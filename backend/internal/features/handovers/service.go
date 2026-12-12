package handovers

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"familyjournal/backend/internal/features/lists"
	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/notify"
	"familyjournal/backend/internal/services"

	"github.com/jmoiron/sqlx"
)

// DefaultRemindHours is the reminder lead time for users without a setting.
const DefaultRemindHours = 3

// MaxRemindHours bounds the lead time (and the look-ahead of the reminder job).
const MaxRemindHours = 72

// Service holds the handover logic.
type Service struct {
	DB      *sqlx.DB
	Notify  *notify.Service
	Journal *services.Service
}

const columns = `h.id, h.family_id, h.person_id, p.name AS person_name,
	h.from_user_id, COALESCE(NULLIF(uf.display_name, ''), uf.email) AS from_name,
	h.to_user_id, COALESCE(NULLIF(ut.display_name, ''), ut.email) AS to_name,
	h.scheduled_at, h.location, h.event_id, h.status, h.sleep, h.health, h.medication, h.homework, h.mood, h.notes,
	h.done_at, h.done_by_user_id, h.post_id, h.created_by_user_id, h.created_at, h.updated_at,
	(SELECT COUNT(*) FROM handover_items i WHERE i.handover_id = h.id AND i.checked = FALSE) AS open_items,
	(SELECT COUNT(*) FROM handover_items i WHERE i.handover_id = h.id) AS total_items`

const from = ` FROM handovers h
	LEFT JOIN persons p ON p.id = h.person_id
	LEFT JOIN users uf ON uf.id = h.from_user_id
	LEFT JOIN users ut ON ut.id = h.to_user_id`

// Filter narrows the handover list.
type Filter struct {
	Status   string
	PersonID int64
	Limit    int
}

// List returns handovers: planned ones soonest first, completed ones newest first.
func (s *Service) List(scope services.AccessScope, f Filter) ([]Handover, error) {
	if err := scope.Require(services.CapJournalRead); err != nil {
		return nil, err
	}
	q := `SELECT ` + columns + from + ` WHERE h.family_id = ?`
	args := []any{scope.FamilyID}
	switch f.Status {
	case "":
	case "planned", "done":
		q += ` AND h.status = ?`
		args = append(args, f.Status)
	default:
		return nil, httpx.Invalid("invalid status")
	}
	if f.PersonID > 0 {
		q += ` AND h.person_id = ?`
		args = append(args, f.PersonID)
	}
	if f.Status == "planned" {
		q += ` ORDER BY h.scheduled_at, h.id`
	} else {
		q += ` ORDER BY h.scheduled_at DESC, h.id DESC`
	}
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 100
	}
	q += ` LIMIT ?`
	args = append(args, f.Limit)
	out := []Handover{}
	return out, s.DB.Select(&out, q, args...)
}

// Next returns the next planned handover (including ones up to 12 hours overdue) or nil.
func (s *Service) Next(scope services.AccessScope, now time.Time) (*Handover, error) {
	if err := scope.Require(services.CapJournalRead); err != nil {
		return nil, err
	}
	var h Handover
	err := s.DB.Get(&h, `SELECT `+columns+from+` WHERE h.family_id = ? AND h.status = 'planned' AND h.scheduled_at >= ?
		ORDER BY h.scheduled_at, h.id LIMIT 1`, scope.FamilyID, now.UTC().Add(-12*time.Hour))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &h, nil
}

// Get returns a handover with its checklist.
func (s *Service) Get(scope services.AccessScope, id int64) (*Handover, error) {
	if err := scope.Require(services.CapJournalRead); err != nil {
		return nil, err
	}
	return s.load(scope.FamilyID, id)
}

func (s *Service) load(familyID, id int64) (*Handover, error) {
	var h Handover
	if err := s.DB.Get(&h, `SELECT `+columns+from+` WHERE h.id = ? AND h.family_id = ?`, id, familyID); err != nil {
		return nil, err
	}
	h.Items = []Item{}
	if err := s.DB.Select(&h.Items, `SELECT id, handover_id, text, direction, checked, sort_order FROM handover_items
		WHERE handover_id = ? ORDER BY direction = 'return', sort_order, id`, id); err != nil {
		return nil, err
	}
	return &h, nil
}

