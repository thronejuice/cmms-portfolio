package httpapi

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/thronejuice/cmms-portfolio/api/internal/repo"
	"github.com/thronejuice/cmms-portfolio/api/internal/service"
)

func pathID(c *fiber.Ctx) (uuid.UUID, error) {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return id, service.ErrNotFound
	}
	return id, nil
}

func queryID(c *fiber.Ctx, key string) (*uuid.UUID, error) {
	v := c.Query(key)
	if v == "" {
		return nil, nil
	}
	id, err := uuid.Parse(v)
	if err != nil {
		return nil, badRequest(key + ": ต้องเป็น UUID")
	}
	return &id, nil
}

func listed[T any](c *fiber.Ctx, items []T, err error) error {
	if err != nil {
		return err
	}
	if items == nil {
		items = []T{}
	}
	return c.JSON(fiber.Map{"items": items})
}

func reply(c *fiber.Ctx, status int, v any, err error) error {
	if err != nil {
		return err
	}
	return c.Status(status).JSON(v)
}

func (s *server) listPlaces(k *repo.PlaceKind) fiber.Handler {
	return func(c *fiber.Ctx) error {
		places, err := s.svc.Places(c.UserContext(), actor(c), k, c.QueryBool("include_inactive"))
		return listed(c, places, err)
	}
}

func (s *server) createPlace(k *repo.PlaceKind) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var in service.NewPlace
		if err := body(c, &in); err != nil {
			return err
		}
		p, err := s.svc.CreatePlace(c.UserContext(), actor(c), k, in)
		return reply(c, fiber.StatusCreated, p, err)
	}
}

func (s *server) updatePlace(k *repo.PlaceKind) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id, err := pathID(c)
		if err != nil {
			return err
		}
		var in service.PlacePatch
		if err := body(c, &in); err != nil {
			return err
		}
		p, err := s.svc.UpdatePlace(c.UserContext(), actor(c), k, id, in)
		return reply(c, fiber.StatusOK, p, err)
	}
}

func (s *server) listAssets(c *fiber.Ctx) error {
	n, size, err := page(c)
	if err != nil {
		return err
	}
	f := repo.AssetFilter{Q: c.Query("q"), Criticality: c.Query("criticality"), Inactive: c.QueryBool("include_inactive")}
	if f.LineID, err = queryID(c, "line_id"); err != nil {
		return err
	}
	assets, total, err := s.svc.Assets(c.UserContext(), actor(c), f, size, (n-1)*size)
	if err != nil {
		return err
	}
	return paged(c, assets, total, n, size)
}

func (s *server) getAsset(c *fiber.Ctx) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	x, err := s.svc.Asset(c.UserContext(), actor(c), id)
	return reply(c, fiber.StatusOK, x, err)
}

func (s *server) getAssetByQR(c *fiber.Ctx) error {
	x, err := s.svc.AssetByQR(c.UserContext(), actor(c), c.Params("value"))
	return reply(c, fiber.StatusOK, x, err)
}

func (s *server) createAsset(c *fiber.Ctx) error {
	var in service.AssetInput
	if err := body(c, &in); err != nil {
		return err
	}
	x, err := s.svc.CreateAsset(c.UserContext(), actor(c), in)
	return reply(c, fiber.StatusCreated, x, err)
}

func (s *server) updateAsset(c *fiber.Ctx) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	var in service.AssetInput
	if err := body(c, &in); err != nil {
		return err
	}
	x, err := s.svc.UpdateAsset(c.UserContext(), actor(c), id, in)
	return reply(c, fiber.StatusOK, x, err)
}

func (s *server) listTerms(c *fiber.Ctx) error {
	terms, err := s.svc.Terms(c.UserContext(), c.QueryBool("include_inactive"))
	return listed(c, terms, err)
}

func (s *server) createTerm(c *fiber.Ctx) error {
	var in service.NewTerm
	if err := body(c, &in); err != nil {
		return err
	}
	t, err := s.svc.CreateTerm(c.UserContext(), actor(c), in)
	return reply(c, fiber.StatusCreated, t, err)
}

func (s *server) updateTerm(c *fiber.Ctx) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	var in service.TermPatch
	if err := body(c, &in); err != nil {
		return err
	}
	t, err := s.svc.UpdateTerm(c.UserContext(), actor(c), id, in)
	return reply(c, fiber.StatusOK, t, err)
}

func (s *server) listSLA(c *fiber.Ctx) error {
	versions, err := s.svc.SLAVersions(c.UserContext(), actor(c))
	for i := range versions {
		versions[i] = utc(versions[i])
	}
	return listed(c, versions, err)
}

func (s *server) effectiveSLA(c *fiber.Ctx) error {
	plant, err := queryID(c, "plant_id")
	if err != nil {
		return err
	}
	if plant == nil {
		return badRequest("plant_id: ต้องระบุ")
	}
	v, err := s.svc.EffectiveSLA(c.UserContext(), actor(c), *plant)
	return reply(c, fiber.StatusOK, utc(v), err)
}

func (s *server) createSLA(c *fiber.Ctx) error {
	var in service.NewSLA
	if err := body(c, &in); err != nil {
		return err
	}
	v, err := s.svc.CreateSLA(c.UserContext(), actor(c), in)
	return reply(c, fiber.StatusCreated, utc(v), err)
}

func (s *server) cancelSLA(c *fiber.Ctx) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	if err := s.svc.CancelSLA(c.UserContext(), actor(c), id); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func utc(v repo.SLAVersion) repo.SLAVersion {
	v.EffectiveFrom = v.EffectiveFrom.UTC()
	if v.EffectiveUntil != nil {
		until := v.EffectiveUntil.In(time.UTC)
		v.EffectiveUntil = &until
	}
	return v
}
