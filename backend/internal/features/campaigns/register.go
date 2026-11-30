// Package campaigns implements the family contact book and contact campaigns
// (appointment search): call queue, attempt protocol, appointments, follow-up
// reminders and the PDF/CSV contact protocol. See section 7 of
// docs/plans/coparently-features-and-contact-campaigns.md.
package campaigns

import (
	"time"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/middleware"
	"familyjournal/backend/internal/platform"

	"github.com/gofiber/fiber/v2"
)

type handler struct{ s *Service }

// Register adds the routes and the follow-up job of this feature.
func Register(d *platform.Deps) {
	s := &Service{DB: d.DB, Notify: d.Notify}
	h := &handler{s: s}

	d.API.Get("/contacts", h.listContacts)
	d.API.Post("/contacts", h.createContact)
	d.API.Post("/contacts/import", h.importContacts)
	d.API.Get("/contacts/:id", h.getContact)
	d.API.Put("/contacts/:id", h.updateContact)
	d.API.Delete("/contacts/:id", h.deleteContact)

	d.API.Get("/campaigns", h.listCampaigns)
	d.API.Post("/campaigns", h.createCampaign)
	d.API.Get("/campaigns/queue", h.crossQueue)
	d.API.Get("/campaigns/:id", h.getCampaign)
	d.API.Put("/campaigns/:id", h.updateCampaign)
	d.API.Delete("/campaigns/:id", h.deleteCampaign)
	d.API.Get("/campaigns/:id/queue", h.queue)
	d.API.Get("/campaigns/:id/attempts", h.campaignAttempts)
	d.API.Get("/campaigns/:id/export.pdf", h.exportPDF)
	d.API.Get("/campaigns/:id/export.csv", h.exportCSV)
	d.API.Post("/campaigns/:id/entries", h.addEntries)

	d.API.Put("/campaign-entries/:id", h.updateEntry)
	d.API.Delete("/campaign-entries/:id", h.deleteEntry)
	d.API.Get("/campaign-entries/:id/attempts", h.entryAttempts)
	d.API.Post("/campaign-entries/:id/attempts", h.logAttempt)
	d.API.Get("/campaign-entries/:id/attempt-defaults", h.attemptDefaults)
	d.API.Post("/campaign-entries/:id/appointments", h.createAppointment)

	d.API.Put("/contact-attempts/:id", h.updateAttempt)
	d.API.Delete("/contact-attempts/:id", h.deleteAttempt)
	d.API.Delete("/campaign-appointments/:id", h.deleteAppointment)

	d.Scheduler.Register("campaign.followups", 5*time.Minute, s.RunFollowups)
}

func (h *handler) listContacts(c *fiber.Ctx) error {
	out, err := h.s.ListContacts(middleware.Scope(c), c.Query("search"), c.Query("kind"))
	if err != nil {
		return httpx.Error(err, "failed to list contacts")
	}
	return c.JSON(out)
}

func (h *handler) getContact(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	out, err := h.s.GetContact(middleware.Scope(c), id)
	if err != nil {
		return httpx.Error(err, "failed to load contact")
	}
	return c.JSON(out)
}

func (h *handler) createContact(c *fiber.Ctx) error {
	var in ContactInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	out, err := h.s.CreateContact(middleware.Scope(c), in)
	if err != nil {
		return httpx.Error(err, "failed to create contact")
	}
	return c.Status(fiber.StatusCreated).JSON(out)
}

func (h *handler) updateContact(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var in ContactInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	out, err := h.s.UpdateContact(middleware.Scope(c), id, in)
	if err != nil {
		return httpx.Error(err, "failed to update contact")
	}
	return c.JSON(out)
}

