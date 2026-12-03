package campaigns

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/notify"
	"familyjournal/backend/internal/services"

	"github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"
)

// Service holds contacts and campaigns logic. Every query filters by family.
type Service struct {
	DB     *sqlx.DB
	Notify *notify.Service
	// Now returns the current time; tests replace it.
	Now func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC().Truncate(time.Second)
	}
	return time.Now().UTC().Truncate(time.Second)
}

const campaignCols = `k.id, k.family_id, k.title, COALESCE(k.goal,'') AS goal, k.person_id, p.name AS person_name, k.status,
	k.followup_days_email, k.started_at, k.closed_at, COALESCE(k.result_note,'') AS result_note, k.created_by_user_id, k.created_at, k.updated_at`

const campaignFrom = ` FROM campaigns k LEFT JOIN persons p ON p.id = k.person_id AND p.family_id = k.family_id`

func validateCampaign(in *CampaignInput) error {
	in.Title = clip(in.Title, 255)
	if in.Title == "" {
		return httpx.Invalid("title is required")
	}
	in.Goal = strings.TrimSpace(in.Goal)
	in.ResultNote = strings.TrimSpace(in.ResultNote)
	if in.Status == "" {
		in.Status = CampaignActive
	}
	if !oneOf(in.Status, campaignStatuses) {
		return httpx.Invalid("invalid status")
	}
	if in.FollowupDaysEmail == 0 {
		in.FollowupDaysEmail = 5
	}
	if in.FollowupDaysEmail < 1 || in.FollowupDaysEmail > 90 {
		return httpx.Invalid("followup_days_email must be between 1 and 90")
	}
	return nil
}

// checkPerson verifies that the person belongs to the family.
func (s *Service) checkPerson(familyID int64, personID *int64) error {
	if personID == nil {
		return nil
	}
	var n int
	if err := s.DB.Get(&n, `SELECT COUNT(*) FROM persons WHERE id = ? AND family_id = ?`, *personID, familyID); err != nil {
		return err
	}
	if n == 0 {
		return httpx.Invalid("unknown person")
	}
	return nil
}

// ListCampaigns returns campaigns with counts. filter: "active" (active + paused,
// default), "archived" (done + cancelled) or "all".
func (s *Service) ListCampaigns(scope services.AccessScope, filter string) ([]CampaignSummary, error) {
	if err := scope.Require(services.CapCampaignsRead); err != nil {
		return nil, err
	}
	q := `SELECT ` + campaignCols + campaignFrom + ` WHERE k.family_id = ?`
	switch filter {
	case "", "active":
		q += ` AND k.status IN ('active','paused')`
	case "archived":
		q += ` AND k.status IN ('done','cancelled')`
	case "all":
	default:
		return nil, httpx.Invalid("invalid filter")
	}
	q += ` ORDER BY FIELD(k.status,'active','paused','done','cancelled'), k.started_at DESC, k.id DESC`
	var list []Campaign
	if err := s.DB.Select(&list, q, scope.FamilyID); err != nil {
		return nil, err
	}
	return s.summaries(scope.FamilyID, list)
}

