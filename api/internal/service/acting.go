package service

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/thronejuice/cmms-portfolio/api/internal/authz"
	"github.com/thronejuice/cmms-portfolio/api/internal/repo"
)

var ErrActingCancelled = &Error{Status: 409, Code: "already_cancelled", Message: "รายการนี้ยกเลิกไปแล้ว"}

// Acting is a role held for somebody who is away. It works on that person's lines, whatever the deputy's own scope is.
type Acting struct {
	PrincipalID   uuid.UUID    `json:"principal_id"`
	PrincipalName string       `json:"principal_name"`
	Roles         []string     `json:"roles"`
	Scopes        authz.Scopes `json:"scopes"`
	EndsAt        time.Time    `json:"ends_at"`
}

func actings(ctx context.Context, st *repo.Store, deputy uuid.UUID) (list []Acting, err error) {
	rows, err := st.ActingFor(ctx, deputy)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		x := Acting{PrincipalID: r.PrincipalID, PrincipalName: r.PrincipalName, EndsAt: r.EndsAt}
		if x.Roles, err = actingRoles(ctx, st, r.PrincipalID); err != nil {
			return nil, err
		}
		if x.Scopes, err = st.Scopes(ctx, r.PrincipalID); err != nil {
			return nil, err
		}
		if len(x.Roles) > 0 {
			list = append(list, x)
		}
	}
	return list, nil
}

func actingRoles(ctx context.Context, st *repo.Store, principal uuid.UUID) ([]string, error) {
	roles, err := st.Roles(ctx, principal)
	return slices.DeleteFunc(roles, func(r string) bool { return !slices.Contains(authz.ActingRoles, r) }), err
}

// Reach is everywhere the caller may look: their own lines and those of the people they stand in for.
func (a Actor) Reach() authz.Scopes {
	reach := slices.Clone(a.Scopes)
	for _, x := range a.Actings {
		reach = append(reach, x.Scopes...)
	}
	return reach
}

// Actings lists those that involve the caller. An administrator sees all of them.
func (s *Service) Actings(ctx context.Context, by Actor, limit, offset int) ([]repo.Acting, int64, error) {
	user := &by.User.ID
	if by.Can(authz.UserAdmin) {
		user = nil
	}
	return s.store.Actings(ctx, user, limit, offset)
}

// Deputies lists who could stand in for a person, the caller by default.
func (s *Service) Deputies(ctx context.Context, by Actor, principal *uuid.UUID) ([]repo.Person, error) {
	who, err := principalFor(by, principal)
	if err != nil {
		return nil, err
	}
	return s.store.Deputies(ctx, who)
}

// principalFor allows only the caller, unless they are an administrator. Being a deputy is not enough, so a role cannot be passed on.
func principalFor(by Actor, principal *uuid.UUID) (uuid.UUID, error) {
	if principal == nil || *principal == by.User.ID {
		return by.User.ID, nil
	}
	if !by.Can(authz.UserAdmin) {
		return uuid.Nil, ErrForbidden
	}
	return *principal, nil
}

type NewActing struct {
	PrincipalID *uuid.UUID `json:"principal_id"` // the caller if left out
	DeputyID    uuid.UUID  `json:"deputy_id"`
	StartsAt    time.Time  `json:"starts_at"`
	EndsAt      time.Time  `json:"ends_at"`
}

func (s *Service) CreateActing(ctx context.Context, by Actor, in NewActing) (a repo.Acting, err error) {
	who, err := principalFor(by, in.PrincipalID)
	if err != nil {
		return a, err
	}
	err = s.store.Tx(ctx, func(tx *repo.Store) error {
		now, err := tx.Now(ctx)
		if err != nil {
			return err
		}
		if !in.StartsAt.Before(in.EndsAt) || !in.EndsAt.After(now) {
			return invalid("ends_at: ต้องหลังเวลาเริ่ม และยังไม่ผ่านไป")
		}
		roles, err := actingRoles(ctx, tx, who)
		if err != nil {
			return err
		}
		if len(roles) == 0 {
			return invalid("principal_id: ตั้งผู้แทนได้เฉพาะตำแหน่งหัวหน้าหรือผู้จัดการ")
		}
		can, err := tx.Deputies(ctx, who)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(can, func(p repo.Person) bool { return p.UserID == in.DeputyID }) {
			return invalid("deputy_id: เลือกผู้รักษาการจากรายชื่อ")
		}
		id := uuid.Must(uuid.NewV7())
		if err := tx.CreateActing(ctx, repo.Acting{ID: id, PrincipalID: who, DeputyID: in.DeputyID, StartsAt: in.StartsAt, EndsAt: in.EndsAt}, by.User.ID); err != nil {
			return err
		}
		if a, err = tx.LockActing(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, &by, by.IP, "acting", id.String(), "create", nil, a)
	})
	return a, explain(err)
}

// CancelActing ends it at once.
func (s *Service) CancelActing(ctx context.Context, by Actor, id uuid.UUID) error {
	return explain(s.store.Tx(ctx, func(tx *repo.Store) error {
		a, err := tx.LockActing(ctx, id)
		if err != nil {
			return err
		}
		if a.PrincipalID != by.User.ID && !by.Can(authz.UserAdmin) {
			return ErrNotFound
		}
		if a.CancelledAt != nil {
			return ErrActingCancelled
		}
		if err := tx.CancelActing(ctx, id); err != nil {
			return err
		}
		return audit(ctx, tx, &by, by.IP, "acting", id.String(), "cancel", a, nil)
	}))
}
