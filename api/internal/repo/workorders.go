package repo

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/thronejuice/cmms-portfolio/api/internal/authz"
	"github.com/thronejuice/cmms-portfolio/api/internal/domain"
)

type WorkOrder struct {
	ID                  uuid.UUID     `json:"id"`
	No                  string        `json:"no"`
	Type                string        `json:"type"`
	Status              domain.Status `json:"status"`
	Priority            string        `json:"priority"`
	Symptom             string        `json:"symptom"`
	MachineCondition    string        `json:"machine_condition"`
	SafetyRisk          bool          `json:"safety_risk"`
	ImpactNote          *string       `json:"impact_note"`
	AffectedQty         *int          `json:"affected_qty"`
	DetectedAt          time.Time     `json:"detected_at"`
	ReportedAt          time.Time     `json:"reported_at"`
	TriagedAt           *time.Time    `json:"triaged_at"`
	StoppedSince        *time.Time    `json:"stopped_since"` // set while the machine is down
	ReporterID          uuid.UUID     `json:"reporter_id"`
	ReporterName        string        `json:"reporter_name"`
	AssetID             uuid.UUID     `json:"asset_id"`
	AssetCode           string        `json:"asset_code"`
	AssetName           string        `json:"asset_name"`
	LineID              uuid.UUID     `json:"line_id"`
	LineCode            string        `json:"line_code"`
	LeadID              *uuid.UUID    `json:"lead_id"`
	LeadName            *string       `json:"lead_name"`
	AcknowledgedAt      *time.Time    `json:"acknowledged_at"`
	ArrivedAt           *time.Time    `json:"arrived_at"`
	RestoredAt          *time.Time    `json:"restored_at"`
	ClosedAt            *time.Time    `json:"closed_at"`
	PartsEta            *time.Time    `json:"parts_eta"`
	ProductionReadyAt   *time.Time    `json:"production_ready_at"`
	FailureCategoryID   *uuid.UUID    `json:"failure_category_id"`
	RootCauseID         *uuid.UUID    `json:"root_cause_id"`
	RepairActionID      *uuid.UUID    `json:"repair_action_id"`
	Diagnosis           *string       `json:"diagnosis"`
	BreachReasonID      *uuid.UUID    `json:"breach_reason_id"`
	UnknownCauseReason  *string       `json:"unknown_cause_reason"`
	ExceptionApprovedBy *uuid.UUID    `json:"exception_approved_by"`
	DuplicateOfID       *uuid.UUID    `json:"duplicate_of_id"`
	DuplicateOfNo       *string       `json:"duplicate_of_no"`
	PreviousID          *uuid.UUID    `json:"previous_id"`
	PreviousNo          *string       `json:"previous_no"`
	RepeatOfID          *uuid.UUID    `json:"repeat_of_id"` // the same machine failed the same way shortly before
	RepeatOfNo          *string       `json:"repeat_of_no"`

	AreaID           uuid.UUID `json:"-"`
	PlantID          uuid.UUID `json:"-"`
	SLAVersionID     uuid.UUID `json:"-" gorm:"column:sla_version_id"`
	Timezone         string    `json:"-"`
	RootCauseUnknown bool      `json:"-"`
}

// Urgent jobs are announced to every technician on duty.
func (w WorkOrder) Urgent() bool { return w.SafetyRisk || w.StoppedSince != nil }

type WorkOrderEvent struct {
	At             time.Time     `json:"at"`
	Status         domain.Status `json:"status"`
	ActorName      string        `json:"actor_name"`
	OnBehalfOfName *string       `json:"on_behalf_of_name"`
	Note           *string       `json:"note"`
}

type Request struct {
	ID              uuid.UUID `json:"id"`
	Kind            string    `json:"kind"`
	RequestedBy     uuid.UUID `json:"requested_by"`
	RequestedByName string    `json:"requested_by_name"`
	Reason          string    `json:"reason"`
	CreatedAt       time.Time `json:"created_at"`
}

