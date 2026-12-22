package httpapi

import (
	"context"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/thronejuice/cmms-portfolio/api/internal/service"
)

// actOnJob is changeJob for the endpoints that need no body.
func actOnJob(do func(context.Context, service.Actor, uuid.UUID) (service.WorkOrderDetail, error)) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id, err := pathID(c)
		if err != nil {
			return err
		}
		d, err := do(c.UserContext(), actor(c), id)
		return reply(c, fiber.StatusOK, tidyJob(d), err)
	}
}

type commentBody struct {
	Text string `json:"text"`
}

func (s *server) addComment(ctx context.Context, by service.Actor, id uuid.UUID, in commentBody) (service.WorkOrderDetail, error) {
	return s.svc.AddComment(ctx, by, id, in.Text)
}

type etaBody struct {
	PartsEta time.Time `json:"parts_eta"`
}

func (s *server) setPartsEta(ctx context.Context, by service.Actor, id uuid.UUID, in etaBody) (service.WorkOrderDetail, error) {
	return s.svc.SetPartsEta(ctx, by, id, in.PartsEta)
}

func (s *server) listTechnicians(c *fiber.Ctx) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	list, err := s.svc.Technicians(c.UserContext(), actor(c), id)
	return reply(c, fiber.StatusOK, fiber.Map{"items": filled(list)}, err)
}

func (s *server) listWorkforce(c *fiber.Ctx) error {
	list, err := s.svc.Workforce(c.UserContext(), actor(c))
	return reply(c, fiber.StatusOK, fiber.Map{"items": filled(list)}, err)
}

func (s *server) listActings(c *fiber.Ctx) error {
	n, size, err := page(c)
	if err != nil {
		return err
	}
	list, total, err := s.svc.Actings(c.UserContext(), actor(c), size, (n-1)*size)
	if err != nil {
		return err
	}
	return paged(c, filled(list), total, n, size)
}

func (s *server) listDeputies(c *fiber.Ctx) error {
	principal, err := queryID(c, "principal_id")
	if err != nil {
		return err
	}
	list, err := s.svc.Deputies(c.UserContext(), actor(c), principal)
	return reply(c, fiber.StatusOK, fiber.Map{"items": filled(list)}, err)
}

func (s *server) createActing(c *fiber.Ctx) error {
	var in service.NewActing
	if err := body(c, &in); err != nil {
		return err
	}
	a, err := s.svc.CreateActing(c.UserContext(), actor(c), in)
	return reply(c, fiber.StatusCreated, a, err)
}

func (s *server) cancelActing(c *fiber.Ctx) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	if err := s.svc.CancelActing(c.UserContext(), actor(c), id); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// filled turns a missing list into an empty one, so that clients never see null.
func filled[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

func tidyJob(d service.WorkOrderDetail) service.WorkOrderDetail {
	d.SLA, d.Crew, d.Downtimes, d.WorkLogs = filled(d.SLA), filled(d.Crew), filled(d.Downtimes), filled(d.WorkLogs)
	d.Parts, d.Comments, d.Attachments, d.SLAPauses, d.Duplicates = filled(d.Parts), filled(d.Comments), filled(d.Attachments), filled(d.SLAPauses), filled(d.Duplicates)
	return d
}