type values struct {
	scheduledAt time.Time
	location    *string
	fields      [6]*string // sleep, health, medication, homework, mood, notes
}

func trimmed(v *string, max int, name string) (*string, error) {
	if v == nil {
		return nil, nil
	}
	t := strings.TrimSpace(*v)
	if t == "" {
		return nil, nil
	}
	if len([]rune(t)) > max {
		return nil, httpx.Invalid(fmt.Sprintf("%s is too long (max. %d characters)", name, max))
	}
	return &t, nil
}

func (s *Service) validate(scope services.AccessScope, in *Input) (values, error) {
	var v values
	t, err := parseTime(in.ScheduledAt, scope.Location())
	if err != nil {
		return v, httpx.Invalid("scheduled_at is required (date and time)")
	}
	v.scheduledAt = t
	if v.location, err = trimmed(in.Location, 500, "location"); err != nil {
		return v, err
	}
	names := []string{"sleep", "health", "medication", "homework", "mood"}
	for i, f := range []*string{in.Sleep, in.Health, in.Medication, in.Homework, in.Mood} {
		if v.fields[i], err = trimmed(f, 1000, names[i]); err != nil {
			return v, err
		}
	}
	if v.fields[5], err = trimmed(in.Notes, 10000, "notes"); err != nil {
		return v, err
	}
	if in.PersonID != nil {
		var n int
		if err := s.DB.Get(&n, `SELECT COUNT(*) FROM persons WHERE id = ? AND family_id = ?`, *in.PersonID, scope.FamilyID); err != nil {
			return v, err
		}
		if n == 0 {
			return v, httpx.Invalid("unknown child")
		}
	}
	for _, uid := range []*int64{in.FromUserID, in.ToUserID} {
		if uid == nil {
			continue
		}
		var n int
		if err := s.DB.Get(&n, `SELECT COUNT(*) FROM family_members WHERE family_id = ? AND user_id = ?`, scope.FamilyID, *uid); err != nil {
			return v, err
		}
		if n == 0 {
			return v, httpx.Invalid("from and to must be family members")
		}
	}
	if in.FromUserID != nil && in.ToUserID != nil && *in.FromUserID == *in.ToUserID {
		return v, httpx.Invalid("from and to must differ")
	}
	return v, nil
}

func validateItems(items []ItemInput) ([]ItemInput, error) {
	if len(items) > 300 {
		return nil, httpx.Invalid("too many items (max. 300)")
	}
	out := make([]ItemInput, 0, len(items))
	for _, it := range items {
		it.Text = strings.TrimSpace(it.Text)
		if it.Text == "" {
			continue
		}
		if len([]rune(it.Text)) > 1000 {
			return nil, httpx.Invalid("item text is too long (max. 1000 characters)")
		}
		if it.Direction == "" {
			it.Direction = "take"
		}
		if it.Direction != "take" && it.Direction != "return" {
			return nil, httpx.Invalid("invalid item direction")
		}
		out = append(out, it)
	}
	return out, nil
}

