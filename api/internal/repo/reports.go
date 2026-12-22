package repo

import (
	"context"
	"database/sql"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/thronejuice/cmms-portfolio/api/internal/authz"
	"github.com/thronejuice/cmms-portfolio/api/internal/domain"
)

// Snapshot runs several reads that must agree with each other. Inside it now() does not move.
func (s *Store) Snapshot(ctx context.Context, fn func(*Store) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error { return fn(&Store{tx, s.targets}) }, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
}

// ReportFilter picks breakdowns that were real jobs. Days are YYYY-MM-DD in the plant's own calendar, both included.
type ReportFilter struct {
	From, To string
	Statuses []domain.Status
	LineID   *uuid.UUID
	AssetID  *uuid.UUID
	Priority string
}

// ReportJob is a job with everything a report counts. Hands-on time that still runs is measured up to now.
type ReportJob struct {
	WorkOrder
	Day             string
	LineName        string
	HandsOnMinutes  float64
	FailureCategory *string
	RootCause       *string
	RepairAction    *string
	BreachReason    *string
	Downtimes       []domain.Period `gorm:"-"`
	Restorations    []domain.Period `gorm:"-"`
	Pauses          []domain.Period `gorm:"-"`
}

const (
	reportDay     = `, to_char(w.reported_at AT TIME ZONE p.timezone, 'YYYY-MM-DD') AS day, fc.name AS failure_category, rc.name AS root_cause`
	reportColumns = reportDay + `, l.name AS line_name, ra.name AS repair_action, br.name AS breach_reason`
	reportTables  = ` LEFT JOIN taxonomy_terms fc ON fc.id = w.failure_category_id LEFT JOIN taxonomy_terms ra ON ra.id = w.repair_action_id LEFT JOIN taxonomy_terms br ON br.id = w.breach_reason_id`
	// Enough to count with, for a report without a list of its jobs.
	countedColumns = `SELECT w.id, w.status, w.priority, w.reported_at, w.acknowledged_at, w.arrived_at, w.restored_at, w.asset_id, l.id AS line_id, w.sla_version_id, rep.id AS repeat_of_id` + reportDay
	countedTables  = ` FROM work_orders w` + placeTables + ` LEFT JOIN taxonomy_terms rc ON rc.id = w.root_cause_id` + repeatTable
)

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

// ReportJobs lists at most limit jobs, oldest first. Without details they hold only what is counted.
func (s *Store) ReportJobs(ctx context.Context, scopes authz.Scopes, f ReportFilter, details bool, limit int) (list []ReportJob, err error) {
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
	query := countedColumns + countedTables
	if details {
		query = workOrderColumns + reportColumns + workOrderTables
	}
	db := s.db.WithContext(ctx)
	if err = db.Raw(query+reportTables+" WHERE "+where+" ORDER BY w.reported_at, w.id LIMIT ?", append(args, limit)...).Scan(&list).Error; err != nil || len(list) == 0 {
		return
	}
	at := make(map[uuid.UUID]*ReportJob, len(list))
	ids := make([]uuid.UUID, len(list))
	for i := range list {
		ids[i], at[list[i].ID] = list[i].ID, &list[i]
	}
	var work []struct {
		WOID    uuid.UUID `gorm:"column:wo_id"`
		Minutes float64
	}
	if err = db.Raw(`SELECT e.wo_id, (sum(extract(epoch FROM coalesce((SELECT n.at FROM work_order_events n WHERE n.wo_id = e.wo_id AND n.id > e.id ORDER BY n.id LIMIT 1), now()) - e.at)) / 60)::float8 AS minutes
		FROM work_order_events e WHERE e.wo_id = ANY(?::uuid[]) AND e.status IN ('Diagnosing', 'Repairing') GROUP BY e.wo_id`, array(ids)).Scan(&work).Error; err != nil {
		return
	}
	for _, x := range work {
		at[x.WOID].HandsOnMinutes = x.Minutes
	}
	downtimes, restorations, pauses, err := s.clocks(ctx, ids)
	for id, j := range at {
		j.Downtimes, j.Restorations, j.Pauses = downtimes[id], restorations[id], pauses[id]
	}
	return
}

