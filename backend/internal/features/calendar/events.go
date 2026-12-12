package calendar

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/services"

	"github.com/jmoiron/sqlx"
)

// ListFilter limits List to events with one of the persons or categories.
type ListFilter struct {
	PersonIDs  []int64
	Categories []string
}

// selectEvents loads visible events that may overlap [from, to). Series are loaded when
// they start before to; expansion decides about the window.
func (s *Service) selectEvents(scope services.AccessScope, from, to time.Time, f ListFilter, includePrivate bool) ([]Event, error) {
	// Series are included when they start before the window ends, or when one of their
	// occurrences was moved into the window (an exception may lie before the series start).
	q := `SELECT ` + eventColumns + ` FROM events e WHERE ` + visibleWhere + `
		AND ((e.starts_at < ? AND (e.rrule IS NOT NULL OR e.ends_at >= ?))
			OR EXISTS (SELECT 1 FROM event_exceptions x WHERE x.event_id = e.id AND x.cancelled = FALSE
				AND x.starts_at IS NOT NULL AND x.starts_at < ? AND COALESCE(x.ends_at, x.starts_at) >= ?))`
	args := []any{scope.FamilyID, scope.UserID, to.UTC(), from.UTC(), to.UTC(), from.UTC()}
	if !includePrivate {
		q += ` AND e.visibility = 'family'`
	}
	if len(f.Categories) > 0 {
		q += ` AND e.category IN (?)`
		args = append(args, f.Categories)
	}
	if len(f.PersonIDs) > 0 {
		q += ` AND EXISTS (SELECT 1 FROM event_participants p WHERE p.event_id = e.id AND p.person_id IN (?))`
		args = append(args, f.PersonIDs)
	}
	q += ` ORDER BY e.starts_at, e.id`
	q, args, err := sqlx.In(q, args...)
	if err != nil {
		return nil, err
	}
	out := []Event{}
	return out, s.DB.Select(&out, s.DB.Rebind(q), args...)
}

func (s *Service) exceptionsFor(ids []int64) (map[int64][]Exception, error) {
	out := map[int64][]Exception{}
	if len(ids) == 0 {
		return out, nil
	}
	q, args, err := sqlx.In(`SELECT id, event_id, original_start, cancelled, title, description, location, starts_at, ends_at
		FROM event_exceptions WHERE event_id IN (?) ORDER BY original_start`, ids)
	if err != nil {
		return nil, err
	}
	var rows []Exception
	if err := s.DB.Select(&rows, s.DB.Rebind(q), args...); err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.EventID] = append(out[r.EventID], r)
	}
	return out, nil
}

// related holds participants, confirmations, reminders and attachment counts per event.
type related struct {
	participants  map[int64][]Participant
	confirmations map[int64][]Confirmation
	reminders     map[int64][]int
	attachments   map[int64]int
}

