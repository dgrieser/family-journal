// Package timetable implements school timetables per child with an optional A/B
// week rhythm, the today view for the dashboard and imports from web-untis-cli (JSON
// or ICS) and from photos or PDFs via the vision model. Imports return a preview that
// the client edits and saves with the normal create endpoint.
// See docs/plans/coparently-features-and-contact-campaigns.md (8.3).
//
// Permissions: every member that may read the calendar reads timetables (there is no
// separate timetable.read capability); timetable.write changes them.
package timetable

import (
	"io"
	"time"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/middleware"
	"familyjournal/backend/internal/platform"
	"familyjournal/backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

type handler struct {
	d *platform.Deps
	s *Service
}

// Register adds the routes of this feature.
func Register(d *platform.Deps) {
	h := &handler{d: d, s: &Service{DB: d.DB}}
	// Fixed paths first so that ":id" does not catch them.
	d.API.Get("/timetables/today", h.today)
	d.API.Post("/timetables/import/webuntis", h.importWebUntis)
	d.API.Post("/timetables/import/image", h.importImage)
	d.API.Get("/timetables", h.list)
	d.API.Post("/timetables", h.create)
	d.API.Get("/timetables/:id", h.get)
	d.API.Put("/timetables/:id", h.update)
	d.API.Delete("/timetables/:id", h.delete)
}

func (h *handler) list(c *fiber.Ctx) error {
	out, err := h.s.List(middleware.Scope(c), int64(c.QueryInt("person_id")))
	if err != nil {
		return httpx.Error(err, "failed to list timetables")
	}
	return c.JSON(out)
}

func (h *handler) get(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	out, err := h.s.Get(middleware.Scope(c), id)
	if err != nil {
		return httpx.Error(err, "failed to load timetable")
	}
	return c.JSON(out)
}

func (h *handler) create(c *fiber.Ctx) error {
	var in Input
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	out, err := h.s.Create(middleware.Scope(c), in)
	if err != nil {
		return httpx.Error(err, "failed to create timetable")
	}
	return c.Status(fiber.StatusCreated).JSON(out)
}

func (h *handler) update(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var in Input
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	out, err := h.s.Update(middleware.Scope(c), id, in)
	if err != nil {
		return httpx.Error(err, "failed to update timetable")
	}
	return c.JSON(out)
}

func (h *handler) delete(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.s.Delete(middleware.Scope(c), id); err != nil {
		return httpx.Error(err, "failed to delete timetable")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *handler) today(c *fiber.Ctx) error {
	scope := middleware.Scope(c)
	day, err := httpx.QueryDate(c, "date", scope.Location())
	if err != nil {
		return err
	}
	date := time.Now().In(scope.Location())
	if day != nil {
		date = *day
	}
	out, err := h.s.Today(scope, time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC))
	if err != nil {
		return httpx.Error(err, "failed to load today's lessons")
	}
	return c.JSON(out)
}

// upload reads the multipart field "file" up to the configured upload limit.
func (h *handler) upload(c *fiber.Ctx) (string, []byte, error) {
	fh, err := c.FormFile("file")
	if err != nil {
		return "", nil, httpx.Invalid("file is required")
	}
	limit := h.d.Config.MaxUploadMB * 1024 * 1024
	if fh.Size > limit {
		return "", nil, httpx.Invalid("file too large")
	}
	r, err := fh.Open()
	if err != nil {
		return "", nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, limit))
	return fh.Filename, data, err
}

func (h *handler) importWebUntis(c *fiber.Ctx) error {
	scope := middleware.Scope(c)
	if err := scope.Require(services.CapTimetableWrite); err != nil {
		return httpx.Error(err, "")
	}
	_, data, err := h.upload(c)
	if err != nil {
		return httpx.Error(err, "failed to read file")
	}
	out, err := ParseWebUntis(data, scope.Location())
	if err != nil {
		return httpx.Error(err, "failed to import timetable")
	}
	return c.JSON(out)
}

func (h *handler) importImage(c *fiber.Ctx) error {
	scope := middleware.Scope(c)
	if err := scope.Require(services.CapTimetableWrite); err != nil {
		return httpx.Error(err, "")
	}
	name, data, err := h.upload(c)
	if err != nil {
		return httpx.Error(err, "failed to read file")
	}
	out, err := ImportImage(c.UserContext(), h.d, scope, name, data)
	if err != nil {
		return httpx.Error(err, "failed to read timetable")
	}
	return c.JSON(out)
}
