// Package core holds platform endpoints that are not a feature of their own:
// feature flags, notifications, share links, journal export and the GDPR export.
package core

import (
	"context"
	"strings"
	"time"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/middleware"
	"familyjournal/backend/internal/notify"
	"familyjournal/backend/internal/platform"
	"familyjournal/backend/internal/services"
	"familyjournal/backend/internal/sharelinks"

	"github.com/gofiber/fiber/v2"
)

type handler struct{ d *platform.Deps }

// Register adds the core routes.
func Register(d *platform.Deps) {
	h := &handler{d: d}
	d.API.Get("/features", h.features)

	d.API.Get("/notifications", h.listNotifications)
	d.API.Post("/notifications/read-all", h.readAll)
	d.API.Post("/notifications/:id/read", h.readOne)
	d.API.Get("/notification-prefs", h.getPrefs)
	d.API.Put("/notification-prefs", h.setPrefs)

	d.API.Get("/share-links", h.listShareLinks)
	d.API.Post("/share-links", h.createShareLink)
	d.API.Delete("/share-links/:id", h.revokeShareLink)
	d.Public.Get("/share/:token", h.publicShare)
	d.Public.Post("/share/:token/action", h.publicShareAction)

	d.API.Get("/journal/export.pdf", h.journalPDF)
	d.API.Get("/journal/export.csv", h.journalCSV)
	d.API.Get("/auth/export", h.gdprExport)

	d.Scheduler.Register("files.orphans", 24*time.Hour, h.cleanupOrphanFiles)
}

// cleanupOrphanFiles removes event and incident attachments whose owner no longer
// exists. Events are deleted from several features (calendar, campaigns, handovers),
// and an upload can race with a delete; this job keeps the file store consistent.
func (h *handler) cleanupOrphanFiles(ctx context.Context, _ time.Time) error {
	var rows []struct {
		ID       int64 `db:"id"`
		FamilyID int64 `db:"family_id"`
	}
	if err := h.d.DB.SelectContext(ctx, &rows, `SELECT f.id, f.family_id FROM files f
		LEFT JOIN events e ON e.id = f.owner_id
		WHERE f.owner_type = 'event' AND f.owner_id IS NOT NULL AND e.id IS NULL
		UNION ALL
		SELECT f.id, f.family_id FROM files f
		LEFT JOIN incidents i ON i.id = f.owner_id AND i.family_id = f.family_id
		WHERE f.owner_type = 'incident' AND f.owner_id IS NOT NULL AND i.id IS NULL`); err != nil {
		return err
	}
	for _, r := range rows {
		if err := h.d.Files.Delete(r.ID, r.FamilyID); err != nil {
			return err
		}
	}
	return nil
}

func (h *handler) features(c *fiber.Ctx) error {
	scope := middleware.Scope(c)
	llmConfigured := h.d.LLM != nil && h.d.LLM.Configured()
	return c.JSON(fiber.Map{
		"llm":         llmConfigured,
		"llm_enabled": llmConfigured && scope.Family != nil && scope.Family.LLMEnabled,
		"smtp":        h.d.Config.SMTPHost != "",
		"holidays":    h.d.Config.HolidaysAPIURL != "",
		"public_url":  h.d.Config.PublicBaseURL,
	})
}

func (h *handler) listNotifications(c *fiber.Ctx) error {
	items, unread, err := h.d.Notify.List(middleware.Scope(c).UserID, c.QueryBool("unread"), c.QueryInt("limit", 50))
	if err != nil {
		return httpx.Error(err, "failed to list notifications")
	}
	return c.JSON(fiber.Map{"items": items, "unread": unread})
}