type Attachment struct {
	ID             uuid.UUID `json:"id"`
	Kind           string    `json:"kind"`
	Name           string    `json:"name"`
	Mime           string    `json:"mime"`
	Size           int       `json:"size"`
	UploadedByName string    `json:"uploaded_by_name"`
	CreatedAt      time.Time `json:"created_at"`

	WOID       uuid.UUID `json:"-" gorm:"column:wo_id"`
	StorageKey string    `json:"-"`
	SHA256     []byte    `json:"-" gorm:"column:sha256"`
	UploadedBy uuid.UUID `json:"-"`
}

const (
	// A repeat has the same kind of failure on the same machine within 7 days of closing the earlier job.
	repeatTable = ` LEFT JOIN LATERAL (SELECT r.id, r.wo_no FROM work_orders r WHERE w.type = 'BM' AND w.status NOT IN ('Rejected', 'Cancelled', 'Duplicate') AND r.type = 'BM' AND r.status = 'Closed' AND r.id <> w.id
		AND r.asset_id = w.asset_id AND r.failure_category_id = w.failure_category_id AND r.closed_at <= w.reported_at AND r.closed_at >= w.reported_at - interval '7 days' ORDER BY r.closed_at DESC LIMIT 1) rep ON true`
	placeTables      = ` JOIN assets x ON x.id = w.asset_id JOIN production_lines l ON l.id = x.line_id JOIN areas a ON a.id = l.area_id JOIN plants p ON p.id = a.plant_id`
	workOrderColumns = `SELECT w.id, w.wo_no AS no, w.type, w.status, w.priority, w.symptom, w.machine_condition, w.safety_risk, w.impact_note, w.affected_qty, w.detected_at, w.reported_at, w.triaged_at,
		(SELECT d.started_at FROM downtime_events d WHERE d.wo_id = w.id AND d.ended_at IS NULL) AS stopped_since, w.reporter_id, u.name AS reporter_name,
		x.id AS asset_id, x.asset_code, x.name AS asset_name, l.id AS line_id, l.code AS line_code, a.id AS area_id, a.plant_id, w.sla_version_id,
		w.duplicate_of_id, dup.wo_no AS duplicate_of_no, w.previous_id, prev.wo_no AS previous_no,
		lead.id AS lead_id, lead.name AS lead_name, w.acknowledged_at, w.arrived_at, w.restored_at, w.closed_at, w.parts_eta, w.production_ready_at,
		w.failure_category_id, w.root_cause_id, w.repair_action_id, w.diagnosis, w.breach_reason_id, w.unknown_cause_reason, w.exception_approved_by,
		p.timezone, coalesce(rc.is_unknown, false) AS root_cause_unknown, rep.id AS repeat_of_id, rep.wo_no AS repeat_of_no`
	workOrderTables = ` FROM work_orders w JOIN users u ON u.id = w.reporter_id` + placeTables + ` LEFT JOIN taxonomy_terms rc ON rc.id = w.root_cause_id
		LEFT JOIN work_orders dup ON dup.id = w.duplicate_of_id LEFT JOIN work_orders prev ON prev.id = w.previous_id
		LEFT JOIN work_order_assignments wl ON wl.wo_id = w.id AND wl.role = 'lead' LEFT JOIN users lead ON lead.id = wl.user_id` + repeatTable
)

type WorkOrderFilter struct {
	Statuses   []domain.Status
	Q          string
	Priority   string
	AssetID    *uuid.UUID
	LineID     *uuid.UUID
	ReporterID *uuid.UUID
	CrewID     *uuid.UUID
}

