package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // the container image has no time zones
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/thronejuice/cmms-portfolio/api/internal/authz"
	"github.com/thronejuice/cmms-portfolio/api/internal/domain"
	"github.com/thronejuice/cmms-portfolio/api/internal/repo"
)

var (
	ErrTransition     = &Error{Status: 409, Code: "invalid_transition", Message: "สถานะของใบงานเปลี่ยนไปแล้ว หรือทำขั้นตอนนี้ไม่ได้"}
	ErrEnded          = &Error{Status: 409, Code: "work_order_ended", Message: "ใบงานนี้จบแล้ว แก้ไม่ได้"}
	ErrNotTaken       = &Error{Status: 409, Code: "not_assigned", Message: "งานนี้ยังไม่มีช่างรับ"}
	ErrTaken          = &Error{Status: 409, Code: "already_assigned", Message: "งานนี้มีช่างรับแล้ว"}
	ErrNotTriaged     = &Error{Status: 409, Code: "not_triaged", Message: "เริ่มคัดกรองก่อน จึงจะมอบหมายได้"}
	ErrOwnRepair      = &Error{Status: 403, Code: "own_repair", Message: "ผู้ที่ซ่อมงานนี้ยืนยันเครื่อง อนุมัติ หรือปิดงานเองไม่ได้"}
	ErrCannotCancel   = &Error{Status: 409, Code: "not_cancellable", Message: "ช่างเริ่มซ่อมแล้วหรือใบจบแล้ว ขอยกเลิกไม่ได้"}
	ErrRequestExists  = &Error{Status: 409, Code: "request_exists", Message: "มีคำขอที่รอคำตอบอยู่แล้ว"}
	ErrNoRequest      = &Error{Status: 409, Code: "no_open_request", Message: "ไม่มีคำขอที่รอคำตอบ"}
	ErrStoppedAlready = &Error{Status: 409, Code: "already_stopped", Message: "เครื่องถูกบันทึกว่าหยุดอยู่แล้ว"}
	ErrNeverStopped   = &Error{Status: 409, Code: "never_stopped", Message: "ใบนี้ยังไม่มีเวลาเครื่องหยุด"}
	ErrNotWaiting     = &Error{Status: 409, Code: "not_waiting", Message: "ใบนี้ไม่ได้อยู่ในสถานะรอ"}
	ErrNoException    = &Error{Status: 409, Code: "no_exception_needed", Message: "ใบนี้ไม่ต้องขอข้อยกเว้น"}
	ErrCrewScope      = &Error{Status: 409, Code: "crew_out_of_scope", Message: "ช่างในใบงานนี้ไม่ได้ดูแลไลน์ของเครื่องใหม่ เปลี่ยนช่างก่อน"}
)

const (
	operator   = "operator"
	technician = "technician"
	supervisor = "supervisor"
	manager    = "manager"
	production = "prod_supervisor"
	admin      = "admin"
)

// job is one change to a locked work order, inside one transaction.
type job struct {
	context.Context
	tx     *repo.Store
	by     Actor
	w      repo.WorkOrder
	before repo.WorkOrder // as last written to the audit log
	crew   []repo.CrewMember
	now    time.Time
}

// change runs fn on a locked job that the caller may see, and returns the result. Other jobs that fn reads are locked with it.
func (s *Service) change(ctx context.Context, by Actor, id uuid.UUID, fn func(*job) error, also ...uuid.UUID) (d WorkOrderDetail, err error) {
	err = s.store.Tx(ctx, func(tx *repo.Store) error {
		j, err := lockJob(ctx, tx, by, id, also...)
		if err != nil {
			return err
		}
		if err := fn(j); err != nil {
			return err
		}
		d, err = detail(ctx, tx, by.Reach(), id)
		return err
	})
	return d, explain(err)
}

func lockJob(ctx context.Context, tx *repo.Store, by Actor, id uuid.UUID, also ...uuid.UUID) (*job, error) {
	if err := tx.LockWorkOrders(ctx, append(also, id)...); err != nil {
		return nil, err
	}
	j := &job{Context: ctx, tx: tx, by: by}
	j.w.ID = id
	if err := j.reload(); err != nil {
		return nil, err
	}
	var err error
	j.now, err = tx.Now(ctx)
	return j, err
}

// reload reads the job again after its machine or crew changed.
func (j *job) reload() (err error) {
	if j.w, err = j.tx.WorkOrder(j, j.by.Reach(), j.w.ID); err != nil {
		return
	}
	j.before = j.w
	j.crew, err = j.tx.Crew(j, j.w.ID)
	return
}

// ---- who may do what

// authority finds a role that lets the caller act on this job: their own, or that of the person they stand in for.
func (a Actor) authority(w repo.WorkOrder, roles ...string) (onBehalfOf *uuid.UUID, ok bool) {
	has := func(mine []string, scopes authz.Scopes) bool {
		return scopes.Covers(w.PlantID, &w.AreaID, &w.LineID) && slices.ContainsFunc(mine, func(r string) bool { return slices.Contains(roles, r) })
	}
	if has(a.Roles, a.Scopes) {
		return nil, true
	}
	for _, x := range a.Actings {
		if has(x.Roles, x.Scopes) {
			return &x.PrincipalID, true
		}
	}
	return nil, false
}

func (j *job) allow(roles ...string) (*uuid.UUID, error) {
	if behalf, ok := j.by.authority(j.w, roles...); ok {
		return behalf, nil
	}
	return nil, ErrForbidden
}

func (j *job) inCrew(id uuid.UUID) bool {
	return slices.ContainsFunc(j.crew, func(m repo.CrewMember) bool { return m.UserID == id })
}

func (j *job) crewIDs() (ids []uuid.UUID) {
	for _, m := range j.crew {
		ids = append(ids, m.UserID)
	}
	return
}

// recorder lets the crew and the supervisor write down the repair, from the moment somebody has the job until it is closed.
func (j *job) recorder() (*uuid.UUID, error) {
	if j.w.Status.IsEnded() {
		return nil, ErrEnded
	}
	var behalf *uuid.UUID
	if !j.inCrew(j.by.User.ID) {
		var err error
		if behalf, err = j.allow(supervisor); err != nil {
			return nil, err
		}
	}
	if j.w.Status.IsUnowned() {
		return nil, ErrNotTaken
	}
	return behalf, nil
}

