package httpapi

import (
	"encoding/json"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/thronejuice/cmms-portfolio/api/internal/authz"
	"github.com/thronejuice/cmms-portfolio/api/internal/repo"
	"github.com/thronejuice/cmms-portfolio/api/internal/service"
)

func (s *server) ready(c *fiber.Ctx) error {
	if err := s.svc.Ready(c.UserContext()); err != nil {
		return &service.Error{Status: 503, Code: "not_ready", Message: "ฐานข้อมูลยังไม่พร้อม"}
	}
	return c.JSON(fiber.Map{"status": "ready"})
}

func (s *server) login(c *fiber.Ctx) error {
	var in struct {
		EmployeeCode string `json:"employee_code"`
		Password     string `json:"password"`
	}
	if err := body(c, &in); err != nil {
		return err
	}
	token, a, err := s.svc.Login(c.UserContext(), in.EmployeeCode, in.Password, c.IP(), c.Get(fiber.HeaderUserAgent))
	if err != nil {
		return err
	}
	c.Locals("actor", a)
	s.setCookie(c, token, s.ttl)
	return writeMe(c, a)
}

func (s *server) me(c *fiber.Ctx) error { return writeMe(c, actor(c)) }

func writeMe(c *fiber.Ctx, a service.Actor) error {
	perms, scopes := a.Permissions, a.Scopes
	if perms == nil {
		perms = []authz.Permission{}
	}
	if scopes == nil {
		scopes = authz.Scopes{}
	}
	return c.JSON(fiber.Map{"id": a.User.ID, "employee_code": a.User.EmployeeCode, "name": a.User.Name, "must_change_password": a.User.MustChangePassword,
		"roles": a.Roles, "permissions": perms, "scopes": scopes, "on_duty": a.OnDuty, "actings": filled(a.Actings), "csrf_token": a.CSRFToken})
}

func (s *server) logout(c *fiber.Ctx) error {
	if err := s.svc.Logout(c.UserContext(), actor(c)); err != nil {
		return err
	}
	s.setCookie(c, "", -time.Hour)
	return c.SendStatus(fiber.StatusNoContent)
}

func (s *server) changePassword(c *fiber.Ctx) error {
	var in struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if err := body(c, &in); err != nil {
		return err
	}
	if err := s.svc.ChangePassword(c.UserContext(), actor(c), in.Current, in.New); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (s *server) listUsers(c *fiber.Ctx) error {
	n, size, err := page(c)
	if err != nil {
		return err
	}
	users, total, err := s.svc.Users(c.UserContext(), c.Query("q"), size, (n-1)*size)
	if err != nil {
		return err
	}
	for i := range users {
		users[i] = tidy(users[i])
	}
	return paged(c, users, total, n, size)
}

func (s *server) createUser(c *fiber.Ctx) error {
	var in service.NewUser
	if err := body(c, &in); err != nil {
		return err
	}
	by := actor(c)
	u, temp, err := s.svc.CreateUser(c.UserContext(), &by, in)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"user": tidy(u), "temporary_password": temp})
}

func (s *server) updateUser(c *fiber.Ctx) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	var in service.UserPatch
	if err := body(c, &in); err != nil {
		return err
	}
	u, err := s.svc.UpdateUser(c.UserContext(), actor(c), id, in)
	if err != nil {
		return err
	}
	return c.JSON(tidy(u))
}

func (s *server) resetPassword(c *fiber.Ctx) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	temp, err := s.svc.ResetPassword(c.UserContext(), actor(c), id)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"temporary_password": temp})
}

// tidy sends empty lists rather than null.
func tidy(u service.UserView) service.UserView {
	if u.Scopes == nil {
		u.Scopes = authz.Scopes{}
	}
	return u
}

func (s *server) auditLogs(c *fiber.Ctx) error {
	n, size, err := page(c)
	if err != nil {
		return err
	}
	f := repo.AuditFilter{EntityType: c.Query("entity_type"), EntityID: c.Query("entity_id")}
	if f.From, err = queryTime(c, "from"); err != nil {
		return err
	}
	if f.To, err = queryTime(c, "to"); err != nil {
		return err
	}
	logs, total, err := s.svc.AuditLogs(c.UserContext(), actor(c), f, size, (n-1)*size)
	if err != nil {
		return err
	}
	type entry struct {
		ID             int64           `json:"id"`
		At             time.Time       `json:"at"`
		ActorID        *uuid.UUID      `json:"actor_id"`
		ActorName      string          `json:"actor_name"`
		OnBehalfOfID   *uuid.UUID      `json:"on_behalf_of_id"`
		OnBehalfOfName *string         `json:"on_behalf_of_name"`
		EntityType     string          `json:"entity_type"`
		EntityID       string          `json:"entity_id"`
		EntityName     *string         `json:"entity_name"`
		Action         string          `json:"action"`
		Before         json.RawMessage `json:"before"`
		After          json.RawMessage `json:"after"`
	}
	out := make([]entry, len(logs))
	for i, l := range logs {
		out[i] = entry{l.ID, l.At.UTC(), l.ActorID, l.ActorName, l.OnBehalfOfID, l.OnBehalfOfName, l.EntityType, l.EntityID, l.EntityName, l.Action, l.BeforeJSON, l.AfterJSON}
	}
	return paged(c, out, total, n, size)
}

func queryTime(c *fiber.Ctx, key string) (*time.Time, error) {
	v := c.Query(key)
	if v == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return nil, badRequest(key + ": ต้องเป็นเวลาแบบ RFC3339")
	}
	return &t, nil
}
