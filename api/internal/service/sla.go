package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/thronejuice/cmms-portfolio/api/internal/domain"
	"github.com/thronejuice/cmms-portfolio/api/internal/repo"
)

var ErrPaused = &Error{Status: 409, Code: "already_paused", Message: "เวลา SLA หยุดนับอยู่แล้ว"}

// ---- alerts

var metricLabel = map[string]string{"response": "Response", "arrival": "Arrival", "restoration": "Restoration"}

// SendSLAAlerts tells people about clocks that passed a threshold: the technicians first, then the supervisor, then
// whoever answers for a missed target. It works from the time passed and from what was already sent, so running it late,
// or on several servers at once, neither loses nor repeats an alert. One failing job does not hold up the others.
func (s *Service) SendSLAAlerts(ctx context.Context) (sent int, err error) {
	jobs, err := s.store.OpenJobs(ctx)
	if err != nil {
		return 0, err
	}
	now, err := s.store.Now(ctx)
	if err != nil {
		return 0, err
	}
	var errs []error
	for _, w := range jobs {
		target, err := s.store.SLATarget(ctx, w.SLAVersionID, w.Priority)
		if err == nil && len(unsent(domain.Meters(target, w.ReportedAt, w.AcknowledgedAt, w.ArrivedAt, w.Restorations, w.Pauses, now), w.Sent)) > 0 {
			var n int
			n, err = s.alert(ctx, w.ID)
			sent += n
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", w.No, err))
		}
		if ctx.Err() != nil {
			break
		}
	}
	return sent, errors.Join(errs...)
}

// alert checks again with the job locked. A job that is being changed is left for the next round.
func (s *Service) alert(ctx context.Context, id uuid.UUID) (sent int, err error) {
	err = s.store.Tx(ctx, func(tx *repo.Store) error {
		w, err := tx.TryLockOpenJob(ctx, id)
		if err != nil || w == nil {
			return err
		}
		due, target, err := dueAlerts(ctx, tx, *w)
		if err != nil {
			return err
		}
		for _, a := range due {
			if err := sendAlert(ctx, tx, *w, target, a); err != nil {
				return err
			}
		}
		sent = len(due)
		return nil
	})
	if err != nil {
		return 0, err
	}
	return sent, nil
}

// dueAlerts lists the alerts that a job still has to send. A new priority starts afresh.
func dueAlerts(ctx context.Context, st *repo.Store, w repo.WorkOrder) ([]repo.SLAAlert, repo.SLATarget, error) {
	meters, target, err := measure(ctx, st, w)
	if err != nil {
		return nil, target, err
	}
	sent, err := st.SentAlerts(ctx, w.ID, w.Priority)
	return unsent(meters, sent), target, err
}

// unsent lists the thresholds that running clocks have passed and nobody was told about.
func unsent(meters []domain.Meter, sent []repo.SLAAlert) (due []repo.SLAAlert) {
	for _, m := range meters {
		for _, level := range m.Reached() {
			if a := (repo.SLAAlert{Metric: m.Metric, Level: level}); !slices.Contains(sent, a) {
				due = append(due, a)
			}
		}
	}
	return
}

func sendAlert(ctx context.Context, tx *repo.Store, w repo.WorkOrder, target repo.SLATarget, a repo.SLAAlert) (err error) {
	if err := tx.AddAlert(ctx, w.ID, w.Priority, a); err != nil {
		return err
	}
	var to []uuid.UUID
	title, level := "", "warning"
	switch a.Level {
	case "warning":
		title = fmt.Sprintf("%s SLA ใช้ไป %d%%", metricLabel[a.Metric], target.WarningPercent)
		crew, err := tx.Crew(ctx, w.ID)
		if err != nil {
			return err
		}
		for _, m := range crew {
			to = append(to, m.UserID)
		}
		if len(crew) == 0 {
			if to, err = tx.Holders(ctx, technician, w, true); err != nil {
				return err
			}
		}
	case "escalated":
		title = fmt.Sprintf("%s SLA ใช้ไป %d%%", metricLabel[a.Metric], target.EscalationPercent)
		if w.LeadID == nil {
			title += " ยังไม่มีคนรับ"
		}
		to, err = tx.Holders(ctx, supervisor, w, false)
	case "breached":
		title, level = "เกิน "+metricLabel[a.Metric]+" SLA", "critical"
		to, err = tx.Holders(ctx, target.BreachRole, w, false)
	}
	if err != nil {
		return err
	}
	if len(to) == 0 {
		slog.Warn("nobody to tell about an SLA alert", "work_order", w.No, "metric", a.Metric, "level", a.Level)
	}
	return tx.Notify(ctx, to, w, title, level)
}