func (s *Store) WorkOrders(ctx context.Context, scopes authz.Scopes, f WorkOrderFilter, limit, offset int) (list []WorkOrder, total int64, err error) {
	where, args := scopes.LineFilter()
	add := func(sql string, arg any) { where, args = where+" AND "+sql, append(args, arg) }
	if len(f.Statuses) > 0 {
		add("w.status IN ?", f.Statuses)
	}
	if f.Q != "" {
		add("strpos(lower(concat_ws(' ', w.wo_no, w.symptom, x.asset_code, x.name)), lower(?)) > 0", f.Q)
	}
	if f.Priority != "" {
		add("w.priority = ?", f.Priority)
	}
	if f.AssetID != nil {
		add("x.id = ?", *f.AssetID)
	}
	if f.LineID != nil {
		add("l.id = ?", *f.LineID)
	}
	if f.ReporterID != nil {
		add("w.reporter_id = ?", *f.ReporterID)
	}
	if f.CrewID != nil {
		add("EXISTS (SELECT 1 FROM work_order_assignments c WHERE c.wo_id = w.id AND c.user_id = ?)", *f.CrewID)
	}
	db := s.db.WithContext(ctx)
	const from, order = " FROM work_orders w" + placeTables + " WHERE ", " ORDER BY w.reported_at DESC, w.id DESC"
	// The page is chosen first, so that the details are only looked up for the jobs on it.
	var page []struct {
		ID    uuid.UUID
		Total int64
	}
	count := "(SELECT count(*)" + from + where + ")"
	all := append(slices.Clone(args), args...)
	if f.Q != "" { // every job is read anyway, so they are counted on the way
		count, all = "count(*) OVER ()", args
	}
	if err = db.Raw("SELECT w.id, "+count+" AS total"+from+where+order+" LIMIT ? OFFSET ?", append(all, limit, offset)...).Scan(&page).Error; err != nil {
		return
	}
	if len(page) == 0 { // also when the page is past the end
		err = db.Raw("SELECT count(*)"+from+where, args...).Scan(&total).Error
		return
	}
	ids := make([]uuid.UUID, len(page))
	for i, x := range page {
		ids[i], total = x.ID, x.Total
	}
	err = db.Raw(workOrderColumns+workOrderTables+" WHERE w.id = ANY(?::uuid[])"+order, array(ids)).Scan(&list).Error
	return
}

// WorkOrder finds one in scope. One out of scope is not found.
func (s *Store) WorkOrder(ctx context.Context, scopes authz.Scopes, id uuid.UUID) (w WorkOrder, err error) {
	where, args := scopes.LineFilter()
	res := s.db.WithContext(ctx).Raw(workOrderColumns+workOrderTables+" WHERE "+where+" AND w.id = ?", append(args, id)...).Scan(&w)
	if res.Error == nil && res.RowsAffected == 0 {
		return w, ErrNotFound
	}
	return w, res.Error
}

// LockWorkOrders holds the rows until the transaction ends, always in the same order so that two callers cannot block each other.
func (s *Store) LockWorkOrders(ctx context.Context, ids ...uuid.UUID) error {
	return s.db.WithContext(ctx).Exec("SELECT 1 FROM work_orders WHERE id IN ? ORDER BY id FOR UPDATE", ids).Error
}

func (s *Store) WorkOrderByKey(ctx context.Context, reporter, key uuid.UUID) (id uuid.UUID, found bool, err error) {
	var ids []uuid.UUID
	err = s.db.WithContext(ctx).Table("work_orders").Where("reporter_id = ? AND idempotency_key = ?", reporter, key).Pluck("id", &ids).Error
	if len(ids) == 0 {
		return uuid.Nil, false, err
	}
	return ids[0], true, err
}

type NewWorkOrder struct {
	ID, AssetID, ReporterID, Key, SLAVersionID uuid.UUID
	PlantID                                    uuid.UUID
	Symptom, Priority, MachineCondition        string
	SafetyRisk                                 bool
	ImpactNote                                 *string
	AffectedQty                                *int
	DetectedAt, ReportedAt                     time.Time
	PreviousID                                 *uuid.UUID
}

