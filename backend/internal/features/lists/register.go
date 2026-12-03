// Package lists implements lists and to-dos (packing, shopping, wishlist, todo) with
// templates, assignees, due reminders and public share links for wishlists.
// See docs/plans/coparently-features-and-contact-campaigns.md, section 9.1.
package lists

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
	s := &Service{DB: d.DB, Notify: d.Notify}
	h := &handler{s: s}

	d.API.Get("/lists", h.list)
	d.API.Post("/lists", h.create)
	d.API.Get("/lists/summary", h.summary)
	d.API.Get("/lists/:id", h.get)
	d.API.Put("/lists/:id", h.update)
	d.API.Delete("/lists/:id", h.remove)
	d.API.Post("/lists/:id/pin", h.pin)
	d.API.Post("/lists/:id/items", h.addItem)
	d.API.Put("/lists/:id/items/:itemId", h.updateItem)
	d.API.Post("/lists/:id/items/:itemId/done", h.setDone)
	d.API.Delete("/lists/:id/items/:itemId", h.deleteItem)
	d.API.Put("/lists/:id/order", h.reorder)
	d.API.Post("/lists/:id/uncheck-all", h.uncheckAll)
	d.API.Post("/lists/:id/save-template", h.saveTemplate)

	d.API.Get("/list-templates", h.listTemplates)
	d.API.Post("/list-templates", h.createTemplate)
	d.API.Get("/list-templates/:id", h.getTemplate)
	d.API.Put("/list-templates/:id", h.updateTemplate)
	d.API.Delete("/list-templates/:id", h.deleteTemplate)

	d.Scheduler.Register("lists.reminders", 5*time.Minute, s.RunReminders)
	d.Share.RegisterResolver("list", shareResolver{s: s})
}

func (h *handler) list(c *fiber.Ctx) error {
	out, err := h.s.ListLists(middleware.Scope(c), c.Query("kind"))
	if err != nil {
		return httpx.Error(err, "failed to list lists")
	}
	return c.JSON(out)
}

func (h *handler) create(c *fiber.Ctx) error {
	var in ListInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	l, err := h.s.CreateList(middleware.Scope(c), in)
	if err != nil {
		return httpx.Error(err, "failed to create list")
	}
	return c.Status(fiber.StatusCreated).JSON(l)
}

func (h *handler) summary(c *fiber.Ctx) error {
	out, err := h.s.Summary(middleware.Scope(c))
	if err != nil {
		return httpx.Error(err, "failed to load list summary")
	}
	return c.JSON(out)
}

func (h *handler) get(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	l, items, err := h.s.GetList(middleware.Scope(c), id)
	if err != nil {
		return httpx.Error(err, "failed to load list")
	}
	return c.JSON(fiber.Map{"list": l, "items": items})
}

func (h *handler) update(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var in ListInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	l, err := h.s.UpdateList(middleware.Scope(c), id, in)
	if err != nil {
		return httpx.Error(err, "failed to update list")
	}
	return c.JSON(l)
}

func (h *handler) remove(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.s.DeleteList(middleware.Scope(c), id); err != nil {
		return httpx.Error(err, "failed to delete list")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *handler) pin(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var req struct {
		Pinned bool `json:"pinned"`
	}
	if err := httpx.Body(c, &req); err != nil {
		return err
	}
	l, err := h.s.SetPinned(middleware.Scope(c), id, req.Pinned)
	if err != nil {
		return httpx.Error(err, "failed to pin list")
	}
	return c.JSON(l)
}

func ids(c *fiber.Ctx) (int64, int64, error) {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return 0, 0, err
	}
	itemID, err := httpx.ID(c, "itemId")
	if err != nil {
		return 0, 0, err
	}
	return id, itemID, nil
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
	item, err := h.s.AddItem(middleware.Scope(c), id, in)
	if err != nil {
		return httpx.Error(err, "failed to add item")
	}
	return c.Status(fiber.StatusCreated).JSON(item)
}

func (h *handler) updateItem(c *fiber.Ctx) error {
	id, itemID, err := ids(c)
	if err != nil {
		return err
	}
	var in ItemInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	item, err := h.s.UpdateItem(middleware.Scope(c), id, itemID, in)
	if err != nil {
		return httpx.Error(err, "failed to update item")
	}
	return c.JSON(item)
}

func (h *handler) setDone(c *fiber.Ctx) error {
	id, itemID, err := ids(c)
	if err != nil {
		return err
	}
	var req struct {
		Done bool `json:"done"`
	}
	if err := httpx.Body(c, &req); err != nil {
		return err
	}
	item, err := h.s.SetDone(middleware.Scope(c), id, itemID, req.Done)
	if err != nil {
		return httpx.Error(err, "failed to update item")
	}
	return c.JSON(item)
}

func (h *handler) deleteItem(c *fiber.Ctx) error {
	id, itemID, err := ids(c)
	if err != nil {
		return err
	}
	if err := h.s.DeleteItem(middleware.Scope(c), id, itemID); err != nil {
		return httpx.Error(err, "failed to delete item")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *handler) reorder(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var req struct {
		ItemIDs []int64 `json:"item_ids"`
	}
	if err := httpx.Body(c, &req); err != nil {
		return err
	}
	if err := h.s.Reorder(middleware.Scope(c), id, req.ItemIDs); err != nil {
		return httpx.Error(err, "failed to reorder items")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *handler) uncheckAll(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.s.UncheckAll(middleware.Scope(c), id); err != nil {
		return httpx.Error(err, "failed to uncheck items")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *handler) saveTemplate(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var req struct {
		Title string `json:"title"`
	}
	if err := httpx.Body(c, &req); err != nil {
		return err
	}
	t, err := h.s.SaveAsTemplate(middleware.Scope(c), id, req.Title)
	if err != nil {
		return httpx.Error(err, "failed to save template")
	}
	return c.Status(fiber.StatusCreated).JSON(t)
}

func (h *handler) listTemplates(c *fiber.Ctx) error {
	out, err := h.s.ListTemplates(middleware.Scope(c))
	if err != nil {
		return httpx.Error(err, "failed to list templates")
	}
	return c.JSON(out)
}

func (h *handler) createTemplate(c *fiber.Ctx) error {
	var in TemplateInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	t, err := h.s.CreateTemplate(middleware.Scope(c), in)
	if err != nil {
		return httpx.Error(err, "failed to create template")
	}
	return c.Status(fiber.StatusCreated).JSON(t)
}

func (h *handler) getTemplate(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	t, err := h.s.GetTemplate(middleware.Scope(c), id)
	if err != nil {
		return httpx.Error(err, "failed to load template")
	}
	return c.JSON(t)
}

func (h *handler) updateTemplate(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var in TemplateInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	t, err := h.s.UpdateTemplate(middleware.Scope(c), id, in)
	if err != nil {
		return httpx.Error(err, "failed to update template")
	}
	return c.JSON(t)
}

func (h *handler) deleteTemplate(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.s.DeleteTemplate(middleware.Scope(c), id); err != nil {
		return httpx.Error(err, "failed to delete template")
	}
	return c.SendStatus(fiber.StatusNoContent)
}
