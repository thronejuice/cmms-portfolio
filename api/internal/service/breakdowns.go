package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/thronejuice/cmms-portfolio/api/internal/authz"
	"github.com/thronejuice/cmms-portfolio/api/internal/domain"
	"github.com/thronejuice/cmms-portfolio/api/internal/repo"
)

const (
	MaxPhotoBytes = 10 << 20
	maxPhotos     = 10
	// A phone clock may run a little ahead of the server.
	clockSlack = 2 * time.Minute
)

var (
	ErrTransition    = &Error{Status: 409, Code: "invalid_transition", Message: "สถานะของใบงานเปลี่ยนไปแล้ว หรือทำขั้นตอนนี้ไม่ได้"}
	ErrEnded         = &Error{Status: 409, Code: "work_order_ended", Message: "ใบงานนี้จบแล้ว แก้ไม่ได้"}
	ErrKeyReused     = &Error{Status: 409, Code: "idempotency_key_reused", Message: "รหัสคำขอนี้ใช้กับการแจ้งซ่อมอื่นไปแล้ว"}
	ErrCannotCancel  = &Error{Status: 409, Code: "not_cancellable", Message: "ช่างเริ่มซ่อมแล้วหรือใบจบแล้ว ขอยกเลิกไม่ได้"}
	ErrRequestExists = &Error{Status: 409, Code: "request_exists", Message: "มีคำขอที่รอคำตอบอยู่แล้ว"}
	ErrNoRequest     = &Error{Status: 409, Code: "no_open_request", Message: "ไม่มีคำขอที่รอคำตอบ"}
	ErrTooManyPhotos = &Error{Status: 409, Code: "too_many_attachments", Message: "แนบได้ไม่เกิน 10 รูปต่อใบ"}
	ErrPhotoSize     = &Error{Status: 413, Code: "file_too_large", Message: "รูปต้องไม่เกิน 10 MB"}
	ErrPhotoType     = &Error{Status: 415, Code: "unsupported_media_type", Message: "ใช้ได้เฉพาะรูป JPG, PNG หรือ WebP"}
)

// WorkOrderDetail is a job with its history and the SLA it was opened under.
type WorkOrderDetail struct {
	repo.WorkOrder
	SLATarget     repo.SLATarget        `json:"sla_target"`
	Events        []repo.WorkOrderEvent `json:"events"`
	Attachments   []repo.Attachment     `json:"attachments"`
	CancelRequest *repo.Request         `json:"cancel_request"`
}

func (s *Service) WorkOrders(ctx context.Context, by Actor, f repo.WorkOrderFilter, limit, offset int) ([]repo.WorkOrder, int64, error) {
	f.Q = strings.TrimSpace(f.Q)
	return s.store.WorkOrders(ctx, by.Scopes, f, limit, offset)
}

func (s *Service) WorkOrder(ctx context.Context, by Actor, id uuid.UUID) (WorkOrderDetail, error) {
	d, err := detail(ctx, s.store, by.Scopes, id)
	return d, explain(err)
}

func detail(ctx context.Context, st *repo.Store, scopes authz.Scopes, id uuid.UUID) (d WorkOrderDetail, err error) {
	if d.WorkOrder, err = st.WorkOrder(ctx, scopes, id); err != nil {
		return
	}
	if d.Events, err = st.Events(ctx, id); err != nil {
		return
	}
	if d.Attachments, err = st.Attachments(ctx, id); err != nil {
		return
	}
	if d.CancelRequest, err = st.OpenRequest(ctx, id, "cancel"); err != nil {
		return
	}
	v, err := st.SLAVersion(ctx, d.SLAVersionID)
	if err != nil {
		return
	}
	for _, t := range v.Targets {
		if t.Priority == d.Priority {
			d.SLATarget = t
		}
	}
	return
}

type Report struct {
	AssetID          uuid.UUID  `json:"asset_id"`
	Symptom          string     `json:"symptom"`
	MachineCondition string     `json:"machine_condition"`
	SafetyRisk       bool       `json:"safety_risk"`
	HappenedAt       *time.Time `json:"happened_at"` // when it stopped or was noticed; now if left out
	ImpactNote       *string    `json:"impact_note"`
	AffectedQty      *int       `json:"affected_qty"`
	PreviousID       *uuid.UUID `json:"previous_id"` // the closed job this machine came back from
}