// CreateBreakdown saves a report with its number, and starts the clocks for downtime and restoration.
func (s *Store) CreateBreakdown(ctx context.Context, n NewWorkOrder) error {
	db := s.db.WithContext(ctx)
	// Months follow the plant's own calendar. The counter is shared, so a number is unique across plants.
	var no string
	if err := db.Raw(`WITH m AS (SELECT to_char(?::timestamptz AT TIME ZONE timezone, 'YYYYMM') AS period FROM plants WHERE id = ?),
		seq AS (INSERT INTO number_sequences (kind, period, last_value) SELECT 'BM', period, 1 FROM m
			ON CONFLICT (kind, period) DO UPDATE SET last_value = number_sequences.last_value + 1 RETURNING period, last_value)
		SELECT 'BM-' || period || '-' || lpad(last_value::text, greatest(4, length(last_value::text)), '0') FROM seq`, n.ReportedAt, n.PlantID).Scan(&no).Error; err != nil {
		return err
	}
	if err := db.Exec(`INSERT INTO work_orders (id, wo_no, asset_id, symptom, priority, reporter_id, idempotency_key, machine_condition, safety_risk, impact_note, affected_qty, detected_at, reported_at, sla_version_id, previous_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, n.ID, no, n.AssetID, n.Symptom, n.Priority, n.ReporterID, n.Key, n.MachineCondition, n.SafetyRisk, n.ImpactNote, n.AffectedQty, n.DetectedAt, n.ReportedAt, n.SLAVersionID, n.PreviousID).Error; err != nil {
		return err
	}
	from := n.ReportedAt
	if n.MachineCondition == "stopped" {
		from = n.DetectedAt
		if err := db.Exec("INSERT INTO downtime_events (wo_id, started_at) VALUES (?, ?)", n.ID, from).Error; err != nil {
			return err
		}
	}
	return db.Exec("INSERT INTO restoration_periods (wo_id, started_at) VALUES (?, ?)", n.ID, from).Error
}

// SaveWorkOrder writes the fields that a change may touch. The machine and the crew have their own functions.
func (s *Store) SaveWorkOrder(ctx context.Context, w WorkOrder) error {
	return s.db.WithContext(ctx).Exec(`UPDATE work_orders SET status = ?, priority = ?, impact_note = ?, affected_qty = ?, detected_at = ?, triaged_at = ?, duplicate_of_id = ?,
		acknowledged_at = ?, arrived_at = ?, restored_at = ?, closed_at = ?, parts_eta = ?, production_ready_at = ?, failure_category_id = ?, root_cause_id = ?, repair_action_id = ?,
		diagnosis = ?, breach_reason_id = ?, unknown_cause_reason = ?, exception_approved_by = ?, updated_at = now() WHERE id = ?`,
		w.Status, w.Priority, w.ImpactNote, w.AffectedQty, w.DetectedAt, w.TriagedAt, w.DuplicateOfID,
		w.AcknowledgedAt, w.ArrivedAt, w.RestoredAt, w.ClosedAt, w.PartsEta, w.ProductionReadyAt, w.FailureCategoryID, w.RootCauseID, w.RepairActionID,
		w.Diagnosis, w.BreachReasonID, w.UnknownCauseReason, w.ExceptionApprovedBy, w.ID).Error
}

// ChangeAsset drops the link to a previous job, because that one was about the other machine.
func (s *Store) ChangeAsset(ctx context.Context, wo, asset uuid.UUID) error {
	return s.db.WithContext(ctx).Exec("UPDATE work_orders SET asset_id = ?, previous_id = NULL, updated_at = now() WHERE id = ?", asset, wo).Error
}

func (s *Store) AddEvent(ctx context.Context, wo uuid.UUID, status domain.Status, actor uuid.UUID, behalf *uuid.UUID, note string) error {
	return s.db.WithContext(ctx).Exec("INSERT INTO work_order_events (wo_id, status, actor_id, on_behalf_of_id, note) VALUES (?, ?, ?, ?, nullif(?, ''))", wo, status, actor, behalf, note).Error
}

// JobRef points to another job.
type JobRef struct {
	ID uuid.UUID `json:"id"`
	No string    `json:"no"`
}

// Duplicates lists the reports that were closed as copies of this job.
func (s *Store) Duplicates(ctx context.Context, wo uuid.UUID) (list []JobRef, err error) {
	err = s.db.WithContext(ctx).Raw("SELECT id, wo_no AS no FROM work_orders WHERE duplicate_of_id = ? ORDER BY wo_no", wo).Scan(&list).Error
	return
}

func (s *Store) Events(ctx context.Context, wo uuid.UUID) (list []WorkOrderEvent, err error) {
	err = s.db.WithContext(ctx).Raw("SELECT e.at, e.status, e.note, u.name AS actor_name, b.name AS on_behalf_of_name FROM work_order_events e JOIN users u ON u.id = e.actor_id LEFT JOIN users b ON b.id = e.on_behalf_of_id WHERE wo_id = ? ORDER BY e.id", wo).Scan(&list).Error
	return
}

// ---- requests

// OpenRequests lists what still waits for an answer, by job.
func (s *Store) OpenRequests(ctx context.Context, jobs ...uuid.UUID) (map[uuid.UUID][]Request, error) {
	var list []struct {
		WOID uuid.UUID `gorm:"column:wo_id"`
		Request
	}
	err := s.db.WithContext(ctx).Raw(`SELECT r.wo_id, r.id, r.kind, r.requested_by, u.name AS requested_by_name, r.reason, r.created_at FROM work_order_requests r JOIN users u ON u.id = r.requested_by
		WHERE r.wo_id = ANY(?::uuid[]) AND r.status = 'open'`, array(jobs)).Scan(&list).Error
	out := map[uuid.UUID][]Request{}
	for _, r := range list {
		out[r.WOID] = append(out[r.WOID], r.Request)
	}
	return out, err
}

// OpenRequest returns nil when there is none of these kinds.
func (s *Store) OpenRequest(ctx context.Context, wo uuid.UUID, kinds ...string) (*Request, error) {
	open, err := s.OpenRequests(ctx, wo)
	for _, r := range open[wo] {
		if slices.Contains(kinds, r.Kind) {
			return &r, err
		}
	}
	return nil, err
}

func (s *Store) AddRequest(ctx context.Context, wo uuid.UUID, kind string, by uuid.UUID, reason string) error {
	return s.db.WithContext(ctx).Exec("INSERT INTO work_order_requests (wo_id, kind, requested_by, reason) VALUES (?, ?, ?, ?)", wo, kind, by, reason).Error
}

func (s *Store) ResolveRequest(ctx context.Context, id uuid.UUID, status string, by uuid.UUID) error {
	return s.db.WithContext(ctx).Exec("UPDATE work_order_requests SET status = ?, resolved_by = ?, resolved_at = now() WHERE id = ?", status, by, id).Error
}

// ---- photos

const attachmentQuery = `SELECT f.*, u.name AS uploaded_by_name FROM attachments f JOIN users u ON u.id = f.uploaded_by`

func (s *Store) Attachments(ctx context.Context, wo uuid.UUID) (list []Attachment, err error) {
	err = s.db.WithContext(ctx).Raw(attachmentQuery+" WHERE wo_id = ? ORDER BY f.created_at, f.id", wo).Scan(&list).Error
	return
}

func (s *Store) Attachment(ctx context.Context, id uuid.UUID) (f Attachment, err error) {
	res := s.db.WithContext(ctx).Raw(attachmentQuery+" WHERE f.id = ?", id).Scan(&f)
	if res.Error == nil && res.RowsAffected == 0 {
		return f, ErrNotFound
	}
	return f, res.Error
}

func (s *Store) AddAttachment(ctx context.Context, f Attachment) error {
	return s.db.WithContext(ctx).Exec("INSERT INTO attachments (id, wo_id, kind, name, mime, size, sha256, storage_key, uploaded_by) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
		f.ID, f.WOID, f.Kind, f.Name, f.Mime, f.Size, f.SHA256, f.StorageKey, f.UploadedBy).Error
}

// ---- notifications and duty

type Notification struct {
	ID        uuid.UUID  `json:"id"`
	WOID      uuid.UUID  `json:"wo_id" gorm:"column:wo_id"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	Level     string     `json:"level"`
	CreatedAt time.Time  `json:"created_at"`
	ReadAt    *time.Time `json:"read_at"`
}

// Holders lists the active people with a role over the job's line, including deputies of those who are away.
func (s *Store) Holders(ctx context.Context, role string, w WorkOrder, onDutyOnly bool) (ids []uuid.UUID, err error) {
	sql := `SELECT DISTINCT u.id FROM (SELECT user_id AS holder, user_id AS principal FROM user_roles WHERE role_code = ?
			UNION ALL SELECT a.deputy_id, a.principal_id FROM acting_assignments a JOIN user_roles r ON r.user_id = a.principal_id WHERE r.role_code = ? AND r.role_code IN ? AND ` + actingNow + `) h
		JOIN users u ON u.id = h.holder JOIN users b ON b.id = h.principal JOIN user_scopes c ON c.user_id = h.principal
		WHERE u.status = 'active' AND b.status = 'active' AND c.plant_id = ? AND (c.area_id IS NULL OR c.area_id = ?) AND (c.line_id IS NULL OR c.line_id = ?)`
	if onDutyOnly {
		sql += " AND EXISTS (SELECT 1 FROM duty_sessions d WHERE d.user_id = u.id AND d.ended_at IS NULL)"
	}
	err = s.db.WithContext(ctx).Raw(sql, role, role, authz.ActingRoles, w.PlantID, w.AreaID, w.LineID).Scan(&ids).Error
	return
}

func (s *Store) Notify(ctx context.Context, to []uuid.UUID, w WorkOrder, title, level string) error {
	slices.SortFunc(to, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	for _, id := range slices.Compact(to) {
		if err := s.db.WithContext(ctx).Exec("INSERT INTO notifications (user_id, wo_id, title, body, level) VALUES (?, ?, ?, ?, ?)", id, w.ID, title, w.No+" · "+w.Symptom, level).Error; err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Notifications(ctx context.Context, user uuid.UUID, limit, offset int) (list []Notification, total, unread int64, err error) {
	db := s.db.WithContext(ctx)
	if err = db.Raw("SELECT count(*), count(*) FILTER (WHERE read_at IS NULL) FROM notifications WHERE user_id = ?", user).Row().Scan(&total, &unread); err != nil {
		return
	}
	err = db.Raw("SELECT * FROM notifications WHERE user_id = ? ORDER BY created_at DESC, id LIMIT ? OFFSET ?", user, limit, offset).Scan(&list).Error
	return
}

// MarkRead marks one notification, or all of them when id is nil.
func (s *Store) MarkRead(ctx context.Context, user uuid.UUID, id *uuid.UUID) error {
	return s.db.WithContext(ctx).Exec("UPDATE notifications SET read_at = now() WHERE user_id = ? AND read_at IS NULL AND (?::uuid IS NULL OR id = ?)", user, id, id).Error
}

func (s *Store) OnDuty(ctx context.Context, user uuid.UUID) (on bool, err error) {
	err = s.db.WithContext(ctx).Raw("SELECT EXISTS (SELECT 1 FROM duty_sessions WHERE user_id = ? AND ended_at IS NULL)", user).Scan(&on).Error
	return
}

// SetDuty reports whether anything changed.
func (s *Store) SetDuty(ctx context.Context, user uuid.UUID, on bool) (bool, error) {
	var res *gorm.DB
	if on {
		res = s.db.WithContext(ctx).Exec("INSERT INTO duty_sessions (user_id) VALUES (?) ON CONFLICT DO NOTHING", user)
	} else {
		res = s.db.WithContext(ctx).Exec("UPDATE duty_sessions SET ended_at = now() WHERE user_id = ? AND ended_at IS NULL", user)
	}
	return res.RowsAffected > 0, res.Error
}

// Now is the database clock, the one clock that all recorded times share.
func (s *Store) Now(ctx context.Context) (now time.Time, err error) {
	err = s.db.WithContext(ctx).Raw("SELECT clock_timestamp()").Row().Scan(&now)
	return
}
