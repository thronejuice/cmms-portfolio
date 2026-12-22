package service

import (
	"context"
	"errors"
	"net/mail"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/thronejuice/cmms-portfolio/api/internal/authz"
	"github.com/thronejuice/cmms-portfolio/api/internal/password"
	"github.com/thronejuice/cmms-portfolio/api/internal/repo"
)

var codePattern = regexp.MustCompile(`^[A-Z0-9-]{3,20}$`)

// UserView is a user with their access. It never carries the password hash.
type UserView struct {
	ID                 uuid.UUID    `json:"id"`
	EmployeeCode       string       `json:"employee_code"`
	Name               string       `json:"name"`
	Email              *string      `json:"email"`
	Status             string       `json:"status"`
	MustChangePassword bool         `json:"must_change_password"`
	Roles              []string     `json:"roles"`
	Scopes             authz.Scopes `json:"scopes"`
}

func view(ctx context.Context, st *repo.Store, u repo.User) (v UserView, err error) {
	v = UserView{ID: u.ID, EmployeeCode: u.EmployeeCode, Name: u.Name, Email: u.Email, Status: u.Status, MustChangePassword: u.MustChangePassword}
	if v.Roles, err = st.Roles(ctx, u.ID); err != nil {
		return
	}
	v.Scopes, err = st.Scopes(ctx, u.ID)
	return
}

func (s *Service) Users(ctx context.Context, q string, limit, offset int) ([]UserView, int64, error) {
	users, total, err := s.store.ListUsers(ctx, strings.TrimSpace(q), limit, offset)
	if err != nil {
		return nil, 0, err
	}
	views := make([]UserView, len(users))
	for i, u := range users {
		if views[i], err = view(ctx, s.store, u); err != nil {
			return nil, 0, err
		}
	}
	return views, total, nil
}

type NewUser struct {
	EmployeeCode string       `json:"employee_code"`
	Name         string       `json:"name"`
	Email        *string      `json:"email"`
	Roles        []string     `json:"roles"`
	Scopes       authz.Scopes `json:"scopes"`
}

// CreateUser returns a temporary password, shown once. by is nil for command-line tasks.
func (s *Service) CreateUser(ctx context.Context, by *Actor, in NewUser) (UserView, string, error) {
	temp := password.Temporary()
	v, err := s.createUser(ctx, by, in, temp, true)
	return v, temp, err
}

// SeedUser creates a demo account with a known password.
func (s *Service) SeedUser(ctx context.Context, in NewUser, pw string) error {
	if !password.Valid(pw) {
		return invalid("password: ต้องยาว 10–128 ตัวอักษร")
	}
	_, err := s.createUser(ctx, nil, in, pw, false)
	return err
}

func (s *Service) createUser(ctx context.Context, by *Actor, in NewUser, pw string, mustChange bool) (v UserView, err error) {
	u := repo.User{ID: uuid.Must(uuid.NewV7()), EmployeeCode: normalizeCode(in.EmployeeCode), Name: strings.TrimSpace(in.Name), Email: in.Email, Status: "active", MustChangePassword: mustChange}
	problems := check(&u, in.Roles)
	if !codePattern.MatchString(u.EmployeeCode) {
		problems = append(problems, "employee_code: ใช้ A–Z, 0–9 และ - ยาว 3–20 ตัว")
	}
	if len(problems) > 0 {
		return v, invalid(problems...)
	}
	u.PasswordHash = password.Hash(pw)
	err = s.store.Tx(ctx, func(tx *repo.Store) error {
		if err := tx.CreateUser(ctx, &u); err != nil {
			return err
		}
		if err := tx.SetRoles(ctx, u.ID, in.Roles); err != nil {
			return err
		}
		if err := tx.SetScopes(ctx, u.ID, in.Scopes); err != nil {
			return err
		}
		if v, err = view(ctx, tx, u); err != nil {
			return err
		}
		return audit(ctx, tx, by, ipOf(by), "user", u.ID.String(), "create", nil, v)
	})
	return v, explain(err)
}

// UserPatch changes only the fields that are set.
type UserPatch struct {
	Name   *string       `json:"name"`
	Email  *string       `json:"email"` // an empty string clears it
	Status *string       `json:"status"`
	Roles  *[]string     `json:"roles"`
	Scopes *authz.Scopes `json:"scopes"`
}

