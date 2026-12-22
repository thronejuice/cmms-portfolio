package httpapi

import (
	"context"
	"io"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/thronejuice/cmms-portfolio/api/internal/domain"
	"github.com/thronejuice/cmms-portfolio/api/internal/repo"
	"github.com/thronejuice/cmms-portfolio/api/internal/service"
)

func (s *server) reportBreakdown(c *fiber.Ctx) error {
	key, err := uuid.Parse(c.Get("Idempotency-Key"))
	if err != nil {
		return badRequest("Idempotency-Key: ต้องส่ง UUID ที่สร้างใหม่ต่อการแจ้งหนึ่งครั้ง")
	}
	var in service.Report
	if err := body(c, &in); err != nil {
		return err
	}
	d, created, err := s.svc.ReportBreakdown(c.UserContext(), actor(c), key, in)
	status := fiber.StatusOK
	if created {
		status = fiber.StatusCreated
	}
	return reply(c, status, tidyJob(d), err)
}

func (s *server) listWorkOrders(c *fiber.Ctx) error {
	n, size, err := page(c)
	if err != nil {
		return err
	}
	f := repo.WorkOrderFilter{Q: c.Query("q"), Priority: c.Query("priority")}
	if f.AssetID, err = queryID(c, "asset_id"); err != nil {
		return err
	}
	if f.LineID, err = queryID(c, "line_id"); err != nil {
		return err
	}
	if f.CrewID, err = queryID(c, "technician_id"); err != nil {
		return err
	}
	if c.QueryBool("mine") {
		id := actor(c).User.ID
		f.ReporterID = &id
	}
	if c.QueryBool("assigned") {
		id := actor(c).User.ID
		f.CrewID = &id
	}
	for _, st := range strings.Split(c.Query("status"), ",") {
		switch st {
		case "":
		case "open":
			f.Statuses = append(f.Statuses, domain.ActiveStatuses()...)
		default:
			f.Statuses = append(f.Statuses, domain.Status(st))
		}
	}
	list, total, err := s.svc.WorkOrders(c.UserContext(), actor(c), f, size, (n-1)*size)
	if err != nil {
		return err
	}
	for i, j := range list {
		list[i].SLA, list[i].Crew, list[i].WorkerIDs, list[i].Downtimes = filled(j.SLA), filled(j.Crew), filled(j.WorkerIDs), filled(j.Downtimes)
	}
	return paged(c, list, total, n, size)
}

func (s *server) getWorkOrder(c *fiber.Ctx) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	d, err := s.svc.WorkOrder(c.UserContext(), actor(c), id)
	return reply(c, fiber.StatusOK, tidyJob(d), err)
}

// changeJob handles every endpoint that changes one job: read the body, act, return the job.
func changeJob[T any](do func(context.Context, service.Actor, uuid.UUID, T) (service.WorkOrderDetail, error)) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id, err := pathID(c)
		if err != nil {
			return err
		}
		var in T
		if err := body(c, &in); err != nil {
			return err
		}
		d, err := do(c.UserContext(), actor(c), id, in)
		return reply(c, fiber.StatusOK, tidyJob(d), err)
	}
}

type reasonBody struct {
	Reason string `json:"reason"`
}

func withReason(do func(context.Context, service.Actor, uuid.UUID, string) (service.WorkOrderDetail, error)) fiber.Handler {
	return changeJob(func(ctx context.Context, by service.Actor, id uuid.UUID, in reasonBody) (service.WorkOrderDetail, error) {
		return do(ctx, by, id, in.Reason)
	})
}

func (s *server) addPhoto(c *fiber.Ctx) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	h, err := c.FormFile("file")
	if err != nil {
		return badRequest("file: ต้องส่งรูปแบบ multipart/form-data")
	}
	if h.Size > service.MaxPhotoBytes {
		return service.ErrPhotoSize
	}
	f, err := h.Open()
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	a, err := s.svc.AddPhoto(c.UserContext(), actor(c), id, c.FormValue("kind", "before"), h.Filename, data)
	return reply(c, fiber.StatusCreated, a, err)
}

func (s *server) getPhoto(c *fiber.Ctx) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	f, r, err := s.svc.Photo(c.UserContext(), actor(c), id)
	if err != nil {
		return err
	}
	c.Set(fiber.HeaderContentType, f.Mime)
	c.Set(fiber.HeaderContentSecurityPolicy, "default-src 'none'; sandbox")
	return c.SendStream(r, f.Size) // closes r
}

func (s *server) listNotifications(c *fiber.Ctx) error {
	n, size, err := page(c)
	if err != nil {
		return err
	}
	list, total, unread, err := s.svc.Notifications(c.UserContext(), actor(c), size, (n-1)*size)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"items": filled(list), "total": total, "unread": unread, "page": n, "page_size": size})
}

func (s *server) markRead(c *fiber.Ctx) error {
	var in struct {
		ID *uuid.UUID `json:"id"`
	}
	if err := body(c, &in); err != nil {
		return err
	}
	if err := s.svc.MarkRead(c.UserContext(), actor(c), in.ID); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (s *server) setDuty(c *fiber.Ctx) error {
	var in struct {
		OnDuty *bool `json:"on_duty"`
	}
	if err := body(c, &in); err != nil {
		return err
	}
	if in.OnDuty == nil {
		return badRequest("on_duty: ต้องระบุ")
	}
	if err := s.svc.SetDuty(c.UserContext(), actor(c), *in.OnDuty); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}
