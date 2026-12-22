// Package httpapi turns HTTP requests into service calls. It holds no business rules.
package httpapi

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/google/uuid"

	"github.com/thronejuice/cmms-portfolio/api/internal/authz"
	"github.com/thronejuice/cmms-portfolio/api/internal/config"
	"github.com/thronejuice/cmms-portfolio/api/internal/repo"
	"github.com/thronejuice/cmms-portfolio/api/internal/service"
)

const (
	requestTimeout = 15 * time.Second
	maxJSONBytes   = 1 << 20
)

type server struct {
	svc    *service.Service
	secure bool
	ttl    time.Duration
}

func New(svc *service.Service, cfg config.Config) *fiber.App {
	s := &server{svc, cfg.CookieSecure, cfg.SessionTTL}
	app := fiber.New(fiber.Config{
		AppName: "cmms-api", DisableStartupMessage: true, ErrorHandler: writeError, BodyLimit: service.MaxPhotoBytes + maxJSONBytes,
		ReadTimeout: 2 * time.Minute, WriteTimeout: 2 * time.Minute, // a photo over weak factory Wi-Fi
		IdleTimeout:             60 * time.Second,
		Immutable:               true, // request strings outlive the handler in audit entries
		EnableTrustedProxyCheck: true, TrustedProxies: cfg.TrustedProxies, ProxyHeader: "X-Real-IP",
	})
	app.Use(observe, recover.New())
	app.Get("/healthz", func(c *fiber.Ctx) error { return c.JSON(fiber.Map{"status": "ok"}) })
	app.Get("/readyz", s.ready)

	v1 := app.Group("/api/v1")
	v1.Post("/auth/login", s.login)

	// Reachable while a temporary password is still in use.
	v1.Get("/me", s.signedIn, s.me)
	v1.Post("/auth/logout", s.signedIn, s.logout)
	v1.Post("/auth/change-password", s.signedIn, s.changePassword)

	for path, kind := range map[string]*repo.PlaceKind{"/plants": repo.Plants, "/areas": repo.Areas, "/lines": repo.Lines} {
		v1.Get(path, s.signedIn, can(authz.OrgRead), s.listPlaces(kind))
		v1.Post(path, s.signedIn, can(authz.MasterWrite), s.createPlace(kind))
		v1.Patch(path+"/:id", s.signedIn, can(authz.MasterWrite), s.updatePlace(kind))
	}
	v1.Get("/assets", s.signedIn, can(authz.OrgRead), s.listAssets)
	v1.Get("/assets/by-qr/:value", s.signedIn, can(authz.OrgRead), s.getAssetByQR)
	v1.Get("/assets/:id", s.signedIn, can(authz.OrgRead), s.getAsset)
	v1.Post("/assets", s.signedIn, can(authz.MasterWrite), s.createAsset)
	v1.Patch("/assets/:id", s.signedIn, can(authz.MasterWrite), s.updateAsset)
	v1.Get("/taxonomy", s.signedIn, can(authz.OrgRead), s.listTerms)
	v1.Post("/taxonomy", s.signedIn, can(authz.MasterWrite), s.createTerm)
	v1.Patch("/taxonomy/:id", s.signedIn, can(authz.MasterWrite), s.updateTerm)
	v1.Get("/sla/versions", s.signedIn, can(authz.SLARead), s.listSLA)
	v1.Get("/sla/effective", s.signedIn, can(authz.SLARead), s.effectiveSLA)
	v1.Post("/sla/versions", s.signedIn, can(authz.SLAWrite), s.createSLA)
	v1.Delete("/sla/versions/:id", s.signedIn, can(authz.SLAWrite), s.cancelSLA)

	v1.Get("/audit-logs", s.signedIn, can(authz.AuditRead), s.auditLogs)
	v1.Get("/users", s.signedIn, can(authz.UserAdmin), s.listUsers)
	v1.Post("/users", s.signedIn, can(authz.UserAdmin), s.createUser)
	v1.Patch("/users/:id", s.signedIn, can(authz.UserAdmin), s.updateUser)
	v1.Post("/users/:id/reset-password", s.signedIn, can(authz.UserAdmin), s.resetPassword)

	v1.Post("/breakdowns", s.signedIn, can(authz.BreakdownCreate), s.reportBreakdown)
	// The service decides who may change a job: it depends on the workflow, the crew, and whom the caller stands in for.
	v1.Get("/work-orders", s.signedIn, can(authz.WorkOrderRead), s.listWorkOrders)
	v1.Get("/work-orders/:id", s.signedIn, can(authz.WorkOrderRead), s.getWorkOrder)
	v1.Post("/work-orders/:id/triage", s.signedIn, can(authz.WorkOrderRead), changeJob(svc.Triage))
	v1.Post("/work-orders/:id/transitions", s.signedIn, can(authz.WorkOrderRead), changeJob(svc.ChangeStatus))
	v1.Post("/work-orders/:id/request-cancel", s.signedIn, can(authz.WorkOrderRead), withReason(svc.RequestCancel))
	v1.Post("/work-orders/:id/decline-cancel", s.signedIn, can(authz.WorkOrderRead), withReason(svc.DeclineCancel))
	v1.Get("/work-orders/:id/technicians", s.signedIn, can(authz.WorkOrderRead), s.listTechnicians)
	v1.Post("/work-orders/:id/assignments", s.signedIn, can(authz.WorkOrderRead), changeJob(svc.Assign))
	v1.Post("/work-orders/:id/dispatch", s.signedIn, can(authz.WorkOrderRead), changeJob(svc.Dispatch))
	v1.Post("/work-orders/:id/request-help", s.signedIn, can(authz.WorkOrderRead), changeJob(svc.RequestHelp))
	v1.Post("/work-orders/:id/close-help", s.signedIn, can(authz.WorkOrderRead), actOnJob(svc.CloseHelp))
	v1.Put("/work-orders/:id/classification", s.signedIn, can(authz.WorkOrderRead), changeJob(svc.Classify))
	v1.Post("/work-orders/:id/work-logs", s.signedIn, can(authz.WorkOrderRead), changeJob(svc.AddWorkLog))
	v1.Put("/work-orders/:id/parts", s.signedIn, can(authz.WorkOrderRead), changeJob(svc.SetPart))
	v1.Post("/work-orders/:id/comments", s.signedIn, can(authz.WorkOrderRead), changeJob(s.addComment))
	v1.Post("/work-orders/:id/machine-stopped", s.signedIn, can(authz.WorkOrderRead), actOnJob(svc.MachineStopped))
	v1.Post("/work-orders/:id/correct-stop", s.signedIn, can(authz.WorkOrderRead), changeJob(svc.CorrectStop))
	v1.Post("/work-orders/:id/correct-asset", s.signedIn, can(authz.WorkOrderRead), changeJob(svc.CorrectAsset))
	v1.Put("/work-orders/:id/parts-eta", s.signedIn, can(authz.WorkOrderRead), changeJob(s.setPartsEta))
	v1.Post("/work-orders/:id/production-ready", s.signedIn, can(authz.WorkOrderRead), actOnJob(svc.ProductionReady))
	v1.Post("/work-orders/:id/request-pause", s.signedIn, can(authz.WorkOrderRead), withReason(svc.RequestPause))
	v1.Post("/work-orders/:id/approve-pause", s.signedIn, can(authz.WorkOrderRead), actOnJob(svc.ApprovePause))
	v1.Post("/work-orders/:id/decline-pause", s.signedIn, can(authz.WorkOrderRead), withReason(svc.DeclinePause))
	v1.Post("/work-orders/:id/approve-unknown-cause", s.signedIn, can(authz.WorkOrderRead), withReason(svc.ApproveUnknownCause))
	v1.Post("/work-orders/:id/attachments", s.signedIn, can(authz.WorkOrderRead), s.addPhoto)
	v1.Get("/attachments/:id", s.signedIn, can(authz.WorkOrderRead), s.getPhoto)
	v1.Get("/notifications", s.signedIn, can(authz.WorkOrderRead), s.listNotifications)
	v1.Post("/notifications/read", s.signedIn, can(authz.WorkOrderRead), s.markRead)
	v1.Get("/technicians", s.signedIn, can(authz.WorkOrderRead), s.listWorkforce)
	v1.Get("/actings", s.signedIn, can(authz.WorkOrderRead), s.listActings)
	v1.Get("/actings/deputies", s.signedIn, can(authz.ActingManage), s.listDeputies)
	v1.Post("/actings", s.signedIn, can(authz.ActingManage), s.createActing)
	v1.Post("/actings/:id/cancel", s.signedIn, can(authz.ActingManage), s.cancelActing)
	v1.Get("/dashboard", s.signedIn, can(authz.WorkOrderRead), s.dashboard)
	v1.Get("/reports/kpis", s.signedIn, can(authz.ReportRead), s.kpis)
	v1.Get("/reports/export", s.signedIn, can(authz.ReportRead), s.exportReport)
	v1.Put("/me/duty", s.signedIn, can(authz.DutySelf), s.setDuty)

	app.Use(func(*fiber.Ctx) error { return service.ErrNotFound })
	return app
}

