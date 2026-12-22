package repo

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/thronejuice/cmms-portfolio/api/internal/domain"
)

type SLAPause struct {
	domain.Period
	Reason          string `json:"reason"`
	RequestedByName string `json:"requested_by_name"`
	ApprovedByName  string `json:"approved_by_name"`
}

func (s *Store) Pauses(ctx context.Context, wo uuid.UUID) (list []SLAPause, err error) {
	err = s.db.WithContext(ctx).Raw(`SELECT p.started_at, p.ended_at, p.reason, r.name AS requested_by_name, a.name AS approved_by_name
		FROM sla_pauses p JOIN users r ON r.id = p.requested_by JOIN users a ON a.id = p.approved_by WHERE p.wo_id = ? ORDER BY p.started_at`, wo).Scan(&list).Error
	return
}

func (s *Store) StartPause(ctx context.Context, wo uuid.UUID, r Request, approvedBy uuid.UUID) error {
	return s.db.WithContext(ctx).Exec("INSERT INTO sla_pauses (wo_id, started_at, reason, requested_by, approved_by) VALUES (?, ?, ?, ?, ?)", wo, r.CreatedAt, r.Reason, r.RequestedBy, approvedBy).Error
}

// EndPause reports whether one was running.
func (s *Store) EndPause(ctx context.Context, wo uuid.UUID, at time.Time) (bool, error) {
	res := s.db.WithContext(ctx).Exec("UPDATE sla_pauses SET ended_at = ? WHERE wo_id = ? AND ended_at IS NULL", at, wo)
	return res.RowsAffected > 0, res.Error
}

// OpenJob is a breakdown whose machine is not back yet, with its clocks and the alerts already sent for its priority.
type OpenJob struct {
	WorkOrder
	Restorations []domain.Period `gorm:"-"`
	Pauses       []domain.Period `gorm:"-"`
	Sent         []SLAAlert      `gorm:"-"`
}

// OpenJobs lists them on all lines, with a fixed number of queries. It is for background work only.
func (s *Store) OpenJobs(ctx context.Context) (list []OpenJob, err error) {
	db := s.db.WithContext(ctx)
	if err = db.Raw(`SELECT w.id, w.wo_no AS no, w.status, w.priority, w.reported_at, w.acknowledged_at, w.arrived_at, w.sla_version_id FROM work_orders w
		WHERE w.type = 'BM' AND w.status IN ? ORDER BY w.reported_at`, domain.ActiveStatuses()).Scan(&list).Error; err != nil || len(list) == 0 {
		return
	}
	ids := make([]uuid.UUID, len(list))
	for i, w := range list {
		ids[i] = w.ID
	}
	_, restorations, pauses, err := s.clocks(ctx, ids)
	if err != nil {
		return
	}
	var alerts []struct {
		WOID     uuid.UUID `gorm:"column:wo_id"`
		Priority string
		SLAAlert
	}
	err = db.Raw("SELECT wo_id, priority, metric, level FROM sla_alerts WHERE wo_id = ANY(?::uuid[])", array(ids)).Scan(&alerts).Error
	sent := map[uuid.UUID]map[string][]SLAAlert{}
	for _, a := range alerts {
		if sent[a.WOID] == nil {
			sent[a.WOID] = map[string][]SLAAlert{}
		}
		sent[a.WOID][a.Priority] = append(sent[a.WOID][a.Priority], a.SLAAlert)
	}
	for i := range list {
		w := &list[i]
		w.Restorations, w.Pauses, w.Sent = restorations[w.ID], pauses[w.ID], sent[w.ID][w.Priority]
	}
	return
}

// TryLockOpenJob returns nil when the job is over, or busy in another transaction.
func (s *Store) TryLockOpenJob(ctx context.Context, id uuid.UUID) (*WorkOrder, error) {
	var ids []uuid.UUID
	if err := s.db.WithContext(ctx).Raw("SELECT id FROM work_orders WHERE id = ? AND status IN ? FOR UPDATE SKIP LOCKED", id, domain.ActiveStatuses()).Scan(&ids).Error; err != nil || len(ids) == 0 {
		return nil, err
	}
	var w WorkOrder
	err := s.db.WithContext(ctx).Raw(workOrderColumns+workOrderTables+" WHERE w.id = ?", id).Scan(&w).Error
	return &w, err
}

type SLAAlert struct{ Metric, Level string }

func (s *Store) SentAlerts(ctx context.Context, wo uuid.UUID, priority string) (list []SLAAlert, err error) {
	err = s.db.WithContext(ctx).Raw("SELECT metric, level FROM sla_alerts WHERE wo_id = ? AND priority = ?", wo, priority).Scan(&list).Error
	return
}

func (s *Store) AddAlert(ctx context.Context, wo uuid.UUID, priority string, a SLAAlert) error {
	return s.db.WithContext(ctx).Exec("INSERT INTO sla_alerts (wo_id, metric, priority, level) VALUES (?, ?, ?, ?)", wo, a.Metric, priority, a.Level).Error
}

// DeleteOldSignIns removes sessions that ended and sign-in attempts from before the given times. The audit log keeps its own record.
func (s *Store) DeleteOldSignIns(ctx context.Context, sessions, attempts time.Time) (n int64, err error) {
	res := s.db.WithContext(ctx).Exec("DELETE FROM sessions WHERE expires_at < ? OR revoked_at < ?", sessions, sessions)
	if res.Error != nil {
		return 0, res.Error
	}
	n = res.RowsAffected
	res = s.db.WithContext(ctx).Exec("DELETE FROM login_attempts WHERE at < ?", attempts)
	return n + res.RowsAffected, res.Error
}
