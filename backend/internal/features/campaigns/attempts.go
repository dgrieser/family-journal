package campaigns

import (
	"database/sql"
	"time"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/services"

	"github.com/jmoiron/sqlx"
)

const attemptCols = `a.id, a.family_id, a.entry_id, a.occurred_at, a.channel, a.direction, COALESCE(a.used_value,'') AS used_value,
	a.outcome, COALESCE(a.spoken_with,'') AS spoken_with, a.duration_minutes, COALESCE(a.notes,'') AS notes, a.new_status,
	a.next_action_at, a.created_by_user_id, COALESCE(NULLIF(u.display_name,''), u.email) AS author_name, a.created_at, a.updated_at,
	c.id AS contact_id, c.name AS contact_name, COALESCE(c.specialty,'') AS contact_specialty, COALESCE(c.city,'') AS contact_city`

const attemptFrom = ` FROM contact_attempts a
	JOIN campaign_entries e ON e.id = a.entry_id
	JOIN contacts c ON c.id = e.contact_id
	LEFT JOIN users u ON u.id = a.created_by_user_id`

// validateAttempt cleans the protocol fields of an attempt.
func validateAttempt(in *AttemptInput, now time.Time) error {
	if in.Channel == "" {
		in.Channel = "phone"
	}
	if !oneOf(in.Channel, channels) {
		return httpx.Invalid("invalid channel")
	}
	if in.Direction == "" {
		in.Direction = "outbound"
	}
	if !oneOf(in.Direction, directions) {
		return httpx.Invalid("invalid direction")
	}
	if !oneOf(in.Outcome, outcomes) {
		return httpx.Invalid("invalid outcome")
	}
	if in.NewStatus != "" && !oneOf(in.NewStatus, entryStatuses) {
		return httpx.Invalid("invalid status")
	}
	if in.OccurredAt == nil {
		in.OccurredAt = &now
	}
	in.OccurredAt = utcPtr(in.OccurredAt)
	if in.OccurredAt.After(now.Add(24 * time.Hour)) {
		return httpx.Invalid("occurred_at is in the future")
	}
	if in.DurationMinutes != nil && (*in.DurationMinutes < 0 || *in.DurationMinutes > 1440) {
		return httpx.Invalid("invalid duration")
	}
	in.UsedValue = clip(in.UsedValue, 500)
	in.SpokenWith = clip(in.SpokenWith, 200)
	in.Notes = clip(in.Notes, 10000)
	return nil
}

// entryContext loads an entry with its contact and campaign.
func (s *Service) entryContext(familyID, entryID int64) (*Entry, *Campaign, error) {
	e, err := s.entry(familyID, entryID)
	if err != nil {
		return nil, nil, err
	}
	c, err := s.campaign(familyID, e.CampaignID)
	if err != nil {
		return nil, nil, err
	}
	return e, c, nil
}

// AttemptDefaults returns the suggested status and next action for every outcome,
// computed now from the contact's phone hours and the campaign's follow-up days.
func (s *Service) AttemptDefaults(scope services.AccessScope, entryID int64) (map[string]AttemptDefault, error) {
	if err := scope.Require(services.CapCampaignsRead); err != nil {
		return nil, err
	}
	e, c, err := s.entryContext(scope.FamilyID, entryID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	out := map[string]AttemptDefault{}
	for _, o := range outcomes {
		out[o] = DefaultForOutcome(o, e.Status, e.Contact.Hours, scope.Location(), now, c.FollowupDaysEmail)
	}
	return out, nil
}

// ListEntryAttempts returns the attempts of one entry, newest first.
func (s *Service) ListEntryAttempts(scope services.AccessScope, entryID int64) ([]Attempt, error) {
	if err := scope.Require(services.CapCampaignsRead); err != nil {
		return nil, err
	}
	if _, err := s.entry(scope.FamilyID, entryID); err != nil {
		return nil, err
	}
	return s.attempts(`a.family_id = ? AND a.entry_id = ? ORDER BY a.occurred_at DESC, a.id DESC`, scope.FamilyID, entryID)
}

// ListCampaignAttempts returns the protocol of a campaign in chronological order,
// optionally limited to [from, to).
func (s *Service) ListCampaignAttempts(scope services.AccessScope, campaignID int64, from, to *time.Time) ([]Attempt, error) {
	if err := scope.Require(services.CapCampaignsRead); err != nil {
		return nil, err
	}
	if _, err := s.campaign(scope.FamilyID, campaignID); err != nil {
		return nil, err
	}
	where := `a.family_id = ? AND e.campaign_id = ?`
	args := []any{scope.FamilyID, campaignID}
	if from != nil {
		where += ` AND a.occurred_at >= ?`
		args = append(args, from.UTC())
	}
	if to != nil {
		where += ` AND a.occurred_at < ?`
		args = append(args, to.UTC())
	}
	return s.attempts(where+` ORDER BY a.occurred_at, a.id`, args...)
}

func (s *Service) attempts(where string, args ...any) ([]Attempt, error) {
	out := []Attempt{}
	if err := s.DB.Select(&out, `SELECT `+attemptCols+attemptFrom+` WHERE `+where, args...); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].markEdited()
	}
	return out, nil
}