// observe gives each request an ID, a deadline and one log line. Queries and bodies are not logged.
func observe(c *fiber.Ctx) error {
	id, start := uuid.NewString(), time.Now()
	c.Locals("request_id", id)
	c.Set("X-Request-ID", id)
	c.Set("X-Content-Type-Options", "nosniff")
	c.Set("Cache-Control", "no-store")
	ctx, cancel := context.WithTimeout(c.UserContext(), requestTimeout)
	defer cancel()
	c.SetUserContext(ctx)
	if err := c.Next(); err != nil {
		if err := writeError(c, err); err != nil {
			return err
		}
	}
	attrs := []any{"request_id", id, "method", c.Method(), "path", c.Path(), "status", c.Response().StatusCode(), "ms", time.Since(start).Milliseconds()}
	if a, ok := c.Locals("actor").(service.Actor); ok {
		attrs = append(attrs, "user_id", a.User.ID)
	}
	slog.Info("request", attrs...)
	return nil
}

func writeError(c *fiber.Ctx, err error) error {
	id, _ := c.Locals("request_id").(string)
	var e *service.Error
	var fe *fiber.Error
	switch {
	case errors.As(err, &e):
	case errors.Is(err, fiber.ErrRequestEntityTooLarge): // only a photo can reach the server's limit
		e = service.ErrPhotoSize
	case errors.As(err, &fe) && fe.Code < 500:
		e = &service.Error{Status: fe.Code, Code: "bad_request", Message: "คำขอไม่ถูกต้อง"}
	default:
		slog.Error("request failed", "request_id", id, "error", err)
		e = &service.Error{Status: 500, Code: "internal", Message: "ระบบขัดข้อง กรุณาลองใหม่"}
	}
	if e.Status == fiber.StatusTooManyRequests {
		c.Set(fiber.HeaderRetryAfter, "900")
	}
	details := e.Details
	if details == nil {
		details = []string{}
	}
	return c.Status(e.Status).JSON(fiber.Map{"code": e.Code, "message": e.Message, "details": details, "request_id": id})
}

