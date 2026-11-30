// Package children implements the child info vault: profile, health records, sizes,
// contacts and the emergency sheet. See docs/plans/coparently-features-and-contact-campaigns.md (8.2).
//
// Permissions: child.read sees everything, child.emergency.read (caregivers) sees only
// emergency contacts, allergies, current medications, doctors, birth date and insurance;
// child.write changes data.
//
// Contacts: records keep the contact details they need (name, phone, specialty) in
// their data plus an optional contact_id into the contact book. There is no foreign key
// because the contact book is a separate feature; when a contact_id is given without
// details, they are filled from the contacts table if it exists.
package children

import (
	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/middleware"
	"familyjournal/backend/internal/platform"

	"github.com/gofiber/fiber/v2"
)

type handler struct{ s *Service }

// Register adds the routes of this feature.
func Register(d *platform.Deps) {
	h := &handler{s: &Service{DB: d.DB, Core: d.Service}}
	d.API.Get("/children", h.list)
	d.API.Get("/children/:id/profile", h.getProfile)
	d.API.Put("/children/:id/profile", h.putProfile)
	d.API.Get("/children/:id/records", h.listRecords)
	d.API.Post("/children/:id/records", h.createRecord)
	d.API.Get("/children/:id/emergency.pdf", h.emergencyPDF)
	d.API.Put("/child-records/:id", h.updateRecord)
	d.API.Delete("/child-records/:id", h.deleteRecord)
}

func (h *handler) list(c *fiber.Ctx) error {
	out, err := h.s.List(middleware.Scope(c))
	if err != nil {
		return httpx.Error(err, "failed to list children")
	}
	return c.JSON(out)
}

func (h *handler) getProfile(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	out, err := h.s.GetProfile(middleware.Scope(c), id)
	if err != nil {
		return httpx.Error(err, "failed to load profile")
	}
	return c.JSON(out)
}

func (h *handler) putProfile(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var in Profile
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	out, err := h.s.SaveProfile(middleware.Scope(c), id, in)
	if err != nil {
		return httpx.Error(err, "failed to save profile")
	}
	return c.JSON(out)
}

func (h *handler) listRecords(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	out, err := h.s.ListRecords(middleware.Scope(c), id, c.Query("type"))
	if err != nil {
		return httpx.Error(err, "failed to list records")
	}
	return c.JSON(out)
}

func (h *handler) createRecord(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var req RecordRequest
	if err := httpx.Body(c, &req); err != nil {
		return err
	}
	out, err := h.s.CreateRecord(middleware.Scope(c), id, req)
	if err != nil {
		return httpx.Error(err, "failed to create record")
	}
	return c.Status(fiber.StatusCreated).JSON(out)
}

func (h *handler) updateRecord(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var req RecordRequest
	if err := httpx.Body(c, &req); err != nil {
		return err
	}
	out, err := h.s.UpdateRecord(middleware.Scope(c), id, req)
	if err != nil {
		return httpx.Error(err, "failed to update record")
	}
	return c.JSON(out)
}

func (h *handler) deleteRecord(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.s.DeleteRecord(middleware.Scope(c), id); err != nil {
		return httpx.Error(err, "failed to delete record")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *handler) emergencyPDF(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	data, name, err := h.s.EmergencySheet(middleware.Scope(c), id)
	if err != nil {
		return httpx.Error(err, "failed to build emergency sheet")
	}
	httpx.Attachment(c, name, "application/pdf")
	return c.Send(data)
}
