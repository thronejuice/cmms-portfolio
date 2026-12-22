package repo

import (
	"context"
	"database/sql"
	"time"

	"github.com/google/uuid"

	"github.com/thronejuice/cmms-portfolio/api/internal/authz"
	"github.com/thronejuice/cmms-portfolio/api/internal/domain"
)

type CrewMember struct {
	UserID uuid.UUID `json:"user_id"`
	Name   string    `json:"name"`
	Role   string    `json:"role"` // lead or member
}

func (s *Store) Crew(ctx context.Context, wo uuid.UUID) (list []CrewMember, err error) {
	err = s.db.WithContext(ctx).Raw("SELECT c.user_id, u.name, c.role FROM work_order_assignments c JOIN users u ON u.id = c.user_id WHERE c.wo_id = ? ORDER BY c.role, u.name", wo).Scan(&list).Error
	return
}

// SetCrew replaces the crew. members must not include the lead.
func (s *Store) SetCrew(ctx context.Context, wo, lead uuid.UUID, members []uuid.UUID) error {
	db := s.db.WithContext(ctx)
	if err := db.Exec("DELETE FROM work_order_assignments WHERE wo_id = ?", wo).Error; err != nil {
		return err
	}
	if err := db.Exec("INSERT INTO work_order_assignments (wo_id, user_id, role) VALUES (?, ?, 'lead')", wo, lead).Error; err != nil {
		return err
	}
	for _, m := range members {
		if err := db.Exec("INSERT INTO work_order_assignments (wo_id, user_id, role) VALUES (?, ?, 'member')", wo, m).Error; err != nil {
			return err
		}
	}
	return nil
}

type Technician struct {
	UserID       uuid.UUID `json:"user_id"`
	EmployeeCode string    `json:"employee_code"`
	Name         string    `json:"name"`
	OnDuty       bool      `json:"on_duty"`
	OpenJobs     int       `json:"open_jobs"`

	Scopes authz.Scopes `json:"scopes" gorm:"-"`
}

// TechnicianScopes lists every active technician with the places they work in.
func (s *Store) TechnicianScopes(ctx context.Context) (map[uuid.UUID]authz.Scopes, error) {
	var list []struct {
		UserID uuid.UUID
		authz.Scope
	}
	err := s.db.WithContext(ctx).Raw(`SELECT c.user_id, c.plant_id, c.area_id, c.line_id FROM user_scopes c JOIN user_roles r ON r.user_id = c.user_id AND r.role_code = 'technician'
		JOIN users u ON u.id = c.user_id WHERE u.status = 'active'`).Scan(&list).Error
	out := map[uuid.UUID]authz.Scopes{}
	for _, r := range list {
		out[r.UserID] = append(out[r.UserID], r.Scope)
	}
	return out, err
}

func (s *Store) Technicians(ctx context.Context, ids []uuid.UUID) (list []Technician, err error) {
	if len(ids) == 0 {
		return
	}
	err = s.db.WithContext(ctx).Raw(`SELECT u.id AS user_id, u.employee_code, u.name, EXISTS (SELECT 1 FROM duty_sessions d WHERE d.user_id = u.id AND d.ended_at IS NULL) AS on_duty,
		(SELECT count(*) FROM work_order_assignments c JOIN work_orders w ON w.id = c.wo_id WHERE c.user_id = u.id AND w.status IN ?) AS open_jobs
		FROM users u WHERE u.id IN ? ORDER BY on_duty DESC, open_jobs, u.name`, domain.ActiveStatuses(), ids).Scan(&list).Error
	return
}

// ---- clocks

func (s *Store) Downtimes(ctx context.Context, wo uuid.UUID) (list []domain.Period, err error) {
	err = s.db.WithContext(ctx).Raw("SELECT started_at, ended_at FROM downtime_events WHERE wo_id = ? ORDER BY started_at", wo).Scan(&list).Error
	return
}

func (s *Store) Restorations(ctx context.Context, wo uuid.UUID) (list []domain.Period, err error) {
	err = s.db.WithContext(ctx).Raw("SELECT started_at, ended_at FROM restoration_periods WHERE wo_id = ? ORDER BY started_at", wo).Scan(&list).Error
	return
}

func (s *Store) StartDowntime(ctx context.Context, wo uuid.UUID, at time.Time) error {
	return s.db.WithContext(ctx).Exec("INSERT INTO downtime_events (wo_id, started_at) VALUES (?, ?)", wo, at).Error
}

func (s *Store) StartRestoration(ctx context.Context, wo uuid.UUID, at time.Time) error {
	return s.db.WithContext(ctx).Exec("INSERT INTO restoration_periods (wo_id, started_at) VALUES (?, ?)", wo, at).Error
}