func (h *handler) deleteContact(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.s.DeleteContact(middleware.Scope(c), id); err != nil {
		return httpx.Error(err, "failed to delete contact")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *handler) importContacts(c *fiber.Ctx) error {
	var req ImportRequest
	if err := httpx.Body(c, &req); err != nil {
		return err
	}
	scope := middleware.Scope(c)
	if c.QueryBool("dry_run") {
		rows, err := h.s.PreviewImport(scope, req)
		if err != nil {
			return httpx.Error(err, "failed to parse import")
		}
		return c.JSON(fiber.Map{"rows": rows})
	}
	res, err := h.s.CommitImport(scope, req)
	if err != nil {
		return httpx.Error(err, "failed to import contacts")
	}
	return c.JSON(res)
}

func (h *handler) listCampaigns(c *fiber.Ctx) error {
	out, err := h.s.ListCampaigns(middleware.Scope(c), c.Query("filter"))
	if err != nil {
		return httpx.Error(err, "failed to list campaigns")
	}
	return c.JSON(out)
}

func (h *handler) getCampaign(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	out, err := h.s.GetCampaign(middleware.Scope(c), id)
	if err != nil {
		return httpx.Error(err, "failed to load campaign")
	}
	return c.JSON(out)
}

func (h *handler) createCampaign(c *fiber.Ctx) error {
	var in CampaignInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	out, err := h.s.CreateCampaign(middleware.Scope(c), in)
	if err != nil {
		return httpx.Error(err, "failed to create campaign")
	}
	return c.Status(fiber.StatusCreated).JSON(out)
}

func (h *handler) updateCampaign(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var in CampaignInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	out, err := h.s.UpdateCampaign(middleware.Scope(c), id, in)
	if err != nil {
		return httpx.Error(err, "failed to update campaign")
	}
	return c.JSON(out)
}

func (h *handler) deleteCampaign(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.s.DeleteCampaign(middleware.Scope(c), id); err != nil {
		return httpx.Error(err, "failed to delete campaign")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *handler) queue(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	out, err := h.s.Queue(middleware.Scope(c), id)
	if err != nil {
		return httpx.Error(err, "failed to load queue")
	}
	return c.JSON(out)
}

func (h *handler) crossQueue(c *fiber.Ctx) error {
	out, err := h.s.CrossQueue(middleware.Scope(c))
	if err != nil {
		return httpx.Error(err, "failed to load queue")
	}
	return c.JSON(out)
}

// period parses optional from/to dates (YYYY-MM-DD, family timezone); to is inclusive.
func period(c *fiber.Ctx) (*time.Time, *time.Time, error) {
	loc := middleware.Scope(c).Location()
	from, err := httpx.QueryDate(c, "from", loc)
	if err != nil {
		return nil, nil, err
	}
	to, err := httpx.QueryDate(c, "to", loc)
	if err != nil {
		return nil, nil, err
	}
	if to != nil {
		end := to.AddDate(0, 0, 1)
		to = &end
	}
	return from, to, nil
}

func (h *handler) campaignAttempts(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	from, to, err := period(c)
	if err != nil {
		return err
	}
	out, err := h.s.ListCampaignAttempts(middleware.Scope(c), id, from, to)
	if err != nil {
		return httpx.Error(err, "failed to list attempts")
	}
	return c.JSON(out)
}

func (h *handler) exportPDF(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	from, to, err := period(c)
	if err != nil {
		return err
	}
	data, name, err := h.s.ExportPDF(middleware.Scope(c), id, from, to)
	if err != nil {
		return httpx.Error(err, "failed to render PDF")
	}
	httpx.Attachment(c, name, "application/pdf")
	return c.Send(data)
}

func (h *handler) exportCSV(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	from, to, err := period(c)
	if err != nil {
		return err
	}
	data, name, err := h.s.ExportCSV(middleware.Scope(c), id, from, to)
	if err != nil {
		return httpx.Error(err, "failed to render CSV")
	}
	httpx.Attachment(c, name, "text/csv; charset=utf-8")
	return c.Send(data)
}

func (h *handler) addEntries(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var in AddEntriesInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	out, err := h.s.AddEntries(middleware.Scope(c), id, in)
	if err != nil {
		return httpx.Error(err, "failed to add contacts")
	}
	return c.Status(fiber.StatusCreated).JSON(out)
}

func (h *handler) updateEntry(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var in EntryUpdate
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	out, err := h.s.UpdateEntry(middleware.Scope(c), id, in)
	if err != nil {
		return httpx.Error(err, "failed to update entry")
	}
	return c.JSON(out)
}

func (h *handler) deleteEntry(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.s.DeleteEntry(middleware.Scope(c), id); err != nil {
		return httpx.Error(err, "failed to delete entry")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *handler) entryAttempts(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	out, err := h.s.ListEntryAttempts(middleware.Scope(c), id)
	if err != nil {
		return httpx.Error(err, "failed to list attempts")
	}
	return c.JSON(out)
}

func (h *handler) attemptDefaults(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	out, err := h.s.AttemptDefaults(middleware.Scope(c), id)
	if err != nil {
		return httpx.Error(err, "failed to compute defaults")
	}
	return c.JSON(out)
}

func (h *handler) logAttempt(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var in AttemptInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	a, e, err := h.s.LogAttempt(middleware.Scope(c), id, in)
	if err != nil {
		return httpx.Error(err, "failed to log attempt")
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"attempt": a, "entry": e})
}

func (h *handler) updateAttempt(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var in AttemptInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	out, err := h.s.UpdateAttempt(middleware.Scope(c), id, in)
	if err != nil {
		return httpx.Error(err, "failed to update attempt")
	}
	return c.JSON(out)
}

func (h *handler) deleteAttempt(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.s.DeleteAttempt(middleware.Scope(c), id); err != nil {
		return httpx.Error(err, "failed to delete attempt")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *handler) createAppointment(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var in AppointmentInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	out, err := h.s.CreateAppointment(middleware.Scope(c), id, in)
	if err != nil {
		return httpx.Error(err, "failed to create appointment")
	}
	return c.Status(fiber.StatusCreated).JSON(out)
}

func (h *handler) deleteAppointment(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.s.DeleteAppointment(middleware.Scope(c), id); err != nil {
		return httpx.Error(err, "failed to delete appointment")
	}
	return c.SendStatus(fiber.StatusNoContent)
}