// notOwnRepair keeps the people who did the repair from confirming it themselves.
func (j *job) notOwnRepair() error {
	did, err := j.tx.DidRepair(j, j.w.ID, j.by.User.ID)
	if err == nil && did {
		err = ErrOwnRepair
	}
	return err
}

// mover checks the caller's right to take a step of the workflow.
func (j *job) mover(step domain.Transition) (*uuid.UUID, error) {
	if step.To == domain.Acknowledged && j.w.Status.IsUnowned() { // taking an urgent job
		if !j.w.Urgent() || !j.by.OnDuty {
			return nil, ErrForbidden
		}
		return j.allow(technician)
	}
	roles := step.Roles
	if !j.inCrew(j.by.User.ID) {
		roles = slices.DeleteFunc(slices.Clone(roles), func(r string) bool { return r == technician })
	}
	behalf, err := j.allow(roles...)
	if err == nil && (step.To == domain.Restored || step.To == domain.Closed) {
		err = j.notOwnRepair()
	}
	return behalf, err
}

// ---- writing it down

func (j *job) event(behalf *uuid.UUID, note string) error {
	return j.tx.AddEvent(j, j.w.ID, j.w.Status, j.by.User.ID, behalf, note)
}

func (j *job) audit(behalf *uuid.UUID, action string, before, after any) error {
	return addAudit(j, j.tx, &j.by, repo.AuditLog{LineID: &j.w.LineID, OnBehalfOfID: behalf, EntityType: "work_order", EntityID: j.w.ID.String(), Action: action, IP: j.by.IP}, before, after)
}

// save writes the job's own fields with an audit entry.
func (j *job) save(behalf *uuid.UUID, action string) error {
	if err := j.tx.SaveWorkOrder(j, j.w); err != nil {
		return err
	}
	err := j.audit(behalf, action, j.before, j.w)
	j.before = j.w
	return err
}

// send notifies everyone listed except the person who caused it.
func (j *job) send(to []uuid.UUID, title, level string) error {
	return notify(j, j.tx, j.by, j.w, to, title, level)
}

func (j *job) sendRole(role, title, level string) error {
	return notifyRole(j, j.tx, j.by, j.w, role, false, title, level)
}

func (j *job) clock(at time.Time) string {
	return at.In(location(j.w.Timezone)).Format("02/01/2006 15:04")
}

var locations sync.Map // reading a time zone again for every cell of a report is slow

func location(name string) *time.Location {
	if known, ok := locations.Load(name); ok {
		return known.(*time.Location)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		loc = time.UTC
	}
	locations.Store(name, loc)
	return loc
}

// ---- triage and assignment

type Triage struct {
	Priority    string  `json:"priority"`
	ImpactNote  *string `json:"impact_note"`
	AffectedQty *int    `json:"affected_qty"`
}

func (in *Triage) check() error {
	impact, problems := impactProblems(in.ImpactNote, in.AffectedQty)
	if !slices.Contains([]string{"P1", "P2", "P3", "P4"}, in.Priority) {
		problems = append(problems, "priority: ต้องเป็น P1–P4")
	}
	if len(problems) > 0 {
		return invalid(problems...)
	}
	in.ImpactNote = impact
	return nil
}

// Triage sets the priority and the effect on production. The new priority is measured from the original
// times, against the SLA the job was opened under.
func (s *Service) Triage(ctx context.Context, by Actor, id uuid.UUID, in Triage) (WorkOrderDetail, error) {
	if err := in.check(); err != nil {
		return WorkOrderDetail{}, err
	}
	return s.change(ctx, by, id, func(j *job) error { return j.triage(in) })
}

func (j *job) triage(in Triage) error {
	behalf, err := j.allow(supervisor)
	if err != nil {
		return err
	}
	if j.w.Status.IsEnded() {
		return ErrEnded
	}
	old := j.w.Priority
	j.w.Priority, j.w.ImpactNote, j.w.AffectedQty = in.Priority, in.ImpactNote, in.AffectedQty
	if old != j.w.Priority {
		j.w.ExceptionApprovedBy = nil // the approval was for the old priority
		if err := j.event(behalf, fmt.Sprintf("เปลี่ยน Priority %s → %s", old, j.w.Priority)); err != nil {
			return err
		}
	}
	// A technician took the job before anyone reviewed it, so this review completes its triage.
	if !j.w.Status.IsUnowned() && j.w.TriagedAt == nil {
		j.w.TriagedAt = &j.now
		if err := j.event(behalf, "คัดกรองย้อนหลังแล้ว"); err != nil {
			return err
		}
	}
	return j.save(behalf, "triage")
}

type Assignment struct {
	LeadID    uuid.UUID   `json:"lead_id"`
	MemberIDs []uuid.UUID `json:"member_ids"`
}

func (s *Service) Assign(ctx context.Context, by Actor, id uuid.UUID, in Assignment) (WorkOrderDetail, error) {
	return s.change(ctx, by, id, func(j *job) error { return j.assign(in) })
}