// EndClocks stops downtime and restoration.
func (s *Store) EndClocks(ctx context.Context, wo uuid.UUID, at time.Time) error {
	if err := s.db.WithContext(ctx).Exec("UPDATE downtime_events SET ended_at = ? WHERE wo_id = ? AND ended_at IS NULL", at, wo).Error; err != nil {
		return err
	}
	return s.db.WithContext(ctx).Exec("UPDATE restoration_periods SET ended_at = ? WHERE wo_id = ? AND ended_at IS NULL", at, wo).Error
}

// MoveFirstStop corrects when the machine first stopped, and with it the start of restoration if that began with the stop.
func (s *Store) MoveFirstStop(ctx context.Context, wo uuid.UUID, at time.Time, restoration bool) error {
	db := s.db.WithContext(ctx)
	if err := db.Exec("UPDATE downtime_events SET started_at = ? WHERE id = (SELECT id FROM downtime_events WHERE wo_id = ? ORDER BY started_at LIMIT 1)", at, wo).Error; err != nil || !restoration {
		return err
	}
	return db.Exec("UPDATE restoration_periods SET started_at = ? WHERE id = (SELECT id FROM restoration_periods WHERE wo_id = ? ORDER BY started_at LIMIT 1)", at, wo).Error
}

// ---- what was done

type WorkLog struct {
	ID        uuid.UUID `json:"id"`
	UserID    uuid.UUID `json:"user_id"`
	UserName  string    `json:"user_name"`
	Activity  string    `json:"activity"`
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at"`
}

func (s *Store) WorkLogs(ctx context.Context, wo uuid.UUID) (list []WorkLog, err error) {
	err = s.db.WithContext(ctx).Raw("SELECT w.id, w.user_id, u.name AS user_name, w.activity, w.started_at, w.ended_at FROM work_logs w JOIN users u ON u.id = w.user_id WHERE wo_id = ? ORDER BY w.started_at, w.id", wo).Scan(&list).Error
	return
}

// DidRepair tells whether somebody is or was one of those who repaired the machine: in the crew, in the work logs, or
// by taking a step that only a technician takes. A failed test also goes back to Repairing, but others decide that.
func (s *Store) DidRepair(ctx context.Context, wo, user uuid.UUID) (did bool, err error) {
	err = s.db.WithContext(ctx).Raw(`SELECT EXISTS (SELECT 1 FROM work_order_assignments WHERE wo_id = @wo AND user_id = @user) OR EXISTS (SELECT 1 FROM work_logs WHERE wo_id = @wo AND user_id = @user)
		OR EXISTS (SELECT 1 FROM (SELECT actor_id, status, lag(status) OVER (ORDER BY id) AS was FROM work_order_events WHERE wo_id = @wo) e
			WHERE actor_id = @user AND status <> was AND (status IN ('OnSite', 'Diagnosing', 'Testing') OR status = 'Repairing' AND was <> 'Testing'))`,
		sql.Named("wo", wo), sql.Named("user", user)).Scan(&did).Error
	return
}

func (s *Store) AddWorkLog(ctx context.Context, wo uuid.UUID, l WorkLog, by uuid.UUID) error {
	return s.db.WithContext(ctx).Exec("INSERT INTO work_logs (wo_id, user_id, activity, started_at, ended_at, created_by) VALUES (?, ?, ?, ?, ?, ?)", wo, l.UserID, l.Activity, l.StartedAt, l.EndedAt, by).Error
}

type Part struct {
	Code string  `json:"code"`
	Name string  `json:"name"`
	Unit string  `json:"unit"`
	Qty  float64 `json:"qty"`
}

func (s *Store) Parts(ctx context.Context, wo uuid.UUID) (list []Part, err error) {
	err = s.db.WithContext(ctx).Raw("SELECT code, name, unit, qty FROM work_order_parts WHERE wo_id = ? ORDER BY code", wo).Scan(&list).Error
	return
}

// SetPart records the total used on the job. Zero removes the part.
func (s *Store) SetPart(ctx context.Context, wo uuid.UUID, p Part) error {
	if p.Qty == 0 {
		return s.db.WithContext(ctx).Exec("DELETE FROM work_order_parts WHERE wo_id = ? AND code = ?", wo, p.Code).Error
	}
	return s.db.WithContext(ctx).Exec(`INSERT INTO work_order_parts (wo_id, code, name, unit, qty) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (wo_id, code) DO UPDATE SET name = excluded.name, unit = excluded.unit, qty = excluded.qty`, wo, p.Code, p.Name, p.Unit, p.Qty).Error
}