// Create stores a planned handover with its checklist (from the request and/or a list
// template) and optionally a calendar event.
func (s *Service) Create(scope services.AccessScope, in Input) (*Handover, error) {
	if err := scope.Require(services.CapHandoversWrite); err != nil {
		return nil, err
	}
	v, err := s.validate(scope, &in)
	if err != nil {
		return nil, err
	}
	items, err := validateItems(in.Items)
	if err != nil {
		return nil, err
	}
	if in.TemplateID != nil {
		t, err := lists.LoadTemplate(s.DB, scope.FamilyID, *in.TemplateID)
		if err != nil {
			return nil, err
		}
		for _, ti := range t.Items {
			text := ti.Text
			if ti.Quantity != nil {
				text = *ti.Quantity + " × " + text
			}
			items = append(items, ItemInput{Text: text, Direction: "take"})
		}
	}
	tx, err := s.DB.Beginx()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(`INSERT INTO handovers (family_id, person_id, from_user_id, to_user_id, scheduled_at, location, status,
			sleep, health, medication, homework, mood, notes, created_by_user_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, 'planned', ?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`,
		scope.FamilyID, in.PersonID, in.FromUserID, in.ToUserID, v.scheduledAt, v.location,
		v.fields[0], v.fields[1], v.fields[2], v.fields[3], v.fields[4], v.fields[5], scope.UserID)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	if err := replaceItems(tx, id, items); err != nil {
		return nil, err
	}
	if in.AddToCalendar {
		if err := s.createEvent(tx, scope, id, in.PersonID, v); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.load(scope.FamilyID, id)
}

// Update changes a planned handover. A completed handover only accepts new notes.
func (s *Service) Update(scope services.AccessScope, id int64, in Input) (*Handover, error) {
	if err := scope.Require(services.CapHandoversWrite); err != nil {
		return nil, err
	}
	h, err := s.load(scope.FamilyID, id)
	if err != nil {
		return nil, err
	}
	if h.Status == "done" {
		notes, err := trimmed(in.Notes, 10000, "notes")
		if err != nil {
			return nil, err
		}
		if _, err := s.DB.Exec(`UPDATE handovers SET notes = ?, updated_at = UTC_TIMESTAMP() WHERE id = ? AND family_id = ?`, notes, id, scope.FamilyID); err != nil {
			return nil, err
		}
		return s.load(scope.FamilyID, id)
	}
	v, err := s.validate(scope, &in)
	if err != nil {
		return nil, err
	}
	tx, err := s.DB.Beginx()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	// Whether child, place and time stay as stored: only then may a member who cannot
	// edit the linked calendar event still save the handover.
	var sameCalendarFields bool
	if err := tx.QueryRowx(`SELECT event_id, (person_id <=> ?) AND (BINARY location <=> BINARY ?) AND scheduled_at = ?
		FROM handovers WHERE id = ? AND family_id = ? FOR UPDATE`,
		in.PersonID, v.location, v.scheduledAt, id, scope.FamilyID).Scan(&h.EventID, &sameCalendarFields); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`UPDATE handovers SET person_id = ?, from_user_id = ?, to_user_id = ?, scheduled_at = ?, location = ?,
			sleep = ?, health = ?, medication = ?, homework = ?, mood = ?, notes = ?, updated_at = UTC_TIMESTAMP()
		WHERE id = ? AND family_id = ?`, in.PersonID, in.FromUserID, in.ToUserID, v.scheduledAt, v.location,
		v.fields[0], v.fields[1], v.fields[2], v.fields[3], v.fields[4], v.fields[5], id, scope.FamilyID); err != nil {
		return nil, err
	}
	if in.Items != nil {
		items, err := validateItems(in.Items)
		if err != nil {
			return nil, err
		}
		if err := replaceItems(tx, id, items); err != nil {
			return nil, err
		}
	}
	eventEditable := h.EventID == nil || canEditEvent(tx, scope, *h.EventID)
	// Without the right to edit the event, the handover may neither drop the event nor
	// move away from it (the event would show another time, place or child).
	if !eventEditable && (!in.AddToCalendar || !sameCalendarFields) {
		return nil, services.ErrPermission
	}
	switch {
	case in.AddToCalendar && h.EventID == nil:
		if err := s.createEvent(tx, scope, id, in.PersonID, v); err != nil {
			return nil, err
		}
	case in.AddToCalendar && h.EventID != nil && !eventEditable:
		// Calendar fields are unchanged (checked above): keep the event as it is.
	case in.AddToCalendar && h.EventID != nil:
		if _, err := tx.Exec(`UPDATE events SET title = ?, location = ?, starts_at = ?, ends_at = ?, updated_by_user_id = ?, updated_at = UTC_TIMESTAMP()
			WHERE id = ? AND family_id = ?`, s.eventTitle(tx, scope, in.PersonID), v.location, v.scheduledAt, v.scheduledAt.Add(30*time.Minute),
			scope.UserID, *h.EventID, scope.FamilyID); err != nil {
			return nil, err
		}
		// Keep the child participant in line with the handover.
		if _, err := tx.Exec(`DELETE FROM event_participants WHERE event_id = ? AND person_id IS NOT NULL`, *h.EventID); err != nil {
			return nil, err
		}
		if in.PersonID != nil {
			if _, err := tx.Exec(`INSERT INTO event_participants (event_id, person_id) VALUES (?, ?)`, *h.EventID, *in.PersonID); err != nil {
				return nil, err
			}
		}
	case !in.AddToCalendar && h.EventID != nil:
		if _, err := tx.Exec(`DELETE FROM events WHERE id = ? AND family_id = ? AND source = 'handover'`, *h.EventID, scope.FamilyID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.load(scope.FamilyID, id)
}

// SetItems replaces the checklist of a planned handover. Entries keep their ID when
// it is sent back.
func (s *Service) SetItems(scope services.AccessScope, id int64, items []ItemInput) (*Handover, error) {
	if err := scope.Require(services.CapHandoversWrite); err != nil {
		return nil, err
	}
	h, err := s.load(scope.FamilyID, id)
	if err != nil {
		return nil, err
	}
	if h.Status == "done" {
		return nil, httpx.Invalid("a completed handover cannot be changed")
	}
	items, err = validateItems(items)
	if err != nil {
		return nil, err
	}
	tx, err := s.DB.Beginx()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := replaceItems(tx, id, items); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`UPDATE handovers SET updated_at = UTC_TIMESTAMP() WHERE id = ?`, id); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.load(scope.FamilyID, id)
}

// replaceItems updates entries with a known ID, inserts new ones and deletes the rest.
func replaceItems(tx *sqlx.Tx, handoverID int64, items []ItemInput) error {
	keep := []any{handoverID}
	for i, it := range items {
		if it.ID > 0 {
			var n int
			if err := tx.Get(&n, `SELECT COUNT(*) FROM handover_items WHERE id = ? AND handover_id = ?`, it.ID, handoverID); err != nil {
				return err
			}
			if n > 0 {
				if _, err := tx.Exec(`UPDATE handover_items SET text = ?, direction = ?, checked = ?, sort_order = ? WHERE id = ? AND handover_id = ?`,
					it.Text, it.Direction, it.Checked, i+1, it.ID, handoverID); err != nil {
					return err
				}
				keep = append(keep, it.ID)
				continue
			}
		}
		res, err := tx.Exec(`INSERT INTO handover_items (handover_id, text, direction, checked, sort_order) VALUES (?, ?, ?, ?, ?)`,
			handoverID, it.Text, it.Direction, it.Checked, i+1)
		if err != nil {
			return err
		}
		newID, err := res.LastInsertId()
		if err != nil {
			return err
		}
		keep = append(keep, newID)
	}
	q := `DELETE FROM handover_items WHERE handover_id = ?`
	if len(keep) > 1 {
		q += ` AND id NOT IN (?` + strings.Repeat(", ?", len(keep)-2) + `)`
	}
	_, err := tx.Exec(q, keep...)
	return err
}

// eventTitle reads through q (the open transaction) so it never needs a second connection.
func (s *Service) eventTitle(q sqlx.Queryer, scope services.AccessScope, personID *int64) string {
	title := msg(scope.Locale, "event_title")
	if personID != nil {
		var name string
		if err := sqlx.Get(q, &name, `SELECT name FROM persons WHERE id = ? AND family_id = ?`, *personID, scope.FamilyID); err == nil {
			title += " " + name
		}
	}
	return title
}

func (s *Service) createEvent(tx *sqlx.Tx, scope services.AccessScope, handoverID int64, personID *int64, v values) error {
	res, err := tx.Exec(`INSERT INTO events (family_id, title, location, starts_at, ends_at, all_day, visibility, source, source_ref,
			created_by_user_id, updated_by_user_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, FALSE, 'family', 'handover', ?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`,
		scope.FamilyID, s.eventTitle(tx, scope, personID), v.location, v.scheduledAt, v.scheduledAt.Add(30*time.Minute),
		fmt.Sprintf("handover:%d", handoverID), scope.UserID, scope.UserID)
	if err != nil {
		return err
	}
	eventID, err := res.LastInsertId()
	if err != nil {
		return err
	}
	if personID != nil {
		if _, err := tx.Exec(`INSERT INTO event_participants (event_id, person_id) VALUES (?, ?)`, eventID, *personID); err != nil {
			return err
		}
	}
	_, err = tx.Exec(`UPDATE handovers SET event_id = ? WHERE id = ?`, eventID, handoverID)
	return err
}

// canEditEvent applies the calendar's edit rules to a linked event: private events only
// by their creator, events of others only by owners and parents. A missing event counts
// as editable (there is nothing to protect).
func canEditEvent(q sqlx.Queryer, scope services.AccessScope, eventID int64) bool {
	var ev struct {
		Visibility string `db:"visibility"`
		CreatedBy  *int64 `db:"created_by_user_id"`
	}
	if err := sqlx.Get(q, &ev, `SELECT visibility, created_by_user_id FROM events WHERE id = ? AND family_id = ?`, eventID, scope.FamilyID); err != nil {
		return true
	}
	own := ev.CreatedBy != nil && *ev.CreatedBy == scope.UserID
	return own || (ev.Visibility != "private" && scope.CanEditOthers())
}

// Delete removes a handover (creator, owner or parent). Its calendar event is deleted
// only when the member may edit that event under the calendar rules; otherwise the
// event stays untouched (a member without calendar rights must not change it, not even
// its source link) and only the handover is removed.
func (s *Service) Delete(scope services.AccessScope, id int64) error {
	if err := scope.Require(services.CapHandoversWrite); err != nil {
		return err
	}
	h, err := s.load(scope.FamilyID, id)
	if err != nil {
		return err
	}
	if !scope.CanEditOthers() && (h.CreatedByUserID == nil || *h.CreatedByUserID != scope.UserID) {
		return services.ErrPermission
	}
	tx, err := s.DB.Beginx()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var eventIDs []int64
	if err := tx.Select(&eventIDs, `SELECT id FROM events WHERE family_id = ? AND source = 'handover' AND source_ref = ?`, scope.FamilyID, fmt.Sprintf("handover:%d", id)); err != nil {
		return err
	}
	for _, eid := range eventIDs {
		if !canEditEvent(tx, scope, eid) {
			continue
		}
		if _, err := tx.Exec(`DELETE FROM events WHERE id = ? AND family_id = ?`, eid, scope.FamilyID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM handovers WHERE id = ? AND family_id = ?`, id, scope.FamilyID); err != nil {
		return err
	}
	return tx.Commit()
}

// editableHandover loads a planned handover for checklist changes.
func (s *Service) editableHandover(scope services.AccessScope, id int64) error {
	if err := scope.Require(services.CapHandoversWrite); err != nil {
		return err
	}
	h, err := s.load(scope.FamilyID, id)
	if err != nil {
		return err
	}
	if h.Status == "done" {
		return httpx.Invalid("a completed handover cannot be changed")
	}
	return nil
}

func (s *Service) touch(id int64) {
	_, _ = s.DB.Exec(`UPDATE handovers SET updated_at = UTC_TIMESTAMP() WHERE id = ?`, id)
}

// AddItem appends one checklist entry. Item-level changes do not overwrite what other
// members changed at the same time.
func (s *Service) AddItem(scope services.AccessScope, id int64, in ItemInput) (*Handover, error) {
	if err := s.editableHandover(scope, id); err != nil {
		return nil, err
	}
	items, err := validateItems([]ItemInput{in})
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, httpx.Invalid("text is required")
	}
	it := items[0]
	if _, err := s.DB.Exec(`INSERT INTO handover_items (handover_id, text, direction, checked, sort_order)
		SELECT ?, ?, ?, FALSE, COALESCE(MAX(sort_order), 0) + 1 FROM handover_items WHERE handover_id = ?`, id, it.Text, it.Direction, id); err != nil {
		return nil, err
	}
	s.touch(id)
	return s.load(scope.FamilyID, id)
}

// ItemPatch changes single fields of a checklist entry; nil fields stay unchanged.
type ItemPatch struct {
	Checked *bool   `json:"checked"`
	Text    *string `json:"text"`
}

// UpdateItem ticks, unticks or renames one checklist entry.
func (s *Service) UpdateItem(scope services.AccessScope, id, itemID int64, p ItemPatch) (*Handover, error) {
	if err := s.editableHandover(scope, id); err != nil {
		return nil, err
	}
	var n int
	if err := s.DB.Get(&n, `SELECT COUNT(*) FROM handover_items WHERE id = ? AND handover_id = ?`, itemID, id); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, sql.ErrNoRows
	}
	if p.Text != nil {
		text := strings.TrimSpace(*p.Text)
		if text == "" || len([]rune(text)) > 1000 {
			return nil, httpx.Invalid("item text is required (max. 1000 characters)")
		}
		if _, err := s.DB.Exec(`UPDATE handover_items SET text = ? WHERE id = ? AND handover_id = ?`, text, itemID, id); err != nil {
			return nil, err
		}
	}
	if p.Checked != nil {
		if _, err := s.DB.Exec(`UPDATE handover_items SET checked = ? WHERE id = ? AND handover_id = ?`, *p.Checked, itemID, id); err != nil {
			return nil, err
		}
	}
	s.touch(id)
	return s.load(scope.FamilyID, id)
}

// DeleteItem removes one checklist entry.
func (s *Service) DeleteItem(scope services.AccessScope, id, itemID int64) (*Handover, error) {
	if err := s.editableHandover(scope, id); err != nil {
		return nil, err
	}
	res, err := s.DB.Exec(`DELETE FROM handover_items WHERE id = ? AND handover_id = ?`, itemID, id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, sql.ErrNoRows
	}
	s.touch(id)
	return s.load(scope.FamilyID, id)
}

// Complete marks a handover as done, writes a journal entry with #Uebergabe and
// notifies the other parents.
func (s *Service) Complete(scope services.AccessScope, id int64) (*Handover, error) {
	if err := scope.Require(services.CapHandoversWrite); err != nil {
		return nil, err
	}
	h, err := s.load(scope.FamilyID, id)
	if err != nil {
		return nil, err
	}
	if h.Status == "done" {
		return nil, httpx.Invalid("handover is already completed")
	}
	// The journal entry is written first: if it fails, the handover stays planned and
	// the user can retry. If completing then fails (or another request completed the
	// handover in between), the entry is removed again.
	var postID *int64
	if s.Journal != nil && scope.Can(services.CapJournalWrite) {
		loc := scope.Location()
		local := h.ScheduledAt.In(loc)
		post := &models.Post{
			Date: time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), local.Minute(), 0, 0, time.UTC),
			Text: journalText(scope.Locale, h, loc),
		}
		if err := s.Journal.CreateOrUpdatePost(scope, post); err != nil {
			return nil, fmt.Errorf("handover %d: journal entry: %w", id, err)
		}
		postID = &post.ID
	}
	dropPost := func() {
		if postID == nil {
			return
		}
		if err := s.Journal.DeletePost(scope, *postID); err != nil {
			log.Printf("handover %d: remove journal entry %d: %v", id, *postID, err)
		}
	}
	res, err := s.DB.Exec(`UPDATE handovers SET status = 'done', done_at = UTC_TIMESTAMP(), done_by_user_id = ?, post_id = COALESCE(?, post_id), updated_at = UTC_TIMESTAMP()
		WHERE id = ? AND family_id = ? AND status = 'planned'`, scope.UserID, postID, id, scope.FamilyID)
	if err != nil {
		dropPost()
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		dropPost()
		return nil, httpx.Invalid("handover is already completed")
	}
	s.notifyDone(scope, h)
	return s.load(scope.FamilyID, id)
}

var mentionable = regexp.MustCompile(`^[\pL\d_]+$`)

// journalText summarises a handover for the journal. The child is mentioned with
// @Name only when the name works as a mention (no spaces or other characters).
func journalText(locale string, h *Handover, loc *time.Location) string {
	var b strings.Builder
	b.WriteString("#Uebergabe ")
	switch {
	case h.FromName != nil && h.ToName != nil:
		fmt.Fprintf(&b, msg(locale, "post_from_to"), *h.FromName, *h.ToName)
	case h.ToName != nil:
		fmt.Fprintf(&b, msg(locale, "post_to"), *h.ToName)
	case h.FromName != nil:
		fmt.Fprintf(&b, msg(locale, "post_from"), *h.FromName)
	default:
		b.WriteString(msg(locale, "post_plain"))
	}
	if h.PersonName != nil {
		name := *h.PersonName
		if mentionable.MatchString(name) {
			name = "@" + name
		}
		b.WriteString(" (" + name + ")")
	}
	b.WriteString("\n")
	layout := "02.01.2006 15:04"
	if locale == "en" {
		layout = "2006-01-02 15:04"
	}
	line := func(key string, v *string) {
		if v != nil && strings.TrimSpace(*v) != "" {
			b.WriteString(msg(locale, key) + ": " + strings.TrimSpace(*v) + "\n")
		}
	}
	when := h.ScheduledAt.In(loc).Format(layout)
	line("label_time", &when)
	line("label_location", h.Location)
	line("label_sleep", h.Sleep)
	line("label_health", h.Health)
	line("label_medication", h.Medication)
	line("label_homework", h.Homework)
	line("label_mood", h.Mood)
	line("label_notes", h.Notes)
	for _, dir := range []string{"take", "return"} {
		var parts []string
		for _, it := range h.Items {
			if it.Direction != dir {
				continue
			}
			mark := "✗"
			if it.Checked {
				mark = "✓"
			}
			parts = append(parts, it.Text+" "+mark)
		}
		if len(parts) > 0 {
			joined := strings.Join(parts, ", ")
			line("label_"+dir, &joined)
		}
	}
	return clipBytes(strings.TrimRight(b.String(), "\n"), maxPostBytes)
}

// maxPostBytes keeps journal summaries well inside the posts.text column (TEXT, 65535 bytes).
const maxPostBytes = 60000

// clipBytes shortens s to at most n bytes on a character boundary, marking the cut.
func clipBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n - len("…")
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

func (s *Service) notifyDone(scope services.AccessScope, h *Handover) {
	if s.Notify == nil {
		return
	}
	var ids []int64
	if err := s.DB.Select(&ids, `SELECT user_id FROM family_members WHERE family_id = ? AND role IN ('owner','parent') AND user_id <> ?`,
		scope.FamilyID, scope.UserID); err != nil {
		log.Printf("handover %d: recipients: %v", h.ID, err)
		return
	}
	for _, uid := range ids {
		locale := userLocale(s.DB, uid)
		title := msg(locale, "done_title")
		if h.PersonName != nil {
			title += ": " + *h.PersonName
		}
		_ = s.Notify.Send(notify.Message{
			FamilyID: scope.FamilyID, UserIDs: []int64{uid}, Kind: "handover.new",
			Title: title, Body: summaryLine(locale, h, scope.Location()),
			Link: fmt.Sprintf("/handovers/%d", h.ID), DedupeKey: fmt.Sprintf("handover.new:%d", h.ID),
		})
	}
}

func summaryLine(locale string, h *Handover, loc *time.Location) string {
	layout := "02.01.2006 15:04"
	if locale == "en" {
		layout = "2006-01-02 15:04"
	}
	out := h.ScheduledAt.In(loc).Format(layout)
	if h.Location != nil {
		out += ", " + *h.Location
	}
	return out
}

// GetSettings returns the reminder lead time of the member.
func (s *Service) GetSettings(scope services.AccessScope) (*Settings, error) {
	st := Settings{RemindHours: DefaultRemindHours}
	err := s.DB.Get(&st, `SELECT remind_hours FROM handover_settings WHERE user_id = ?`, scope.UserID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	return &st, nil
}

// SaveSettings stores the reminder lead time (0 turns reminders off).
func (s *Service) SaveSettings(scope services.AccessScope, st Settings) (*Settings, error) {
	if st.RemindHours < 0 || st.RemindHours > MaxRemindHours {
		return nil, httpx.Invalid(fmt.Sprintf("remind_hours must be between 0 and %d", MaxRemindHours))
	}
	if _, err := s.DB.Exec(`INSERT INTO handover_settings (user_id, remind_hours) VALUES (?, ?)
		ON DUPLICATE KEY UPDATE remind_hours = VALUES(remind_hours)`, scope.UserID, st.RemindHours); err != nil {
		return nil, err
	}
	return s.GetSettings(scope)
}