func (s *Service) loadRelated(scope services.AccessScope, ids []int64) (*related, error) {
	r := &related{participants: map[int64][]Participant{}, confirmations: map[int64][]Confirmation{}, reminders: map[int64][]int{}, attachments: map[int64]int{}}
	if len(ids) == 0 {
		return r, nil
	}
	in := func(q string, args ...any) (string, []any, error) {
		q, a, err := sqlx.In(q, args...)
		return s.DB.Rebind(q), a, err
	}
	q, args, err := in(`SELECT p.event_id, p.person_id, p.user_id,
			COALESCE(pe.name, NULLIF(u.display_name, ''), u.email, '') AS name
		FROM event_participants p
		LEFT JOIN persons pe ON pe.id = p.person_id
		LEFT JOIN users u ON u.id = p.user_id
		WHERE p.event_id IN (?) AND (p.user_id IS NULL OR EXISTS (
			SELECT 1 FROM family_members fm WHERE fm.family_id = ? AND fm.user_id = p.user_id
		)) ORDER BY p.id`, ids, scope.FamilyID)
	if err != nil {
		return nil, err
	}
	var parts []Participant
	if err := s.DB.Select(&parts, q, args...); err != nil {
		return nil, err
	}
	for _, p := range parts {
		r.participants[p.EventID] = append(r.participants[p.EventID], p)
	}
	q, args, err = in(`SELECT c.event_id, c.user_id, COALESCE(NULLIF(u.display_name, ''), u.email) AS name, c.status, c.comment,
			c.requested_by_user_id, c.created_at, c.decided_at
		FROM event_confirmations c JOIN users u ON u.id = c.user_id
		WHERE c.event_id IN (?) ORDER BY c.id`, ids)
	if err != nil {
		return nil, err
	}
	var confs []Confirmation
	if err := s.DB.Select(&confs, q, args...); err != nil {
		return nil, err
	}
	for _, c := range confs {
		r.confirmations[c.EventID] = append(r.confirmations[c.EventID], c)
	}
	q, args, err = in(`SELECT event_id, minutes_before FROM event_reminders WHERE user_id = ? AND event_id IN (?) ORDER BY minutes_before`, scope.UserID, ids)
	if err != nil {
		return nil, err
	}
	var rems []struct {
		EventID int64 `db:"event_id"`
		Minutes int   `db:"minutes_before"`
	}
	if err := s.DB.Select(&rems, q, args...); err != nil {
		return nil, err
	}
	for _, m := range rems {
		r.reminders[m.EventID] = append(r.reminders[m.EventID], m.Minutes)
	}
	q, args, err = in(`SELECT owner_id, COUNT(*) AS n FROM files WHERE family_id = ? AND owner_type = 'event' AND owner_id IN (?) GROUP BY owner_id`, scope.FamilyID, ids)
	if err != nil {
		return nil, err
	}
	var counts []struct {
		OwnerID int64 `db:"owner_id"`
		N       int   `db:"n"`
	}
	if err := s.DB.Select(&counts, q, args...); err != nil {
		return nil, err
	}
	for _, c := range counts {
		r.attachments[c.OwnerID] = c.N
	}
	return r, nil
}

func (s *Service) toOccurrence(scope services.AccessScope, ev *Event, o occurrence, rel *related) Occurrence {
	out := Occurrence{
		ID: ev.ID, OccurrenceStart: o.Original, Start: o.Start, End: o.End, AllDay: ev.AllDay,
		Title: ev.Title, Description: ev.Description, Location: ev.Location, Category: ev.Category, Color: ev.Color,
		Visibility: ev.Visibility, Source: ev.Source, ContactID: ev.ContactID, RRule: ev.RRule, Series: ev.IsSeries(),
		ReadOnly: ev.Source == SourceExternal, CanEdit: canEdit(scope, ev),
		Participants: rel.participants[ev.ID], Confirmations: rel.confirmations[ev.ID], Reminders: rel.reminders[ev.ID],
		AttachmentCount: rel.attachments[ev.ID], CreatedBy: ev.CreatedBy, UpdatedBy: ev.UpdatedBy,
		CreatedAt: ev.CreatedAt, UpdatedAt: ev.UpdatedAt,
	}
	if exc := o.Exc; exc != nil {
		out.Modified = true
		if exc.Title != nil {
			out.Title = *exc.Title
		}
		if exc.Description != nil {
			out.Description = exc.Description
		}
		if exc.Location != nil {
			out.Location = exc.Location
		}
	}
	if out.Participants == nil {
		out.Participants = []Participant{}
	}
	if out.Confirmations == nil {
		out.Confirmations = []Confirmation{}
	}
	if out.Reminders == nil {
		out.Reminders = []int{}
	}
	return out
}

// List returns the occurrences of visible events overlapping [from, to).
func (s *Service) List(scope services.AccessScope, from, to time.Time, f ListFilter) ([]Occurrence, error) {
	if err := scope.Require(services.CapCalendarRead); err != nil {
		return nil, err
	}
	if !to.After(from) {
		return nil, httpx.Invalid("to must be after from")
	}
	if to.Sub(from) > maxWindow {
		return nil, httpx.Invalid("time range too large")
	}
	events, err := s.selectEvents(scope, from, to, f, true)
	if err != nil {
		return nil, err
	}
	return s.expandAll(scope, events, from, to)
}

