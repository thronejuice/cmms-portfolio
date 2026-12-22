package domain

import "testing"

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