func (s *Service) UpdateUser(ctx context.Context, by Actor, id uuid.UUID, in UserPatch) (after UserView, err error) {
	err = s.store.Tx(ctx, func(tx *repo.Store) error {
		// Two administrators must not remove each other at the same moment and leave none.
		if err := tx.Lock(ctx, "user-admins"); err != nil {
			return err
		}
		u, err := tx.LockUser(ctx, id)
		if err != nil {
			return err
		}
		before, err := view(ctx, tx, u)
		if err != nil {
			return err
		}
		roles := before.Roles
		if in.Roles != nil {
			roles = *in.Roles
		}
		if in.Name != nil {
			u.Name = strings.TrimSpace(*in.Name)
		}
		if in.Email != nil {
			u.Email = in.Email
		}
		if in.Status != nil {
			u.Status = *in.Status
		}
		if problems := check(&u, roles); len(problems) > 0 {
			return invalid(problems...)
		}
		if err := tx.SaveUser(ctx, &u); err != nil {
			return err
		}
		if in.Roles != nil {
			if err := tx.SetRoles(ctx, id, roles); err != nil {
				return err
			}
		}
		if in.Scopes != nil {
			if err := tx.SetScopes(ctx, id, *in.Scopes); err != nil {
				return err
			}
		}
		if n, err := tx.CountActiveWith(ctx, authz.UserAdmin); err != nil {
			return err
		} else if n == 0 {
			return ErrLastAdmin
		}
		if u.Status != "active" {
			if err := tx.RevokeSessions(ctx, id, uuid.Nil); err != nil {
				return err
			}
		}
		if after, err = view(ctx, tx, u); err != nil {
			return err
		}
		return audit(ctx, tx, &by, by.IP, "user", id.String(), "update", before, after)
	})
	return after, explain(err)
}

// ResetPassword signs the user out everywhere and returns a temporary password, shown once.
func (s *Service) ResetPassword(ctx context.Context, by Actor, id uuid.UUID) (string, error) {
	temp := password.Temporary()
	hash := password.Hash(temp)
	err := s.store.Tx(ctx, func(tx *repo.Store) error {
		u, err := tx.LockUser(ctx, id)
		if err != nil {
			return err
		}
		u.PasswordHash, u.MustChangePassword = hash, true
		if err := tx.SaveUser(ctx, &u); err != nil {
			return err
		}
		if err := tx.RevokeSessions(ctx, id, uuid.Nil); err != nil {
			return err
		}
		return audit(ctx, tx, &by, by.IP, "user", id.String(), "reset_password", nil, nil)
	})
	return temp, explain(err)
}

// check validates the parts shared by create and update, and turns an empty email into none.
func check(u *repo.User, roles []string) (problems []string) {
	if n := utf8.RuneCountInString(u.Name); n < 1 || n > 100 {
		problems = append(problems, "name: ต้องยาว 1–100 ตัวอักษร")
	}
	if u.Email != nil {
		if e := strings.TrimSpace(*u.Email); e == "" {
			u.Email = nil
		} else if a, err := mail.ParseAddress(e); err != nil || a.Address != e || len(e) > 254 {
			problems = append(problems, "email: รูปแบบไม่ถูกต้อง")
		} else {
			u.Email = &e
		}
	}
	if u.Status != "active" && u.Status != "inactive" {
		problems = append(problems, "status: ต้องเป็น active หรือ inactive")
	}
	if len(roles) == 0 {
		problems = append(problems, "roles: ต้องมีอย่างน้อย 1 บทบาท")
	}
	return
}

// explain turns database refusals into errors the caller can act on.
func explain(err error) error {
	if errors.Is(err, repo.ErrNotFound) {
		return ErrNotFound
	}
	switch repo.Constraint(err) {
	case "users_employee_code_key":
		return ErrCodeTaken
	case "user_roles_role_fk":
		return invalid("roles: ไม่รู้จักบทบาทนี้")
	case "user_scopes_plant_fk", "user_scopes_area_fk", "user_scopes_line_fk", "user_scopes_check":
		return invalid("scopes: โรงงาน พื้นที่ หรือไลน์ไม่ตรงกัน")
	}
	return err
}

func ipOf(a *Actor) string {
	if a == nil {
		return ""
	}
	return a.IP
}
