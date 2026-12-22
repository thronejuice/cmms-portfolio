// Package domain holds the business rules, without HTTP or a database.
package domain

import (
	_ "embed"
	"encoding/json"
	"slices"
)

type Status string

const (
	Submitted         Status = "Submitted"
	UnderTriage       Status = "UnderTriage"
	Rejected          Status = "Rejected"
	Cancelled         Status = "Cancelled"
	Duplicate         Status = "Duplicate"
	Assigned          Status = "Assigned"
	Acknowledged      Status = "Acknowledged"
	OnSite            Status = "OnSite"
	Repairing         Status = "Repairing"
	WaitingParts      Status = "WaitingParts"
	WaitingProduction Status = "WaitingProduction"
	Testing           Status = "Testing"
	Restored          Status = "Restored"
	Reopened          Status = "Reopened"
	Closed            Status = "Closed"
)

// Transition is one allowed step, the roles that may take it, and whether they must say why.
type Transition struct {
	To     Status   `json:"to"`
	Roles  []string `json:"roles"`
	Reason bool     `json:"reason"`
}

// workflow.json is the agreed workflow. A test in the web app checks that its copy is the same.
//
//go:embed workflow.json
var workflowJSON []byte

var workflow = func() (w struct {
	Void        []Status                `json:"void"`
	Unowned     []Status                `json:"unowned"`
	Transitions map[Status][]Transition `json:"transitions"`
	Labels      map[Status]string       `json:"labels"`
}) {
	if err := json.Unmarshal(workflowJSON, &w); err != nil {
		panic(err)
	}
	return
}()

// Steps lists what may follow a status. Assigned is not among them, because that needs a technician.
func Steps(from Status) []Transition { return workflow.Transitions[from] }

func FindTransition(from, to Status) (Transition, bool) {
	for _, t := range Steps(from) {
		if t.To == to {
			return t, true
		}
	}
	return Transition{}, false
}

func (s Status) Label() string { return workflow.Labels[s] }

// IsVoid means it never became a repair job, so SLA and KPIs leave it out.
func (s Status) IsVoid() bool { return slices.Contains(workflow.Void, s) }

// IsUnowned means the job is waiting for somebody to take it.
func (s Status) IsUnowned() bool { return slices.Contains(workflow.Unowned, s) }

// IsActive means the machine has not been handed back yet.
func (s Status) IsActive() bool { return !s.IsVoid() && s != Restored && s != Closed }

// IsEnded means the record is final.
func (s Status) IsEnded() bool { return s.IsVoid() || s == Closed }

// IsCancellable tells the reporter whether asking to withdraw the report still makes sense.
func (s Status) IsCancellable() bool { _, ok := FindTransition(s, Cancelled); return ok }

// ActiveStatuses lists every status for which IsActive is true.
func ActiveStatuses() (list []Status) {
	for s := range workflow.Transitions {
		if s.IsActive() {
			list = append(list, s)
		}
	}
	slices.Sort(list)
	return
}

// FirstPriority is what a report gets until a supervisor reviews it.
func FirstPriority(safetyRisk bool) string {
	if safetyRisk {
		return "P1"
	}
	return "P3"
}
