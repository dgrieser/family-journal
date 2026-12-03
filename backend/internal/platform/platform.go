// Package platform bundles the shared services that feature packages use.
//
// Every feature package under internal/features exposes
//
//	func Register(d *platform.Deps)
//
// and adds its routes to d.API (session + family scope already checked; use
// middleware.Scope(c) to get the services.AccessScope) and, for token-based public
// endpoints, to d.Public (no session). Background jobs go to d.Scheduler.
package platform

import (
	"errors"
	"fmt"
	"time"

	"familyjournal/backend/internal/config"
	"familyjournal/backend/internal/files"
	"familyjournal/backend/internal/llm"
	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/notify"
	"familyjournal/backend/internal/scheduler"
	"familyjournal/backend/internal/services"
	"familyjournal/backend/internal/sharelinks"

	"github.com/gofiber/fiber/v2"
	"github.com/jmoiron/sqlx"
)

// AIRateLimitPerHour caps LLM calls per family and hour.
const AIRateLimitPerHour = 60

var (
	// ErrAIUnavailable means no LLM is configured on the server.
	ErrAIUnavailable = errors.New("AI features are not configured on this server")
	// ErrAIDisabled means the family has not enabled AI features.
	ErrAIDisabled = errors.New("AI features are disabled for this family")
	// ErrAIRateLimited means the family used up its hourly AI budget.
	ErrAIRateLimited = errors.New("AI rate limit reached, try again later")
)

// Deps is passed to every feature's Register function.
type Deps struct {
	DB        *sqlx.DB
	Config    config.Config
	Service   *services.Service
	Files     *files.Service
	Notify    *notify.Service
	Scheduler *scheduler.Scheduler
	Share     *sharelinks.Service
	LLM       *llm.Client

	// API registers routes below /api/v1 behind RequireAuth.
	API *Router
	// Public registers routes below /api/v1/public without authentication (tokens only).
	Public *Router
}

// AI returns the LLM client if the server has one, the family enabled it, the member
// may use it and the hourly budget is not used up.
func (d *Deps) AI(scope services.AccessScope) (*llm.Client, error) {
	if d.LLM == nil || !d.LLM.Configured() {
		return nil, ErrAIUnavailable
	}
	if scope.Family == nil || !scope.Family.LLMEnabled {
		return nil, ErrAIDisabled
	}
	if !scope.Can(services.CapAI) {
		return nil, services.ErrPermission
	}
	if err := d.reserveAI(scope); err != nil {
		return nil, err
	}
	return d.LLM, nil
}

// reserveAI counts the hourly budget and stores a pending usage row in one transaction
// (the family row is locked), so concurrent requests cannot exceed the limit. The consent
// is checked again under the lock, so a request that started before AI was disabled in
// the family settings does not reach the provider. RecordAI
// completes the reservation; unfinished reservations keep counting for an hour.
func (d *Deps) reserveAI(scope services.AccessScope) error {
	tx, err := d.DB.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var enabled bool
	if err := tx.Get(&enabled, `SELECT llm_enabled FROM families WHERE id = ? FOR UPDATE`, scope.FamilyID); err != nil {
		return err
	}
	if !enabled {
		return ErrAIDisabled
	}
	var n int
	if err := tx.Get(&n, `SELECT COUNT(*) FROM llm_usage WHERE family_id = ? AND created_at > ?`, scope.FamilyID, time.Now().UTC().Add(-time.Hour)); err != nil {
		return err
	}
	if n >= AIRateLimitPerHour {
		return ErrAIRateLimited
	}
	if _, err := tx.Exec(`INSERT INTO llm_usage (family_id, user_id, purpose, success, created_at) VALUES (?, ?, 'pending', FALSE, UTC_TIMESTAMP())`,
		scope.FamilyID, scope.UserID); err != nil {
		return err
	}
	return tx.Commit()
}

// RecordAI completes the newest pending reservation of the user with the call result
// (no content is stored), or adds a row when there is none.
func (d *Deps) RecordAI(scope services.AccessScope, purpose string, usage llm.Usage, callErr error) {
	res, err := d.DB.Exec(`UPDATE llm_usage SET purpose = ?, input_tokens = ?, output_tokens = ?, success = ?
		WHERE family_id = ? AND user_id = ? AND purpose = 'pending' ORDER BY id DESC LIMIT 1`,
		purpose, usage.InputTokens, usage.OutputTokens, callErr == nil, scope.FamilyID, scope.UserID)
	if err == nil {
		if n, _ := res.RowsAffected(); n > 0 {
			return
		}
	}
	_, _ = d.DB.Exec(`INSERT INTO llm_usage (family_id, user_id, purpose, input_tokens, output_tokens, success, created_at)
		VALUES (?, ?, ?, ?, ?, ?, UTC_TIMESTAMP())`, scope.FamilyID, scope.UserID, purpose, usage.InputTokens, usage.OutputTokens, callErr == nil)
}

// AIError maps AI availability errors to HTTP errors (503 / 403 / 429). Other errors
// are returned unchanged.
func AIError(err error) error {
	switch {
	case errors.Is(err, ErrAIUnavailable):
		return fiber.NewError(fiber.StatusServiceUnavailable, err.Error())
	case errors.Is(err, ErrAIDisabled):
		return fiber.NewError(fiber.StatusForbidden, err.Error())
	case errors.Is(err, ErrAIRateLimited):
		return fiber.NewError(fiber.StatusTooManyRequests, err.Error())
	case errors.Is(err, llm.ErrNotConfigured):
		return fiber.NewError(fiber.StatusServiceUnavailable, ErrAIUnavailable.Error())
	}
	return err
}

// Members lists the active members of a family.
func (d *Deps) Members(familyID int64) ([]models.FamilyMember, error) {
	return d.Service.Families.ListMembers(familyID)
}

// MemberUserIDs returns the user IDs of members whose role is in roles (all if empty).
func (d *Deps) MemberUserIDs(familyID int64, roles ...string) ([]int64, error) {
	members, err := d.Members(familyID)
	if err != nil {
		return nil, err
	}
	var out []int64
	for _, m := range members {
		if len(roles) == 0 {
			out = append(out, m.UserID)
			continue
		}
		for _, r := range roles {
			if m.Role == r {
				out = append(out, m.UserID)
				break
			}
		}
	}
	return out, nil
}

// Family loads a family by ID (for background jobs that have no scope).
func (d *Deps) Family(id int64) (*models.Family, error) {
	return d.Service.Families.GetFamily(id)
}

// ScopeFor builds a scope for a user in background jobs.
func (d *Deps) ScopeFor(userID int64) (services.AccessScope, error) {
	u, err := d.Service.GetUserByID(userID)
	if err != nil {
		return services.AccessScope{}, fmt.Errorf("load user %d: %w", userID, err)
	}
	return d.Service.ResolveScope(u)
}