func (s *Service) attempt(familyID, id int64) (*Attempt, error) {
	list, err := s.attempts(`a.family_id = ? AND a.id = ?`, familyID, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, sql.ErrNoRows
	}
	return &list[0], nil
}

// LogAttempt records an attempt and updates the entry status and next action in one
// transaction. Status and next action default per DefaultForOutcome; the client may
// override both (next_action_at null = no next action).
func (s *Service) LogAttempt(scope services.AccessScope, entryID int64, in AttemptInput) (*Attempt, *Entry, error) {
	if err := scope.Require(services.CapCampaignsWrite); err != nil {
		return nil, nil, err
	}
	now := s.now()
	if err := validateAttempt(&in, now); err != nil {
		return nil, nil, err
	}
	e, c, err := s.entryContext(scope.FamilyID, entryID)
	if err != nil {
		return nil, nil, err
	}
	def := DefaultForOutcome(in.Outcome, e.Status, e.Contact.Hours, scope.Location(), now, c.FollowupDaysEmail)
	status := def.Status
	if in.NewStatus != "" {
		status = in.NewStatus
	}
	next := def.NextActionAt
	switch {
	case in.NextActionAt.Set:
		next = utcPtr(in.NextActionAt.Value)
	case isFinal(status):
		next = nil
	}
	var id int64
	err = s.inTx(func(tx *sqlx.Tx) error {
		var locked int64
		if err := tx.Get(&locked, `SELECT id FROM campaign_entries WHERE id = ? AND family_id = ? FOR UPDATE`, entryID, scope.FamilyID); err != nil {
			return err
		}
		res, err := tx.Exec(`INSERT INTO contact_attempts (family_id, entry_id, occurred_at, channel, direction, used_value, outcome, spoken_with, duration_minutes, notes, new_status, next_action_at, created_by_user_id, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			scope.FamilyID, entryID, *in.OccurredAt, in.Channel, in.Direction, nullStr(in.UsedValue), in.Outcome, nullStr(in.SpokenWith),
			in.DurationMinutes, nullStr(in.Notes), status, next, scope.UserID, now, now)
		if err != nil {
			return err
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
		_, err = tx.Exec(`UPDATE campaign_entries SET status = ?, next_action_at = ?, updated_at = ? WHERE id = ? AND family_id = ?`,
			status, next, now, entryID, scope.FamilyID)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	a, err := s.attempt(scope.FamilyID, id)
	if err != nil {
		return nil, nil, err
	}
	e, err = s.entry(scope.FamilyID, entryID)
	if err != nil {
		return nil, nil, err
	}
	return a, e, nil
}

// canChangeAttempt allows the author and members who may edit others' items.
func canChangeAttempt(scope services.AccessScope, a *Attempt) error {
	if err := scope.Require(services.CapCampaignsWrite); err != nil {
		return err
	}
	if scope.CanEditOthers() || (a.CreatedByUserID != nil && *a.CreatedByUserID == scope.UserID) {
		return nil
	}
	return services.ErrPermission
}

// UpdateAttempt edits the protocol fields of an attempt. The entry status is not
// recomputed. The row counts as edited from now on (updated_at > created_at).
func (s *Service) UpdateAttempt(scope services.AccessScope, id int64, in AttemptInput) (*Attempt, error) {
	if err := scope.Require(services.CapCampaignsWrite); err != nil {
		return nil, err
	}
	a, err := s.attempt(scope.FamilyID, id)
	if err != nil {
		return nil, err
	}
	if err := canChangeAttempt(scope, a); err != nil {
		return nil, err
	}
	now := s.now()
	if in.OccurredAt == nil {
		in.OccurredAt = &a.OccurredAt
	}
	if err := validateAttempt(&in, now); err != nil {
		return nil, err
	}
	// markEdited needs more than one second between creation and update.
	if now.Sub(a.CreatedAt) <= 2*time.Second {
		now = a.CreatedAt.Add(2 * time.Second)
	}
	_, err = s.DB.Exec(`UPDATE contact_attempts SET occurred_at = ?, channel = ?, direction = ?, used_value = ?, outcome = ?, spoken_with = ?, duration_minutes = ?, notes = ?, updated_at = ?
		WHERE id = ? AND family_id = ?`,
		*in.OccurredAt, in.Channel, in.Direction, nullStr(in.UsedValue), in.Outcome, nullStr(in.SpokenWith), in.DurationMinutes, nullStr(in.Notes), now, id, scope.FamilyID)
	if err != nil {
		return nil, err
	}
	return s.attempt(scope.FamilyID, id)
}

// DeleteAttempt removes an attempt. The entry status is not changed.
func (s *Service) DeleteAttempt(scope services.AccessScope, id int64) error {
	if err := scope.Require(services.CapCampaignsWrite); err != nil {
		return err
	}
	a, err := s.attempt(scope.FamilyID, id)
	if err != nil {
		return err
	}
	if err := canChangeAttempt(scope, a); err != nil {
		return err
	}
	_, err = s.DB.Exec(`DELETE FROM contact_attempts WHERE id = ? AND family_id = ?`, id, scope.FamilyID)
	return err
}