func (s *Service) expandAll(scope services.AccessScope, events []Event, from, to time.Time) ([]Occurrence, error) {
	loc := scope.Location()
	var seriesIDs, allIDs []int64
	for _, ev := range events {
		allIDs = append(allIDs, ev.ID)
		if ev.IsSeries() {
			seriesIDs = append(seriesIDs, ev.ID)
		}
	}
	excs, err := s.exceptionsFor(seriesIDs)
	if err != nil {
		return nil, err
	}
	type hit struct {
		ev *Event
		o  occurrence
	}
	var hits []hit
	used := map[int64]bool{}
	for i := range events {
		ev := &events[i]
		occs, err := expandEvent(ev, excs[ev.ID], from, to, loc)
		if err != nil {
			return nil, err
		}
		for _, o := range occs {
			hits = append(hits, hit{ev, o})
			used[ev.ID] = true
		}
	}
	var ids []int64
	for _, id := range allIDs {
		if used[id] {
			ids = append(ids, id)
		}
	}
	rel, err := s.loadRelated(scope, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Occurrence, 0, len(hits))
	for _, h := range hits {
		out = append(out, s.toOccurrence(scope, h.ev, h.o, rel))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Start.Equal(out[j].Start) {
			return out[i].Start.Before(out[j].Start)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// Get returns the series master or single event with attachments.
func (s *Service) Get(scope services.AccessScope, id int64) (*EventDetail, error) {
	if err := scope.Require(services.CapCalendarRead); err != nil {
		return nil, err
	}
	ev, err := s.loadEvent(scope, id)
	if err != nil {
		return nil, err
	}
	rel, err := s.loadRelated(scope, []int64{id})
	if err != nil {
		return nil, err
	}
	att, err := s.Files.ListByOwner(scope.FamilyID, "event", id)
	if err != nil {
		return nil, err
	}
	o := occurrence{Original: ev.StartsAt.UTC(), Start: ev.StartsAt.UTC(), End: ev.EndsAt.UTC()}
	return &EventDetail{Occurrence: s.toOccurrence(scope, ev, o, rel), Attachments: att}, nil
}

// insertEvent stores a new event with participants. createdBy keeps the owner when a
// series is split.
func insertEvent(tx *sqlx.Tx, familyID int64, d *eventData, source string, sourceRef *string, createdBy *int64, updatedBy int64) (int64, error) {
	res, err := tx.Exec(`INSERT INTO events (family_id, title, description, location, starts_at, ends_at, all_day, rrule, rrule_tz, category, color,
			visibility, source, source_ref, created_by_user_id, updated_by_user_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`,
		familyID, d.Title, d.Description, d.Location, d.Start.UTC(), d.End.UTC(), d.AllDay, d.RRule, seriesZone(d), d.Category, d.Color,
		d.Visibility, source, sourceRef, createdBy, updatedBy)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	return id, replaceParticipants(tx, id, d)
}

// seriesZone is the rrule_tz value to store: only timed series keep their own zone.
func seriesZone(d *eventData) *string {
	if d.RRule == nil || d.AllDay {
		return nil
	}
	return d.RRuleTZ
}

func replaceParticipants(tx *sqlx.Tx, eventID int64, d *eventData) error {
	if _, err := tx.Exec(`DELETE FROM event_participants WHERE event_id = ?`, eventID); err != nil {
		return err
	}
	for _, pid := range d.PersonIDs {
		if _, err := tx.Exec(`INSERT INTO event_participants (event_id, person_id) VALUES (?, ?)`, eventID, pid); err != nil {
			return err
		}
	}
	for _, uid := range d.UserIDs {
		if _, err := tx.Exec(`INSERT INTO event_participants (event_id, user_id) VALUES (?, ?)`, eventID, uid); err != nil {
			return err
		}
	}
	return nil
}

// replaceReminders sets the reminders of one user.
func replaceReminders(tx *sqlx.Tx, eventID, userID int64, minutes []int) error {
	if _, err := tx.Exec(`DELETE FROM event_reminders WHERE event_id = ? AND user_id = ?`, eventID, userID); err != nil {
		return err
	}
	for _, m := range minutes {
		if _, err := tx.Exec(`INSERT INTO event_reminders (event_id, user_id, minutes_before) VALUES (?, ?, ?)`, eventID, userID, m); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) inTx(fn func(tx *sqlx.Tx) error) error {
	tx, err := s.DB.Beginx()
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Create stores a new manual event.
func (s *Service) Create(scope services.AccessScope, in EventInput) (*EventDetail, error) {
	if err := scope.Require(services.CapCalendarWrite); err != nil {
		return nil, err
	}
	d, err := s.normalize(scope, in)
	if err != nil {
		return nil, err
	}
	var id int64
	err = s.inTx(func(tx *sqlx.Tx) error {
		uid := scope.UserID
		if id, err = insertEvent(tx, scope.FamilyID, d, SourceManual, nil, &uid, scope.UserID); err != nil {
			return err
		}
		return replaceReminders(tx, id, scope.UserID, d.Reminders)
	})
	if err != nil {
		return nil, err
	}
	return s.Get(scope, id)
}

func parseOccurrence(v string) (time.Time, bool, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return time.Time{}, false, nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return time.Time{}, false, httpx.Invalid("invalid occurrence_start")
	}
	return t.UTC(), true, nil
}

func normScope(v string) (string, error) {
	switch v {
	case "", ScopeAll:
		return ScopeAll, nil
	case ScopeThis, ScopeFollowing:
		return v, nil
	}
	return "", httpx.Invalid("invalid scope")
}

// Update changes an event. For series, scope selects the occurrence (this), the
// occurrence and all later ones (following) or the whole series (all).
func (s *Service) Update(scope services.AccessScope, id int64, in EventInput) (*EventDetail, error) {
	ev, err := s.loadEditable(scope, id)
	if err != nil {
		return nil, err
	}
	// Only the creator may make an event private; otherwise the editor would lose access
	// while the creator keeps it.
	if in.Visibility == "private" && ev.Visibility != "private" && (ev.CreatedBy == nil || *ev.CreatedBy != scope.UserID) {
		return nil, httpx.Invalid("only the creator can make an event private")
	}
	// A handover event mirrors its time and place into the shared handover record, which
	// every member can read (and reminders email). A private edit would leak through it.
	if in.Visibility == "private" && linkedHandover(ev) {
		return nil, httpx.Invalid("a handover event cannot be private")
	}
	mode, err := normScope(in.Scope)
	if err != nil {
		return nil, err
	}
	occ, hasOcc, err := parseOccurrence(in.OccurrenceStart)
	if err != nil {
		return nil, err
	}
	loc := scope.Location()
	if ev.IsSeries() && mode != ScopeAll {
		if !hasOcc || !isOccurrence(ev, occ, loc) {
			return nil, httpx.Invalid("occurrence_start is not an occurrence of this series")
		}
		if mode == ScopeThis {
			// The series rule cannot change for a single occurrence.
			in.RRule = ""
		}
	}
	d, err := s.normalize(scope, in)
	if err != nil {
		return nil, err
	}
	if !ev.IsSeries() || mode == ScopeAll || (mode == ScopeFollowing && occ.Equal(ev.StartsAt)) {
		if err := s.updateAll(scope, ev, d, occ, hasOcc); err != nil {
			return nil, err
		}
		return s.Get(scope, id)
	}
	if mode == ScopeThis {
		newID, err := s.updateThis(scope, ev, d, occ)
		if err != nil {
			return nil, err
		}
		return s.Get(scope, newID)
	}
	newID, err := s.updateFollowing(scope, ev, d, occ)
	if err != nil {
		return nil, err
	}
	return s.Get(scope, newID)
}

func (s *Service) updateAll(scope services.AccessScope, ev *Event, d *eventData, occ time.Time, hasOcc bool) error {
	// The series keeps the zone it repeats in (imported series may use their own).
	d.RRuleTZ = ev.RRuleTZ
	loc := ev.zone(scope.Location())
	if d.AllDay {
		loc = scope.Location()
	}
	start, end := d.Start, d.End
	shifted := false
	// The edited occurrence may already be moved by an exception; time changes are
	// measured against its effective start and end, not its original slot.
	effStart, effEnd := occ, occ.Add(ev.EndsAt.Sub(ev.StartsAt))
	if ev.IsSeries() && hasOcc {
		excs, err := s.exceptionsFor([]int64{ev.ID})
		if err != nil {
			return err
		}
		for _, x := range excs[ev.ID] {
			if x.OriginalStart.Equal(occ) && x.StartsAt != nil {
				effStart = *x.StartsAt
				if x.EndsAt != nil {
					effEnd = *x.EndsAt
				}
			}
		}
	}
	timeUnchanged := hasOcc && d.Start.Equal(effStart) && d.End.Equal(effEnd)
	if ev.IsSeries() && d.RRule != nil && hasOcc && timeUnchanged {
		// Metadata-only edit: the series keeps its own timing.
		start, end = ev.StartsAt, ev.EndsAt
	} else if ev.IsSeries() && d.RRule != nil && hasOcc && !(occ.Equal(ev.StartsAt) && effStart.Equal(occ)) {
		// The client edited one occurrence: move the series start by the same change.
		start = shiftLocal(ev.StartsAt, effStart, d.Start, loc)
		if d.AllDay {
			end = time.Date(start.In(loc).Year(), start.In(loc).Month(), start.In(loc).Day()+dayDiff(d.Start.In(loc), d.End.In(loc)), 0, 0, 0, 0, loc).UTC()
		} else {
			end = start.Add(d.End.Sub(d.Start))
		}
		// Re-validate the rule against the new start (UNTIL must not lie before it).
		rr, err := normalizeRRule(*d.RRule, start, loc)
		if err != nil {
			return httpx.Invalid(err.Error())
		}
		d.RRule = &rr
	}
	if ev.IsSeries() && d.RRule != nil && !start.Equal(ev.StartsAt) {
		shifted = true
	}
	return s.inTx(func(tx *sqlx.Tx) error {
		if _, err := tx.Exec(`UPDATE events SET title = ?, description = ?, location = ?, starts_at = ?, ends_at = ?, all_day = ?, rrule = ?,
				rrule_tz = ?, category = ?, color = ?, visibility = ?, updated_by_user_id = ?, updated_at = UTC_TIMESTAMP()
			WHERE id = ? AND family_id = ?`,
			d.Title, d.Description, d.Location, start.UTC(), end.UTC(), d.AllDay, d.RRule, seriesZone(d), d.Category, d.Color, d.Visibility,
			scope.UserID, ev.ID, scope.FamilyID); err != nil {
			return err
		}
		// A planned handover follows its calendar event (time and place), so reminders
		// and the dashboard agree with the calendar.
		if linkedHandover(ev) {
			if hid, err := strconv.ParseInt(strings.TrimPrefix(*ev.SourceRef, "handover:"), 10, 64); err == nil {
				if _, err := tx.Exec(`UPDATE handovers SET scheduled_at = ?, location = ?, updated_at = UTC_TIMESTAMP()
					WHERE id = ? AND family_id = ? AND status = 'planned'`, start.UTC(), d.Location, hid, scope.FamilyID); err != nil {
					return err
				}
			}
		}
		if err := replaceParticipants(tx, ev.ID, d); err != nil {
			return err
		}
		if err := replaceReminders(tx, ev.ID, scope.UserID, d.Reminders); err != nil {
			return err
		}
		if d.Visibility == "private" {
			// Nobody else can see the event any more.
			if _, err := tx.Exec(`DELETE FROM event_confirmations WHERE event_id = ?`, ev.ID); err != nil {
				return err
			}
		}
		if d.RRule == nil {
			_, err := tx.Exec(`DELETE FROM event_exceptions WHERE event_id = ?`, ev.ID)
			return err
		}
		return fixExceptions(tx, ev, start, d, shifted, loc)
	})
}

// linkedHandover reports whether the event is the calendar entry of a handover.
func linkedHandover(ev *Event) bool {
	return ev.Source == "handover" && ev.SourceRef != nil && strings.HasPrefix(*ev.SourceRef, "handover:")
}

// fixExceptions moves exceptions with a shifted series and drops those that no longer
// belong to an occurrence.
func fixExceptions(tx *sqlx.Tx, old *Event, newStart time.Time, d *eventData, shifted bool, loc *time.Location) error {
	var excs []Exception
	if err := tx.Select(&excs, `SELECT id, event_id, original_start, cancelled, title, description, location, starts_at, ends_at
		FROM event_exceptions WHERE event_id = ?`, old.ID); err != nil {
		return err
	}
	if len(excs) == 0 {
		return nil
	}
	updated := Event{ID: old.ID, StartsAt: newStart, EndsAt: newStart.Add(d.End.Sub(d.Start)), AllDay: d.AllDay, RRule: d.RRule, RRuleTZ: seriesZone(d)}
	// Two phases: move kept keys to unique temporary values first, so shifting adjacent
	// exceptions never collides with the unique (event_id, original_start) key.
	type move struct {
		id   int64
		orig time.Time
	}
	var moves []move
	for _, exc := range excs {
		orig := exc.OriginalStart
		if shifted {
			orig = shiftLocal(orig, old.StartsAt, newStart, loc)
		}
		if !isOccurrence(&updated, orig, loc) {
			if _, err := tx.Exec(`DELETE FROM event_exceptions WHERE id = ?`, exc.ID); err != nil {
				return err
			}
			continue
		}
		// Overrides that only kept the original slot (e.g. renamed occurrences) follow
		// the series to its new time and duration.
		if err := releaseOriginalSlot(tx, old, exc, loc); err != nil {
			return err
		}
		if shifted {
			moves = append(moves, move{id: exc.ID, orig: orig})
		}
	}
	for _, m := range moves {
		if _, err := tx.Exec(`UPDATE event_exceptions SET original_start = DATE_ADD('1000-01-01', INTERVAL id SECOND) WHERE id = ?`, m.id); err != nil {
			return err
		}
	}
	for _, m := range moves {
		if _, err := tx.Exec(`UPDATE event_exceptions SET original_start = ? WHERE id = ?`, m.orig.UTC(), m.id); err != nil {
			return err
		}
	}
	return nil
}

// releaseOriginalSlot clears the stored times of an exception that only repeats the
// original slot of its occurrence in old (e.g. a renamed occurrence), so it inherits the
// times of the series it now belongs to. Genuinely rescheduled occurrences keep theirs.
func releaseOriginalSlot(tx *sqlx.Tx, old *Event, exc Exception, loc *time.Location) error {
	if exc.StartsAt == nil || exc.EndsAt == nil || !exc.StartsAt.Equal(exc.OriginalStart) ||
		!exc.EndsAt.Equal(occurrenceEnd(old, exc.OriginalStart, loc)) {
		return nil
	}
	_, err := tx.Exec(`UPDATE event_exceptions SET starts_at = NULL, ends_at = NULL WHERE id = ?`, exc.ID)
	return err
}

// updateThis changes a single occurrence. Title, description, location and times are
// stored as an exception; other changes detach the occurrence into its own event.
// It returns the ID of the event that now holds the occurrence.
func (s *Service) updateThis(scope services.AccessScope, ev *Event, d *eventData, occ time.Time) (int64, error) {
	same, err := s.sameSeriesFields(scope, ev, d)
	if err != nil {
		return 0, err
	}
	if same {
		// An empty string overrides the series value; NULL would inherit it again.
		desc, location := d.Description, d.Location
		if desc == nil {
			empty := ""
			desc = &empty
		}
		if location == nil {
			empty := ""
			location = &empty
		}
		err := s.inTx(func(tx *sqlx.Tx) error {
			return upsertException(tx, ev.ID, occ, false, &d.Title, desc, location, &d.Start, &d.End)
		})
		return ev.ID, err
	}
	var newID int64
	err = s.inTx(func(tx *sqlx.Tx) error {
		if err := upsertException(tx, ev.ID, occ, true, nil, nil, nil, nil, nil); err != nil {
			return err
		}
		d.RRule = nil
		if newID, err = insertEvent(tx, scope.FamilyID, d, SourceManual, nil, ev.CreatedBy, scope.UserID); err != nil {
			return err
		}
		if err := copyReminders(tx, ev.ID, newID, scope.UserID); err != nil {
			return err
		}
		return replaceReminders(tx, newID, scope.UserID, d.Reminders)
	})
	return newID, err
}

// sameSeriesFields reports whether d only changes fields an exception can hold.
func (s *Service) sameSeriesFields(scope services.AccessScope, ev *Event, d *eventData) (bool, error) {
	if d.AllDay != ev.AllDay || d.Visibility != ev.Visibility || !eqPtr(d.Category, ev.Category) || !eqPtr(d.Color, ev.Color) {
		return false, nil
	}
	rel, err := s.loadRelated(scope, []int64{ev.ID})
	if err != nil {
		return false, err
	}
	var persons, users []int64
	for _, p := range rel.participants[ev.ID] {
		if p.PersonID != nil {
			persons = append(persons, *p.PersonID)
		}
		if p.UserID != nil {
			users = append(users, *p.UserID)
		}
	}
	if !eqIDs(uniqueIDs(persons), d.PersonIDs) || !eqIDs(uniqueIDs(users), d.UserIDs) {
		return false, nil
	}
	mine := rel.reminders[ev.ID]
	if len(mine) != len(d.Reminders) {
		return false, nil
	}
	for i := range mine {
		if mine[i] != d.Reminders[i] {
			return false, nil
		}
	}
	return true, nil
}

func eqPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func eqIDs(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func upsertException(tx *sqlx.Tx, eventID int64, original time.Time, cancelled bool, title, description, location *string, start, end *time.Time) error {
	_, err := tx.Exec(`INSERT INTO event_exceptions (event_id, original_start, cancelled, title, description, location, starts_at, ends_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE cancelled = VALUES(cancelled), title = VALUES(title), description = VALUES(description),
			location = VALUES(location), starts_at = VALUES(starts_at), ends_at = VALUES(ends_at)`,
		eventID, original.UTC(), cancelled, title, description, location, nullableTime(start), nullableTime(end))
	return err
}

// copyReminders copies the reminders of other users to a new event (the editor's own
// reminders are set from the request).
func copyReminders(tx *sqlx.Tx, fromID, toID, exceptUser int64) error {
	_, err := tx.Exec(`INSERT INTO event_reminders (event_id, user_id, minutes_before)
		SELECT ?, user_id, minutes_before FROM event_reminders WHERE event_id = ? AND user_id <> ?`, toID, fromID, exceptUser)
	return err
}

// updateFollowing ends the series before occ and starts a new series with the changes.
func (s *Service) updateFollowing(scope services.AccessScope, ev *Event, d *eventData, occ time.Time) (int64, error) {
	loc := scope.Location()
	d.RRuleTZ = ev.RRuleTZ
	truncated, err := setUntil(*ev.RRule, occ.Add(-time.Second))
	if err != nil {
		return 0, err
	}
	// Keep the remaining COUNT when the rule is unchanged or only the weekdays moved
	// (dragging an occurrence to another day) and the limit itself was not edited.
	if d.RRule != nil && (*d.RRule == *ev.RRule || sameRuleExceptByDay(*d.RRule, *ev.RRule)) {
		if c := ruleCount(*ev.RRule); c > 0 {
			left := c - countBefore(ev, occ, loc)
			if left < 1 {
				left = 1
			}
			rr, err := withCount(*d.RRule, left)
			if err != nil {
				return 0, err
			}
			d.RRule = &rr
		}
	}
	var newID int64
	err = s.inTx(func(tx *sqlx.Tx) error {
		if _, err := tx.Exec(`UPDATE events SET rrule = ?, updated_by_user_id = ?, updated_at = UTC_TIMESTAMP() WHERE id = ? AND family_id = ?`,
			truncated, scope.UserID, ev.ID, scope.FamilyID); err != nil {
			return err
		}
		if newID, err = insertEvent(tx, scope.FamilyID, d, SourceManual, nil, ev.CreatedBy, scope.UserID); err != nil {
			return err
		}
		if err := carryExceptions(tx, ev, newID, d, occ, loc); err != nil {
			return err
		}
		if err := copyReminders(tx, ev.ID, newID, scope.UserID); err != nil {
			return err
		}
		return replaceReminders(tx, newID, scope.UserID, d.Reminders)
	})
	return newID, err
}

// carryExceptions moves the exceptions after occ from the truncated series to the new
// series that starts at d.Start. Keys follow a moved start like a series shift; the
// exception of occ itself (replaced by the edit) and exceptions that are no longer
// occurrences of the new rule are dropped.
func carryExceptions(tx *sqlx.Tx, old *Event, newID int64, d *eventData, occ time.Time, family *time.Location) error {
	var excs []Exception
	if err := tx.Select(&excs, `SELECT id, event_id, original_start, cancelled, title, description, location, starts_at, ends_at
		FROM event_exceptions WHERE event_id = ? AND original_start >= ?`, old.ID, occ.UTC()); err != nil {
		return err
	}
	next := Event{ID: newID, StartsAt: d.Start, EndsAt: d.End, AllDay: d.AllDay, RRule: d.RRule, RRuleTZ: seriesZone(d)}
	zone := old.zone(family)
	for _, exc := range excs {
		key := exc.OriginalStart
		if !d.Start.Equal(occ) {
			key = shiftLocal(key, occ, d.Start, zone)
		}
		if d.RRule == nil || exc.OriginalStart.Equal(occ) || !isOccurrence(&next, key, family) {
			if _, err := tx.Exec(`DELETE FROM event_exceptions WHERE id = ?`, exc.ID); err != nil {
				return err
			}
			continue
		}
		// Overrides that only kept their original slot follow the new series' timing.
		if err := releaseOriginalSlot(tx, old, exc, family); err != nil {
			return err
		}
		// The new series has no exceptions yet and the shift keeps keys distinct, so
		// moving one row at a time cannot collide with the unique key.
		if _, err := tx.Exec(`UPDATE event_exceptions SET event_id = ?, original_start = ? WHERE id = ?`, newID, key.UTC(), exc.ID); err != nil {
			return err
		}
	}
	return nil
}

// Delete removes an event, one occurrence (this) or an occurrence and all later ones (following).
func (s *Service) Delete(scope services.AccessScope, id int64, mode, occurrenceStart string) error {
	ev, err := s.loadEditable(scope, id)
	if err != nil {
		return err
	}
	if mode, err = normScope(mode); err != nil {
		return err
	}
	occ, hasOcc, err := parseOccurrence(occurrenceStart)
	if err != nil {
		return err
	}
	loc := scope.Location()
	if ev.IsSeries() && mode != ScopeAll {
		if !hasOcc || !isOccurrence(ev, occ, loc) {
			return httpx.Invalid("occurrence_start is not an occurrence of this series")
		}
		if mode == ScopeThis {
			return s.inTx(func(tx *sqlx.Tx) error {
				return upsertException(tx, ev.ID, occ, true, nil, nil, nil, nil, nil)
			})
		}
		if occ.After(ev.StartsAt) {
			truncated, err := setUntil(*ev.RRule, occ.Add(-time.Second))
			if err != nil {
				return err
			}
			return s.inTx(func(tx *sqlx.Tx) error {
				if _, err := tx.Exec(`UPDATE events SET rrule = ?, updated_by_user_id = ?, updated_at = UTC_TIMESTAMP() WHERE id = ? AND family_id = ?`,
					truncated, scope.UserID, ev.ID, scope.FamilyID); err != nil {
					return err
				}
				_, err := tx.Exec(`DELETE FROM event_exceptions WHERE event_id = ? AND original_start >= ?`, ev.ID, occ.UTC())
				return err
			})
		}
	}
	return s.deleteEvent(scope.FamilyID, ev.ID)
}

func (s *Service) deleteEvent(familyID, id int64) error {
	if err := s.Files.DeleteByOwner(familyID, "event", id); err != nil {
		return fmt.Errorf("delete event files: %w", err)
	}
	_, err := s.DB.Exec(`DELETE FROM events WHERE id = ? AND family_id = ?`, id, familyID)
	return err
}

// sameRuleExceptByDay reports whether two RRULEs differ at most in BYDAY.
func sameRuleExceptByDay(a, b string) bool {
	norm := func(r string) string {
		var parts []string
		for _, p := range strings.Split(strings.TrimPrefix(r, "RRULE:"), ";") {
			if p != "" && !strings.HasPrefix(strings.ToUpper(p), "BYDAY=") {
				parts = append(parts, strings.ToUpper(p))
			}
		}
		sort.Strings(parts)
		return strings.Join(parts, ";")
	}
	return norm(a) == norm(b)
}
