package services

import (
	"time"

	"familyjournal/backend/internal/models"
)

// AccessScope describes who makes a request: the user, the system role (admin/user),
// the family and the role inside that family. Every content query is limited to
// FamilyID. Writes on items of other authors need CanEditOthers.
type AccessScope struct {
	UserID     int64
	Role       string // system role: models.RoleAdmin or models.RoleUser
	FamilyID   int64
	MemberRole string // models.MemberOwner, ...
	Family     *models.Family
	Locale     string // UI language of the user: "de" or "en"
}

// Location returns the family timezone.
func (a AccessScope) Location() *time.Location {
	return a.Family.Location()
}

func NewAccessScope(userID int64, role string) AccessScope {
	return AccessScope{UserID: userID, Role: role}
}

// IsAdmin reports the system admin role. It does not grant access to family content.
func (a AccessScope) IsAdmin() bool {
	return a.Role == models.RoleAdmin
}

// CanEditOthers reports whether the member may change items created by other members.
func (a AccessScope) CanEditOthers() bool {
	return a.MemberRole == models.MemberOwner || a.MemberRole == models.MemberParent
}

// OwnerFilter returns nil when the member may edit items of everyone in the family,
// or the user ID when edits are limited to the member's own items.
func (a AccessScope) OwnerFilter() *int64 {
	if a.CanEditOthers() {
		return nil
	}
	id := a.UserID
	return &id
}
