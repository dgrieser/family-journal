package models

import (
	"errors"
	"time"
)

// ErrLastOwner is returned when a change would leave a family without an owner.
var ErrLastOwner = errors.New("the last owner cannot be removed or demoted")

// Member roles inside a family.
const (
	MemberOwner     = "owner"
	MemberParent    = "parent"
	MemberCaregiver = "caregiver"
	MemberViewer    = "viewer"
)

// ValidMemberRole reports whether role is a known family member role.
func ValidMemberRole(role string) bool {
	switch role {
	case MemberOwner, MemberParent, MemberCaregiver, MemberViewer:
		return true
	}
	return false
}

type Family struct {
	ID          int64     `db:"id" json:"id"`
	Name        string    `db:"name" json:"name"`
	Timezone    string    `db:"timezone" json:"timezone"`
	Currency    string    `db:"currency" json:"currency"`
	Country     string    `db:"country" json:"country"`
	Subdivision *string   `db:"subdivision" json:"subdivision"`
	LLMEnabled  bool      `db:"llm_enabled" json:"llm_enabled"`
	CreatedAt   time.Time `db:"created_at" json:"created_at"`
	UpdatedAt   time.Time `db:"updated_at" json:"updated_at"`
}

// Location returns the family timezone, falling back to Europe/Berlin and then UTC.
func (f *Family) Location() *time.Location {
	if f != nil && f.Timezone != "" {
		if loc, err := time.LoadLocation(f.Timezone); err == nil {
			return loc
		}
	}
	if loc, err := time.LoadLocation("Europe/Berlin"); err == nil {
		return loc
	}
	return time.UTC
}

type FamilyMember struct {
	ID           int64     `db:"id" json:"id"`
	FamilyID     int64     `db:"family_id" json:"family_id"`
	UserID       int64     `db:"user_id" json:"user_id"`
	Role         string    `db:"role" json:"role"`
	Relationship *string   `db:"relationship" json:"relationship"`
	Email        string    `db:"email" json:"email"`
	DisplayName  *string   `db:"display_name" json:"display_name"`
	CreatedAt    time.Time `db:"created_at" json:"created_at"`
	UpdatedAt    time.Time `db:"updated_at" json:"updated_at"`
}

// Name returns the display name or, if unset, the email address.
func (m FamilyMember) Name() string {
	if m.DisplayName != nil && *m.DisplayName != "" {
		return *m.DisplayName
	}
	return m.Email
}

type FamilyInvite struct {
	ID               int64      `db:"id" json:"id"`
	FamilyID         int64      `db:"family_id" json:"family_id"`
	Email            string     `db:"email" json:"email"`
	Role             string     `db:"role" json:"role"`
	Relationship     *string    `db:"relationship" json:"relationship"`
	TokenHash        string     `db:"token_hash" json:"-"`
	InvitedByUserID  *int64     `db:"invited_by_user_id" json:"invited_by_user_id"`
	ExpiresAt        time.Time  `db:"expires_at" json:"expires_at"`
	AcceptedAt       *time.Time `db:"accepted_at" json:"accepted_at"`
	AcceptedByUserID *int64     `db:"accepted_by_user_id" json:"accepted_by_user_id"`
	CreatedAt        time.Time  `db:"created_at" json:"created_at"`
	FamilyName       string     `db:"family_name" json:"family_name,omitempty"`
}

// DefaultHashtags are created for every new family. They are ordinary, editable tags.
var DefaultHashtags = []string{
	"Arzt", "Therapie", "Medikation", "Schule", "Kita", "Uebergabe",
	"Krankheit", "Vorfall", "Termin", "Pflegekasse", "Jugendamt", "Entwicklung",
}
