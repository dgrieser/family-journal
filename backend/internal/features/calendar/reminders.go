package calendar

import (
	"context"
	"fmt"
	"log"
	"time"

	"familyjournal/backend/internal/notify"
)

// reminderGrace is how late a reminder may still be sent (for example after a restart).
const reminderGrace = time.Hour

type reminderRow struct {
	Event
	UserID   int64  `db:"r_user_id"`
	Minutes  int    `db:"r_minutes"`
	Locale   string `db:"r_locale"`
	Timezone string `db:"r_timezone"`
}

// SendDueReminders sends every reminder whose time (occurrence start minus minutes)
// lies in (now - grace, now]. event_reminder_log makes each reminder go out once.
func (s *Service) SendDueReminders(ctx context.Context, now time.Time) error {
	now = now.UTC()
	var rows []reminderRow
	err := s.DB.SelectContext(ctx, &rows, `SELECT `+eventColumns+`, r.user_id AS r_user_id, r.minutes_before AS r_minutes,
			u.locale AS r_locale, f.timezone AS r_timezone
		FROM event_reminders r
		JOIN events e ON e.id = r.event_id
		JOIN families f ON f.id = e.family_id
		JOIN family_members fm ON fm.user_id = r.user_id AND fm.family_id = e.family_id
		JOIN users u ON u.id = r.user_id AND u.active = TRUE
		WHERE (e.visibility = 'family' OR e.created_by_user_id = r.user_id)
		  AND ((e.starts_at <= ? AND (e.rrule IS NOT NULL OR e.starts_at > ?))
		    OR EXISTS (SELECT 1 FROM event_exceptions x WHERE x.event_id = e.id AND x.cancelled = FALSE
		      AND x.starts_at IS NOT NULL AND x.starts_at <= ? AND x.starts_at > ?))`,
		now.Add(maxReminderMins*time.Minute), now.Add(-reminderGrace), now.Add(maxReminderMins*time.Minute), now.Add(-reminderGrace))
	if err != nil {
		return err
	}
	excCache := map[int64][]Exception{}
	for i := range rows {
		r := &rows[i]
		if err := ctx.Err(); err != nil {
			return err
		}
		loc, err := time.LoadLocation(r.Timezone)
		if err != nil {
			loc = time.UTC
		}
		lead := time.Duration(r.Minutes) * time.Minute
		// Occurrence starts whose reminder time falls into (now - grace, now].
		from, to := now.Add(lead-reminderGrace), now.Add(lead).Add(time.Second)
		excs, ok := excCache[r.ID]
		if !ok && r.IsSeries() {
			m, err := s.exceptionsFor([]int64{r.ID})
			if err != nil {
				return err
			}
			excs = m[r.ID]
			excCache[r.ID] = excs
		}
		occs, err := expandEvent(&r.Event, excs, from, to, loc)
		if err != nil {
			log.Printf("calendar reminders: %v", err)
			continue
		}
		for _, o := range occs {
			fire := o.Start.Add(-lead)
			if o.Start.Before(from) || !o.Start.Before(to) || fire.After(now) {
				continue
			}
			if err := s.sendReminder(r, o, loc); err != nil {
				log.Printf("calendar reminder event %d user %d: %v", r.ID, r.UserID, err)
			}
		}
	}
	return nil
}

func (s *Service) sendReminder(r *reminderRow, o occurrence, loc *time.Location) error {
	// Skip reminders already logged. The log row is written only after delivery; the
	// notification's DedupeKey keeps a retry after a crash from sending it twice.
	var sent bool
	if err := s.DB.Get(&sent, `SELECT EXISTS(SELECT 1 FROM event_reminder_log WHERE event_id = ? AND user_id = ? AND minutes_before = ? AND occurrence_start = ?)`,
		r.ID, r.UserID, r.Minutes, o.Original.UTC()); err != nil {
		return err
	}
	if sent {
		return nil
	}
	title := r.Title
	if o.Exc != nil && o.Exc.Title != nil {
		title = *o.Exc.Title
	}
	body := msg(r.Locale, "reminder.body", formatWhen(o.Start, r.AllDay, loc, r.Locale))
	location := r.Location
	if o.Exc != nil && o.Exc.Location != nil {
		location = o.Exc.Location
	}
	if location != nil {
		body += "\n" + *location
	}
	if err := s.Notify.Send(notify.Message{
		FamilyID:  r.FamilyID,
		UserIDs:   []int64{r.UserID},
		Kind:      "event.reminder",
		Title:     msg(r.Locale, "reminder.title", title),
		Body:      body,
		Link:      eventLink(&r.Event, o.Start, loc),
		DedupeKey: fmt.Sprintf("event.reminder:%d:%d:%d", r.ID, r.Minutes, o.Original.Unix()),
	}); err != nil {
		return err // not logged: the next run retries within the grace period
	}
	_, err := s.DB.Exec(`INSERT IGNORE INTO event_reminder_log (event_id, user_id, minutes_before, occurrence_start, sent_at)
		VALUES (?, ?, ?, ?, UTC_TIMESTAMP())`, r.ID, r.UserID, r.Minutes, o.Original.UTC())
	return err
}