// CleanUp removes what is no longer needed to keep people signed in or locked out.
func (s *Service) CleanUp(ctx context.Context) (int64, error) {
	now, err := s.store.Now(ctx)
	if err != nil {
		return 0, err
	}
	return s.store.DeleteOldSignIns(ctx, now.Add(-7*24*time.Hour), now.Add(-24*time.Hour))
}

// ---- pausing the restoration clock

// RequestPause asks production to agree that the wait is theirs, so that it does not count towards restoration.
func (s *Service) RequestPause(ctx context.Context, by Actor, id uuid.UUID, reason string) (WorkOrderDetail, error) {
	reason, err := required("reason", reason, 500)
	if err != nil {
		return WorkOrderDetail{}, err
	}
	return s.change(ctx, by, id, func(j *job) error {
		behalf, err := j.recorder()
		if err != nil {
			return err
		}
		if !j.heldByProduction() {
			return ErrNotWaiting
		}
		pauses, err := j.tx.Pauses(j, id)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(pauses, func(p repo.SLAPause) bool { return p.EndedAt == nil }) {
			return ErrPaused
		}
		if err := j.ask(behalf, "sla_pause", "ขอหยุดนับเวลา SLA", "request_pause", reason); err != nil {
			return err
		}
		return j.sendRole(production, "ช่างขอหยุดนับเวลา SLA ระหว่างรอฝ่ายผลิต", "warning")
	})
}

// ApprovePause stops the clock from the moment it was asked for. It runs again when production is ready or the crew goes on.
func (s *Service) ApprovePause(ctx context.Context, by Actor, id uuid.UUID) (WorkOrderDetail, error) {
	return s.change(ctx, by, id, func(j *job) error {
		behalf, r, err := j.pauseRequest()
		if err != nil {
			return err
		}
		if r.RequestedBy == by.User.ID {
			return ErrOwnRepair
		}
		if err := j.notOwnRepair(); err != nil {
			return err
		}
		if err := j.tx.StartPause(j, id, *r, by.User.ID); err != nil {
			return err
		}
		if err := j.tx.ResolveRequest(j, r.ID, "accepted", by.User.ID); err != nil {
			return err
		}
		if err := j.event(behalf, "อนุมัติหยุดนับเวลา SLA ตั้งแต่ "+j.clock(r.CreatedAt)); err != nil {
			return err
		}
		if err := j.audit(behalf, "approve_pause", nil, map[string]any{"from": r.CreatedAt, "reason": r.Reason}); err != nil {
			return err
		}
		return j.send(append(j.crewIDs(), r.RequestedBy), "ฝ่ายผลิตอนุมัติหยุดนับเวลา SLA", "info")
	})
}

func (s *Service) DeclinePause(ctx context.Context, by Actor, id uuid.UUID, reason string) (WorkOrderDetail, error) {
	reason, err := required("reason", reason, 500)
	if err != nil {
		return WorkOrderDetail{}, err
	}
	return s.change(ctx, by, id, func(j *job) error {
		behalf, r, err := j.pauseRequest()
		if err != nil {
			return err
		}
		if err := j.tx.ResolveRequest(j, r.ID, "declined", by.User.ID); err != nil {
			return err
		}
		if err := j.event(behalf, "ไม่อนุมัติหยุดนับเวลา SLA: "+reason); err != nil {
			return err
		}
		if err := j.audit(behalf, "decline_pause", nil, map[string]string{"reason": reason}); err != nil {
			return err
		}
		return j.send(append(j.crewIDs(), r.RequestedBy), "ไม่อนุมัติหยุดนับเวลา SLA: "+reason, "warning")
	})
}

func (j *job) heldByProduction() bool {
	return j.w.Status == domain.WaitingProduction && j.w.ProductionReadyAt == nil
}

// pauseRequest finds the open request, for a production supervisor to answer.
func (j *job) pauseRequest() (*uuid.UUID, *repo.Request, error) {
	behalf, err := j.allow(production)
	if err != nil {
		return nil, nil, err
	}
	r, err := j.tx.OpenRequest(j, j.w.ID, "sla_pause")
	if err == nil && r == nil {
		err = ErrNoRequest
	}
	return behalf, r, err
}

// resume runs the clock again once production no longer holds the machine. An unanswered request is dropped.
func (j *job) resume(behalf *uuid.UUID) error {
	if err := j.resolve("withdrawn", "sla_pause"); err != nil {
		return err
	}
	ended, err := j.tx.EndPause(j, j.w.ID, j.now)
	if err != nil || !ended {
		return err
	}
	return j.event(behalf, "นับเวลา SLA ต่อ")
}
