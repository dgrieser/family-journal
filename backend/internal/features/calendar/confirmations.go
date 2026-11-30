package calendar

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/notify"
	"familyjournal/backend/internal/services"
)

// messages holds the notification texts per locale.
var messages = map[string]map[string]string{
	"de": {
		"confirm.request":  "Bitte Termin bestätigen: %s",
		"confirm.body":     "%s bittet dich, den Termin am %s zu bestätigen.",
		"confirm.accepted": "Termin bestätigt: %s",
		"confirm.declined": "Termin abgelehnt: %s",
		"confirm.decided":  "%s hat geantwortet (%s).",
		"reminder.title":   "Erinnerung: %s",
		"reminder.body":    "Beginn: %s",
		"all_day":          "ganztägig",
	},
	"en": {
		"confirm.request":  "Please confirm: %s",
		"confirm.body":     "%s asks you to confirm the event on %s.",
		"confirm.accepted": "Event confirmed: %s",
		"confirm.declined": "Event declined: %s",
		"confirm.decided":  "%s answered (%s).",
		"reminder.title":   "Reminder: %s",
		"reminder.body":    "Starts: %s",
		"all_day":          "all day",
	},
}

func msg(locale, key string, args ...any) string {
	m, ok := messages[locale]
	if !ok {
		m = messages["de"]
	}
	return fmt.Sprintf(m[key], args...)
}

// formatWhen formats an occurrence start for notifications in the family timezone.
func formatWhen(t time.Time, allDay bool, loc *time.Location, locale string) string {
	l := t.In(loc)
	if locale == "en" {
		if allDay {
			return l.Format("Mon, 2 Jan 2006") + " (" + msg(locale, "all_day") + ")"
		}
		return l.Format("Mon, 2 Jan 2006 15:04")
	}
	days := []string{"So.", "Mo.", "Di.", "Mi.", "Do.", "Fr.", "Sa."}
	if allDay {
		return days[l.Weekday()] + " " + l.Format("02.01.2006") + " (" + msg(locale, "all_day") + ")"
	}
	return days[l.Weekday()] + " " + l.Format("02.01.2006 15:04") + " Uhr"
}

func eventLink(ev *Event, start time.Time, loc *time.Location) string {
	return fmt.Sprintf("/calendar?date=%s&event=%d", start.In(loc).Format("2006-01-02"), ev.ID)
}

// nextStart returns the start of the next actual occurrence of ev (exceptions applied),
// or the series start when no occurrence is left.
func (s *Service) nextStart(ev *Event, now time.Time, loc *time.Location) (time.Time, error) {
	if !ev.IsSeries() {
		return ev.StartsAt, nil
	}
	excs, err := s.exceptionsFor([]int64{ev.ID})
	if err != nil {
		return time.Time{}, err
	}
	if o, ok := nextOccurrence(ev, excs[ev.ID], now, loc); ok {
		return o.Start, nil
	}
	return ev.StartsAt, nil
}

// RequestConfirmations asks members to confirm an event and notifies them.
func (s *Service) RequestConfirmations(scope services.AccessScope, id int64, userIDs []int64) error {
	ev, err := s.loadEditable(scope, id)
	if err != nil {
		return err
	}
	if ev.Visibility == "private" {
		return httpx.Invalid("private events cannot be confirmed by others")
	}
	ids := uniqueIDs(userIDs)
	if len(ids) == 0 {
		return httpx.Invalid("choose at least one member")
	}
	for _, uid := range ids {
		if uid == scope.UserID {
			return httpx.Invalid("you cannot ask yourself")
		}
	}
	if err := s.checkMembers(scope.FamilyID, ids); err != nil {
		return err
	}
	now := s.now()
	for _, uid := range ids {
		if _, err := s.DB.Exec(`INSERT INTO event_confirmations (event_id, user_id, status, requested_by_user_id, created_at)
			VALUES (?, ?, 'pending', ?, ?)
			ON DUPLICATE KEY UPDATE status = 'pending', comment = NULL, requested_by_user_id = VALUES(requested_by_user_id),
				created_at = VALUES(created_at), decided_at = NULL`, ev.ID, uid, scope.UserID, now); err != nil {
			return err
		}
	}
	loc := scope.Location()
	start, err := s.nextStart(ev, now, loc)
	if err != nil {
		return err
	}
	requester, _ := s.userInfo(scope.UserID)
	for _, uid := range ids {
		_, locale := s.userInfo(uid)
		_ = s.Notify.Send(notify.Message{
			FamilyID:  scope.FamilyID,
			UserIDs:   []int64{uid},
			Kind:      "event.confirmation",
			Title:     msg(locale, "confirm.request", ev.Title),
			Body:      msg(locale, "confirm.body", requester, formatWhen(start, ev.AllDay, loc, locale)),
			Link:      eventLink(ev, start, loc),
			DedupeKey: fmt.Sprintf("event.confirmation.request:%d:%d:%d", ev.ID, uid, now.Unix()),
		})
	}
	return nil
}