// cookieName uses the __Host- prefix over HTTPS, so another subdomain cannot plant a session.
func (s *server) cookieName() string {
	if s.secure {
		return "__Host-cmms_session"
	}
	return "cmms_session"
}

func (s *server) setCookie(c *fiber.Ctx, token string, ttl time.Duration) {
	c.Cookie(&fiber.Cookie{Name: s.cookieName(), Value: token, Path: "/", MaxAge: int(ttl.Seconds()), Expires: time.Now().Add(ttl),
		HTTPOnly: true, Secure: s.secure, SameSite: fiber.CookieSameSiteLaxMode})
}

// signedIn loads the person behind the session cookie and checks the CSRF token on every change.
func (s *server) signedIn(c *fiber.Ctx) error {
	token := c.Cookies(s.cookieName())
	if token == "" {
		return service.ErrUnauthenticated
	}
	a, err := s.svc.Authenticate(c.UserContext(), token, c.IP())
	if err != nil {
		return err
	}
	c.Locals("actor", a)
	if m := c.Method(); m != fiber.MethodGet && m != fiber.MethodHead &&
		subtle.ConstantTimeCompare([]byte(c.Get("X-CSRF-Token")), []byte(a.CSRFToken)) != 1 {
		return service.ErrCSRF
	}
	return c.Next()
}

func can(p authz.Permission) fiber.Handler {
	return func(c *fiber.Ctx) error {
		if actor(c).User.MustChangePassword {
			return service.ErrMustChangePassword
		}
		if !actor(c).Can(p) {
			return service.ErrForbidden
		}
		return c.Next()
	}
}

func actor(c *fiber.Ctx) service.Actor { return c.Locals("actor").(service.Actor) }

func badRequest(detail string) *service.Error {
	return &service.Error{Status: 400, Code: "bad_request", Message: "คำขอไม่ถูกต้อง", Details: []string{detail}}
}

// body reads JSON and refuses unknown fields, so a misspelt one is not silently ignored.
// Insisting on the JSON content type also keeps plain HTML forms on other sites from signing anyone in.
func body(c *fiber.Ctx, into any) error {
	if ct, _, _ := strings.Cut(c.Get(fiber.HeaderContentType), ";"); !strings.EqualFold(strings.TrimSpace(ct), fiber.MIMEApplicationJSON) {
		return &service.Error{Status: 415, Code: "unsupported_media_type", Message: "ต้องส่งเป็น application/json"}
	}
	if len(c.Body()) > maxJSONBytes {
		return badRequest("ข้อมูลใหญ่เกินไป")
	}
	d := json.NewDecoder(bytes.NewReader(c.Body()))
	d.DisallowUnknownFields()
	if err := d.Decode(into); err != nil {
		return badRequest("body: อ่าน JSON ไม่ได้ หรือมีฟิลด์ที่ไม่รู้จัก")
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return badRequest("body: มีข้อมูลเกินหลัง JSON")
	}
	return nil
}

func page(c *fiber.Ctx) (page, size int, err error) {
	page, size = c.QueryInt("page", 1), c.QueryInt("page_size", 20)
	if page < 1 || page > 100_000 || size < 1 || size > 100 {
		return 0, 0, badRequest("page ต้องเริ่มที่ 1 และ page_size ไม่เกิน 100")
	}
	return
}

func paged[T any](c *fiber.Ctx, items []T, total int64, page, size int) error {
	if items == nil {
		items = []T{}
	}
	return c.JSON(fiber.Map{"items": items, "total": total, "page": page, "page_size": size})
}