func (s *Service) summaries(familyID int64, list []Campaign) ([]CampaignSummary, error) {
	out := make([]CampaignSummary, len(list))
	if len(list) == 0 {
		return out, nil
	}
	ids := make([]int64, len(list))
	idx := map[int64]int{}
	for i, c := range list {
		ids[i] = c.ID
		idx[c.ID] = i
		out[i] = CampaignSummary{Campaign: c, Counts: map[string]int{}}
		for _, st := range entryStatuses {
			out[i].Counts[st] = 0
		}
	}
	now := s.now()
	var counts []struct {
		CampaignID int64  `db:"campaign_id"`
		Status     string `db:"status"`
		N          int    `db:"n"`
	}
	q, args, err := sqlx.In(`SELECT campaign_id, status, COUNT(*) AS n FROM campaign_entries WHERE family_id = ? AND campaign_id IN (?) GROUP BY campaign_id, status`, familyID, ids)
	if err != nil {
		return nil, err
	}
	if err := s.DB.Select(&counts, s.DB.Rebind(q), args...); err != nil {
		return nil, err
	}
	for _, c := range counts {
		out[idx[c.CampaignID]].Counts[c.Status] = c.N
		out[idx[c.CampaignID]].EntriesTotal += c.N
	}
	var due []struct {
		CampaignID int64      `db:"campaign_id"`
		Next       *time.Time `db:"next_at"`
		DueNow     int        `db:"due_now"`
	}
	q, args, err = sqlx.In(`SELECT campaign_id, MIN(next_action_at) AS next_at, SUM(next_action_at <= ?) AS due_now FROM campaign_entries
		WHERE family_id = ? AND campaign_id IN (?) AND next_action_at IS NOT NULL
		AND status NOT IN ('appointment','declined','not_suitable') GROUP BY campaign_id`, now, familyID, ids)
	if err != nil {
		return nil, err
	}
	if err := s.DB.Select(&due, s.DB.Rebind(q), args...); err != nil {
		return nil, err
	}
	for _, d := range due {
		out[idx[d.CampaignID]].NextDueAt = d.Next
		out[idx[d.CampaignID]].DueNow = d.DueNow
	}
	var totals []struct {
		CampaignID int64 `db:"campaign_id"`
		N          int   `db:"n"`
	}
	q, args, err = sqlx.In(`SELECT e.campaign_id, COUNT(*) AS n FROM contact_attempts a JOIN campaign_entries e ON e.id = a.entry_id
		WHERE a.family_id = ? AND e.campaign_id IN (?) GROUP BY e.campaign_id`, familyID, ids)
	if err != nil {
		return nil, err
	}
	if err := s.DB.Select(&totals, s.DB.Rebind(q), args...); err != nil {
		return nil, err
	}
	for _, t := range totals {
		out[idx[t.CampaignID]].Attempts = t.N
	}
	totals = totals[:0]
	q, args, err = sqlx.In(`SELECT e.campaign_id, COUNT(*) AS n FROM campaign_appointments a JOIN campaign_entries e ON e.id = a.entry_id
		WHERE a.family_id = ? AND e.campaign_id IN (?) GROUP BY e.campaign_id`, familyID, ids)
	if err != nil {
		return nil, err
	}
	if err := s.DB.Select(&totals, s.DB.Rebind(q), args...); err != nil {
		return nil, err
	}
	for _, t := range totals {
		out[idx[t.CampaignID]].AppointmentCount = t.N
	}
	return out, nil
}

func (s *Service) campaign(familyID, id int64) (*Campaign, error) {
	var c Campaign
	if err := s.DB.Get(&c, `SELECT `+campaignCols+campaignFrom+` WHERE k.id = ? AND k.family_id = ?`, id, familyID); err != nil {
		return nil, err
	}
	return &c, nil
}

// GetCampaign returns a campaign with counts, entries (with contacts) and appointments.
func (s *Service) GetCampaign(scope services.AccessScope, id int64) (*CampaignDetail, error) {
	if err := scope.Require(services.CapCampaignsRead); err != nil {
		return nil, err
	}
	c, err := s.campaign(scope.FamilyID, id)
	if err != nil {
		return nil, err
	}
	sums, err := s.summaries(scope.FamilyID, []Campaign{*c})
	if err != nil {
		return nil, err
	}
	entries, err := s.entries(scope.FamilyID, id)
	if err != nil {
		return nil, err
	}
	appts, err := s.appointments(scope, `e.campaign_id = ?`, id)
	if err != nil {
		return nil, err
	}
	return &CampaignDetail{CampaignSummary: sums[0], Entries: entries, Appointments: appts}, nil
}

