// Package handovers implements the handover protocol: planned handovers of a child
// between members with status notes, a take/return checklist, reminders, an optional
// calendar entry and a journal entry (#Uebergabe) on completion.
// See docs/plans/coparently-features-and-contact-campaigns.md, section 9.3.
package handovers

import (
	"time"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/middleware"
	"familyjournal/backend/internal/platform"

	"github.com/gofiber/fiber/v2"
)

type handler struct{ s *Service }

// Register adds the routes and jobs of this feature.
func Register(d *platform.Deps) {
	s := &Service{DB: d.DB, Notify: d.Notify, Journal: d.Service}
	h := &handler{s: s}
	d.API.Get("/handovers", h.list)
	d.API.Post("/handovers", h.create)
	d.API.Get("/handovers/next", h.next)
	d.API.Get("/handovers/settings", h.getSettings)
	d.API.Put("/handovers/settings", h.saveSettings)
	d.API.Get("/handovers/:id", h.get)
	d.API.Put("/handovers/:id", h.update)
	d.API.Delete("/handovers/:id", h.remove)
	d.API.Post("/handovers/:id/done", h.done)
	d.API.Put("/handovers/:id/items", h.items)
	d.API.Post("/handovers/:id/items", h.addItem)
	d.API.Patch("/handovers/:id/items/:itemId", h.updateItem)
	d.API.Delete("/handovers/:id/items/:itemId", h.deleteItem)
	d.Scheduler.Register("handovers.reminders", 5*time.Minute, s.RunReminders)
}

func (h *handler) list(c *fiber.Ctx) error {
	out, err := h.s.List(middleware.Scope(c), Filter{Status: c.Query("status"), PersonID: int64(c.QueryInt("person_id")), Limit: c.QueryInt("limit")})
	if err != nil {
		return httpx.Error(err, "failed to list handovers")
	}
	return c.JSON(out)
}

func (h *handler) next(c *fiber.Ctx) error {
	out, err := h.s.Next(middleware.Scope(c), time.Now())
	if err != nil {
		return httpx.Error(err, "failed to load next handover")
	}
	return c.JSON(fiber.Map{"handover": out})
}

func (h *handler) get(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	out, err := h.s.Get(middleware.Scope(c), id)
	if err != nil {
		return httpx.Error(err, "failed to load handover")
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
		return httpx.Error(err, "failed to create handover")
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
		return httpx.Error(err, "failed to update handover")
	}
	return c.JSON(out)
}

func (h *handler) remove(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.s.Delete(middleware.Scope(c), id); err != nil {
		return httpx.Error(err, "failed to delete handover")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *handler) done(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	out, err := h.s.Complete(middleware.Scope(c), id)
	if err != nil {
		return httpx.Error(err, "failed to complete handover")
	}
	return c.JSON(out)
}

func (h *handler) items(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var req struct {
		Items []ItemInput `json:"items"`
	}
	if err := httpx.Body(c, &req); err != nil {
		return err
	}
	out, err := h.s.SetItems(middleware.Scope(c), id, req.Items)
	if err != nil {
		return httpx.Error(err, "failed to update checklist")
	}
	return c.JSON(out)
}

func (h *handler) getSettings(c *fiber.Ctx) error {
	out, err := h.s.GetSettings(middleware.Scope(c))
	if err != nil {
		return httpx.Error(err, "failed to load settings")
	}
	return c.JSON(out)
}

func (h *handler) saveSettings(c *fiber.Ctx) error {
	var in Settings
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	out, err := h.s.SaveSettings(middleware.Scope(c), in)
	if err != nil {
		return httpx.Error(err, "failed to save settings")
	}
	return c.JSON(out)
}

func (h *handler) addItem(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var in ItemInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	out, err := h.s.AddItem(middleware.Scope(c), id, in)
	if err != nil {
		return httpx.Error(err, "failed to add checklist item")
	}
	return c.Status(fiber.StatusCreated).JSON(out)
}

func itemIDs(c *fiber.Ctx) (int64, int64, error) {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return 0, 0, err
	}
	itemID, err := httpx.ID(c, "itemId")
	return id, itemID, err
}

func (h *handler) updateItem(c *fiber.Ctx) error {
	id, itemID, err := itemIDs(c)
	if err != nil {
		return err
	}
	var p ItemPatch
	if err := httpx.Body(c, &p); err != nil {
		return err
	}
	out, err := h.s.UpdateItem(middleware.Scope(c), id, itemID, p)
	if err != nil {
		return httpx.Error(err, "failed to update checklist item")
	}
	return c.JSON(out)
}

func (h *handler) deleteItem(c *fiber.Ctx) error {
	id, itemID, err := itemIDs(c)
	if err != nil {
		return err
	}
	out, err := h.s.DeleteItem(middleware.Scope(c), id, itemID)
	if err != nil {
		return httpx.Error(err, "failed to delete checklist item")
	}
	return c.JSON(out)
}
