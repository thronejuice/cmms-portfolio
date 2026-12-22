package domain

import (
	"math"
	"slices"
	"time"
)

// SLATarget is the promise for one priority. BreachRole is told when it is missed.
type SLATarget struct {
	Priority           string `json:"priority"`
	ResponseMinutes    int    `json:"response_minutes"`
	ArrivalMinutes     int    `json:"arrival_minutes"`
	RestorationMinutes int    `json:"restoration_minutes"`
	WarningPercent     int    `json:"warning_percent"`
	EscalationPercent  int    `json:"escalation_percent"`
	BreachRole         string `json:"breach_role"`
}

// Period without an end is still running.
type Period struct {
	StartedAt time.Time  `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at"`
}

// Meter is one SLA clock. State is ok, warning, escalated or breached, or met once it stopped in time.
type Meter struct {
	Metric         string `json:"metric"`
	TargetMinutes  int    `json:"target_minutes"`
	ElapsedMinutes int    `json:"elapsed_minutes"`
	State          string `json:"state"`
	Done           bool   `json:"done"`
}

// Meters measures a job around the clock. Response and arrival count from the report. Restoration adds up the
// periods the machine was not right, so healthy running time before a reopening does not count.
// Pauses count only against restoration.
// A new priority brings new targets but never restarts a clock.
func Meters(t SLATarget, reported time.Time, acknowledged, arrived *time.Time, restoration, pauses []Period, now time.Time) []Meter {
	since := func(end *time.Time) time.Duration { return Period{reported, end}.length(now) }
	var down time.Duration
	for _, p := range restoration {
		down += p.length(now)
		for _, x := range pauses {
			down -= p.overlap(x, now)
		}
	}
	running := slices.ContainsFunc(restoration, func(p Period) bool { return p.EndedAt == nil })
	return []Meter{
		meter("response", t.ResponseMinutes, since(acknowledged), acknowledged != nil, t),
		meter("arrival", t.ArrivalMinutes, since(arrived), arrived != nil, t),
		meter("restoration", t.RestorationMinutes, down, !running, t),
	}
}

// Breached reports whether any clock went past its target.
func Breached(meters []Meter) bool {
	return slices.ContainsFunc(meters, func(m Meter) bool { return m.State == "breached" })
}

// Minutes adds up periods, counting one that still runs up to now.
func Minutes(list []Period, now time.Time) (total float64) {
	for _, p := range list {
		total += p.length(now).Minutes()
	}
	return
}

func (p Period) length(now time.Time) time.Duration {
	if p.EndedAt != nil {
		now = *p.EndedAt
	}
	return max(0, now.Sub(p.StartedAt))
}

func (p Period) overlap(q Period, now time.Time) time.Duration {
	end := func(x Period) time.Time {
		if x.EndedAt != nil {
			return *x.EndedAt
		}
		return now
	}
	from, to := p.StartedAt, end(p)
	if q.StartedAt.After(from) {
		from = q.StartedAt
	}
	if e := end(q); e.Before(to) {
		to = e
	}
	return max(0, to.Sub(from))
}

// Reached lists the thresholds a running clock has passed, lowest first.
func (m Meter) Reached() []string {
	levels := []string{"warning", "escalated", "breached"}
	if m.Done {
		return nil
	}
	return levels[:slices.Index(levels, m.State)+1]
}

func meter(metric string, target int, elapsed time.Duration, done bool, t SLATarget) Meter {
	m := Meter{metric, target, int(math.Round(elapsed.Minutes())), "ok", done}
	limit := time.Duration(target) * time.Minute
	switch percent := elapsed * 100; {
	case done && elapsed <= limit:
		m.State = "met"
	case elapsed >= limit:
		m.State = "breached"
	case percent >= limit*time.Duration(t.EscalationPercent):
		m.State = "escalated"
	case percent >= limit*time.Duration(t.WarningPercent):
		m.State = "warning"
	}
	return m
}