func (h *handler) readAll(c *fiber.Ctx) error {
	if err := h.d.Notify.MarkRead(middleware.Scope(c).UserID, 0); err != nil {
		return httpx.Error(err, "failed to update notifications")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *handler) readOne(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.d.Notify.MarkRead(middleware.Scope(c).UserID, id); err != nil {
		return httpx.Error(err, "failed to update notification")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *handler) getPrefs(c *fiber.Ctx) error {
	prefs, err := h.d.Notify.Prefs(middleware.Scope(c).UserID)
	if err != nil {
		return httpx.Error(err, "failed to load preferences")
	}
	return c.JSON(prefs)
}

func (h *handler) setPrefs(c *fiber.Ctx) error {
	var prefs []notify.Pref
	if err := httpx.Body(c, &prefs); err != nil {
		return err
	}
	if err := h.d.Notify.SetPrefs(middleware.Scope(c).UserID, prefs); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, err.Error())
	}
	return h.getPrefs(c)
}

func (h *handler) listShareLinks(c *fiber.Ctx) error {
	scope := middleware.Scope(c)
	if err := scope.Require(services.CapShareLinks); err != nil {
		return httpx.Error(err, "")
	}
	links, err := h.d.Share.List(scope.FamilyID, c.Query("target_type"), int64(c.QueryInt("target_id")))
	if err != nil {
		return httpx.Error(err, "failed to list share links")
	}
	return c.JSON(links)
}

func (h *handler) createShareLink(c *fiber.Ctx) error {
	scope := middleware.Scope(c)
	if err := scope.Require(services.CapShareLinks); err != nil {
		return httpx.Error(err, "")
	}
	var req struct {
		TargetType  string `json:"target_type"`
		TargetID    int64  `json:"target_id"`
		Permission  string `json:"permission"`
		ExpiresDays int    `json:"expires_days"`
	}
	if err := httpx.Body(c, &req); err != nil {
		return err
	}
	r, ok := h.d.Share.Resolver(req.TargetType)
	if !ok || !r.Owns(scope.FamilyID, req.TargetID) {
		return fiber.NewError(fiber.StatusNotFound, "not found")
	}
	var expires *time.Time
	if req.ExpiresDays > 0 {
		t := time.Now().UTC().AddDate(0, 0, req.ExpiresDays)
		expires = &t
	}
	link, url, err := h.d.Share.Create(scope.FamilyID, req.TargetType, req.TargetID, req.Permission, expires, scope.UserID)
	if err != nil {
		return httpx.Error(err, "failed to create share link")
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"link": link, "url": url})
}

func (h *handler) revokeShareLink(c *fiber.Ctx) error {
	scope := middleware.Scope(c)
	if err := scope.Require(services.CapShareLinks); err != nil {
		return httpx.Error(err, "")
	}
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.d.Share.Revoke(scope.FamilyID, id); err != nil {
		return httpx.Error(err, "failed to revoke share link")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *handler) resolveShare(c *fiber.Ctx) (*sharelinks.Link, sharelinks.Resolver, error) {
	link, err := h.d.Share.Lookup(strings.TrimSpace(c.Params("token")))
	if err != nil {
		return nil, nil, fiber.NewError(fiber.StatusNotFound, "not found")
	}
	r, ok := h.d.Share.Resolver(link.TargetType)
	if !ok {
		return nil, nil, fiber.NewError(fiber.StatusNotFound, "not found")
	}
	return link, r, nil
}

func (h *handler) publicShare(c *fiber.Ctx) error {
	link, r, err := h.resolveShare(c)
	if err != nil {
		return err
	}
	view, err := r.View(*link)
	if err != nil {
		return httpx.Error(err, "failed to load shared item")
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(fiber.Map{"permission": link.Permission, "target_type": link.TargetType, "data": view})
}

func (h *handler) publicShareAction(c *fiber.Ctx) error {
	link, r, err := h.resolveShare(c)
	if err != nil {
		return err
	}
	if link.Permission != "check" {
		return fiber.NewError(fiber.StatusForbidden, "forbidden")
	}
	out, err := r.Action(*link, c.Body())
	if err != nil {
		return httpx.Error(err, "failed to update shared item")
	}
	return c.JSON(out)
}
