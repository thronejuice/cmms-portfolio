package domain

import (
	"testing"
	"time"
)

func TestWorkflow(t *testing.T) {
	for _, c := range []struct {
		from, to Status
		want     bool
	}{{Submitted, UnderTriage, true}, {Submitted, Rejected, false}, {UnderTriage, Rejected, true}, {"Repairing", Cancelled, false}, {"Restored", Closed, true}, {Closed, "Reopened", false}, {Cancelled, Submitted, false}} {
		if _, got := FindTransition(c.from, c.to); got != c.want {
			t.Errorf("%s → %s = %v", c.from, c.to, got)
		}
	}
	if got := len(ActiveStatuses()); got != 11 {
		t.Errorf("%d active statuses: %v", got, ActiveStatuses())
	}
	for s, want := range map[Status][4]bool{ // active, unowned, cancellable, ended
		Submitted: {true, true, true, false}, "Repairing": {true, false, false, false}, Restored: {false, false, false, false}, Closed: {false, false, false, true}, Duplicate: {false, false, false, true},
	} {
		if got := [4]bool{s.IsActive(), s.IsUnowned(), s.IsCancellable(), s.IsEnded()}; got != want {
			t.Errorf("%s = %v, want %v", s, got, want)
		}
	}
}

func TestMeters(t *testing.T) {
	start := time.Date(2026, 7, 31, 23, 50, 0, 0, time.UTC) // runs past midnight and into the next month
	at := func(minutes float64) *time.Time {
		x := start.Add(time.Duration(minutes * float64(time.Minute)))
		return &x
	}
	p1 := SLATarget{"P1", 5, 10, 60, 50, 80, "manager"}
	for _, c := range []struct {
		name        string
		ack, arrive *time.Time
		periods     []Period
		now         float64
		want        string
	}{
		{"just reported", nil, nil, []Period{{start, nil}}, 0, "ok ok ok"},
		{"half way", at(5), at(10), []Period{{start, nil}}, 30, "met met warning"},
		{"just before half", at(5), at(10), []Period{{start, nil}}, 29.99, "met met ok"},
		{"80 percent", at(5), at(10), []Period{{start, nil}}, 48, "met met escalated"},
		{"at the target", at(5.1), nil, []Period{{start, nil}}, 60, "breached breached breached"},
		{"finished exactly at the target", at(1), at(2), []Period{{start, at(60)}}, 999, "met met met"},
		{"healthy time before reopening", at(1), at(2), []Period{{start, at(10)}, {*at(110), nil}}, 115, "met met ok"},
	} {
		m := Meters(p1, start, c.ack, c.arrive, c.periods, nil, *at(c.now))
		if got := m[0].State + " " + m[1].State + " " + m[2].State; got != c.want {
			t.Errorf("%s = %s, want %s", c.name, got, c.want)
		}
	}
}

func TestPausesCountOnlyWhileTheMachineIsDown(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	at := func(m int) *time.Time { x := start.Add(time.Duration(m) * time.Minute); return &x }
	p1 := SLATarget{"P1", 5, 10, 60, 50, 80, "manager"}
	for _, c := range []struct {
		periods, pauses []Period
		now, want       int
	}{
		{[]Period{{start, nil}}, []Period{{*at(10), at(30)}}, 40, 20},
		{[]Period{{start, nil}}, []Period{{*at(10), nil}}, 500, 10},
		{[]Period{{start, nil}}, []Period{{*at(10), at(20)}, {*at(30), at(40)}}, 50, 30},
		{[]Period{{start, at(20)}, {*at(50), nil}}, []Period{{*at(10), at(60)}}, 70, 20},
		{[]Period{{start, at(20)}}, []Period{{*at(30), at(40)}}, 70, 20},
	} {
		m := Meters(p1, start, nil, nil, c.periods, c.pauses, *at(c.now))
		if m[2].ElapsedMinutes != c.want || m[0].ElapsedMinutes != c.now {
			t.Errorf("%v: restoration %d, want %d; response %d", c.pauses, m[2].ElapsedMinutes, c.want, m[0].ElapsedMinutes)
		}
	}
}
