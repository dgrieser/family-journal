package repositories

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"familyjournal/backend/internal/models"

	"github.com/jmoiron/sqlx"
)

const familyColumns = `id, name, timezone, currency, country, subdivision, llm_enabled, created_at, updated_at`

const memberSelect = `SELECT fm.id, fm.family_id, fm.user_id, fm.role, fm.relationship, u.email, u.display_name, fm.created_at, fm.updated_at
	FROM family_members fm JOIN users u ON u.id = fm.user_id`

// CreateFamilyWithOwner creates a family, adds the owner and the default tags in one transaction.
func (r *Repository) CreateFamilyWithOwner(name string, ownerID int64) (*models.Family, error) {
	tx, err := r.DB.Beginx()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO families (name, created_at, updated_at) VALUES (?, NOW(), NOW())`, name)
	if err != nil {
		return nil, err
	}
	familyID, err := lastInsertID(res)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`INSERT INTO family_members (family_id, user_id, role, created_at, updated_at) VALUES (?, ?, 'owner', NOW(), NOW())`, familyID, ownerID); err != nil {
		if isDuplicateKeyError(err) {
			return nil, models.ErrDuplicate
		}
		return nil, err
	}
	for _, tag := range models.DefaultHashtags {
		if _, err := tx.Exec(`INSERT IGNORE INTO hashtags (family_id, name, name_lower, created_at) VALUES (?, ?, ?, NOW())`, familyID, tag, strings.ToLower(tag)); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return r.GetFamily(familyID)
}

func (r *Repository) GetFamily(id int64) (*models.Family, error) {
	var f models.Family
	if err := r.DB.Get(&f, `SELECT `+familyColumns+` FROM families WHERE id = ?`, id); err != nil {
		return nil, err
	}
	return &f, nil
}

// UpdateFamily saves the settings. When the timezone changes, all-day events and their
// exceptions are moved so they keep their calendar dates (they are stored as midnight
// UTC instants of the family timezone).
func (r *Repository) UpdateFamily(f *models.Family) error {
	// The family row stays locked until commit, so concurrent timezone changes each
	// rebase from the zone the other one stored.
	tx, err := r.DB.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var oldTZ string
	if err := tx.Get(&oldTZ, `SELECT timezone FROM families WHERE id = ? FOR UPDATE`, f.ID); err != nil {
		return err
	}
	if err := r.updateFamilyRow(tx, f); err != nil {
		return err
	}
	oldLoc, err1 := time.LoadLocation(oldTZ)
	newLoc, err2 := time.LoadLocation(f.Timezone)
	if oldTZ == f.Timezone || err1 != nil || err2 != nil {
		return tx.Commit()
	}
	// Timed series without their own zone repeat in the family zone. Pin them to the old
	// zone, so occurrences and their stored exceptions keep matching.
	if _, err := tx.Exec(`UPDATE events SET rrule_tz = ?
		WHERE family_id = ? AND all_day = FALSE AND rrule IS NOT NULL AND rrule_tz IS NULL`, oldTZ, f.ID); err != nil {
		return err
	}
	rebase := func(t time.Time) time.Time {
		l := t.In(oldLoc)
		return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, newLoc).UTC()
	}
	var events []struct {
		ID     int64     `db:"id"`
		Starts time.Time `db:"starts_at"`
		Ends   time.Time `db:"ends_at"`
		RRule  *string   `db:"rrule"`
	}
	if err := tx.Select(&events, `SELECT id, starts_at, ends_at, rrule FROM events WHERE family_id = ? AND all_day = TRUE FOR UPDATE`, f.ID); err != nil {
		return err
	}
	for _, e := range events {
		rrule := e.RRule
		if rrule != nil {
			v := rebaseUntil(*rrule, oldLoc, newLoc)
			rrule = &v
		}
		if _, err := tx.Exec(`UPDATE events SET starts_at = ?, ends_at = ?, rrule = ? WHERE id = ?`, rebase(e.Starts), rebase(e.Ends), rrule, e.ID); err != nil {
			return err
		}
	}
	var excs []struct {
		ID     int64      `db:"id"`
		Orig   time.Time  `db:"original_start"`
		Starts *time.Time `db:"starts_at"`
		Ends   *time.Time `db:"ends_at"`
	}
	if err := tx.Select(&excs, `SELECT x.id, x.original_start, x.starts_at, x.ends_at FROM event_exceptions x
		JOIN events e ON e.id = x.event_id WHERE e.family_id = ? AND e.all_day = TRUE FOR UPDATE`, f.ID); err != nil {
		return err
	}
	// Two phases: unique temporary keys first, so rebasing adjacent exceptions never
	// collides with the unique (event_id, original_start) key.
	for _, x := range excs {
		if _, err := tx.Exec(`UPDATE event_exceptions SET original_start = DATE_ADD('1000-01-01', INTERVAL id SECOND) WHERE id = ?`, x.ID); err != nil {
			return err
		}
	}
	for _, x := range excs {
		var starts, ends *time.Time
		if x.Starts != nil {
			v := rebase(*x.Starts)
			starts = &v
		}
		if x.Ends != nil {
			v := rebase(*x.Ends)
			ends = &v
		}
		if _, err := tx.Exec(`UPDATE event_exceptions SET original_start = ?, starts_at = ?, ends_at = ? WHERE id = ?`, rebase(x.Orig), starts, ends, x.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *Repository) updateFamilyRow(db sqlx.Execer, f *models.Family) error {
	_, err := db.Exec(`UPDATE families SET name = ?, timezone = ?, currency = ?, country = ?, subdivision = ?, llm_enabled = ?, updated_at = NOW() WHERE id = ?`,
		f.Name, f.Timezone, f.Currency, f.Country, f.Subdivision, f.LLMEnabled, f.ID)
	return err
}

func (r *Repository) GetMembershipByUser(userID int64) (*models.FamilyMember, error) {
	var m models.FamilyMember
	if err := r.DB.Get(&m, memberSelect+` WHERE fm.user_id = ?`, userID); err != nil {
		return nil, err
	}
	return &m, nil
}

func (r *Repository) GetMember(familyID, memberID int64) (*models.FamilyMember, error) {
	var m models.FamilyMember
	if err := r.DB.Get(&m, memberSelect+` WHERE fm.family_id = ? AND fm.id = ?`, familyID, memberID); err != nil {
		return nil, err
	}
	return &m, nil
}

func (r *Repository) ListMembers(familyID int64) ([]models.FamilyMember, error) {
	var members []models.FamilyMember
	if err := r.DB.Select(&members, memberSelect+` WHERE fm.family_id = ? AND u.active = TRUE ORDER BY FIELD(fm.role,'owner','parent','caregiver','viewer'), u.email`, familyID); err != nil {
		return nil, err
	}
	return members, nil
}

func (r *Repository) AddMember(familyID, userID int64, role string, relationship *string) error {
	_, err := r.DB.Exec(`INSERT INTO family_members (family_id, user_id, role, relationship, created_at, updated_at) VALUES (?, ?, ?, ?, NOW(), NOW())`,
		familyID, userID, role, relationship)
	if isDuplicateKeyError(err) {
		return models.ErrDuplicate
	}
	return err
}

// UpdateMember changes role and relationship. The family row is locked so that the
// last-owner check and the change happen atomically.
func (r *Repository) UpdateMember(familyID, memberID int64, role string, relationship *string) error {
	return r.withOwnerGuard(familyID, memberID, role != models.MemberOwner, func(tx *sqlx.Tx) error {
		_, err := tx.Exec(`UPDATE family_members SET role = ?, relationship = ?, updated_at = NOW() WHERE family_id = ? AND id = ?`,
			role, relationship, familyID, memberID)
		return err
	})
}

// RemoveMember deletes a membership, refusing to remove the last owner.
func (r *Repository) RemoveMember(familyID, memberID int64) error {
	return r.withOwnerGuard(familyID, memberID, true, func(tx *sqlx.Tx) error {
		// Open invitations to the removed member's address would let them rejoin.
		if _, err := tx.Exec(`DELETE i FROM family_invites i
			JOIN family_members fm ON fm.family_id = i.family_id
			JOIN users u ON u.id = fm.user_id
			WHERE fm.family_id = ? AND fm.id = ? AND i.accepted_at IS NULL
			AND BINARY LOWER(TRIM(i.email)) = BINARY LOWER(TRIM(u.email))`, familyID, memberID); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM family_members WHERE family_id = ? AND id = ?`, familyID, memberID)
		return err
	})
}

