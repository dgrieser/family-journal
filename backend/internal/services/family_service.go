package services

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"log"
	"net/mail"
	"strings"
	"time"

	"familyjournal/backend/internal/email"
	"familyjournal/backend/internal/models"
)

var (
	ErrInviteInvalid  = errors.New("invitation is invalid or expired")
	ErrInviteEmail    = errors.New("this invitation is for another e-mail address")
	ErrLastOwner      = models.ErrLastOwner
	ErrAlreadyMember  = errors.New("you already belong to a family with content or other members")
	ErrInvalidTZ      = errors.New("invalid timezone")
	ErrInvalidCurency = errors.New("invalid currency")
)

// InviteTTL is how long an invitation link stays valid.
const InviteTTL = 7 * 24 * time.Hour

// HashToken returns the hex SHA-256 of a token. Only hashes are stored.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// NewToken returns a random URL-safe token (hex, 32 bytes of entropy).
func NewToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// ResolveScope loads the family membership of a user. A user without a family gets
// a new family with the user as owner.
func (s *Service) ResolveScope(user *models.User) (AccessScope, error) {
	scope := AccessScope{UserID: user.ID, Role: user.Role, Locale: user.Locale}
	member, err := s.Families.GetMembershipByUser(user.ID)
	if errors.Is(err, sql.ErrNoRows) {
		name := "Familie"
		if user.DisplayName != nil && *user.DisplayName != "" {
			name = "Familie " + *user.DisplayName
		}
		if r := []rune(name); len(r) > 120 {
			name = string(r[:120])
		}
		if _, err := s.Families.CreateFamilyWithOwner(name, user.ID); err != nil && !errors.Is(err, models.ErrDuplicate) {
			return scope, err
		}
		member, err = s.Families.GetMembershipByUser(user.ID)
	}
	if err != nil {
		return scope, err
	}
	family, err := s.Families.GetFamily(member.FamilyID)
	if err != nil {
		return scope, err
	}
	scope.FamilyID = member.FamilyID
	scope.MemberRole = member.Role
	scope.Family = family
	return scope, nil
}

func (s *Service) ListMembers(scope AccessScope) ([]models.FamilyMember, error) {
	members, err := s.Families.ListMembers(scope.FamilyID)
	return ensureSlice(members), err
}

// FamilyUpdate holds editable family settings. Nil fields stay unchanged.
type FamilyUpdate struct {
	Name        *string `json:"name"`
	Timezone    *string `json:"timezone"`
	Currency    *string `json:"currency"`
	Country     *string `json:"country"`
	Subdivision *string `json:"subdivision"`
	LLMEnabled  *bool   `json:"llm_enabled"`
}

func (s *Service) UpdateFamily(scope AccessScope, upd FamilyUpdate) (*models.Family, error) {
	if err := scope.Require(CapFamilyManage); err != nil {
		return nil, err
	}
	f, err := s.Families.GetFamily(scope.FamilyID)
	if err != nil {
		return nil, err
	}
	if upd.Name != nil && strings.TrimSpace(*upd.Name) != "" {
		f.Name = strings.TrimSpace(*upd.Name)
	}
	if upd.Timezone != nil {
		// "Local" is the server zone and unknown to browsers.
		if _, err := time.LoadLocation(*upd.Timezone); err != nil || *upd.Timezone == "" || *upd.Timezone == "Local" {
			return nil, ErrInvalidTZ
		}
		f.Timezone = *upd.Timezone
	}
	if upd.Currency != nil {
		c := strings.ToUpper(strings.TrimSpace(*upd.Currency))
		if len(c) != 3 || strings.Trim(c, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
			return nil, ErrInvalidCurency
		}
		f.Currency = c
	}
	if upd.Country != nil && len(strings.TrimSpace(*upd.Country)) == 2 {
		f.Country = strings.ToUpper(strings.TrimSpace(*upd.Country))
	}
	if upd.Subdivision != nil {
		sub := strings.ToUpper(strings.TrimSpace(*upd.Subdivision))
		if sub == "" {
			f.Subdivision = nil
		} else {
			f.Subdivision = &sub
		}
	}
	if upd.LLMEnabled != nil {
		f.LLMEnabled = *upd.LLMEnabled
	}
	if err := s.Families.UpdateFamily(f); err != nil {
		return nil, err
	}
	return s.Families.GetFamily(f.ID)
}

func (s *Service) UpdateMember(scope AccessScope, memberID int64, role string, relationship *string) error {
	if err := scope.Require(CapFamilyManage); err != nil {
		return err
	}
	if !models.ValidMemberRole(role) {
		return errors.New("invalid role")
	}
	m, err := s.Families.GetMember(scope.FamilyID, memberID)
	if err != nil {
		return err
	}
	if m.Role == models.MemberOwner && role != models.MemberOwner {
		n, err := s.Families.CountOtherActiveOwners(scope.FamilyID, memberID)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrLastOwner
		}
	}
	return s.Families.UpdateMember(scope.FamilyID, memberID, role, relationship)
}