type periodsByJob map[uuid.UUID][]domain.Period

// clocks reads everything that is measured for many jobs at once.
func (s *Store) clocks(ctx context.Context, jobs []uuid.UUID) (downtimes, restorations, pauses periodsByJob, err error) {
	if downtimes, err = s.periods(ctx, "downtime_events", jobs); err != nil {
		return
	}
	if restorations, err = s.periods(ctx, "restoration_periods", jobs); err != nil {
		return
	}
	pauses, err = s.periods(ctx, "sla_pauses", jobs)
	return
}

// array writes ids as one PostgreSQL array, because a parameter for each of thousands is slow and has a limit.
func array(ids []uuid.UUID) string {
	list := make([]string, len(ids))
	for i, id := range ids {
		list[i] = id.String()
	}
	return "{" + strings.Join(list, ",") + "}"
}

// periods reads one of the tables of time periods for many jobs at once.
func (s *Store) periods(ctx context.Context, table string, jobs []uuid.UUID) (periodsByJob, error) {
	var list []struct {
		WOID uuid.UUID `gorm:"column:wo_id"`
		domain.Period
	}
	err := s.db.WithContext(ctx).Raw("SELECT wo_id, started_at, ended_at FROM "+table+" WHERE wo_id = ANY(?::uuid[]) ORDER BY started_at", array(jobs)).Scan(&list).Error
	out := periodsByJob{}
	for _, r := range list {
		out[r.WOID] = append(out[r.WOID], r.Period)
	}
	return out, err
}

// JobRow is a job with what a list shows about it and what decides whose turn it is.
type JobRow struct {
	WorkOrder
	Crew         []CrewMember
	Workers      []uuid.UUID // everyone with labour recorded on the job
	Downtimes    []domain.Period
	Restorations []domain.Period
	Pauses       []domain.Period
	Requests     []Request // still open
}

// JobRows adds those details with a fixed number of queries.
func (s *Store) JobRows(ctx context.Context, jobs []WorkOrder) ([]JobRow, error) {
	rows, at, ids := make([]JobRow, len(jobs)), map[uuid.UUID]*JobRow{}, make([]uuid.UUID, len(jobs))
	for i, w := range jobs {
		rows[i].WorkOrder, ids[i], at[w.ID] = w, w.ID, &rows[i]
	}
	if len(jobs) == 0 {
		return rows, nil
	}
	db := s.db.WithContext(ctx)
	var crew []struct {
		WOID uuid.UUID `gorm:"column:wo_id"`
		CrewMember
	}
	if err := db.Raw("SELECT c.wo_id, c.user_id, u.name, c.role FROM work_order_assignments c JOIN users u ON u.id = c.user_id WHERE c.wo_id = ANY(?::uuid[]) ORDER BY c.role, u.name", array(ids)).Scan(&crew).Error; err != nil {
		return nil, err
	}
	for _, c := range crew {
		at[c.WOID].Crew = append(at[c.WOID].Crew, c.CrewMember)
	}
	var workers []struct {
		WOID   uuid.UUID `gorm:"column:wo_id"`
		UserID uuid.UUID
	}
	if err := db.Raw("SELECT DISTINCT wo_id, user_id FROM work_logs WHERE wo_id = ANY(?::uuid[])", array(ids)).Scan(&workers).Error; err != nil {
		return nil, err
	}
	for _, w := range workers {
		at[w.WOID].Workers = append(at[w.WOID].Workers, w.UserID)
	}
	requests, err := s.OpenRequests(ctx, ids...)
	if err != nil {
		return nil, err
	}
	downtimes, restorations, pauses, err := s.clocks(ctx, ids)
	for id, r := range at {
		r.Requests, r.Downtimes, r.Restorations, r.Pauses = requests[id], downtimes[id], restorations[id], pauses[id]
	}
	return rows, err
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
