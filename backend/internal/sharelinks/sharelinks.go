// Package sharelinks manages public, token-based links to single objects (for example a
// wishlist that grandparents can tick without an account).
//
// A feature registers a Resolver for its target type. The public routes
// GET /api/v1/public/share/:token and POST /api/v1/public/share/:token/action
// call the resolver after the token was checked.
package sharelinks

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"
)

var ErrNotFound = errors.New("share link not found")

// Link is a stored share link.
type Link struct {
	ID         int64      `db:"id" json:"id"`
	FamilyID   int64      `db:"family_id" json:"family_id"`
	TargetType string     `db:"target_type" json:"target_type"`
	TargetID   int64      `db:"target_id" json:"target_id"`
	TokenHash  string     `db:"token_hash" json:"-"`
	Permission string     `db:"permission" json:"permission"`
	ExpiresAt  *time.Time `db:"expires_at" json:"expires_at"`
	RevokedAt  *time.Time `db:"revoked_at" json:"revoked_at"`
	CreatedAt  time.Time  `db:"created_at" json:"created_at"`
}

// Resolver returns the public view of a target and executes public actions.
type Resolver interface {
	// Owns reports whether the target exists in the family and the member may share it.
	Owns(familyID, targetID int64) bool
	// View returns the JSON-serialisable public representation.
	View(link Link) (any, error)
	// Action runs a public action (e.g. tick an item). body is the raw JSON body.
	// Only called when link.Permission == "check".
	Action(link Link, body []byte) (any, error)
}

// Service stores share links.
type Service struct {
	DB        *sqlx.DB
	BaseURL   string
	mu        sync.RWMutex
	resolvers map[string]Resolver
}

// RegisterResolver connects a target type with its resolver.
func (s *Service) RegisterResolver(targetType string, r Resolver) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.resolvers == nil {
		s.resolvers = map[string]Resolver{}
	}
	s.resolvers[targetType] = r
}

// Resolver returns the resolver of a target type.
func (s *Service) Resolver(targetType string) (Resolver, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.resolvers[targetType]
	return r, ok
}

func hash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Create stores a new link and returns it with its public URL (the token is not stored).
func (s *Service) Create(familyID int64, targetType string, targetID int64, permission string, expiresAt *time.Time, userID int64) (*Link, string, error) {
	if permission != "check" {
		permission = "read"
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return nil, "", err
	}
	token := hex.EncodeToString(b)
	res, err := s.DB.Exec(`INSERT INTO share_links (family_id, target_type, target_id, token_hash, permission, expires_at, created_by_user_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP())`, familyID, targetType, targetID, hash(token), permission, expiresAt, userID)
	if err != nil {
		return nil, "", err
	}
	id, _ := res.LastInsertId()
	var l Link
	if err := s.DB.Get(&l, `SELECT id, family_id, target_type, target_id, token_hash, permission, expires_at, revoked_at, created_at FROM share_links WHERE id = ?`, id); err != nil {
		return nil, "", err
	}
	return &l, s.BaseURL + "/s/" + token, nil
}

// List returns the active links of a target.
func (s *Service) List(familyID int64, targetType string, targetID int64) ([]Link, error) {
	out := []Link{}
	err := s.DB.Select(&out, `SELECT id, family_id, target_type, target_id, token_hash, permission, expires_at, revoked_at, created_at
		FROM share_links WHERE family_id = ? AND target_type = ? AND target_id = ? AND revoked_at IS NULL
		AND (expires_at IS NULL OR expires_at >= UTC_TIMESTAMP(6)) ORDER BY created_at DESC`, familyID, targetType, targetID)
	return out, err
}

// Revoke disables a link.
func (s *Service) Revoke(familyID, id int64) error {
	_, err := s.DB.Exec(`UPDATE share_links SET revoked_at = UTC_TIMESTAMP() WHERE id = ? AND family_id = ?`, id, familyID)
	return err
}

// Lookup finds an active link by its token.
func (s *Service) Lookup(token string) (*Link, error) {
	if len(token) < 20 || len(token) > 100 {
		return nil, ErrNotFound
	}
	var l Link
	err := s.DB.Get(&l, `SELECT id, family_id, target_type, target_id, token_hash, permission, expires_at, revoked_at, created_at
		FROM share_links WHERE token_hash = ?`, hash(token))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if l.RevokedAt != nil || (l.ExpiresAt != nil && time.Now().UTC().After(*l.ExpiresAt)) {
		return nil, ErrNotFound
	}
	return &l, nil
}
