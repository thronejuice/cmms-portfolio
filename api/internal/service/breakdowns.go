package service

import (
	"context"
	"crypto/sha256"
	"errors"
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
	ErrKeyReused     = &Error{Status: 409, Code: "idempotency_key_reused", Message: "รหัสคำขอนี้ใช้กับการแจ้งซ่อมอื่นไปแล้ว"}
	ErrTooManyPhotos = &Error{Status: 409, Code: "too_many_attachments", Message: "แนบได้ไม่เกิน 10 รูปต่อใบ"}
	ErrPhotoSize     = &Error{Status: 413, Code: "file_too_large", Message: "รูปต้องไม่เกิน 10 MB"}
	ErrPhotoType     = &Error{Status: 415, Code: "unsupported_media_type", Message: "ใช้ได้เฉพาะรูป JPG, PNG หรือ WebP"}
)

// WorkOrderDetail is a job with everything recorded on it, measured against the SLA it was opened under.
type WorkOrderDetail struct {
	repo.WorkOrder
	SLATarget     repo.SLATarget        `json:"sla_target"`
	SLA           []domain.Meter        `json:"sla"`
	Crew          []repo.CrewMember     `json:"crew"`
	Downtimes     []domain.Period       `json:"downtimes"`
	WorkLogs      []repo.WorkLog        `json:"work_logs"`
	Parts         []repo.Part           `json:"parts"`
	Comments      []repo.Comment        `json:"comments"`
	Events        []repo.WorkOrderEvent `json:"events"`
	Attachments   []repo.Attachment     `json:"attachments"`
	CancelRequest *repo.Request         `json:"cancel_request"`
	HelpRequest   *repo.Request         `json:"help_request"`
	SLAPauses     []repo.SLAPause       `json:"sla_pauses"`
	PauseRequest  *repo.Request         `json:"pause_request"`
	Duplicates    []repo.JobRef         `json:"duplicates"`
}

// JobRow is a job in a list.
type JobRow struct {
	repo.WorkOrder
	SLA           []domain.Meter    `json:"sla"`
	Crew          []repo.CrewMember `json:"crew"`
	WorkerIDs     []uuid.UUID       `json:"worker_ids"`
	Downtimes     []domain.Period   `json:"downtimes"`
	CancelRequest *repo.Request     `json:"cancel_request"`
	HelpRequest   *repo.Request     `json:"help_request"`
	PauseRequest  *repo.Request     `json:"pause_request"`
}