// ReportBreakdown opens a job. Sending the same key again returns the first job instead of opening another,
// so a phone that lost its connection can safely retry. created is false in that case.
func (s *Service) ReportBreakdown(ctx context.Context, by Actor, key uuid.UUID, in Report) (d WorkOrderDetail, created bool, err error) {
	in.Symptom = strings.TrimSpace(in.Symptom)
	var problems []string
	if in.AssetID == uuid.Nil {
		problems = append(problems, "asset_id: เลือกเครื่องก่อน")
	}
	if n := utf8.RuneCountInString(in.Symptom); n < 1 || n > 500 {
		problems = append(problems, "symptom: ระบุอาการ ไม่เกิน 500 ตัวอักษร")
	}
	if !slices.Contains([]string{"stopped", "abnormal", "degraded"}, in.MachineCondition) {
		problems = append(problems, "machine_condition: ต้องเป็น stopped, abnormal หรือ degraded")
	}
	impact, more := impactProblems(in.ImpactNote, in.AffectedQty)
	if problems = append(problems, more...); len(problems) > 0 {
		return d, false, invalid(problems...)
	}
	err = s.store.Tx(ctx, func(tx *repo.Store) error {
		if err := tx.Lock(ctx, "report:"+by.User.ID.String()+key.String()); err != nil {
			return err
		}
		if id, ok, err := tx.WorkOrderByKey(ctx, by.User.ID, key); err != nil {
			return err
		} else if ok {
			if d, err = detail(ctx, tx, by.Scopes, id); err != nil {
				return err
			}
			// The machine may have been corrected since, so only the reporter's own words are compared.
			if d.Symptom != in.Symptom {
				return ErrKeyReused
			}
			return nil
		}
		now, err := tx.Now(ctx)
		if err != nil {
			return err
		}
		happened := now
		if in.HappenedAt != nil {
			if in.HappenedAt.After(now.Add(clockSlack)) {
				return invalid("happened_at: ต้องไม่อยู่ในอนาคต")
			}
			if in.HappenedAt.Before(now) {
				happened = *in.HappenedAt
			}
		}
		asset, err := tx.AssetBy(ctx, by.Scopes, "id", in.AssetID)
		if errors.Is(err, repo.ErrNotFound) || err == nil && !asset.IsActive {
			return invalid("asset_id: ไม่พบเครื่องนี้ หรือเลิกใช้งานแล้ว")
		} else if err != nil {
			return err
		}
		if in.PreviousID != nil {
			prev, err := tx.WorkOrder(ctx, by.Scopes, *in.PreviousID)
			if err != nil && !errors.Is(err, repo.ErrNotFound) {
				return err
			}
			if err != nil || prev.AssetID != asset.ID || prev.Status != domain.Closed {
				return invalid("previous_id: ต้องเป็นใบที่ปิดแล้วของเครื่องเดียวกัน")
			}
		}
		sla, err := tx.EffectiveSLA(ctx, asset.PlantID, &now)
		if err != nil {
			return err
		}
		id := uuid.Must(uuid.NewV7())
		if err := tx.CreateBreakdown(ctx, repo.NewWorkOrder{ID: id, AssetID: asset.ID, PlantID: asset.PlantID, ReporterID: by.User.ID, Key: key, SLAVersionID: sla.ID, Symptom: in.Symptom,
			Priority: domain.FirstPriority(in.SafetyRisk), MachineCondition: in.MachineCondition, SafetyRisk: in.SafetyRisk, ImpactNote: impact, AffectedQty: in.AffectedQty,
			DetectedAt: happened, ReportedAt: now, PreviousID: in.PreviousID}); err != nil {
			return err
		}
		if err := tx.AddEvent(ctx, id, domain.Submitted, by.User.ID, ""); err != nil {
			return err
		}
		if d, err = detail(ctx, tx, by.Scopes, id); err != nil {
			return err
		}
		created = true
		if err := auditJob(ctx, tx, by, d.WorkOrder, "report", nil, d.WorkOrder); err != nil {
			return err
		}
		level := "info"
		if d.Urgent() {
			level = "critical"
			if err := notifyRole(ctx, tx, by, d.WorkOrder, "technician", true, "งานด่วน ยังไม่มีคนรับ", level); err != nil {
				return err
			}
		}
		return notifyRole(ctx, tx, by, d.WorkOrder, "supervisor", false, "แจ้งซ่อมใหม่ รอคัดกรอง", level)
	})
	return d, created, explain(err)
}

type Triage struct {
	Priority    string  `json:"priority"`
	ImpactNote  *string `json:"impact_note"`
	AffectedQty *int    `json:"affected_qty"`
}