func (j *job) assign(in Assignment) error {
	behalf, err := j.allow(supervisor)
	if err != nil {
		return err
	}
	switch {
	case j.w.Status == domain.Submitted:
		return ErrNotTriaged
	case !j.w.Status.IsActive():
		return ErrEnded
	}
	members := slices.DeleteFunc(slices.Clone(in.MemberIDs), func(id uuid.UUID) bool { return id == in.LeadID })
	slices.SortFunc(members, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	members = slices.Compact(members)
	can, err := j.tx.Holders(j, technician, j.w, false)
	if err != nil {
		return err
	}
	if !slices.Contains(can, in.LeadID) {
		return invalid("lead_id: เลือกช่างที่ดูแลไลน์นี้")
	}
	if slices.ContainsFunc(members, func(id uuid.UUID) bool { return !slices.Contains(can, id) }) {
		return invalid("member_ids: เลือกช่างที่ดูแลไลน์นี้")
	}
	was, wasLead, wasCrew := j.w.Status, j.w.LeadID, j.crew
	if err := j.tx.SetCrew(j, j.w.ID, in.LeadID, members); err != nil {
		return err
	}
	if err := j.reload(); err != nil {
		return err
	}
	if was.IsUnowned() {
		j.w.Status = domain.Assigned
	}
	if j.w.TriagedAt == nil {
		j.w.TriagedAt = &j.now
	}
	if err := j.tx.SaveWorkOrder(j, j.w); err != nil {
		return err
	}
	if err := j.event(behalf, "มอบหมาย "+names(j.crew)); err != nil {
		return err
	}
	if err := j.audit(behalf, "assign", map[string]any{"status": was, "crew": wasCrew}, map[string]any{"status": j.w.Status, "crew": j.crew}); err != nil {
		return err
	}
	if err := j.resolve("accepted", "help", "handover"); err != nil {
		return err
	}
	var gone, fresh []uuid.UUID
	for _, m := range wasCrew {
		if !j.inCrew(m.UserID) {
			gone = append(gone, m.UserID)
		}
	}
	for _, m := range j.crew {
		had := slices.ContainsFunc(wasCrew, func(o repo.CrewMember) bool { return o.UserID == m.UserID })
		if !had || m.UserID == in.LeadID && (wasLead == nil || *wasLead != in.LeadID) {
			fresh = append(fresh, m.UserID)
		}
	}
	if err := j.send(gone, fmt.Sprintf("งานนี้ส่งต่อให้ %s แล้ว คุณไม่ต้องทำต่อ", *j.w.LeadName), "info"); err != nil {
		return err
	}
	level := "info"
	if j.serious() {
		level = "critical"
	}
	return j.send(fresh, "คุณได้รับมอบหมายงาน", level)
}

type Dispatch struct {
	Triage
	Assignment
}

// Dispatch triages and assigns a job that nobody has taken, in one step or not at all.
func (s *Service) Dispatch(ctx context.Context, by Actor, id uuid.UUID, in Dispatch) (WorkOrderDetail, error) {
	if err := in.check(); err != nil {
		return WorkOrderDetail{}, err
	}
	return s.change(ctx, by, id, func(j *job) error {
		if _, err := j.allow(supervisor); err != nil {
			return err
		}
		if !j.w.Status.IsUnowned() {
			return ErrTaken
		}
		if j.w.Status == domain.Submitted {
			if err := j.move(StatusChange{To: domain.UnderTriage}); err != nil {
				return err
			}
		}
		if err := j.triage(in.Triage); err != nil {
			return err
		}
		return j.assign(in.Assignment)
	})
}

// Technicians lists who can be assigned to the job, those on duty with the least work first.
func (s *Service) Technicians(ctx context.Context, by Actor, id uuid.UUID) ([]repo.Technician, error) {
	w, err := s.store.WorkOrder(ctx, by.Reach(), id)
	if err != nil {
		return nil, explain(err)
	}
	if _, ok := by.authority(w, supervisor); !ok {
		return nil, ErrForbidden
	}
	ids, err := s.store.Holders(ctx, technician, w, false)
	if err != nil {
		return nil, err
	}
	return s.technicians(ctx, func(id uuid.UUID, _ authz.Scopes) bool { return slices.Contains(ids, id) })
}

// Workforce lists the technicians who work anywhere the caller may look, for those who follow the work of others.
func (s *Service) Workforce(ctx context.Context, by Actor) ([]repo.Technician, error) {
	if !by.Can(authz.ReportRead) && len(by.Actings) == 0 {
		return nil, ErrForbidden
	}
	return s.technicians(ctx, func(_ uuid.UUID, scopes authz.Scopes) bool { return scopes.Overlap(by.Reach()) })
}

func (s *Service) technicians(ctx context.Context, pick func(uuid.UUID, authz.Scopes) bool) ([]repo.Technician, error) {
	scopes, err := s.store.TechnicianScopes(ctx)
	if err != nil {
		return nil, err
	}
	var ids []uuid.UUID
	for id, x := range scopes {
		if pick(id, x) {
			ids = append(ids, id)
		}
	}
	list, err := s.store.Technicians(ctx, ids)
	for i := range list {
		list[i].Scopes = scopes[list[i].UserID]
	}
	return list, err
}

// ---- the workflow

type StatusChange struct {
	To                 domain.Status `json:"to"`
	Reason             string        `json:"reason"`
	DuplicateOfID      *uuid.UUID    `json:"duplicate_of_id"`
	PartsEta           *time.Time    `json:"parts_eta"`
	MachineStopped     bool          `json:"machine_stopped"` // when reopening
	BreachReasonID     *uuid.UUID    `json:"breach_reason_id"`
	UnknownCauseReason string        `json:"unknown_cause_reason"`
}

// ChangeStatus takes one step of the workflow. Only Assign moves a job to Assigned, because that needs a technician.
func (s *Service) ChangeStatus(ctx context.Context, by Actor, id uuid.UUID, in StatusChange) (WorkOrderDetail, error) {
	var also []uuid.UUID
	if in.To == domain.Duplicate {
		if in.DuplicateOfID == nil || *in.DuplicateOfID == id {
			return WorkOrderDetail{}, invalid("duplicate_of_id: เลือกใบงานหลักที่ซ้ำก่อน")
		}
		also = append(also, *in.DuplicateOfID)
	}
	return s.change(ctx, by, id, func(j *job) error { return j.move(in) }, also...)
}

func (j *job) move(in StatusChange) error {
	step, ok := domain.FindTransition(j.w.Status, in.To)
	if !ok {
		return ErrTransition
	}
	behalf, err := j.mover(step)
	if err != nil {
		return err
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if n := utf8.RuneCountInString(in.Reason); step.Reason && n == 0 || n > 500 {
		return invalid("reason: ต้องระบุ และยาวไม่เกิน 500 ตัวอักษร")
	}
	was, note := j.w.Status, in.Reason
	j.w.PartsEta, j.w.ProductionReadyAt = nil, nil
	switch in.To {
	case domain.Duplicate:
		target, err := j.tx.WorkOrder(j, j.by.Reach(), *in.DuplicateOfID)
		if err != nil && !errors.Is(err, repo.ErrNotFound) {
			return err
		}
		if err != nil || target.Type != "BM" || target.Status.IsVoid() {
			return invalid("duplicate_of_id: ต้องเป็นใบแจ้งซ่อมที่ยังไม่ถูกยกเลิก")
		}
		j.w.DuplicateOfID, note = &target.ID, "ซ้ำกับ "+target.No
	case domain.Acknowledged:
		if was.IsUnowned() { // the first one to take it leads
			others := slices.DeleteFunc(j.crewIDs(), func(id uuid.UUID) bool { return id == j.by.User.ID || j.w.LeadID != nil && id == *j.w.LeadID })
			if err := j.tx.SetCrew(j, j.w.ID, j.by.User.ID, others); err != nil {
				return err
			}
			if err := j.reload(); err != nil {
				return err
			}
			note = "ช่างรับงานเอง"
		}
		first(&j.w.AcknowledgedAt, j.now)
	case domain.OnSite:
		first(&j.w.ArrivedAt, j.now)
	case domain.WaitingParts:
		if in.PartsEta != nil {
			if !in.PartsEta.After(j.now) {
				return invalid("parts_eta: ต้องอยู่ในอนาคต")
			}
			j.w.PartsEta = in.PartsEta
			note += " · คาดว่าได้ " + j.clock(*in.PartsEta)
		}
	case domain.Restored:
		j.w.RestoredAt = &j.now
	case domain.Reopened:
		j.w.RestoredAt, j.w.ExceptionApprovedBy = nil, nil
		if err := j.tx.StartRestoration(j, j.w.ID, j.now); err != nil {
			return err
		}
		if in.MachineStopped {
			j.w.StoppedSince = &j.now
			if err := j.tx.StartDowntime(j, j.w.ID, j.now); err != nil {
				return err
			}
		}
	case domain.Closed:
		if note, err = j.close(in); err != nil {
			return err
		}
	}
	if in.To == domain.Restored || in.To.IsVoid() {
		j.w.StoppedSince = nil
		if err := j.tx.EndClocks(j, j.w.ID, j.now); err != nil {
			return err
		}
	}
	j.w.Status = in.To
	if err := j.save(behalf, "change_status"); err != nil {
		return err
	}
	if err := j.event(behalf, note); err != nil {
		return err
	}
	if was == domain.WaitingProduction {
		if err := j.resume(behalf); err != nil {
			return err
		}
	}
	if !in.To.IsActive() || in.To == domain.Testing {
		if err := j.resolve("withdrawn", "help", "handover"); err != nil {
			return err
		}
	}
	if err := j.endCancelRequest(); err != nil {
		return err
	}
	return j.announce(was)
}

// close checks that the record is complete. It returns the note for the history.
func (j *job) close(in StatusChange) (note string, err error) {
	var missing []string
	if j.w.FailureCategoryID == nil {
		missing = append(missing, "ยังไม่ระบุประเภทความเสีย")
	}
	if j.w.RootCauseID == nil {
		missing = append(missing, "ยังไม่ระบุสาเหตุราก")
	}
	if j.w.RepairActionID == nil {
		missing = append(missing, "ยังไม่ระบุวิธีซ่อม")
	}
	if j.needsException() {
		if j.w.ExceptionApprovedBy == nil {
			missing = append(missing, "P1/P2 ที่ไม่ทราบสาเหตุ ต้องให้ผู้จัดการบำรุงอนุมัติ")
		}
	} else if j.w.RootCauseUnknown {
		reason, err := optional("unknown_cause_reason", &in.UnknownCauseReason, 500)
		if err != nil {
			return "", err
		}
		if j.w.UnknownCauseReason = reason; reason == nil {
			missing = append(missing, "ต้องระบุเหตุผลที่ไม่ทราบสาเหตุ (unknown_cause_reason)")
		}
	}
	meters, _, err := measure(j, j.tx, j.w)
	if err != nil {
		return "", err
	}
	if domain.Breached(meters) {
		if in.BreachReasonID == nil {
			missing = append(missing, "เกิน SLA ต้องระบุสาเหตุ (breach_reason_id)")
		} else {
			t, err := j.term("breach_reason_id", "sla_breach_reason", *in.BreachReasonID, nil)
			if err != nil {
				return "", err
			}
			j.w.BreachReasonID, note = &t.ID, "สาเหตุเกิน SLA: "+t.Name
		}
	}
	if len(missing) > 0 {
		return "", &Error{Status: 409, Code: "close_blocked", Message: "ยังปิดงานไม่ได้", Details: missing}
	}
	j.w.ClosedAt = &j.now
	first(&j.w.TriagedAt, j.now)
	return note, nil
}

func (j *job) serious() bool        { return j.w.Priority == "P1" || j.w.Priority == "P2" }
func (j *job) needsException() bool { return j.w.RootCauseUnknown && j.serious() }

// announce tells the people who have to act next, and the reporter.
func (j *job) announce(was domain.Status) error {
	var errs []error
	role := func(role, title, level string) { errs = append(errs, j.sendRole(role, title, level)) }
	send := func(to []uuid.UUID, title, level string) { errs = append(errs, j.send(to, title, level)) }
	reporter := []uuid.UUID{j.w.ReporterID}
	switch to := j.w.Status; to {
	case domain.Acknowledged:
		if was.IsUnowned() {
			title := j.by.User.Name + " รับงานเอง"
			if j.w.TriagedAt == nil {
				title += " รอคัดกรองย้อนหลัง"
			}
			role(supervisor, title, "info")
		}
		send(reporter, *j.w.LeadName+" รับงานของคุณแล้ว", "info")
	case domain.OnSite:
		send(reporter, "ช่างถึงหน้างานแล้ว", "info")
	case domain.WaitingParts:
		title := "งานรออะไหล่"
		if j.w.PartsEta != nil {
			title += " คาดว่าได้ " + j.clock(*j.w.PartsEta)
		}
		role(supervisor, title, "warning")
	case domain.WaitingProduction:
		role(production, "ช่างรอฝ่ายผลิต", "warning")
	case domain.Testing:
		role(production, "ซ่อมเสร็จ รอยืนยันเครื่อง", "warning")
	case domain.Repairing:
		if was == domain.Testing {
			send(j.crewIDs(), "ทดสอบไม่ผ่าน ซ่อมต่อ", "critical")
		}
	case domain.Restored:
		role(supervisor, "เครื่องกลับมาผลิตได้ รอปิดงาน", "info")
		send(reporter, "เครื่องกลับมาผลิตได้แล้ว", "info")
		if j.needsException() {
			role(manager, "ไม่ทราบสาเหตุราก รออนุมัติข้อยกเว้น", "warning")
		}
	case domain.Reopened:
		to := j.crewIDs()
		boss, err := j.tx.Holders(j, supervisor, j.w, false)
		errs = append(errs, err)
		if j.w.Urgent() {
			duty, err := j.tx.Holders(j, technician, j.w, true)
			errs = append(errs, err)
			to = append(to, duty...)
		}
		send(append(to, boss...), "เครื่องเสียอีก งานถูกเปิดใหม่", "critical")
	default:
		if to.IsEnded() {
			send(reporter, "ใบแจ้งของคุณ: "+to.Label(), "info")
		}
	}
	return errors.Join(errs...)
}

// ---- requests

// resolve answers an open request of these kinds, if there is one.
func (j *job) resolve(status string, kinds ...string) error {
	r, err := j.tx.OpenRequest(j, j.w.ID, kinds...)
	if err != nil || r == nil {
		return err
	}
	return j.tx.ResolveRequest(j, r.ID, status, j.by.User.ID)
}

// endCancelRequest answers the reporter's request once the job is cancelled, or once the repair has begun.
func (j *job) endCancelRequest() error {
	if j.w.Status.IsCancellable() {
		return nil
	}
	if j.w.Status.IsVoid() {
		return j.resolve("accepted", "cancel")
	}
	r, err := j.tx.OpenRequest(j, j.w.ID, "cancel")
	if err != nil || r == nil {
		return err
	}
	if err := j.tx.ResolveRequest(j, r.ID, "declined", j.by.User.ID); err != nil {
		return err
	}
	return j.send([]uuid.UUID{r.RequestedBy}, "ยกเลิกใบไม่ได้แล้ว เพราะช่างเริ่มซ่อม", "warning")
}

// ask opens a request, or fails when one is waiting for an answer.
func (j *job) ask(behalf *uuid.UUID, kind, label, action, reason string) error {
	if err := j.tx.AddRequest(j, j.w.ID, kind, j.by.User.ID, reason); err != nil {
		return err // a second one breaks work_order_requests_open_key
	}
	if err := j.event(behalf, label+": "+reason); err != nil {
		return err
	}
	return j.audit(behalf, action, nil, map[string]string{"kind": kind, "reason": reason})
}

// RequestCancel lets the reporter withdraw a wrong report. The supervisor decides.
func (s *Service) RequestCancel(ctx context.Context, by Actor, id uuid.UUID, reason string) (WorkOrderDetail, error) {
	reason, err := required("reason", reason, 500)
	if err != nil {
		return WorkOrderDetail{}, err
	}
	return s.change(ctx, by, id, func(j *job) error {
		if j.w.ReporterID != by.User.ID {
			return ErrForbidden
		}
		if !j.w.Status.IsCancellable() {
			return ErrCannotCancel
		}
		if err := j.ask(nil, "cancel", "ผู้แจ้งขอยกเลิก", "request_cancel", reason); err != nil {
			return err
		}
		to, err := j.tx.Holders(j, supervisor, j.w, false)
		if err != nil {
			return err
		}
		if j.w.LeadID != nil {
			to = append(to, *j.w.LeadID)
		}
		return j.send(to, "ผู้แจ้งขอยกเลิกใบ", "warning")
	})
}

func (s *Service) DeclineCancel(ctx context.Context, by Actor, id uuid.UUID, reason string) (WorkOrderDetail, error) {
	reason, err := required("reason", reason, 500)
	if err != nil {
		return WorkOrderDetail{}, err
	}
	return s.change(ctx, by, id, func(j *job) error {
		behalf, err := j.allow(supervisor)
		if err != nil {
			return err
		}
		r, err := j.tx.OpenRequest(j, id, "cancel")
		if err != nil {
			return err
		}
		if r == nil {
			return ErrNoRequest
		}
		if err := j.tx.ResolveRequest(j, r.ID, "declined", by.User.ID); err != nil {
			return err
		}
		if err := j.event(behalf, "ไม่ยกเลิกใบ: "+reason); err != nil {
			return err
		}
		if err := j.audit(behalf, "decline_cancel", nil, map[string]string{"reason": reason}); err != nil {
			return err
		}
		to := []uuid.UUID{r.RequestedBy}
		if j.w.LeadID != nil {
			to = append(to, *j.w.LeadID)
		}
		return j.send(to, "ไม่ยกเลิกใบ: "+reason, "info")
	})
}

type HelpRequest struct {
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
}

// RequestHelp asks the supervisor for another pair of hands, or to pass the job on. The crew stays responsible until the supervisor reassigns.
func (s *Service) RequestHelp(ctx context.Context, by Actor, id uuid.UUID, in HelpRequest) (WorkOrderDetail, error) {
	label := map[string]string{"help": "ขอคนช่วย", "handover": "ขอส่งต่องาน"}[in.Kind]
	if label == "" {
		return WorkOrderDetail{}, invalid("kind: ต้องเป็น help หรือ handover")
	}
	reason, err := required("reason", in.Reason, 500)
	if err != nil {
		return WorkOrderDetail{}, err
	}
	return s.change(ctx, by, id, func(j *job) error {
		if !j.inCrew(by.User.ID) {
			return ErrForbidden
		}
		if !j.w.Status.IsActive() {
			return ErrEnded
		}
		if j.w.Status.IsUnowned() {
			return ErrNotTaken
		}
		if err := j.ask(nil, in.Kind, label, "request_help", reason); err != nil {
			return err
		}
		return j.sendRole(supervisor, by.User.Name+" "+label, "warning")
	})
}

// CloseHelp ends the request without a change of crew: withdrawn by the one who asked, or declined by the supervisor.
func (s *Service) CloseHelp(ctx context.Context, by Actor, id uuid.UUID) (WorkOrderDetail, error) {
	return s.change(ctx, by, id, func(j *job) error {
		r, err := j.tx.OpenRequest(j, id, "help", "handover")
		if err != nil {
			return err
		}
		if r == nil {
			return ErrNoRequest
		}
		status, behalf := "withdrawn", (*uuid.UUID)(nil)
		if r.RequestedBy != by.User.ID {
			status = "declined"
			if behalf, err = j.allow(supervisor); err != nil {
				return err
			}
		}
		if err := j.tx.ResolveRequest(j, r.ID, status, by.User.ID); err != nil {
			return err
		}
		if err := j.event(behalf, "ปิดคำขอของช่าง"); err != nil {
			return err
		}
		if err := j.audit(behalf, "close_help", nil, map[string]string{"status": status}); err != nil {
			return err
		}
		return j.send([]uuid.UUID{r.RequestedBy}, "หัวหน้าปิดคำขอของคุณ ทำงานเดิมต่อ", "info")
	})
}

// ---- recording the repair

type Classification struct {
	FailureCategoryID *uuid.UUID `json:"failure_category_id"`
	RootCauseID       *uuid.UUID `json:"root_cause_id"`
	RepairActionID    *uuid.UUID `json:"repair_action_id"`
	Diagnosis         *string    `json:"diagnosis"`
}

// Classify replaces the findings. What is left out is cleared.
func (s *Service) Classify(ctx context.Context, by Actor, id uuid.UUID, in Classification) (WorkOrderDetail, error) {
	diagnosis, err := optional("diagnosis", in.Diagnosis, 2000)
	if err != nil {
		return WorkOrderDetail{}, err
	}
	return s.change(ctx, by, id, func(j *job) error {
		behalf, err := j.recorder()
		if err != nil {
			return err
		}
		unknown := false
		for _, f := range []struct {
			field, kind string
			new, old    *uuid.UUID
		}{{"failure_category_id", "failure_category", in.FailureCategoryID, j.w.FailureCategoryID}, {"root_cause_id", "root_cause", in.RootCauseID, j.w.RootCauseID}, {"repair_action_id", "repair_action", in.RepairActionID, j.w.RepairActionID}} {
			if f.new != nil {
				t, err := j.term(f.field, f.kind, *f.new, f.old)
				if err != nil {
					return err
				}
				unknown = unknown || t.IsUnknown
			}
		}
		if !same(in.RootCauseID, j.w.RootCauseID) { // the approval was for the old cause
			j.w.ExceptionApprovedBy, j.w.UnknownCauseReason = nil, nil
		}
		wasUnknown := j.w.RootCauseUnknown
		j.w.FailureCategoryID, j.w.RootCauseID, j.w.RepairActionID, j.w.Diagnosis, j.w.RootCauseUnknown = in.FailureCategoryID, in.RootCauseID, in.RepairActionID, diagnosis, unknown
		if err := j.save(behalf, "classify"); err != nil {
			return err
		}
		if j.needsException() && !wasUnknown && j.w.Status == domain.Restored {
			return j.sendRole(manager, "ไม่ทราบสาเหตุราก รออนุมัติข้อยกเว้น", "warning")
		}
		return nil
	})
}

// term checks a choice from the lists. One that was retired later stays valid where it was already chosen.
func (j *job) term(field, kind string, id uuid.UUID, old *uuid.UUID) (repo.Term, error) {
	t, err := j.tx.Term(j, id)
	if err != nil && !errors.Is(err, repo.ErrNotFound) {
		return t, err
	}
	if err != nil || t.Kind != kind || !t.IsActive && !same(old, &id) {
		return t, invalid(field + ": เลือกจากรายการที่ใช้งานอยู่")
	}
	return t, nil
}

type WorkLogInput struct {
	UserID    *uuid.UUID `json:"user_id"` // the caller if left out
	Activity  string     `json:"activity"`
	StartedAt time.Time  `json:"started_at"`
	EndedAt   time.Time  `json:"ended_at"`
}

func (s *Service) AddWorkLog(ctx context.Context, by Actor, id uuid.UUID, in WorkLogInput) (WorkOrderDetail, error) {
	activity, err := required("activity", in.Activity, 500)
	if err != nil {
		return WorkOrderDetail{}, err
	}
	who := by.User.ID
	if in.UserID != nil {
		who = *in.UserID
	}
	return s.change(ctx, by, id, func(j *job) error {
		behalf, err := j.recorder()
		if err != nil {
			return err
		}
		if !j.inCrew(who) {
			return invalid("user_id: เลือกช่างที่อยู่ในใบงานนี้")
		}
		if who != by.User.ID && !same(j.w.LeadID, &by.User.ID) { // the lead or a supervisor may write for others
			if _, err := j.allow(supervisor); err != nil {
				return err
			}
		}
		if !in.StartedAt.Before(in.EndedAt) {
			return invalid("ended_at: เวลาสิ้นสุดต้องหลังเวลาเริ่ม")
		}
		if in.EndedAt.After(j.now.Add(clockSlack)) {
			return invalid("ended_at: เวลาทำงานต้องไม่อยู่ในอนาคต")
		}
		logs, err := j.tx.WorkLogs(j, id)
		if err != nil {
			return err
		}
		for _, l := range logs {
			if l.UserID == who && l.StartedAt.Before(in.EndedAt) && in.StartedAt.Before(l.EndedAt) {
				return invalid("started_at: เวลาซ้อนกับรายการเดิมของช่างคนนี้")
			}
		}
		entry := repo.WorkLog{UserID: who, Activity: activity, StartedAt: in.StartedAt, EndedAt: in.EndedAt}
		if err := j.tx.AddWorkLog(j, id, entry, by.User.ID); err != nil {
			return err
		}
		return j.audit(behalf, "add_work_log", nil, map[string]any{"user_id": who, "activity": activity, "started_at": in.StartedAt, "ended_at": in.EndedAt})
	})
}

// SetPart records the total of one part used on the job, so that a retry does not count twice and a mistake can be corrected.
func (s *Service) SetPart(ctx context.Context, by Actor, id uuid.UUID, p repo.Part) (d WorkOrderDetail, err error) {
	if p.Code, err = required("code", strings.ToUpper(p.Code), 50); err != nil {
		return
	}
	if !(p.Qty >= 0 && p.Qty <= 1_000_000) || p.Qty > 0 && p.Qty < 0.001 {
		return d, invalid("qty: ต้องไม่ติดลบ ใส่ 0 เพื่อลบรายการ")
	}
	if p.Qty > 0 {
		if p.Name, err = required("name", p.Name, 200); err != nil {
			return
		}
		if p.Unit, err = required("unit", p.Unit, 30); err != nil {
			return
		}
	}
	return s.change(ctx, by, id, func(j *job) error {
		behalf, err := j.recorder()
		if err != nil {
			return err
		}
		parts, err := j.tx.Parts(j, id)
		if err != nil {
			return err
		}
		var before any
		if i := slices.IndexFunc(parts, func(x repo.Part) bool { return x.Code == p.Code }); i >= 0 {
			before = parts[i]
		}
		if err := j.tx.SetPart(j, id, p); err != nil {
			return err
		}
		return j.audit(behalf, "set_part", before, p)
	})
}

func (s *Service) AddComment(ctx context.Context, by Actor, id uuid.UUID, text string) (WorkOrderDetail, error) {
	text, err := required("text", text, 1000)
	if err != nil {
		return WorkOrderDetail{}, err
	}
	return s.change(ctx, by, id, func(j *job) error {
		if _, err := j.allow(operator, technician, supervisor, manager, production, admin); err != nil {
			return err
		}
		if j.w.Status.IsEnded() {
			return ErrEnded
		}
		to, err := j.tx.Holders(j, supervisor, j.w, false)
		if err != nil {
			return err
		}
		thread, err := j.tx.Comments(j, id)
		if err != nil {
			return err
		}
		for _, c := range thread {
			to = append(to, c.UserID)
		}
		if err := j.tx.AddComment(j, id, by.User.ID, text); err != nil {
			return err
		}
		short := []rune(text)
		if len(short) > 60 {
			short = append(short[:60:60], '…')
		}
		return j.send(append(append(to, j.w.ReporterID), j.crewIDs()...), by.User.Name+": "+string(short), "info")
	})
}

// ---- the machine

// MachineStopped starts the downtime of a machine that was still running when it was reported.
func (s *Service) MachineStopped(ctx context.Context, by Actor, id uuid.UUID) (WorkOrderDetail, error) {
	return s.change(ctx, by, id, func(j *job) error {
		behalf, err := j.recorder()
		if err != nil {
			return err
		}
		if !j.w.Status.IsActive() {
			return ErrTransition
		}
		if j.w.StoppedSince != nil {
			return ErrStoppedAlready
		}
		if err := j.tx.StartDowntime(j, id, j.now); err != nil {
			return err
		}
		if err := j.event(behalf, "เครื่องหยุด (เริ่มนับ downtime)"); err != nil {
			return err
		}
		return j.audit(behalf, "machine_stopped", nil, map[string]any{"stopped_at": j.now})
	})
}

type StopCorrection struct {
	StoppedAt time.Time `json:"stopped_at"`
	Reason    string    `json:"reason"`
}

// CorrectStop changes when the machine first stopped. The SLA clock moves with it if the report said the machine was down.
func (s *Service) CorrectStop(ctx context.Context, by Actor, id uuid.UUID, in StopCorrection) (WorkOrderDetail, error) {
	reason, err := required("reason", in.Reason, 500)
	if err != nil {
		return WorkOrderDetail{}, err
	}
	return s.change(ctx, by, id, func(j *job) error {
		behalf, err := j.allow(supervisor)
		if err != nil {
			return err
		}
		if j.w.Status.IsEnded() {
			return ErrEnded
		}
		stops, err := j.tx.Downtimes(j, id)
		if err != nil {
			return err
		}
		if len(stops) == 0 {
			return ErrNeverStopped
		}
		old, reportedStopped := stops[0], j.w.MachineCondition == "stopped"
		// The machine ran well before the report, and between two failures.
		periods, err := j.tx.Restorations(j, id)
		if err != nil {
			return err
		}
		wrongSince := j.w.ReportedAt
		for _, p := range periods {
			if !p.StartedAt.After(old.StartedAt) {
				wrongSince = p.StartedAt
			}
		}
		switch {
		case in.StoppedAt.After(j.now), old.EndedAt != nil && !in.StoppedAt.Before(*old.EndedAt):
			return invalid("stopped_at: ต้องอยู่ก่อนเวลากลับมาผลิต และไม่อยู่ในอนาคต")
		case reportedStopped && in.StoppedAt.After(j.w.ReportedAt):
			return invalid("stopped_at: เครื่องที่แจ้งว่าหยุด ต้องหยุดก่อนหรือพร้อมเวลาแจ้ง")
		case !reportedStopped && in.StoppedAt.Before(wrongSince):
			return invalid("stopped_at: ก่อนหน้านั้นเครื่องยังเดินอยู่ เวลาหยุดต้องไม่ก่อนเวลาแจ้งหรือเวลาเปิดใหม่")
		}
		if err := j.tx.MoveFirstStop(j, id, in.StoppedAt, reportedStopped); err != nil {
			return err
		}
		if reportedStopped {
			j.w.DetectedAt = in.StoppedAt
		}
		if err := j.tx.SaveWorkOrder(j, j.w); err != nil {
			return err
		}
		if err := j.event(behalf, "แก้เวลาเครื่องหยุด: "+reason); err != nil {
			return err
		}
		return j.audit(behalf, "correct_stop", map[string]any{"stopped_at": old.StartedAt}, map[string]any{"stopped_at": in.StoppedAt, "reason": reason})
	})
}

type AssetCorrection struct {
	AssetID uuid.UUID `json:"asset_id"`
	Reason  string    `json:"reason"`
}

// CorrectAsset moves a report to the right machine. The SLA agreed when it was opened stays.
func (s *Service) CorrectAsset(ctx context.Context, by Actor, id uuid.UUID, in AssetCorrection) (WorkOrderDetail, error) {
	reason, err := required("reason", in.Reason, 500)
	if err != nil {
		return WorkOrderDetail{}, err
	}
	return s.change(ctx, by, id, func(j *job) error {
		behalf, err := j.allow(supervisor)
		if err != nil {
			return err
		}
		if j.w.Status.IsEnded() {
			return ErrEnded
		}
		next, err := j.tx.AssetBy(j, by.Reach(), "id", in.AssetID)
		if err != nil && !errors.Is(err, repo.ErrNotFound) {
			return err
		}
		if err != nil || !next.IsActive || next.ID == j.w.AssetID {
			return invalid("asset_id: เลือกเครื่องอื่นที่ใช้งานอยู่")
		}
		old := j.before
		if err := j.tx.ChangeAsset(j, id, next.ID); err != nil {
			return err
		}
		if err := j.reload(); err != nil {
			return err
		}
		can, err := j.tx.Holders(j, technician, j.w, false)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(j.crew, func(m repo.CrewMember) bool { return !slices.Contains(can, m.UserID) }) {
			return ErrCrewScope
		}
		if err := j.event(behalf, fmt.Sprintf("แก้เครื่อง %s %s → %s %s: %s", old.AssetCode, old.AssetName, next.AssetCode, next.Name, reason)); err != nil {
			return err
		}
		if err := j.audit(behalf, "correct_asset", map[string]any{"asset_id": old.AssetID, "asset_code": old.AssetCode}, map[string]any{"asset_id": next.ID, "asset_code": next.AssetCode, "reason": reason}); err != nil {
			return err
		}
		return j.send(append(j.crewIDs(), j.w.ReporterID), "แก้เครื่องเป็น "+next.Name, "warning")
	})
}

// ---- waiting and approval

// SetPartsEta says when the parts are expected, while the job waits for them.
func (s *Service) SetPartsEta(ctx context.Context, by Actor, id uuid.UUID, eta time.Time) (WorkOrderDetail, error) {
	return s.change(ctx, by, id, func(j *job) error {
		behalf, err := j.recorder()
		if err != nil {
			return err
		}
		if j.w.Status != domain.WaitingParts {
			return ErrNotWaiting
		}
		if !eta.After(j.now) {
			return invalid("parts_eta: ต้องอยู่ในอนาคต")
		}
		j.w.PartsEta = &eta
		if err := j.save(behalf, "set_parts_eta"); err != nil {
			return err
		}
		title := "คาดว่าได้อะไหล่ " + j.clock(eta)
		if err := j.event(behalf, title); err != nil {
			return err
		}
		if err := j.sendRole(supervisor, title, "info"); err != nil {
			return err
		}
		return j.send([]uuid.UUID{*j.w.LeadID}, title, "info")
	})
}

// ProductionReady tells the crew they can go on. The status stays until they are back, so the wait is not counted as repair time.
func (s *Service) ProductionReady(ctx context.Context, by Actor, id uuid.UUID) (WorkOrderDetail, error) {
	return s.change(ctx, by, id, func(j *job) error {
		behalf, err := j.allow(production)
		if err != nil {
			return err
		}
		if !j.heldByProduction() {
			return ErrNotWaiting
		}
		j.w.ProductionReadyAt = &j.now
		if err := j.save(behalf, "production_ready"); err != nil {
			return err
		}
		if err := j.event(behalf, "ฝ่ายผลิตพร้อมแล้ว"); err != nil {
			return err
		}
		if err := j.resume(behalf); err != nil {
			return err
		}
		return j.send(j.crewIDs(), "ฝ่ายผลิตพร้อมแล้ว ซ่อมต่อได้", "warning")
	})
}

// ApproveUnknownCause lets a P1 or P2 job close although nobody knows the root cause.
func (s *Service) ApproveUnknownCause(ctx context.Context, by Actor, id uuid.UUID, reason string) (WorkOrderDetail, error) {
	reason, err := required("reason", reason, 500)
	if err != nil {
		return WorkOrderDetail{}, err
	}
	return s.change(ctx, by, id, func(j *job) error {
		behalf, err := j.allow(manager)
		if err != nil {
			return err
		}
		if j.w.Status != domain.Restored || !j.needsException() || j.w.ExceptionApprovedBy != nil {
			return ErrNoException
		}
		if err := j.notOwnRepair(); err != nil {
			return err
		}
		j.w.ExceptionApprovedBy, j.w.UnknownCauseReason = &by.User.ID, &reason
		if err := j.save(behalf, "approve_unknown_cause"); err != nil {
			return err
		}
		if err := j.event(behalf, "อนุมัติปิดโดยไม่ทราบสาเหตุ: "+reason); err != nil {
			return err
		}
		return j.sendRole(supervisor, "ข้อยกเว้นอนุมัติแล้ว ปิดงานได้", "info")
	})
}

// ---- helpers

// first sets a time only once.
func first(field **time.Time, at time.Time) {
	if *field == nil {
		*field = &at
	}
}

func same(a, b *uuid.UUID) bool { return a == b || a != nil && b != nil && *a == *b }

func names(crew []repo.CrewMember) string {
	list := make([]string, len(crew))
	for i, m := range crew {
		list[i] = m.Name
	}
	return strings.Join(list, ", ")
}

// optional trims a text. An empty one becomes nil.
func optional(field string, text *string, limit int) (*string, error) {
	if text == nil {
		return nil, nil
	}
	clean := strings.TrimSpace(*text)
	if utf8.RuneCountInString(clean) > limit {
		return nil, invalid(fmt.Sprintf("%s: ยาวได้ไม่เกิน %d ตัวอักษร", field, limit))
	}
	if clean == "" {
		return nil, nil
	}
	return &clean, nil
}

func required(field, text string, limit int) (string, error) {
	clean, err := optional(field, &text, limit)
	if err == nil && clean == nil {
		err = invalid(field + ": ต้องระบุ")
	}
	if err != nil {
		return "", err
	}
	return *clean, nil
}
