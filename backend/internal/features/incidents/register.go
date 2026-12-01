// Package incidents implements the private incident log: entries only their author can
// read and write, an AI rewrite into a neutral protocol, attachments and a PDF export.
// See docs/plans/coparently-features-and-contact-campaigns.md, section 10.3.
package incidents

import (
	"slices"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/middleware"
	"familyjournal/backend/internal/platform"
	"familyjournal/backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

type handler struct {
	svc  *Service
	fact *Factualizer
}

// Register adds the routes of this feature.
func Register(d *platform.Deps) {
	svc := &Service{DB: d.DB, Files: d.Files}
	h := &handler{svc: svc, fact: &Factualizer{D: d, Svc: svc}}
	d.API.Get("/incidents", h.list)
	d.API.Post("/incidents", h.create)
	d.API.Get("/incidents/export.pdf", h.exportPDF)
	d.API.Get("/incidents/:id", h.get)
	d.API.Put("/incidents/:id", h.update)
	d.API.Delete("/incidents/:id", h.remove)
	d.API.Post("/incidents/:id/factualize", h.factualize)
	d.API.Post("/incidents/:id/attachments", h.upload)
	d.API.Get("/incidents/:id/attachments/:fileId", h.download)
	d.API.Delete("/incidents/:id/attachments/:fileId", h.deleteFile)
}

// filter parses from/to (YYYY-MM-DD in the family timezone, both inclusive), person_id,
// category and ids.
func filter(c *fiber.Ctx, scope services.AccessScope) (Filter, error) {
	var f Filter
	loc := scope.Location()
	from, err := httpx.QueryDate(c, "from", loc)
	if err != nil {
		return f, err
	}
	to, err := httpx.QueryDate(c, "to", loc)
	if err != nil {
		return f, err
	}
	f.From = from
	if to != nil {
		end := to.AddDate(0, 0, 1)
		f.To = &end
	}
	f.PersonID = int64(c.QueryInt("person_id"))
	f.Category = c.Query("category")
	if f.Category != "" && !slices.Contains(Categories, f.Category) {
		return f, fiber.NewError(fiber.StatusBadRequest, "invalid category")
	}
	if f.IDs, err = httpx.QueryIDList(c, "ids"); err != nil {
		return f, err
	}
	return f, nil
}

func (h *handler) list(c *fiber.Ctx) error {
	scope := middleware.Scope(c)
	f, err := filter(c, scope)
	if err != nil {
		return err
	}
	items, err := h.svc.List(scope, f)
	if err != nil {
		return httpx.Error(err, "failed to list incidents")
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(items)
}

func (h *handler) get(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	inc, err := h.svc.Get(middleware.Scope(c), id)
	if err != nil {
		return httpx.Error(err, "failed to load incident")
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(inc)
}

func (h *handler) create(c *fiber.Ctx) error {
	var in Input
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	inc, err := h.svc.Create(middleware.Scope(c), in)
	if err != nil {
		return httpx.Error(err, "failed to create incident")
	}
	return c.Status(fiber.StatusCreated).JSON(inc)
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
	inc, err := h.svc.Update(middleware.Scope(c), id, in)
	if err != nil {
		return httpx.Error(err, "failed to update incident")
	}
	return c.JSON(inc)
}

func (h *handler) remove(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.svc.Delete(middleware.Scope(c), id); err != nil {
		return httpx.Error(err, "failed to delete incident")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *handler) factualize(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	inc, res, err := h.fact.Factualize(c.UserContext(), middleware.Scope(c), id)
	if err != nil {
		return httpx.Error(platform.AIError(err), "failed to rewrite incident")
	}
	return c.JSON(fiber.Map{"incident": inc, "result": res})
}

func (h *handler) upload(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	fh, err := c.FormFile("file")
	if err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "file is required")
	}
	f, err := h.svc.AddFile(middleware.Scope(c), id, fh)
	if err != nil {
		return httpx.Error(err, "failed to store file")
	}
	return c.Status(fiber.StatusCreated).JSON(f)
}

func (h *handler) download(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	fileID, err := httpx.ID(c, "fileId")
	if err != nil {
		return err
	}
	path, f, err := h.svc.FilePath(middleware.Scope(c), id, fileID)
	if err != nil {
		return httpx.Error(err, "failed to load file")
	}
	c.Set(fiber.HeaderCacheControl, "private, no-store")
	httpx.Attachment(c, f.OriginalName, f.FileType)
	return c.SendFile(path)
}

func (h *handler) deleteFile(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	fileID, err := httpx.ID(c, "fileId")
	if err != nil {
		return err
	}
	if err := h.svc.DeleteFile(middleware.Scope(c), id, fileID); err != nil {
		return httpx.Error(err, "failed to delete file")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *handler) exportPDF(c *fiber.Ctx) error {
	scope := middleware.Scope(c)
	f, err := filter(c, scope)
	if err != nil {
		return err
	}
	data, err := h.svc.PDF(scope, ExportOptions{Filter: f, WithOriginal: c.QueryBool("original", false), Signature: c.QueryBool("signature", true)})
	if err != nil {
		return httpx.Error(err, "failed to render PDF")
	}
	httpx.Attachment(c, "incident-log.pdf", "application/pdf")
	return c.Send(data)
}
