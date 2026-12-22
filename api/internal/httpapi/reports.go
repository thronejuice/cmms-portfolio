package httpapi

import (
	"github.com/gofiber/fiber/v2"

	"github.com/thronejuice/cmms-portfolio/api/internal/repo"
)

func reportFilter(c *fiber.Ctx) (f repo.ReportFilter, err error) {
	f = repo.ReportFilter{From: c.Query("from"), To: c.Query("to"), Priority: c.Query("priority")}
	if f.LineID, err = queryID(c, "line_id"); err != nil {
		return
	}
	f.AssetID, err = queryID(c, "asset_id")
	return
}

func (s *server) kpis(c *fiber.Ctx) error {
	f, err := reportFilter(c)
	if err != nil {
		return err
	}
	r, err := s.svc.KPIs(c.UserContext(), actor(c), f)
	return reply(c, fiber.StatusOK, r, err)
}

var reportTypes = map[string]string{
	"csv": "text/csv; charset=utf-8", "pdf": "application/pdf", "xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
}

func (s *server) exportReport(c *fiber.Ctx) error {
	f, err := reportFilter(c)
	if err != nil {
		return err
	}
	format := c.Query("format")
	name, data, err := s.svc.ReportFile(c.UserContext(), actor(c), f, format)
	if err != nil {
		return err
	}
	c.Set(fiber.HeaderContentType, reportTypes[format])
	c.Set(fiber.HeaderContentDisposition, `attachment; filename="`+name+`"`)
	return c.Send(data)
}

func (s *server) dashboard(c *fiber.Ctx) error {
	d, err := s.svc.Dashboard(c.UserContext(), actor(c))
	return reply(c, fiber.StatusOK, d, err)
}
