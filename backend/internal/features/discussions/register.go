// Package discussions implements discussion threads between family members and the tone
// check (POST /ai/tone) used before sending messages, comments and posts.
// See docs/plans/coparently-features-and-contact-campaigns.md, sections 10.1 and 10.2.
package discussions

import (
	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/middleware"
	"familyjournal/backend/internal/platform"

	"github.com/gofiber/fiber/v2"
)

type handler struct {
	svc  *Service
	tone *ToneChecker
}

// Register adds the routes of this feature.
func Register(d *platform.Deps) {
	h := &handler{svc: &Service{DB: d.DB, Notify: d.Notify}, tone: &ToneChecker{D: d}}
	d.API.Post("/ai/tone", h.checkTone)

	d.API.Get("/discussions", h.list)
	d.API.Post("/discussions", h.create)
	d.API.Get("/discussions/summary", h.summary)
	d.API.Get("/discussions/:id", h.get)
	d.API.Post("/discussions/:id/messages", h.addMessage)
	d.API.Post("/discussions/:id/close", h.close)
	d.API.Post("/discussions/:id/reopen", h.reopen)
	d.API.Put("/discussions/:id/participants", h.setParticipants)
	d.API.Get("/discussions/:id/export.pdf", h.exportPDF)
	d.API.Get("/discussions/:id/export.csv", h.exportCSV)
}

func (h *handler) checkTone(c *fiber.Ctx) error {
	var req struct {
		Text   string `json:"text"`
		Locale string `json:"locale"`
	}
	if err := httpx.Body(c, &req); err != nil {
		return err
	}
	res, err := h.tone.Check(c.UserContext(), middleware.Scope(c), req.Text, req.Locale)
	if err != nil {
		return httpx.Error(err, "failed to check tone")
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(res)
}

func (h *handler) list(c *fiber.Ctx) error {
	items, err := h.svc.List(middleware.Scope(c), c.Query("status"))
	if err != nil {
		return httpx.Error(err, "failed to list discussions")
	}
	return c.JSON(items)
}

func (h *handler) summary(c *fiber.Ctx) error {
	out, err := h.svc.Summary(middleware.Scope(c))
	if err != nil {
		return httpx.Error(err, "failed to load discussions")
	}
	return c.JSON(out)
}

func (h *handler) create(c *fiber.Ctx) error {
	var in CreateInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	d, err := h.svc.Create(middleware.Scope(c), in)
	if err != nil {
		return httpx.Error(err, "failed to create discussion")
	}
	return c.Status(fiber.StatusCreated).JSON(d)
}

func (h *handler) get(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	d, err := h.svc.Get(middleware.Scope(c), id)
	if err != nil {
		return httpx.Error(err, "failed to load discussion")
	}
	return c.JSON(d)
}

func (h *handler) addMessage(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var req struct {
		Text string `json:"text"`
	}
	if err := httpx.Body(c, &req); err != nil {
		return err
	}
	m, err := h.svc.AddMessage(middleware.Scope(c), id, req.Text)
	if err != nil {
		return httpx.Error(err, "failed to send message")
	}
	return c.Status(fiber.StatusCreated).JSON(m)
}

func (h *handler) close(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var req struct {
		ResultNote string `json:"result_note"`
	}
	if err := httpx.Body(c, &req); err != nil {
		return err
	}
	d, err := h.svc.Close(middleware.Scope(c), id, req.ResultNote)
	if err != nil {
		return httpx.Error(err, "failed to close discussion")
	}
	return c.JSON(d)
}

func (h *handler) reopen(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	d, err := h.svc.Reopen(middleware.Scope(c), id)
	if err != nil {
		return httpx.Error(err, "failed to reopen discussion")
	}
	return c.JSON(d)
}

func (h *handler) setParticipants(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var req struct {
		UserIDs []int64 `json:"user_ids"`
	}
	if err := httpx.Body(c, &req); err != nil {
		return err
	}
	d, err := h.svc.SetParticipants(middleware.Scope(c), id, req.UserIDs)
	if err != nil {
		return httpx.Error(err, "failed to update participants")
	}
	if d == nil {
		return c.SendStatus(fiber.StatusNoContent)
	}
	return c.JSON(d)
}

func (h *handler) exportPDF(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	scope := middleware.Scope(c)
	d, err := h.svc.Thread(scope, id)
	if err != nil {
		return httpx.Error(err, "failed to load discussion")
	}
	data, err := PDF(scope, d, c.QueryBool("signature", false))
	if err != nil {
		return httpx.Error(err, "failed to render PDF")
	}
	httpx.Attachment(c, exportFileName(d, "pdf"), "application/pdf")
	return c.Send(data)
}

func (h *handler) exportCSV(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	scope := middleware.Scope(c)
	d, err := h.svc.Thread(scope, id)
	if err != nil {
		return httpx.Error(err, "failed to load discussion")
	}
	data, err := CSV(scope, d)
	if err != nil {
		return httpx.Error(err, "failed to render CSV")
	}
	httpx.Attachment(c, exportFileName(d, "csv"), "text/csv; charset=utf-8")
	return c.Send(data)
}
