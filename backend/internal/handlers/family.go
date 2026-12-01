package handlers

import (
	"errors"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/middleware"
	"familyjournal/backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

type FamilyHandler struct {
	Service       *services.Service
	PublicBaseURL string
}

func familyError(err error, context string) error {
	switch {
	case errors.Is(err, services.ErrLastOwner), errors.Is(err, services.ErrInvalidTZ),
		errors.Is(err, services.ErrInvalidCurency), errors.Is(err, services.ErrInvalidEmail),
		errors.Is(err, services.ErrInviteInvalid), errors.Is(err, services.ErrInviteEmail), errors.Is(err, services.ErrAlreadyMember):
		return fiber.NewError(fiber.StatusBadRequest, err.Error())
	}
	return httpx.Error(err, context)
}

func (h *FamilyHandler) Get(c *fiber.Ctx) error {
	scope := middleware.Scope(c)
	members, err := h.Service.ListMembers(scope)
	if err != nil {
		return httpx.Error(err, "failed to load family")
	}
	return c.JSON(fiber.Map{"family": scope.Family, "members": members, "member_role": scope.MemberRole})
}

func (h *FamilyHandler) Update(c *fiber.Ctx) error {
	var upd services.FamilyUpdate
	if err := httpx.Body(c, &upd); err != nil {
		return err
	}
	family, err := h.Service.UpdateFamily(middleware.Scope(c), upd)
	if err != nil {
		return familyError(err, "failed to update family")
	}
	return c.JSON(family)
}

func (h *FamilyHandler) UpdateMember(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var req struct {
		Role         string  `json:"role"`
		Relationship *string `json:"relationship"`
	}
	if err := httpx.Body(c, &req); err != nil {
		return err
	}
	if err := h.Service.UpdateMember(middleware.Scope(c), id, req.Role, req.Relationship); err != nil {
		return familyError(err, "failed to update member")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *FamilyHandler) RemoveMember(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.Service.RemoveMember(middleware.Scope(c), id); err != nil {
		return familyError(err, "failed to remove member")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *FamilyHandler) ListInvites(c *fiber.Ctx) error {
	invites, err := h.Service.ListInvites(middleware.Scope(c))
	if err != nil {
		return httpx.Error(err, "failed to list invites")
	}
	return c.JSON(invites)
}

func (h *FamilyHandler) CreateInvite(c *fiber.Ctx) error {
	var req struct {
		Email        string  `json:"email"`
		Role         string  `json:"role"`
		Relationship *string `json:"relationship"`
	}
	if err := httpx.Body(c, &req); err != nil {
		return err
	}
	inv, link, err := h.Service.CreateInvite(middleware.Scope(c), req.Email, req.Role, req.Relationship, h.PublicBaseURL)
	if err != nil {
		return familyError(err, "failed to create invite")
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"invite": inv, "link": link})
}

func (h *FamilyHandler) DeleteInvite(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.Service.DeleteInvite(middleware.Scope(c), id); err != nil {
		return httpx.Error(err, "failed to delete invite")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// LookupInvite is public: it shows the family name and role for an invite link.
func (h *FamilyHandler) LookupInvite(c *fiber.Ctx) error {
	inv, err := h.Service.LookupInvite(c.Params("token"))
	if err != nil {
		return fiber.NewError(fiber.StatusNotFound, services.ErrInviteInvalid.Error())
	}
	return c.JSON(fiber.Map{"family_name": inv.FamilyName, "role": inv.Role, "email": inv.Email, "expires_at": inv.ExpiresAt})
}

// AcceptInvite lets a logged-in user join the invite's family.
func (h *FamilyHandler) AcceptInvite(c *fiber.Ctx) error {
	if err := h.Service.AcceptInvite(middleware.Scope(c).UserID, c.Params("token")); err != nil {
		return familyError(err, "failed to accept invite")
	}
	return c.SendStatus(fiber.StatusNoContent)
}
