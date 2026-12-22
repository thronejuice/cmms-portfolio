// Package authz says who may do what, and where.
package authz

import "github.com/google/uuid"

type Permission string

const (
	OrgRead   Permission = "org.read"
	UserAdmin Permission = "user.admin"
	AuditRead Permission = "audit.read"
)

// Scope is one part of the organization a user may see. A nil area or line means all of them.
type Scope struct {
	PlantID uuid.UUID  `json:"plant_id"`
	AreaID  *uuid.UUID `json:"area_id"`
	LineID  *uuid.UUID `json:"line_id"`
}

// Scopes with no entries allow nothing.
type Scopes []Scope

// LineFilter is the WHERE clause every line-bound query must use.
// It expects the aliases l (production_lines) and a (areas).
func (s Scopes) LineFilter() (string, []any) {
	sql, args := "(false", []any{}
	for _, x := range s {
		switch {
		case x.LineID != nil:
			sql, args = sql+" OR l.id = ?", append(args, *x.LineID)
		case x.AreaID != nil:
			sql, args = sql+" OR a.id = ?", append(args, *x.AreaID)
		default:
			sql, args = sql+" OR a.plant_id = ?", append(args, x.PlantID)
		}
	}
	return sql + ")", args
}