// Triage sets the priority and the effect on production. The new priority is measured from the original
// times, against the SLA the job was opened under.
func (s *Service) Triage(ctx context.Context, by Actor, id uuid.UUID, in Triage) (WorkOrderDetail, error) {
	impact, problems := impactProblems(in.ImpactNote, in.AffectedQty)
	if !slices.Contains([]string{"P1", "P2", "P3", "P4"}, in.Priority) {
		problems = append(problems, "priority: ต้องเป็น P1–P4")
	}
	if len(problems) > 0 {
		return WorkOrderDetail{}, invalid(problems...)
	}
	return s.change(ctx, by, id, func(tx *repo.Store, w *repo.WorkOrder) error {
		if w.Status.IsEnded() {
			return ErrEnded
		}
		before := *w
		w.Priority, w.ImpactNote, w.AffectedQty = in.Priority, impact, in.AffectedQty
		if err := tx.SaveWorkOrder(ctx, *w); err != nil {
			return err
		}
		if before.Priority != w.Priority {
			if err := tx.AddEvent(ctx, id, w.Status, by.User.ID, fmt.Sprintf("เปลี่ยน Priority %s → %s", before.Priority, w.Priority)); err != nil {
				return err
			}
		}
		return auditJob(ctx, tx, by, *w, "triage", before, *w)
	})
}

type StatusChange struct {
	To            domain.Status `json:"to"`
	Reason        string        `json:"reason"`
	DuplicateOfID *uuid.UUID    `json:"duplicate_of_id"`
}

var voidLabel = map[domain.Status]string{domain.Rejected: "ปฏิเสธ", domain.Cancelled: "ยกเลิก", domain.Duplicate: "ใบซ้ำ"}

// ChangeStatus covers the steps up to handing the job to a technician. The repair itself follows in phase B4.
func (s *Service) ChangeStatus(ctx context.Context, by Actor, id uuid.UUID, in StatusChange) (WorkOrderDetail, error) {
	if in.To != domain.UnderTriage && !in.To.IsVoid() {
		return WorkOrderDetail{}, invalid("to: ต้องเป็น UnderTriage, Rejected, Cancelled หรือ Duplicate")
	}
	in.Reason = strings.TrimSpace(in.Reason)
	var also []uuid.UUID
	if in.To == domain.Duplicate {
		if in.DuplicateOfID == nil || *in.DuplicateOfID == id {
			return WorkOrderDetail{}, invalid("duplicate_of_id: เลือกใบงานหลักที่ซ้ำก่อน")
		}
		also = append(also, *in.DuplicateOfID)
	}
	return s.change(ctx, by, id, func(tx *repo.Store, w *repo.WorkOrder) error {
		step, ok := domain.FindTransition(w.Status, in.To)
		if !ok {
			return ErrTransition
		}
		if !slices.ContainsFunc(by.Roles, func(r string) bool { return slices.Contains(step.Roles, r) }) {
			return ErrForbidden
		}
		if n := utf8.RuneCountInString(in.Reason); step.Reason && n == 0 || n > 500 {
			return invalid("reason: ต้องระบุ และยาวไม่เกิน 500 ตัวอักษร")
		}
		before, note := *w, in.Reason
		if in.To == domain.Duplicate {
			target, err := tx.WorkOrder(ctx, by.Scopes, *in.DuplicateOfID)
			if err != nil && !errors.Is(err, repo.ErrNotFound) {
				return err
			}
			if err != nil || target.Type != "BM" || target.Status.IsVoid() {
				return invalid("duplicate_of_id: ต้องเป็นใบแจ้งซ่อมที่ยังไม่ถูกยกเลิก")
			}
			w.DuplicateOfID, note = &target.ID, "ซ้ำกับ "+target.No
		}
		w.Status = in.To
		if err := tx.SaveWorkOrder(ctx, *w); err != nil {
			return err
		}
		if err := tx.AddEvent(ctx, id, w.Status, by.User.ID, note); err != nil {
			return err
		}
		if err := auditJob(ctx, tx, by, *w, "change_status", before, *w); err != nil {
			return err
		}
		if !w.Status.IsVoid() {
			return nil
		}
		if r, err := tx.OpenRequest(ctx, id, "cancel"); err != nil {
			return err
		} else if r != nil {
			if err := tx.ResolveRequest(ctx, r.ID, "accepted", by.User.ID); err != nil {
				return err
			}
		}
		return notify(ctx, tx, by, *w, []uuid.UUID{w.ReporterID}, "ใบแจ้งของคุณ: "+voidLabel[w.Status], "info")
	}, also...)
}

