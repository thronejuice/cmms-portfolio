// Package authz says who may do what, and where.
package authz

import "github.com/google/uuid"

type Permission string

const (
	OrgRead     Permission = "org.read"
	UserAdmin   Permission = "user.admin"
	AuditRead   Permission = "audit.read"
	MasterWrite Permission = "master.write"
	SLARead     Permission = "sla.read"
	SLAWrite    Permission = "sla.write"

	BreakdownCreate Permission = "breakdown.create"
	WorkOrderRead   Permission = "wo.read"
	DutySelf        Permission = "duty.self"
	ActingManage    Permission = "acting.manage"
	ReportRead      Permission = "report.read"
)

// ActingRoles can be handed to a deputy. Other roles of the same person stay with them.
var ActingRoles = []string{"supervisor", "manager", "prod_supervisor"}

// Scope is one part of the organization a user may see. A nil area or line means all of them.
type Scope struct {
	PlantID uuid.UUID  `json:"plant_id"`
	AreaID  *uuid.UUID `json:"area_id"`
	LineID  *uuid.UUID `json:"line_id"`
}

// Scopes with no entries allow nothing.
type Scopes []Scope

// Covers reports whether the scopes include all of the given place.
// Pass a nil line for a whole area, and a nil area for a whole plant.
func (s Scopes) Covers(plant uuid.UUID, area, line *uuid.UUID) bool {
	for _, x := range s {
		if x.PlantID == plant && within(x.AreaID, area) && within(x.LineID, line) {
			return true
		}
	}
	return false
}

// Overlap reports whether some line could be inside both.
func (s Scopes) Overlap(other Scopes) bool {
	either := func(a, b *uuid.UUID) bool { return a == nil || b == nil || *a == *b }
	for _, x := range s {
		for _, y := range other {
			if x.PlantID == y.PlantID && either(x.AreaID, y.AreaID) && either(x.LineID, y.LineID) {
				return true
			}
		}
	}
	return false
}

func within(limit, place *uuid.UUID) bool {
	return limit == nil || place != nil && *limit == *place
}

// Filters for the queries that list places. They expect the aliases p (plants), a (areas) and l (production_lines).

// LineFilter is the WHERE clause every line-bound query must use.
func (s Scopes) LineFilter() (string, []any) {
	return s.filter(func(x Scope) (string, any) {
		switch {
		case x.LineID != nil:
			return "l.id", *x.LineID
		case x.AreaID != nil:
			return "a.id", *x.AreaID
		}
		return "a.plant_id", x.PlantID
	})
}

// AreaFilter also shows the area around a line the user may see.
func (s Scopes) AreaFilter() (string, []any) {
	return s.filter(func(x Scope) (string, any) {
		if x.AreaID != nil {
			return "a.id", *x.AreaID
		}
		return "a.plant_id", x.PlantID
	})
}

// PlantFilter also shows the plant around an area or line the user may see.
func (s Scopes) PlantFilter() (string, []any) {
	return s.filter(func(x Scope) (string, any) { return "p.id", x.PlantID })
}

func (s Scopes) filter(match func(Scope) (string, any)) (string, []any) {
	sql, args := "(false", []any{}
	for _, x := range s {
		column, id := match(x)
		sql, args = sql+" OR "+column+" = ?", append(args, id)
	}
	return sql + ")", args
}