// withOwnerGuard locks the family, and when the member is an owner who loses that role,
// checks that another owner remains before running change.
func (r *Repository) withOwnerGuard(familyID, memberID int64, losesOwner bool, change func(*sqlx.Tx) error) error {
	tx, err := r.DB.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var locked int64
	if err := tx.Get(&locked, `SELECT id FROM families WHERE id = ? FOR UPDATE`, familyID); err != nil {
		return err
	}
	var role string
	if err := tx.Get(&role, `SELECT role FROM family_members WHERE family_id = ? AND id = ?`, familyID, memberID); err != nil {
		return err
	}
	if role == models.MemberOwner && losesOwner {
		var owners int
		if err := tx.Get(&owners, `SELECT COUNT(*) FROM family_members fm JOIN users u ON u.id = fm.user_id
			WHERE fm.family_id = ? AND fm.id <> ? AND fm.role = 'owner' AND u.active = TRUE`, familyID, memberID); err != nil {
			return err
		}
		if owners == 0 {
			return models.ErrLastOwner
		}
	}
	if err := change(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// CountOtherActiveOwners counts owners other than the member whose account is active.
func (r *Repository) CountOtherActiveOwners(familyID, memberID int64) (int, error) {
	var n int
	err := r.DB.Get(&n, `SELECT COUNT(*) FROM family_members fm JOIN users u ON u.id = fm.user_id
		WHERE fm.family_id = ? AND fm.id <> ? AND fm.role = 'owner' AND u.active = TRUE`, familyID, memberID)
	return n, err
}

func (r *Repository) CreateInvite(inv *models.FamilyInvite) error {
	res, err := r.DB.Exec(`INSERT INTO family_invites (family_id, email, role, relationship, token_hash, invited_by_user_id, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, NOW())`, inv.FamilyID, inv.Email, inv.Role, inv.Relationship, inv.TokenHash, inv.InvitedByUserID, inv.ExpiresAt)
	if err != nil {
		return err
	}
	inv.ID, err = lastInsertID(res)
	return err
}

func (r *Repository) ListOpenInvites(familyID int64) ([]models.FamilyInvite, error) {
	var invites []models.FamilyInvite
	err := r.DB.Select(&invites, `SELECT id, family_id, email, role, relationship, token_hash, invited_by_user_id, expires_at, accepted_at, accepted_by_user_id, created_at
		FROM family_invites WHERE family_id = ? AND accepted_at IS NULL AND expires_at > ? ORDER BY created_at DESC`, familyID, time.Now().UTC())
	return invites, err
}

func (r *Repository) GetInviteByTokenHash(hash string) (*models.FamilyInvite, error) {
	var inv models.FamilyInvite
	err := r.DB.Get(&inv, `SELECT i.id, i.family_id, i.email, i.role, i.relationship, i.token_hash, i.invited_by_user_id, i.expires_at, i.accepted_at, i.accepted_by_user_id, i.created_at, f.name AS family_name
		FROM family_invites i JOIN families f ON f.id = i.family_id WHERE i.token_hash = ?`, hash)
	if err != nil {
		return nil, err
	}
	return &inv, nil
}

func (r *Repository) DeleteInvite(familyID, inviteID int64) error {
	_, err := r.DB.Exec(`DELETE FROM family_invites WHERE family_id = ? AND id = ? AND accepted_at IS NULL`, familyID, inviteID)
	return err
}

// AcceptInvite marks the invite as used and adds the user to the family. If the user
// already belongs to another family that has no other members and no content of their
// own, membership is moved; otherwise ErrDuplicate is returned.
func (r *Repository) AcceptInvite(inviteID, familyID, userID int64, role string, relationship *string, activate bool) error {
	tx, err := r.DB.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Only the account with the invited e-mail address may accept.
	res, err := tx.Exec(`UPDATE family_invites i JOIN users u ON u.id = ?
		SET i.accepted_at = NOW(), i.accepted_by_user_id = u.id
		WHERE i.id = ? AND i.accepted_at IS NULL AND i.expires_at > ?
		  AND BINARY LOWER(TRIM(i.email)) = BINARY LOWER(TRIM(u.email))`,
		userID, inviteID, time.Now().UTC())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return models.ErrForbidden
	}
	var current struct {
		FamilyID int64 `db:"family_id"`
	}
	err = tx.Get(&current, `SELECT family_id FROM family_members WHERE user_id = ? FOR UPDATE`, userID)
	if err == nil {
		if current.FamilyID == familyID {
			return models.ErrDuplicate
		}
		// Lock the old family: a member joining it at the same time (the insert takes a
		// shared lock on this row) either waits and fails, or is seen by the check below.
		var lockedID int64
		if err := tx.Get(&lockedID, `SELECT id FROM families WHERE id = ? FOR UPDATE`, current.FamilyID); err != nil {
			return err
		}
		empty, err := familyIsEmpty(tx, current.FamilyID, userID)
		if err != nil {
			return err
		}
		if !empty {
			return models.ErrDuplicate
		}
		// The user's own family is empty: remove it so the user can join.
		if _, err := tx.Exec(`DELETE FROM families WHERE id = ?`, current.FamilyID); err != nil {
			return err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO family_members (family_id, user_id, role, relationship, created_at, updated_at) VALUES (?, ?, ?, ?, NOW(), NOW())`,
		familyID, userID, role, relationship); err != nil {
		return err
	}
	if activate {
		if _, err := tx.Exec(`UPDATE users SET active = TRUE, updated_at = NOW() WHERE id = ?`, userID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// familyIsEmpty reports whether a family has no other members and no content. It checks
// every table with a family_id column (so new features are covered automatically),
// except membership, invitations and the default tags created with the family.
func familyIsEmpty(tx *sqlx.Tx, familyID, userID int64) (bool, error) {
	var others int
	if err := tx.Get(&others, `SELECT COUNT(*) FROM family_members WHERE family_id = ? AND user_id <> ?`, familyID, userID); err != nil {
		return false, err
	}
	if others > 0 {
		return false, nil
	}
	var tables []string
	if err := tx.Select(&tables, `SELECT TABLE_NAME FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND COLUMN_NAME = 'family_id'
		AND TABLE_NAME NOT IN ('family_members', 'family_invites', 'notifications', 'llm_usage', 'share_links')`); err != nil {
		return false, err
	}
	for _, table := range tables {
		query := "SELECT EXISTS(SELECT 1 FROM `" + table + "` WHERE family_id = ?"
		// Defaults that the app creates on its own do not count as content.
		switch table {
		case "hashtags":
			// Default tags count once they were renamed.
			q, args, err := sqlx.In(`SELECT EXISTS(SELECT 1 FROM hashtags WHERE family_id = ?
				AND (created_by_user_id IS NOT NULL OR BINARY name NOT IN (?)))`, familyID, models.DefaultHashtags)
			if err != nil {
				return false, err
			}
			var custom bool
			if err := tx.Get(&custom, q, args...); err != nil {
				return false, err
			}
			if custom {
				return false, nil
			}
			continue
		case "document_folders":
			query += " AND system_key IS NULL"
		case "expense_categories":
			// A default category counts once it was edited (color) or got default shares;
			// renamed ones already lost their default_key.
			query += " AND (default_key IS NULL OR updated_at <> created_at" +
				" OR EXISTS (SELECT 1 FROM expense_category_shares s WHERE s.category_id = expense_categories.id))"
		}
		query += ")"
		var exists bool
		if err := tx.Get(&exists, query, familyID); err != nil {
			return false, err
		}
		if exists {
			return false, nil
		}
	}
	return true, nil
}

// rebaseUntil keeps the local wall-clock time of a UTC UNTIL value when the zone
// changes, so a series still ends on the same calendar day.
func rebaseUntil(rrule string, oldLoc, newLoc *time.Location) string {
	parts := strings.Split(rrule, ";")
	for i, p := range parts {
		if !strings.HasPrefix(strings.ToUpper(p), "UNTIL=") {
			continue
		}
		v := p[len("UNTIL="):]
		t, err := time.Parse("20060102T150405Z", v)
		if err != nil {
			continue // date-only or local UNTIL values carry no zone
		}
		l := t.In(oldLoc)
		moved := time.Date(l.Year(), l.Month(), l.Day(), l.Hour(), l.Minute(), l.Second(), 0, newLoc).UTC()
		parts[i] = "UNTIL=" + moved.Format("20060102T150405Z")
	}
	return strings.Join(parts, ";")
}