// RequestCancel lets the reporter withdraw a wrong report. The supervisor decides.
func (s *Service) RequestCancel(ctx context.Context, by Actor, id uuid.UUID, reason string) (WorkOrderDetail, error) {
	reason, err := needReason(reason)
	if err != nil {
		return WorkOrderDetail{}, err
	}
	return s.change(ctx, by, id, func(tx *repo.Store, w *repo.WorkOrder) error {
		if w.ReporterID != by.User.ID {
			return ErrForbidden
		}
		if !w.Status.IsCancellable() {
			return ErrCannotCancel
		}
		if r, err := tx.OpenRequest(ctx, id, "cancel"); err != nil {
			return err
		} else if r != nil {
			return ErrRequestExists
		}
		if err := tx.AddRequest(ctx, id, "cancel", by.User.ID, reason); err != nil {
			return err
		}
		if err := tx.AddEvent(ctx, id, w.Status, by.User.ID, "ผู้แจ้งขอยกเลิก: "+reason); err != nil {
			return err
		}
		if err := auditJob(ctx, tx, by, *w, "request_cancel", nil, map[string]string{"reason": reason}); err != nil {
			return err
		}
		return notifyRole(ctx, tx, by, *w, "supervisor", false, "ผู้แจ้งขอยกเลิกใบ", "warning")
	})
}

func (s *Service) DeclineCancel(ctx context.Context, by Actor, id uuid.UUID, reason string) (WorkOrderDetail, error) {
	reason, err := needReason(reason)
	if err != nil {
		return WorkOrderDetail{}, err
	}
	return s.change(ctx, by, id, func(tx *repo.Store, w *repo.WorkOrder) error {
		r, err := tx.OpenRequest(ctx, id, "cancel")
		if err != nil {
			return err
		}
		if r == nil {
			return ErrNoRequest
		}
		if err := tx.ResolveRequest(ctx, r.ID, "declined", by.User.ID); err != nil {
			return err
		}
		if err := tx.AddEvent(ctx, id, w.Status, by.User.ID, "ไม่ยกเลิกใบ: "+reason); err != nil {
			return err
		}
		if err := auditJob(ctx, tx, by, *w, "decline_cancel", nil, map[string]string{"reason": reason}); err != nil {
			return err
		}
		return notify(ctx, tx, by, *w, []uuid.UUID{r.RequestedBy}, "ไม่ยกเลิกใบ: "+reason, "info")
	})
}

// change runs fn on a locked job in the caller's scope and returns the result. Other jobs that fn reads are locked with it.
func (s *Service) change(ctx context.Context, by Actor, id uuid.UUID, fn func(*repo.Store, *repo.WorkOrder) error, also ...uuid.UUID) (d WorkOrderDetail, err error) {
	err = s.store.Tx(ctx, func(tx *repo.Store) error {
		if err := tx.LockWorkOrders(ctx, append(also, id)...); err != nil {
			return err
		}
		w, err := tx.WorkOrder(ctx, by.Scopes, id)
		if err != nil {
			return err
		}
		if err := fn(tx, &w); err != nil {
			return err
		}
		d, err = detail(ctx, tx, by.Scopes, id)
		return err
	})
	return d, explain(err)
}

// ---- photos

var photoTypes = []string{"image/jpeg", "image/png", "image/webp"}

// AddPhoto attaches a picture. Sending the same picture again returns the one already there.
func (s *Service) AddPhoto(ctx context.Context, by Actor, id uuid.UUID, kind, name string, data []byte) (f repo.Attachment, err error) {
	if len(data) > MaxPhotoBytes {
		return f, ErrPhotoSize
	}
	mime := http.DetectContentType(data) // from the content; the name and declared type prove nothing
	if !slices.Contains(photoTypes, mime) {
		return f, ErrPhotoType
	}
	if !slices.Contains([]string{"before", "after", "other"}, kind) {
		return f, invalid("kind: ต้องเป็น before, after หรือ other")
	}
	sum := sha256.Sum256(data)
	f = repo.Attachment{ID: uuid.Must(uuid.NewV7()), WOID: id, Kind: kind, Name: cleanName(name), Mime: mime, Size: len(data), SHA256: sum[:], UploadedBy: by.User.ID}
	stored := false
	err = s.store.Tx(ctx, func(tx *repo.Store) error {
		if err := tx.LockWorkOrders(ctx, id); err != nil {
			return err
		}
		w, err := tx.WorkOrder(ctx, by.Scopes, id)
		if err != nil {
			return err
		}
		if !canAddPhoto(by, w) {
			if w.Status.IsEnded() {
				return ErrEnded
			}
			return ErrForbidden
		}
		photos, err := tx.Attachments(ctx, id)
		if err != nil {
			return err
		}
		for _, p := range photos {
			if string(p.SHA256) == string(f.SHA256) {
				f = p
				return nil
			}
		}
		if len(photos) >= maxPhotos {
			return ErrTooManyPhotos
		}
		if f.StorageKey, err = s.files.Put(data); err != nil {
			return err
		}
		stored = true
		if err := tx.AddAttachment(ctx, f); err != nil {
			return err
		}
		if err := auditJob(ctx, tx, by, w, "add_photo", nil, map[string]string{"name": f.Name, "kind": f.Kind}); err != nil {
			return err
		}
		f, err = tx.Attachment(ctx, f.ID)
		return err
	})
	if err != nil && stored {
		err = errors.Join(err, s.files.Delete(f.StorageKey))
	}
	return f, explain(err)
}

