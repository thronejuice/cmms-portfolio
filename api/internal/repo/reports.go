package repo

import (
	"context"
	"database/sql"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/thronejuice/cmms-portfolio/api/internal/authz"
	"github.com/thronejuice/cmms-portfolio/api/internal/domain"
)

// Snapshot runs several reads that must agree with each other. Inside it now() does not move.
func (s *Store) Snapshot(ctx context.Context, fn func(*Store) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error { return fn(&Store{tx}) }, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
}

// ReportFilter picks breakdowns that were real jobs. Days are YYYY-MM-DD in the plant's own calendar, both included.
type ReportFilter struct {
	From, To string
	Statuses []domain.Status
	LineID   *uuid.UUID
	AssetID  *uuid.UUID
	Priority string
}

// ReportJob is a job with everything a report counts. Clocks that still run are measured up to now.
type ReportJob struct {
	WorkOrder
	Day                string
	LineName           string
	FirstStoppedAt     sql.NullTime
	DowntimeMinutes    float64
	HandsOnMinutes     float64
	RestorationMinutes float64
	FailureCategory    *string
	RootCause          *string
	RepairAction       *string
	BreachReason       *string
	Restorations       []domain.Period `gorm:"-"`
	Pauses             []domain.Period `gorm:"-"`
}

const reportColumns = `, to_char(w.reported_at AT TIME ZONE p.timezone, 'YYYY-MM-DD') AS day, l.name AS line_name,
	(SELECT min(started_at) FROM downtime_events WHERE wo_id = w.id) AS first_stopped_at,
	(SELECT coalesce(sum(extract(epoch FROM coalesce(ended_at, now()) - started_at)) / 60, 0)::float8 FROM downtime_events WHERE wo_id = w.id) AS downtime_minutes,
	(SELECT coalesce(sum(extract(epoch FROM coalesce(ended_at, now()) - started_at)) / 60, 0)::float8 FROM restoration_periods WHERE wo_id = w.id) AS restoration_minutes,
	(SELECT coalesce(sum(extract(epoch FROM coalesce(until, now()) - at)) / 60, 0)::float8
		FROM (SELECT status, at, lead(at) OVER (ORDER BY id) AS until FROM work_order_events WHERE wo_id = w.id) e WHERE status IN ('Diagnosing', 'Repairing')) AS hands_on_minutes,
	(SELECT name FROM taxonomy_terms WHERE id = w.failure_category_id) AS failure_category, (SELECT name FROM taxonomy_terms WHERE id = w.root_cause_id) AS root_cause,
	(SELECT name FROM taxonomy_terms WHERE id = w.repair_action_id) AS repair_action, (SELECT name FROM taxonomy_terms WHERE id = w.breach_reason_id) AS breach_reason`

func (f ReportFilter) places(scopes authz.Scopes) (where string, args []any) {
	where, args = scopes.LineFilter()
	if f.LineID != nil {
		where, args = where+" AND l.id = ?", append(args, *f.LineID)
	}
	if f.AssetID != nil {
		where, args = where+" AND x.id = ?", append(args, *f.AssetID)
	}
	return
}

// ReportJobs lists at most limit jobs, oldest first.
func (s *Store) ReportJobs(ctx context.Context, scopes authz.Scopes, f ReportFilter, limit int) (list []ReportJob, err error) {
	where, args := f.places(scopes)
	where += " AND w.type = 'BM' AND w.status NOT IN ('Rejected', 'Cancelled', 'Duplicate')"
	if f.From != "" {
		// The first condition can use an index. The second one is exact.
		where += ` AND w.reported_at BETWEEN ?::date - interval '1 day' AND ?::date + interval '2 days' AND (w.reported_at AT TIME ZONE p.timezone)::date BETWEEN ?::date AND ?::date`
		args = append(args, f.From, f.To, f.From, f.To)
	}
	if len(f.Statuses) > 0 {
		where, args = where+" AND w.status IN ?", append(args, f.Statuses)
	}
	if f.Priority != "" {
		where, args = where+" AND w.priority = ?", append(args, f.Priority)
	}
	db := s.db.WithContext(ctx)
	if err = db.Raw(workOrderColumns+reportColumns+workOrderTables+" JOIN plants p ON p.id = a.plant_id WHERE "+where+" ORDER BY w.reported_at, w.id LIMIT ?", append(args, limit)...).Scan(&list).Error; err != nil || len(list) == 0 {
		return
	}
	at := make(map[uuid.UUID]*ReportJob, len(list))
	ids := make([]uuid.UUID, len(list))
	for i := range list {
		ids[i], at[list[i].ID] = list[i].ID, &list[i]
	}
	type period struct {
		WOID uuid.UUID `gorm:"column:wo_id"`
		domain.Period
	}
	var restorations, pauses []period
	if err = db.Raw("SELECT wo_id, started_at, ended_at FROM restoration_periods WHERE wo_id IN ? ORDER BY started_at", ids).Scan(&restorations).Error; err != nil {
		return
	}
	if err = db.Raw("SELECT wo_id, started_at, ended_at FROM sla_pauses WHERE wo_id IN ? ORDER BY started_at", ids).Scan(&pauses).Error; err != nil {
		return
	}
	for _, r := range restorations {
		at[r.WOID].Restorations = append(at[r.WOID].Restorations, r.Period)
	}
	for _, r := range pauses {
		at[r.WOID].Pauses = append(at[r.WOID].Pauses, r.Period)
	}
	return
}

// ReportMachine is a machine in the report, with the hours of the period that have passed.
type ReportMachine struct {
	ID       uuid.UUID
	Code     string
	Name     string
	LineID   uuid.UUID
	LineCode string
	LineName string
	IsActive bool
	Hours    float64
}

func (s *Store) ReportMachines(ctx context.Context, scopes authz.Scopes, f ReportFilter) (list []ReportMachine, err error) {
	where, args := f.places(scopes)
	err = s.db.WithContext(ctx).Raw(`SELECT x.id, x.asset_code AS code, x.name, l.id AS line_id, l.code AS line_code, l.name AS line_name, x.is_active,
		greatest(0, extract(epoch FROM least(now(), (?::date + 1)::timestamp AT TIME ZONE p.timezone) - ?::date::timestamp AT TIME ZONE p.timezone) / 3600)::float8 AS hours
		FROM assets x JOIN production_lines l ON l.id = x.line_id JOIN areas a ON a.id = l.area_id JOIN plants p ON p.id = a.plant_id WHERE `+where+" ORDER BY l.code, x.asset_code",
		append([]any{f.To, f.From}, args...)...).Scan(&list).Error
	return
}
