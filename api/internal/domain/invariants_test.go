package domain

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

// The workflow is finite, so checking every status is a proof. docs/INVARIANTS.md explains the rules.
func TestWorkflowInvariants(t *testing.T) {
	all := []Status{}
	for s := range workflow.Labels {
		all = append(all, s)
	}
	// Reach lists every status that can follow, without passing through the one left out.
	reach := func(from, without Status) []Status {
		seen := []Status{from}
		for i := 0; i < len(seen); i++ {
			next := []Status{}
			for _, step := range workflow.Transitions[seen[i]] {
				next = append(next, step.To)
			}
			if seen[i].IsUnowned() && seen[i] != Submitted {
				next = append(next, Assigned)
			}
			for _, to := range next {
				if to != without && !slices.Contains(seen, to) {
					seen = append(seen, to)
				}
			}
		}
		return seen
	}
	if got := reach(Submitted, ""); len(got) != len(all) {
		t.Errorf("only %d of %d statuses can be reached: %v", len(got), len(all), got)
	}
	for _, s := range all {
		switch after := reach(s, ""); {
		case s.IsEnded() && len(after) != 1:
			t.Errorf("%s is final, but goes on to %v", s, after)
		case !s.IsEnded() && !slices.Contains(after, Closed):
			t.Errorf("%s can never be closed", s)
		}
		if s.IsEnded() && s.IsActive() || s.IsUnowned() && !s.IsActive() || s.IsCancellable() && !s.IsActive() {
			t.Errorf("%s belongs to groups that exclude each other", s)
		}
		for _, step := range workflow.Transitions[s] {
			if len(step.Roles) == 0 || workflow.Labels[step.To] == "" {
				t.Errorf("%s → %s: nobody may do it, or it has no name", s, step.To)
			}
		}
	}
	for _, gate := range []Status{Testing, Restored} {
		if slices.Contains(reach(Submitted, gate), Closed) {
			t.Errorf("a job can be closed without %s", gate)
		}
	}
}

// The restoration clock is compared with counting the minutes one by one.
func TestMetersAgreeWithCounting(t *testing.T) {
	zero := time.Date(2026, 1, 31, 23, 0, 0, 0, time.UTC)
	at := func(m int) *time.Time { x := zero.Add(time.Duration(m) * time.Minute); return &x }
	rank := map[string]int{"ok": 0, "warning": 1, "escalated": 2, "breached": 3}
	for seed := range uint64(5000) {
		r := rand.New(rand.NewPCG(seed, 0))
		// periods follow each other, and only the last may still be running
		periods := func(open bool) (list []Period) {
			for m, n := r.IntN(30), r.IntN(4); n > 0; n-- {
				end := m + r.IntN(60)
				list = append(list, Period{*at(m), at(end)})
				if m = end + r.IntN(40); n == 1 && open {
					list[len(list)-1].EndedAt = nil
				}
			}
			return
		}
		down, pauses := periods(r.IntN(2) == 0), periods(r.IntN(2) == 0)
		target := SLATarget{"P1", 1 + r.IntN(20), 20 + r.IntN(20), 40 + r.IntN(200), 1 + r.IntN(49), 50 + r.IntN(50), "manager"}
		now := 400 + r.IntN(100)
		in := func(list []Period, m int) bool {
			return slices.ContainsFunc(list, func(p Period) bool {
				return !p.StartedAt.After(*at(m)) && (p.EndedAt == nil || p.EndedAt.After(*at(m)))
			})
		}
		want := 0
		for m := range now {
			if in(down, m) && !in(pauses, m) {
				want++
			}
		}
		name := fmt.Sprintf("seed %d: down %v, pauses %v, now %d", seed, down, pauses, now)
		first, later := Meters(target, zero, nil, nil, down, pauses, *at(now)), Meters(target, zero, nil, nil, down, pauses, *at(now + r.IntN(300)))
		if m := first[2]; m.ElapsedMinutes != want || (m.State == "breached") != (want > target.RestorationMinutes || !m.Done && want == target.RestorationMinutes) {
			t.Fatalf("%s: %+v, want %d minutes", name, m, want)
		}
		for i := range first {
			if !first[i].Done && rank[first[i].State] > rank[later[i].State] {
				t.Fatalf("%s: %s went back from %s to %s", name, first[i].Metric, first[i].State, later[i].State)
			}
			if got := len(first[i].Reached()); !first[i].Done && got != rank[first[i].State] {
				t.Fatalf("%s: %s reached %d levels", name, first[i].State, got)
			}
		}
	}
}