func (s *Service) WorkOrders(ctx context.Context, by Actor, f repo.WorkOrderFilter, limit, offset int) ([]JobRow, int64, error) {
	f.Q = strings.TrimSpace(f.Q)
	jobs, total, err := s.store.WorkOrders(ctx, by.Reach(), f, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.store.JobRows(ctx, jobs)
	if err != nil {
		return nil, 0, err
	}
	now, err := s.store.Now(ctx)
	if err != nil {
		return nil, 0, err
	}
	versions, out := slaVersions{}, make([]JobRow, len(rows))
	for i, r := range rows {
		x := JobRow{WorkOrder: r.WorkOrder, Crew: r.Crew, WorkerIDs: r.Workers, Downtimes: r.Downtimes}
		if !r.Status.IsVoid() {
			v, err := versions.get(ctx, s.store, r.SLAVersionID)
			if err != nil {
				return nil, 0, err
			}
			x.SLA = domain.Meters(targetFor(v, r.Priority), r.ReportedAt, r.AcknowledgedAt, r.ArrivedAt, r.Restorations, r.Pauses, now)
		}
		for _, q := range r.Requests {
			switch q.Kind {
			case "cancel":
				x.CancelRequest = &q
			case "sla_pause":
				x.PauseRequest = &q
			default:
				x.HelpRequest = &q
			}
		}
		out[i] = x
	}
	return out, total, nil
}

// slaVersions keeps the versions already read, because most jobs in a list share one.
type slaVersions map[uuid.UUID]repo.SLAVersion

func (m slaVersions) get(ctx context.Context, st *repo.Store, id uuid.UUID) (v repo.SLAVersion, err error) {
	v, ok := m[id]
	if !ok {
		if v, err = st.SLAVersion(ctx, id); err == nil {
			m[id] = v
		}
	}
	return
}

func (s *Service) WorkOrder(ctx context.Context, by Actor, id uuid.UUID) (WorkOrderDetail, error) {
	d, err := detail(ctx, s.store, by.Reach(), id)
	return d, explain(err)
}

func detail(ctx context.Context, st *repo.Store, scopes authz.Scopes, id uuid.UUID) (d WorkOrderDetail, err error) {
	if d.WorkOrder, err = st.WorkOrder(ctx, scopes, id); err != nil {
		return
	}
	if d.SLA, d.SLATarget, err = measure(ctx, st, d.WorkOrder); err != nil {
		return
	}
	if d.Crew, err = st.Crew(ctx, id); err != nil {
		return
	}
	if d.Downtimes, err = st.Downtimes(ctx, id); err != nil {
		return
	}
	if d.WorkLogs, err = st.WorkLogs(ctx, id); err != nil {
		return
	}
	if d.Parts, err = st.Parts(ctx, id); err != nil {
		return
	}
	if d.Comments, err = st.Comments(ctx, id); err != nil {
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
	if d.HelpRequest, err = st.OpenRequest(ctx, id, "help", "handover"); err != nil {
		return
	}
	if d.SLAPauses, err = st.Pauses(ctx, id); err != nil {
		return
	}
	if d.PauseRequest, err = st.OpenRequest(ctx, id, "sla_pause"); err != nil {
		return
	}
	d.Duplicates, err = st.Duplicates(ctx, id)
	return
}

// measure reads the SLA clocks of a job. One that never became a repair has none.
func targetFor(v repo.SLAVersion, priority string) (target repo.SLATarget) {
	for _, t := range v.Targets {
		if t.Priority == priority {
			target = t
		}
	}
	return
}

func measure(ctx context.Context, st *repo.Store, w repo.WorkOrder) (meters []domain.Meter, target repo.SLATarget, err error) {
	v, err := st.SLAVersion(ctx, w.SLAVersionID)
	if err != nil {
		return
	}
	target = targetFor(v, w.Priority)
	if w.Status.IsVoid() {
		return
	}
	periods, err := st.Restorations(ctx, w.ID)
	if err != nil {
		return
	}
	paused, err := st.Pauses(ctx, w.ID)
	if err != nil {
		return
	}
	pauses := make([]domain.Period, len(paused))
	for i, p := range paused {
		pauses[i] = p.Period
	}
	now, err := st.Now(ctx)
	return domain.Meters(target, w.ReportedAt, w.AcknowledgedAt, w.ArrivedAt, periods, pauses, now), target, err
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
			if d, err = detail(ctx, tx, by.Reach(), id); err != nil {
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
		asset, err := tx.AssetBy(ctx, by.Reach(), "id", in.AssetID)
		if errors.Is(err, repo.ErrNotFound) || err == nil && !asset.IsActive {
			return invalid("asset_id: ไม่พบเครื่องนี้ หรือเลิกใช้งานแล้ว")
		} else if err != nil {
			return err
		}
		if in.PreviousID != nil {
			prev, err := tx.WorkOrder(ctx, by.Reach(), *in.PreviousID)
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
		if err := tx.AddEvent(ctx, id, domain.Submitted, by.User.ID, nil, ""); err != nil {
			return err
		}
		if d, err = detail(ctx, tx, by.Reach(), id); err != nil {
			return err
		}
		created = true
		if err := auditAt(ctx, tx, &by, by.IP, &d.LineID, "work_order", id.String(), "report", nil, d.WorkOrder); err != nil {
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
		j, err := lockJob(ctx, tx, by, id)
		if err != nil {
			return err
		}
		// The reporter may add photos until the machine is back, the crew and the supervisor until the job is closed.
		var behalf *uuid.UUID
		if j.w.ReporterID != by.User.ID || !j.w.Status.IsActive() {
			if behalf, err = j.recorder(); err != nil {
				return err
			}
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
		if err := j.audit(behalf, "add_photo", nil, map[string]string{"name": f.Name, "kind": f.Kind}); err != nil {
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

// Photo opens a picture for someone who may see its job. The caller closes it.
func (s *Service) Photo(ctx context.Context, by Actor, id uuid.UUID) (repo.Attachment, io.ReadCloser, error) {
	f, err := s.store.Attachment(ctx, id)
	if err != nil {
		return f, nil, explain(err)
	}
	if _, err := s.store.WorkOrder(ctx, by.Reach(), f.WOID); err != nil {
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