// RespondConfirmation accepts or declines a request to the current user and notifies
// the requester.
func (s *Service) RespondConfirmation(scope services.AccessScope, id int64, status string, comment *string) error {
	if err := scope.Require(services.CapCalendarRead); err != nil {
		return err
	}
	if status != "accepted" && status != "declined" {
		return httpx.Invalid("status must be accepted or declined")
	}
	c := trimPtr(comment, 500)
	if comment != nil && utf8.RuneCountInString(strings.TrimSpace(*comment)) > 500 {
		return httpx.Invalid("comment is too long")
	}
	ev, err := s.loadEvent(scope, id)
	if err != nil {
		return err
	}
	var requestedBy *int64
	if err := s.DB.Get(&requestedBy, `SELECT requested_by_user_id FROM event_confirmations WHERE event_id = ? AND user_id = ?`, ev.ID, scope.UserID); err != nil {
		return err
	}
	now := s.now()
	if _, err := s.DB.Exec(`UPDATE event_confirmations SET status = ?, comment = ?, decided_at = ? WHERE event_id = ? AND user_id = ?`,
		status, c, now, ev.ID, scope.UserID); err != nil {
		return err
	}
	if requestedBy == nil || *requestedBy == scope.UserID {
		return nil
	}
	loc := scope.Location()
	start, err := s.nextStart(ev, now, loc)
	if err != nil {
		return err
	}
	name, _ := s.userInfo(scope.UserID)
	_, locale := s.userInfo(*requestedBy)
	key := "confirm.accepted"
	if status == "declined" {
		key = "confirm.declined"
	}
	body := msg(locale, "confirm.decided", name, formatWhen(start, ev.AllDay, loc, locale))
	if c != nil {
		body += "\n\n" + *c
	}
	_ = s.Notify.Send(notify.Message{
		FamilyID:  scope.FamilyID,
		UserIDs:   []int64{*requestedBy},
		Kind:      "event.confirmation",
		Title:     msg(locale, key, ev.Title),
		Body:      body,
		Link:      eventLink(ev, start, loc),
		DedupeKey: fmt.Sprintf("event.confirmation.answer:%d:%d:%d", ev.ID, scope.UserID, now.Unix()),
	})
	return nil
}

// WithdrawConfirmation removes a request.
func (s *Service) WithdrawConfirmation(scope services.AccessScope, id, userID int64) error {
	ev, err := s.loadEditable(scope, id)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(`DELETE FROM event_confirmations WHERE event_id = ? AND user_id = ?`, ev.ID, userID)
	return err
}

// PendingConfirmations lists requests waiting for the current user (for the dashboard).
func (s *Service) PendingConfirmations(scope services.AccessScope) ([]PendingConfirmation, error) {
	if err := scope.Require(services.CapCalendarRead); err != nil {
		return nil, err
	}
	var rows []struct {
		Event
		RequestedBy *int64    `db:"c_requested_by"`
		RequestedAt time.Time `db:"c_created_at"`
		Requester   *string   `db:"c_requester"`
	}
	err := s.DB.Select(&rows, `SELECT `+eventColumns+`, c.requested_by_user_id AS c_requested_by, c.created_at AS c_created_at,
			COALESCE(NULLIF(u.display_name, ''), u.email) AS c_requester
		FROM event_confirmations c
		JOIN events e ON e.id = c.event_id
		LEFT JOIN users u ON u.id = c.requested_by_user_id
		WHERE c.user_id = ? AND c.status = 'pending' AND `+visibleWhere+`
		ORDER BY c.created_at DESC`, scope.UserID, scope.FamilyID, scope.UserID)
	if err != nil {
		return nil, err
	}
	loc := scope.Location()
	now := s.now()
	var seriesIDs []int64
	for i := range rows {
		if rows[i].IsSeries() {
			seriesIDs = append(seriesIDs, rows[i].ID)
		}
	}
	excs, err := s.exceptionsFor(seriesIDs)
	if err != nil {
		return nil, err
	}
	out := make([]PendingConfirmation, 0, len(rows))
	for i := range rows {
		ev := &rows[i].Event
		o := occurrence{Start: ev.StartsAt.UTC(), End: ev.EndsAt.UTC()}
		if n, ok := nextOccurrence(ev, excs[ev.ID], now, loc); ok {
			o = n
		}
		p := PendingConfirmation{
			EventID: ev.ID, Title: ev.Title, Start: o.Start, End: o.End, AllDay: ev.AllDay,
			Series: ev.IsSeries(), RequestedBy: rows[i].RequestedBy, RequestedAt: rows[i].RequestedAt,
		}
		if rows[i].Requester != nil {
			p.RequestedName = *rows[i].Requester
		}
		out = append(out, p)
	}
	return out, nil
}
