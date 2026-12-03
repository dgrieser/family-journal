package handlers

import (
	"strings"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/middleware"
	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/session"
)

type HashtagsHandler struct {
	Service *services.Service
	Store   *session.Store
}

func (h *HashtagsHandler) List(c *fiber.Ctx) error {
	tags, err := h.Service.ListAllHashtags(middleware.Scope(c))
	if err != nil {
		return httpx.Error(err, "failed to list hashtags")
	}
	return c.JSON(tags)
}

func (h *HashtagsHandler) Create(c *fiber.Ctx) error {
	var req struct {
		Name string `json:"name"`
	}
	if err := httpx.Body(c, &req); err != nil {
		return err
	}
	if strings.TrimSpace(req.Name) == "" {
		return fiber.NewError(fiber.StatusBadRequest, "name is required")
	}
	tag, err := h.Service.CreateHashtag(middleware.Scope(c), req.Name)
	if err != nil {
		return httpx.Error(err, "failed to create hashtag")
	}
	return c.Status(fiber.StatusCreated).JSON(tag)
}

func (h *HashtagsHandler) Update(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := httpx.Body(c, &req); err != nil {
		return err
	}
	if strings.TrimSpace(req.Name) == "" {
		return fiber.NewError(fiber.StatusBadRequest, "name is required")
	}
	tag := &models.Hashtag{ID: id, Name: req.Name}
	if err := h.Service.UpdateHashtag(middleware.Scope(c), tag); err != nil {
		return httpx.Error(err, "failed to update hashtag")
	}
	return c.JSON(tag)
}

func (h *HashtagsHandler) Delete(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.Service.DeleteHashtag(middleware.Scope(c), id); err != nil {
		return httpx.Error(err, "failed to delete hashtag")
	}
	return c.SendStatus(fiber.StatusNoContent)
}