type Comment struct {
	ID        uuid.UUID `json:"id"`
	UserID    uuid.UUID `json:"user_id"`
	UserName  string    `json:"user_name"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Store) Comments(ctx context.Context, wo uuid.UUID) (list []Comment, err error) {
	err = s.db.WithContext(ctx).Raw("SELECT c.id, c.user_id, u.name AS user_name, c.body AS text, c.created_at FROM work_order_comments c JOIN users u ON u.id = c.user_id WHERE wo_id = ? ORDER BY c.created_at, c.id", wo).Scan(&list).Error
	return
}

func (s *Store) AddComment(ctx context.Context, wo, user uuid.UUID, text string) error {
	return s.db.WithContext(ctx).Exec("INSERT INTO work_order_comments (wo_id, user_id, body) VALUES (?, ?, ?)", wo, user, text).Error
}

// ---- acting

type Acting struct {
	ID            uuid.UUID  `json:"id"`
	PrincipalID   uuid.UUID  `json:"principal_id"`
	PrincipalName string     `json:"principal_name"`
	DeputyID      uuid.UUID  `json:"deputy_id"`
	DeputyName    string     `json:"deputy_name"`
	StartsAt      time.Time  `json:"starts_at"`
	EndsAt        time.Time  `json:"ends_at"`
	CancelledAt   *time.Time `json:"cancelled_at"`
	CreatedByName string     `json:"created_by_name"`
}

const (
	actingNow   = "a.cancelled_at IS NULL AND a.starts_at <= now() AND now() < a.ends_at"
	actingQuery = "SELECT a.*, b.name AS principal_name, d.name AS deputy_name, c.name AS created_by_name FROM acting_assignments a JOIN users b ON b.id = a.principal_id JOIN users d ON d.id = a.deputy_id JOIN users c ON c.id = a.created_by WHERE "
)

// ActingFor lists whom a person stands in for right now.
func (s *Store) ActingFor(ctx context.Context, deputy uuid.UUID) (list []Acting, err error) {
	err = s.db.WithContext(ctx).Raw(actingQuery+actingNow+" AND a.deputy_id = ? AND b.status = 'active' ORDER BY a.ends_at, a.id", deputy).Scan(&list).Error
	return
}

// Actings lists those that involve a person, or all of them when user is nil.
func (s *Store) Actings(ctx context.Context, user *uuid.UUID, limit, offset int) (list []Acting, total int64, err error) {
	const mine = "(?::uuid IS NULL OR a.principal_id = ? OR a.deputy_id = ?)"
	db := s.db.WithContext(ctx)
	if err = db.Raw("SELECT count(*) FROM acting_assignments a WHERE "+mine, user, user, user).Scan(&total).Error; err != nil {
		return
	}
	err = db.Raw(actingQuery+mine+" ORDER BY a.starts_at DESC, a.id LIMIT ? OFFSET ?", user, user, user, limit, offset).Scan(&list).Error
	return
}

func (s *Store) LockActing(ctx context.Context, id uuid.UUID) (a Acting, err error) {
	res := s.db.WithContext(ctx).Raw(actingQuery+"a.id = ? FOR UPDATE OF a", id).Scan(&a)
	if res.Error == nil && res.RowsAffected == 0 {
		return a, ErrNotFound
	}
	return a, res.Error
}

func (s *Store) CreateActing(ctx context.Context, a Acting, by uuid.UUID) error {
	return s.db.WithContext(ctx).Exec("INSERT INTO acting_assignments (id, principal_id, deputy_id, starts_at, ends_at, created_by) VALUES (?, ?, ?, ?, ?, ?)", a.ID, a.PrincipalID, a.DeputyID, a.StartsAt, a.EndsAt, by).Error
}

func (s *Store) CancelActing(ctx context.Context, id uuid.UUID) error {
	return s.db.WithContext(ctx).Exec("UPDATE acting_assignments SET cancelled_at = now() WHERE id = ?", id).Error
}

type Person struct {
	UserID       uuid.UUID `json:"user_id"`
	EmployeeCode string    `json:"employee_code"`
	Name         string    `json:"name"`
}

// Deputies lists the active people who may stand in for somebody: not administrators, not read-only users.
// plantsOf limits them to those who work in a plant of that person.
func (s *Store) Deputies(ctx context.Context, plantsOf uuid.UUID) (list []Person, err error) {
	err = s.db.WithContext(ctx).Raw(`SELECT u.id AS user_id, u.employee_code, u.name FROM users u WHERE u.status = 'active' AND u.id <> ?
		AND EXISTS (SELECT 1 FROM user_roles r WHERE r.user_id = u.id) AND NOT EXISTS (SELECT 1 FROM user_roles r WHERE r.user_id = u.id AND r.role_code IN ('admin', 'viewer'))
		AND EXISTS (SELECT 1 FROM user_scopes c JOIN user_scopes m ON m.plant_id = c.plant_id WHERE c.user_id = u.id AND m.user_id = ?) ORDER BY u.name, u.id`, plantsOf, plantsOf).Scan(&list).Error
	return
}
