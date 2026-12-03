package handlers

import (
	"errors"
	"log"
	"net/mail"
	"strings"

	"familyjournal/backend/internal/models"

	"familyjournal/backend/internal/middleware"
	"familyjournal/backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/session"
)

type AuthHandler struct {
	Service *services.Service
	Store   *session.Store
}

type authRequest struct {
	Email       string `json:"email"`
	Password    string `json:"password"`
	InviteToken string `json:"inviteToken"`
}

// profileResponse is the user plus family context the frontend needs on every page.
type profileResponse struct {
	*models.User
	Family       *models.Family `json:"family"`
	MemberRole   string         `json:"member_role"`
	Capabilities []string       `json:"capabilities"`
}

func (h *AuthHandler) Register(c *fiber.Ctx) error {
	var req authRequest
	if err := c.BodyParser(&req); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid payload")
	}
	user, err := h.Service.Register(req.Email, req.Password, req.InviteToken)
	if err != nil {
		return fiber.NewError(fiber.StatusBadRequest, err.Error())
	}
	if user.IsActive {
		// Invited users are active at once: log them in.
		if err := h.establishSession(c, user.ID, user.Role); err != nil {
			return err
		}
	}
	return c.JSON(user)
}

func (h *AuthHandler) Login(c *fiber.Ctx) error {
	var req authRequest
	if err := c.BodyParser(&req); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid payload")
	}
	user, err := h.Service.Authenticate(req.Email, req.Password)
	if err != nil {
		return fiber.NewError(fiber.StatusUnauthorized, err.Error())
	}
	if err := h.establishSession(c, user.ID, user.Role); err != nil {
		return err
	}
	return c.JSON(user)
}

func (h *AuthHandler) establishSession(c *fiber.Ctx, userID int64, role string) error {
	sess, err := h.Store.Get(c)
	if err != nil {
		log.Printf("session get error: %v", err)
		return fiber.NewError(fiber.StatusInternalServerError, "session error")
	}
	if err := sess.Regenerate(); err != nil {
		log.Printf("session regenerate error: %v", err)
		return fiber.NewError(fiber.StatusInternalServerError, "session error")
	}
	sess.Set("user_id", userID)
	sess.Set("role", role)
	if err := sess.Save(); err != nil {
		log.Printf("session save error: %v", err)
		return fiber.NewError(fiber.StatusInternalServerError, "session error")
	}
	return nil
}

func (h *AuthHandler) Logout(c *fiber.Ctx) error {
	sess, err := h.Store.Get(c)
	if err != nil {
		log.Printf("session get error: %v", err)
		return fiber.NewError(fiber.StatusInternalServerError, "session error")
	}
	if err := sess.Destroy(); err != nil {
		log.Printf("session destroy error: %v", err)
		return fiber.NewError(fiber.StatusInternalServerError, "session error")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *AuthHandler) Profile(c *fiber.Ctx) error {
	scope := middleware.Scope(c)
	user, err := h.Service.GetUserByID(scope.UserID)
	if err != nil {
		return fiber.NewError(fiber.StatusNotFound, "not found")
	}
	return c.JSON(profileResponse{
		User:         user,
		Family:       scope.Family,
		MemberRole:   scope.MemberRole,
		Capabilities: services.Capabilities(scope.MemberRole),
	})
}

func (h *AuthHandler) UpdateProfile(c *fiber.Ctx) error {
	userID, _, err := middleware.GetSessionUser(c, h.Store)
	if err != nil {
		return fiber.NewError(fiber.StatusUnauthorized, "unauthorized")
	}
	var req struct {
		Email           string  `json:"email"`
		CurrentPassword string  `json:"currentPassword"`
		NewPassword     string  `json:"newPassword"`
		DisplayName     *string `json:"display_name"`
		Locale          string  `json:"locale"`
	}
	if err := c.BodyParser(&req); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid payload")
	}
	if req.Email == "" && req.NewPassword == "" && req.DisplayName == nil && req.Locale == "" {
		return fiber.NewError(fiber.StatusBadRequest, "nothing to update")
	}
	if req.Email != "" {
		addr, err := mail.ParseAddress(strings.TrimSpace(req.Email))
		if err != nil {
			return fiber.NewError(fiber.StatusBadRequest, services.ErrInvalidEmail.Error())
		}
		if err := h.Service.UpdateUserProfile(userID, strings.ToLower(addr.Address)); err != nil {
			if errors.Is(err, models.ErrDuplicate) {
				return fiber.NewError(fiber.StatusConflict, services.ErrEmailTaken.Error())
			}
			log.Printf("update profile error: %v", err)
			return fiber.NewError(fiber.StatusInternalServerError, "failed to update profile")
		}
	}
	if req.DisplayName != nil || req.Locale != "" {
		current, err := h.Service.GetUserByID(userID)
		if err != nil {
			return fiber.NewError(fiber.StatusNotFound, "not found")
		}
		name := current.DisplayName
		if req.DisplayName != nil {
			name = req.DisplayName
		}
		locale := current.Locale
		if req.Locale != "" {
			locale = req.Locale
		}
		if err := h.Service.UpdatePreferences(userID, name, locale); err != nil {
			log.Printf("update preferences error: %v", err)
			return fiber.NewError(fiber.StatusInternalServerError, "failed to update profile")
		}
	}
	if req.NewPassword != "" {
		if req.CurrentPassword == "" {
			return fiber.NewError(fiber.StatusBadRequest, "currentPassword required")
		}
		if err := h.Service.ChangePassword(userID, req.CurrentPassword, req.NewPassword); err != nil {
			log.Printf("change password error: %v", err)
			if errors.Is(err, services.ErrInvalidCredentials) {
				return fiber.NewError(fiber.StatusUnauthorized, "invalid credentials")
			}
			if errors.Is(err, services.ErrInvalidPassword) {
				return fiber.NewError(fiber.StatusBadRequest, err.Error())
			}
			return fiber.NewError(fiber.StatusInternalServerError, "failed to change password")
		}
	}
	user, err := h.Service.GetUserByID(userID)
	if err != nil {
		log.Printf("get profile error: %v", err)
		return fiber.NewError(fiber.StatusNotFound, "not found")
	}
	return c.JSON(user)
}
