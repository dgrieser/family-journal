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

type PersonsHandler struct {
	Service *services.Service
	Store   *session.Store
}

type personRequest struct {
	Name        string  `json:"name"`
	Description *string `json:"description"`
	IsChild     bool    `json:"is_child"`
}

func (h *PersonsHandler) List(c *fiber.Ctx) error {
	search := strings.TrimSpace(c.Query("search"))
	persons, err := h.Service.ListPersons(middleware.Scope(c), search, c.QueryBool("children"), parsePagination(c))
	if err != nil {
		return httpx.Error(err, "failed to list persons")
	}
	return c.JSON(persons)
}

func (h *PersonsHandler) Get(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	person, err := h.Service.GetPerson(middleware.Scope(c), id)
	if err != nil {
		return httpx.Error(err, "failed to load person")
	}
	return c.JSON(person)
}

func (h *PersonsHandler) Create(c *fiber.Ctx) error {
	var req personRequest
	if err := httpx.Body(c, &req); err != nil {
		return err
	}
	if strings.TrimSpace(req.Name) == "" {
		return fiber.NewError(fiber.StatusBadRequest, "name is required")
	}
	person, err := h.Service.CreatePerson(middleware.Scope(c), strings.TrimSpace(req.Name), req.Description, req.IsChild)
	if err != nil {
		return httpx.Error(err, "failed to create person")
	}
	return c.Status(fiber.StatusCreated).JSON(person)
}

func (h *PersonsHandler) Update(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var req personRequest
	if err := httpx.Body(c, &req); err != nil {
		return err
	}
	if strings.TrimSpace(req.Name) == "" {
		return fiber.NewError(fiber.StatusBadRequest, "name is required")
	}
	person := &models.Person{ID: id, Name: strings.TrimSpace(req.Name), Description: req.Description, IsChild: req.IsChild}
	scope := middleware.Scope(c)
	if err := h.Service.UpdatePerson(scope, person); err != nil {
		return httpx.Error(err, "failed to update person")
	}
	updated, err := h.Service.GetPerson(scope, id)
	if err != nil {
		return httpx.Error(err, "failed to load person")
	}
	return c.JSON(updated)
}

func (h *PersonsHandler) Delete(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.Service.DeletePerson(middleware.Scope(c), id); err != nil {
		return httpx.Error(err, "failed to delete person")
	}
	return c.SendStatus(fiber.StatusNoContent)
}