// The reporter may add photos until the machine is back, and the supervisor from the moment someone has the job.
func canAddPhoto(by Actor, w repo.WorkOrder) bool {
	return w.ReporterID == by.User.ID && w.Status.IsActive() ||
		by.Can(authz.BreakdownTriage) && !w.Status.IsEnded() && !w.Status.IsUnowned()
}

// Photo opens a picture for someone who may see its job. The caller closes it.
func (s *Service) Photo(ctx context.Context, by Actor, id uuid.UUID) (repo.Attachment, io.ReadCloser, error) {
	f, err := s.store.Attachment(ctx, id)
	if err != nil {
		return f, nil, explain(err)
	}
	if _, err := s.store.WorkOrder(ctx, by.Scopes, f.WOID); err != nil {
		return f, nil, explain(err)
	}
	r, err := s.files.Open(f.StorageKey)
	return f, r, err
}

// ---- notifications and duty

func (s *Service) Notifications(ctx context.Context, by Actor, limit, offset int) ([]repo.Notification, int64, int64, error) {
	return s.store.Notifications(ctx, by.User.ID, limit, offset)
}

func (s *Service) MarkRead(ctx context.Context, by Actor, id *uuid.UUID) error {
	return s.store.MarkRead(ctx, by.User.ID, id)
}

// SetDuty starts or ends the technician's shift. Urgent jobs are announced to those on duty.
func (s *Service) SetDuty(ctx context.Context, by Actor, on bool) error {
	return s.store.Tx(ctx, func(tx *repo.Store) error {
		changed, err := tx.SetDuty(ctx, by.User.ID, on)
		if err != nil || !changed {
			return err
		}
		action := "duty_off"
		if on {
			action = "duty_on"
		}
		return audit(ctx, tx, &by, by.IP, "user", by.User.ID.String(), action, nil, nil)
	})
}

// ---- helpers

// notify tells everyone listed except the person who caused it.
func notify(ctx context.Context, tx *repo.Store, by Actor, w repo.WorkOrder, to []uuid.UUID, title, level string) error {
	to = slices.DeleteFunc(slices.Clone(to), func(id uuid.UUID) bool { return id == by.User.ID })
	return tx.Notify(ctx, to, w, title, level)
}

func notifyRole(ctx context.Context, tx *repo.Store, by Actor, w repo.WorkOrder, role string, onDutyOnly bool, title, level string) error {
	to, err := tx.Holders(ctx, role, w, onDutyOnly)
	if err != nil {
		return err
	}
	return notify(ctx, tx, by, w, to, title, level)
}

func auditJob(ctx context.Context, tx *repo.Store, by Actor, w repo.WorkOrder, action string, before, after any) error {
	return auditAt(ctx, tx, &by, by.IP, &w.LineID, "work_order", w.ID.String(), action, before, after)
}

func needReason(reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	if n := utf8.RuneCountInString(reason); n < 1 || n > 500 {
		return "", invalid("reason: ต้องระบุ และยาวไม่เกิน 500 ตัวอักษร")
	}
	return reason, nil
}

func impactProblems(note *string, qty *int) (clean *string, problems []string) {
	if note != nil {
		if n := strings.TrimSpace(*note); n != "" {
			clean = &n
		}
		if utf8.RuneCountInString(*note) > 500 {
			problems = append(problems, "impact_note: ยาวได้ไม่เกิน 500 ตัวอักษร")
		}
	}
	if qty != nil && (*qty < 0 || *qty > 1_000_000_000) {
		problems = append(problems, "affected_qty: ต้องไม่ติดลบ")
	}
	return
}

func cleanName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return -1
		}
		return r
	}, filepath.Base(strings.ReplaceAll(name, `\`, "/")))
	if name == "." || name == "/" || name == "" {
		name = "photo"
	}
	return truncate(name, 100)
}
