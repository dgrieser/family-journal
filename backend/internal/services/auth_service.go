package services

import (
	"errors"
	"log"
	"net/mail"
	"strings"

	"familyjournal/backend/internal/email"
	"familyjournal/backend/internal/models"
	"golang.org/x/crypto/bcrypt"
)

// Register creates a user. Without an invitation the account waits for admin approval.
// With a valid invitation token the account is active at once and joins that family.
func (s *Service) Register(userEmail, password, inviteToken string) (*models.User, error) {
	userEmail = strings.ToLower(strings.TrimSpace(userEmail))
	addr, err := mail.ParseAddress(userEmail)
	if err != nil || addr.Address != userEmail {
		return nil, ErrInvalidEmail
	}

	if len(password) < 6 || len(password) > 72 {
		return nil, ErrInvalidPassword
	}
	var invite *models.FamilyInvite
	if inviteToken != "" {
		inv, err := s.LookupInvite(inviteToken)
		if err != nil {
			return nil, err
		}
		if !inviteMatches(inv, userEmail) {
			return nil, ErrInviteEmail
		}
		invite = inv
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	user := &models.User{
		Email:    userEmail,
		Password: string(hash),
		Role:     models.RoleUser,
		// Invited accounts become active together with the accepted invitation (one
		// transaction), so a failed acceptance never leaves a usable account behind.
		IsActive: false,
	}
	if err := s.Users.CreateUser(user); err != nil {
		if errors.Is(err, models.ErrDuplicate) {
			return nil, ErrEmailTaken
		}
		return nil, err
	}

	if invite != nil {
		if err := s.acceptInvite(user.ID, inviteToken, true); err != nil {
			// Do not leave an active account behind that skipped admin approval.
			if delErr := s.Users.DeleteUser(user.ID); delErr != nil {
				log.Printf("register: rollback of user %d failed: %v", user.ID, delErr)
			}
			return nil, err
		}
		user.IsActive = true
		return user, nil
	}

	go func() {
		if err := email.SendRegistrationPending(s.Email, user.Email); err != nil {
			log.Printf("email: registration pending to %s: %v", user.Email, err)
		}
	}()

	if adminEmails, err := s.Users.GetAdminEmails(); err != nil {
		log.Printf("register: failed to get admin emails for notification: %v", err)
	} else {
		go func() {
			if err := email.SendNewUserNotification(s.Email, adminEmails, user.Email); err != nil {
				log.Printf("email: new user notification: %v", err)
			}
		}()
	}

	return user, nil
}

func (s *Service) Authenticate(userEmail, password string) (*models.User, error) {
	user, err := s.Users.GetUserByEmail(userEmail)
	if err != nil {
		return nil, ErrInvalidCredentials
	}
	if !user.IsActive {
		return nil, ErrInactiveUser
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(password)); err != nil {
		return nil, ErrInvalidCredentials
	}
	return user, nil
}