func (s *Service) RemoveMember(scope AccessScope, memberID int64) error {
	m, err := s.Families.GetMember(scope.FamilyID, memberID)
	if err != nil {
		return err
	}
	// Members may leave on their own; removing others needs family.manage.
	if m.UserID != scope.UserID {
		if err := scope.Require(CapFamilyManage); err != nil {
			return err
		}
	}
	if m.Role == models.MemberOwner {
		n, err := s.Families.CountOtherActiveOwners(scope.FamilyID, memberID)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrLastOwner
		}
	}
	return s.Families.RemoveMember(scope.FamilyID, memberID)
}

// CreateInvite stores an invitation and emails the link. The returned token appears
// only here; the link is also returned so the inviter can share it by other means.
func (s *Service) CreateInvite(scope AccessScope, emailAddr, role string, relationship *string, baseURL string) (*models.FamilyInvite, string, error) {
	if err := scope.Require(CapFamilyInvite); err != nil {
		return nil, "", err
	}
	if !models.ValidMemberRole(role) {
		return nil, "", errors.New("invalid role")
	}
	// Only owners may invite new owners.
	if role == models.MemberOwner && scope.MemberRole != models.MemberOwner {
		return nil, "", ErrPermission
	}
	emailAddr = strings.ToLower(strings.TrimSpace(emailAddr))
	if addr, err := mail.ParseAddress(emailAddr); err != nil || addr.Address != emailAddr {
		return nil, "", ErrInvalidEmail
	}
	token, err := NewToken()
	if err != nil {
		return nil, "", err
	}
	inviter := scope.UserID
	inv := &models.FamilyInvite{
		FamilyID:        scope.FamilyID,
		Email:           emailAddr,
		Role:            role,
		Relationship:    relationship,
		TokenHash:       HashToken(token),
		InvitedByUserID: &inviter,
		ExpiresAt:       time.Now().UTC().Add(InviteTTL),
	}
	if err := s.Families.CreateInvite(inv); err != nil {
		return nil, "", err
	}
	link := strings.TrimRight(baseURL, "/") + "/invite/" + token
	inviterName := "A family member"
	if u, err := s.Users.GetUserByID(scope.UserID); err == nil {
		inviterName = u.Email
		if u.DisplayName != nil && *u.DisplayName != "" {
			inviterName = *u.DisplayName
		}
	}
	familyName := ""
	if scope.Family != nil {
		familyName = scope.Family.Name
	}
	go func() {
		if err := email.SendFamilyInvite(s.Email, emailAddr, familyName, inviterName, link); err != nil {
			log.Printf("email: family invite to %s: %v", emailAddr, err)
		}
	}()
	return inv, link, nil
}

func (s *Service) ListInvites(scope AccessScope) ([]models.FamilyInvite, error) {
	if err := scope.Require(CapFamilyInvite); err != nil {
		return nil, err
	}
	invites, err := s.Families.ListOpenInvites(scope.FamilyID)
	return ensureSlice(invites), err
}

func (s *Service) DeleteInvite(scope AccessScope, inviteID int64) error {
	if err := scope.Require(CapFamilyInvite); err != nil {
		return err
	}
	return s.Families.DeleteInvite(scope.FamilyID, inviteID)
}

// LookupInvite returns an open invitation for a token.
func (s *Service) LookupInvite(token string) (*models.FamilyInvite, error) {
	inv, err := s.Families.GetInviteByTokenHash(HashToken(token))
	if err != nil {
		return nil, ErrInviteInvalid
	}
	if inv.AcceptedAt != nil || time.Now().UTC().After(inv.ExpiresAt) {
		return nil, ErrInviteInvalid
	}
	return inv, nil
}

// AcceptInvite adds the user to the invite's family.
func (s *Service) AcceptInvite(userID int64, token string) error {
	return s.acceptInvite(userID, token, false)
}

// acceptInvite adds the user to the invite's family; activate also activates the
// account in the same transaction.
func (s *Service) acceptInvite(userID int64, token string, activate bool) error {
	inv, err := s.LookupInvite(token)
	if err != nil {
		return err
	}
	user, err := s.Users.GetUserByID(userID)
	if err != nil {
		return err
	}
	if !inviteMatches(inv, user.Email) {
		return ErrInviteEmail
	}
	if err := s.Families.AcceptInvite(inv.ID, inv.FamilyID, userID, inv.Role, inv.Relationship, activate); err != nil {
		if errors.Is(err, models.ErrDuplicate) {
			return ErrAlreadyMember
		}
		if errors.Is(err, models.ErrForbidden) {
			return ErrInviteInvalid
		}
		return err
	}
	return nil
}

// inviteMatches reports whether the invitation was sent to this e-mail address.
func inviteMatches(inv *models.FamilyInvite, email string) bool {
	return strings.EqualFold(strings.TrimSpace(inv.Email), strings.TrimSpace(email))
}