// CreateCampaign starts a campaign.
func (s *Service) CreateCampaign(scope services.AccessScope, in CampaignInput) (*CampaignDetail, error) {
	if err := scope.Require(services.CapCampaignsWrite); err != nil {
		return nil, err
	}
	if err := validateCampaign(&in); err != nil {
		return nil, err
	}
	if err := s.checkPerson(scope.FamilyID, in.PersonID); err != nil {
		return nil, err
	}
	now := s.now()
	var closed any
	if in.Status == CampaignDone || in.Status == CampaignCancelled {
		closed = now
	}
	res, err := s.DB.Exec(`INSERT INTO campaigns (family_id, title, goal, person_id, status, followup_days_email, started_at, closed_at, result_note, created_by_user_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		scope.FamilyID, in.Title, nullStr(in.Goal), in.PersonID, in.Status, in.FollowupDaysEmail, now, closed, nullStr(in.ResultNote), scope.UserID, now, now)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return s.GetCampaign(scope, id)
}

// UpdateCampaign changes a campaign. Closing (done, cancelled) sets closed_at;
// reopening clears it.
func (s *Service) UpdateCampaign(scope services.AccessScope, id int64, in CampaignInput) (*CampaignDetail, error) {
	if err := scope.Require(services.CapCampaignsWrite); err != nil {
		return nil, err
	}
	if err := validateCampaign(&in); err != nil {
		return nil, err
	}
	if err := s.checkPerson(scope.FamilyID, in.PersonID); err != nil {
		return nil, err
	}
	cur, err := s.campaign(scope.FamilyID, id)
	if err != nil {
		return nil, err
	}
	if err := s.setCampaign(s.DB, scope, cur, in); err != nil {
		return nil, err
	}
	return s.GetCampaign(scope, id)
}

func (s *Service) setCampaign(db sqlx.Execer, scope services.AccessScope, cur *Campaign, in CampaignInput) error {
	closed := cur.ClosedAt
	closing := in.Status == CampaignDone || in.Status == CampaignCancelled
	now := s.now()
	switch {
	case closing && closed == nil:
		closed = &now
	case !closing:
		closed = nil
	}
	_, err := db.Exec(`UPDATE campaigns SET title = ?, goal = ?, person_id = ?, status = ?, followup_days_email = ?, closed_at = ?, result_note = ?, updated_at = ?
		WHERE id = ? AND family_id = ?`,
		in.Title, nullStr(in.Goal), in.PersonID, in.Status, in.FollowupDaysEmail, closed, nullStr(in.ResultNote), now, cur.ID, scope.FamilyID)
	return err
}

// DeleteCampaign removes a campaign with its entries and protocol. Calendar events
// of appointments stay in the calendar.
func (s *Service) DeleteCampaign(scope services.AccessScope, id int64) error {
	if err := scope.Require(services.CapCampaignsWrite); err != nil {
		return err
	}
	return s.inTx(func(tx *sqlx.Tx) error {
		// Members who may not change others' records delete only their own campaigns,
		// and only while no entry holds attempts of others (same rule as DeleteEntry).
		if !scope.CanEditOthers() {
			var own bool
			if err := tx.Get(&own, `SELECT created_by_user_id <=> ? FROM campaigns WHERE id = ? AND family_id = ? FOR UPDATE`, scope.UserID, id, scope.FamilyID); err != nil {
				return err
			}
			if !own {
				return services.ErrPermission
			}
			// Lock entries before checking attempts so a concurrent insert cannot escape the check.
			var entries []int64
			if err := tx.Select(&entries, `SELECT id FROM campaign_entries WHERE campaign_id = ? ORDER BY id FOR UPDATE`, id); err != nil {
				return err
			}
			var protected bool
			if err := tx.Get(&protected, `SELECT EXISTS(SELECT 1 FROM contact_attempts a
				JOIN campaign_entries e ON e.id = a.entry_id
				WHERE e.campaign_id = ? AND NOT (a.created_by_user_id <=> ?))`, id, scope.UserID); err != nil {
				return err
			}
			if protected {
				return services.ErrPermission
			}
		}
		res, err := tx.Exec(`DELETE FROM campaigns WHERE id = ? AND family_id = ?`, id, scope.FamilyID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return sql.ErrNoRows
		}
		return nil
	})
}

const entryCols = `e.id, e.family_id, e.campaign_id, e.contact_id, e.status, e.priority, e.next_action_at, e.waitlist_position,
	COALESCE(e.waitlist_estimate,'') AS waitlist_estimate, COALESCE(e.note,'') AS note, e.sort_order, e.created_at, e.updated_at`

// entries loads the entries of a campaign with contacts and attempt statistics.
func (s *Service) entries(familyID, campaignID int64) ([]Entry, error) {
	out := []Entry{}
	if err := s.DB.Select(&out, `SELECT `+entryCols+` FROM campaign_entries e WHERE e.family_id = ? AND e.campaign_id = ? ORDER BY e.sort_order, e.id`, familyID, campaignID); err != nil {
		return nil, err
	}
	return out, s.enrichEntries(familyID, out)
}

// enrichEntries adds contacts, attempt counts and the last attempt.
func (s *Service) enrichEntries(familyID int64, list []Entry) error {
	if len(list) == 0 {
		return nil
	}
	entryIDs := make([]int64, len(list))
	contactIDs := make([]int64, 0, len(list))
	idx := map[int64]int{}
	for i, e := range list {
		entryIDs[i] = e.ID
		contactIDs = append(contactIDs, e.ContactID)
		idx[e.ID] = i
	}
	contacts, err := s.contactsByID(familyID, contactIDs)
	if err != nil {
		return err
	}
	for i := range list {
		list[i].Contact = contacts[list[i].ContactID]
	}
	var stats []struct {
		EntryID int64 `db:"entry_id"`
		N       int   `db:"n"`
	}
	q, args, err := sqlx.In(`SELECT entry_id, COUNT(*) AS n FROM contact_attempts WHERE family_id = ? AND entry_id IN (?) GROUP BY entry_id`, familyID, entryIDs)
	if err != nil {
		return err
	}
	if err := s.DB.Select(&stats, s.DB.Rebind(q), args...); err != nil {
		return err
	}
	for _, st := range stats {
		list[idx[st.EntryID]].Attempts = st.N
	}
	var last []struct {
		EntryID    int64     `db:"entry_id"`
		OccurredAt time.Time `db:"occurred_at"`
		Channel    string    `db:"channel"`
		Outcome    string    `db:"outcome"`
		SpokenWith string    `db:"spoken_with"`
		Notes      string    `db:"notes"`
	}
	q, args, err = sqlx.In(`SELECT a.entry_id, a.occurred_at, a.channel, a.outcome, COALESCE(a.spoken_with,'') AS spoken_with, COALESCE(a.notes,'') AS notes
		FROM contact_attempts a
		WHERE a.family_id = ? AND a.entry_id IN (?) AND a.id = (
			SELECT a2.id FROM contact_attempts a2 WHERE a2.entry_id = a.entry_id ORDER BY a2.occurred_at DESC, a2.id DESC LIMIT 1)`, familyID, entryIDs)
	if err != nil {
		return err
	}
	if err := s.DB.Select(&last, s.DB.Rebind(q), args...); err != nil {
		return err
	}
	for _, l := range last {
		list[idx[l.EntryID]].LastAttempt = &AttemptSummary{OccurredAt: l.OccurredAt, Channel: l.Channel, Outcome: l.Outcome, SpokenWith: l.SpokenWith, Notes: l.Notes}
	}
	return nil
}

// entry loads one entry of the family.
func (s *Service) entry(familyID, id int64) (*Entry, error) {
	var e Entry
	if err := s.DB.Get(&e, `SELECT `+entryCols+` FROM campaign_entries e WHERE e.id = ? AND e.family_id = ?`, id, familyID); err != nil {
		return nil, err
	}
	list := []Entry{e}
	if err := s.enrichEntries(familyID, list); err != nil {
		return nil, err
	}
	return &list[0], nil
}

// AddEntriesInput adds existing contacts (ContactIDs) or one new contact (Contact).
type AddEntriesInput struct {
	ContactID  int64         `json:"contact_id"`
	ContactIDs []int64       `json:"contact_ids"`
	Contact    *ContactInput `json:"contact"`
	Priority   int           `json:"priority"`
}

// AddEntries adds contacts to a campaign. Contacts that are already in the campaign
// are skipped; the result lists the new entries.
func (s *Service) AddEntries(scope services.AccessScope, campaignID int64, in AddEntriesInput) ([]Entry, error) {
	if err := scope.Require(services.CapCampaignsWrite); err != nil {
		return nil, err
	}
	if in.Contact != nil {
		if err := scope.Require(services.CapContactsWrite); err != nil {
			return nil, err
		}
		if err := validateContact(in.Contact); err != nil {
			return nil, err
		}
	}
	if in.Priority == 0 {
		in.Priority = 2
	}
	if in.Priority < 1 || in.Priority > 3 {
		return nil, httpx.Invalid("priority must be 1, 2 or 3")
	}
	ids := in.ContactIDs
	if in.ContactID > 0 {
		ids = append(ids, in.ContactID)
	}
	if in.Contact == nil && len(ids) == 0 {
		return nil, httpx.Invalid("contact_id, contact_ids or contact is required")
	}
	if _, err := s.campaign(scope.FamilyID, campaignID); err != nil {
		return nil, err
	}
	var newIDs []int64
	err := s.inTx(func(tx *sqlx.Tx) error {
		if in.Contact != nil {
			id, err := insertContact(tx, scope, *in.Contact, s.now())
			if err != nil {
				return err
			}
			ids = append(ids, id)
		}
		var err error
		newIDs, err = s.insertEntries(tx, scope.FamilyID, campaignID, ids, in.Priority)
		return err
	})
	if err != nil {
		return nil, err
	}
	out := []Entry{}
	if len(newIDs) == 0 {
		return out, nil
	}
	// Load and enrich all new entries at once instead of once per entry.
	q, args, err := sqlx.In(`SELECT `+entryCols+` FROM campaign_entries e
		WHERE e.family_id = ? AND e.id IN (?) ORDER BY e.sort_order, e.id`, scope.FamilyID, newIDs)
	if err != nil {
		return nil, err
	}
	if err := s.DB.Select(&out, s.DB.Rebind(q), args...); err != nil {
		return nil, err
	}
	if len(out) != len(newIDs) {
		return nil, sql.ErrNoRows
	}
	if err := s.enrichEntries(scope.FamilyID, out); err != nil {
		return nil, err
	}
	return out, nil
}

// insertEntries adds contacts of the family to a campaign and skips duplicates.
func (s *Service) insertEntries(tx *sqlx.Tx, familyID, campaignID int64, contactIDs []int64, priority int) ([]int64, error) {
	var maxSort int
	if err := tx.Get(&maxSort, `SELECT COALESCE(MAX(sort_order), 0) FROM campaign_entries WHERE campaign_id = ? AND family_id = ?`, campaignID, familyID); err != nil {
		return nil, err
	}
	now := s.now()
	seen := map[int64]bool{}
	var out []int64
	for _, cid := range contactIDs {
		if seen[cid] {
			continue
		}
		seen[cid] = true
		var n int
		if err := tx.Get(&n, `SELECT COUNT(*) FROM contacts WHERE id = ? AND family_id = ?`, cid, familyID); err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, httpx.Invalid("unknown contact")
		}
		maxSort++
		res, err := tx.Exec(`INSERT INTO campaign_entries (family_id, campaign_id, contact_id, status, priority, sort_order, created_at, updated_at)
			VALUES (?, ?, ?, 'open', ?, ?, ?, ?)`, familyID, campaignID, cid, priority, maxSort, now, now)
		if err != nil {
			var me *mysql.MySQLError
			if errors.As(err, &me) && me.Number == 1062 {
				continue // already in the campaign
			}
			return nil, err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

// EntryUpdate changes fields of an entry; nil fields stay unchanged.
type EntryUpdate struct {
	Status           *string `json:"status"`
	Priority         *int    `json:"priority"`
	Note             *string `json:"note"`
	NextActionAt     OptTime `json:"next_action_at"`
	WaitlistPosition OptInt  `json:"waitlist_position"`
	WaitlistEstimate *string `json:"waitlist_estimate"`
	SortOrder        *int    `json:"sort_order"`
}

// UpdateEntry changes status, priority, note, next action or waiting list data.
// A final status (appointment, declined, not_suitable) clears the next action unless
// one is given.
func (s *Service) UpdateEntry(scope services.AccessScope, id int64, in EntryUpdate) (*Entry, error) {
	if err := scope.Require(services.CapCampaignsWrite); err != nil {
		return nil, err
	}
	e, err := s.entry(scope.FamilyID, id)
	if err != nil {
		return nil, err
	}
	// Only supplied fields are written, so concurrent attempt logging is not overwritten.
	sets := []string{}
	args := []any{}
	set := func(col string, v any) {
		sets = append(sets, col+" = ?")
		args = append(args, v)
	}
	if in.Status != nil {
		if !oneOf(*in.Status, entryStatuses) {
			return nil, httpx.Invalid("invalid status")
		}
		if *in.Status != e.Status && isFinal(*in.Status) && !in.NextActionAt.Set {
			set("next_action_at", nil)
		}
		set("status", *in.Status)
	}
	if in.Priority != nil {
		if *in.Priority < 1 || *in.Priority > 3 {
			return nil, httpx.Invalid("priority must be 1, 2 or 3")
		}
		set("priority", *in.Priority)
	}
	if in.Note != nil {
		set("note", nullStr(strings.TrimSpace(*in.Note)))
	}
	if in.NextActionAt.Set {
		set("next_action_at", utcPtr(in.NextActionAt.Value))
	}
	if in.WaitlistPosition.Set {
		set("waitlist_position", in.WaitlistPosition.Value)
	}
	if in.WaitlistEstimate != nil {
		set("waitlist_estimate", nullStr(clip(*in.WaitlistEstimate, 120)))
	}
	if in.SortOrder != nil {
		set("sort_order", *in.SortOrder)
	}
	if len(sets) > 0 {
		set("updated_at", s.now())
		args = append(args, id, scope.FamilyID)
		if _, err := s.DB.Exec(`UPDATE campaign_entries SET `+strings.Join(sets, ", ")+` WHERE id = ? AND family_id = ?`, args...); err != nil {
			return nil, err
		}
	}
	return s.entry(scope.FamilyID, id)
}

// DeleteEntry removes an entry with its attempts. Calendar events stay. Members who
// may not change others' attempts can only delete entries without such attempts.
func (s *Service) DeleteEntry(scope services.AccessScope, id int64) error {
	if err := scope.Require(services.CapCampaignsWrite); err != nil {
		return err
	}
	return s.inTx(func(tx *sqlx.Tx) error {
		var entryID int64
		if err := tx.Get(&entryID, `SELECT id FROM campaign_entries WHERE id = ? AND family_id = ? FOR UPDATE`, id, scope.FamilyID); err != nil {
			return err
		}
		if !scope.CanEditOthers() {
			var protected bool
			if err := tx.Get(&protected, `SELECT EXISTS(SELECT 1 FROM contact_attempts WHERE entry_id = ? AND NOT (created_by_user_id <=> ?))`, entryID, scope.UserID); err != nil {
				return err
			}
			if protected {
				return services.ErrPermission
			}
		}
		_, err := tx.Exec(`DELETE FROM campaign_entries WHERE id = ? AND family_id = ?`, entryID, scope.FamilyID)
		return err
	})
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC().Truncate(time.Second)
	return &u
}

// memberName returns the display name or email of a user.
func (s *Service) memberName(userID int64) string {
	var u struct {
		Email       string  `db:"email"`
		DisplayName *string `db:"display_name"`
	}
	if err := s.DB.Get(&u, `SELECT email, display_name FROM users WHERE id = ?`, userID); err != nil {
		return ""
	}
	return models.FamilyMember{Email: u.Email, DisplayName: u.DisplayName}.Name()
}
