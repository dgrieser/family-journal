package handovers

import (
	"context"
	"fmt"
	"strings"
	"time"

	"familyjournal/backend/internal/notify"
)

type reminderRow struct {
	ID          int64     `db:"id"`
	FamilyID    int64     `db:"family_id"`
	Timezone    string    `db:"timezone"`
	FromUserID  *int64    `db:"from_user_id"`
	ToUserID    *int64    `db:"to_user_id"`
	ScheduledAt time.Time `db:"scheduled_at"`
	Location    *string   `db:"location"`
	PersonName  *string   `db:"person_name"`
	OpenItems   int       `db:"open_items"`
}

// RunReminders notifies the members of upcoming handovers once their personal lead
// time (handover_settings, default 3 hours) is reached. Recipients are the giving and
// the receiving member, or all owners and parents when neither is set. The DedupeKey
// contains the time, so a rescheduled handover is announced again.
func (s *Service) RunReminders(ctx context.Context, now time.Time) error {
	now = now.UTC()
	var rows []reminderRow
	if err := s.DB.SelectContext(ctx, &rows, `SELECT h.id, h.family_id, f.timezone, h.from_user_id, h.to_user_id, h.scheduled_at, h.location,
			p.name AS person_name,
			(SELECT COUNT(*) FROM handover_items i WHERE i.handover_id = h.id AND i.checked = FALSE) AS open_items
		FROM handovers h JOIN families f ON f.id = h.family_id LEFT JOIN persons p ON p.id = h.person_id
		WHERE h.status = 'planned' AND h.scheduled_at > ? AND h.scheduled_at <= ?`,
		now, now.Add(MaxRemindHours*time.Hour)); err != nil {
		return err
	}
	for _, r := range rows {
		var recipients []int64
		for _, uid := range []*int64{r.FromUserID, r.ToUserID} {
			if uid != nil {
				recipients = append(recipients, *uid)
			}
		}
		if len(recipients) == 0 {
			if err := s.DB.SelectContext(ctx, &recipients, `SELECT user_id FROM family_members WHERE family_id = ? AND role IN ('owner','parent')`, r.FamilyID); err != nil {
				return err
			}
		}
		for _, uid := range recipients {
			if !s.isMember(r.FamilyID, uid) {
				continue
			}
			hours := DefaultRemindHours
			if err := s.DB.GetContext(ctx, &hours, `SELECT remind_hours FROM handover_settings WHERE user_id = ?`, uid); err != nil {
				hours = DefaultRemindHours
			}
			if hours <= 0 || now.Before(r.ScheduledAt.Add(-time.Duration(hours)*time.Hour)) {
				continue
			}
			_ = s.Notify.Send(reminderMessage(r, uid, userLocale(s.DB, uid)))
		}
	}
	return nil
}

func reminderMessage(r reminderRow, uid int64, locale string) notify.Message {
	loc := time.UTC
	if l, err := time.LoadLocation(r.Timezone); err == nil {
		loc = l
	}
	layout := "02.01. 15:04"
	if locale == "en" {
		layout = "Jan 2, 15:04"
	}
	title := fmt.Sprintf(msg(locale, "reminder_title"), r.ScheduledAt.In(loc).Format(layout))
	if r.PersonName != nil {
		title += " (" + *r.PersonName + ")"
	}
	var body []string
	if r.Location != nil {
		body = append(body, fmt.Sprintf(msg(locale, "reminder_place"), *r.Location))
	}
	if r.OpenItems > 0 {
		body = append(body, fmt.Sprintf(msg(locale, "reminder_open"), r.OpenItems))
	} else {
		body = append(body, msg(locale, "reminder_none"))
	}
	return notify.Message{
		FamilyID: r.FamilyID, UserIDs: []int64{uid}, Kind: "handover.reminder",
		Title: title, Body: strings.Join(body, "\n"), Link: fmt.Sprintf("/handovers/%d", r.ID),
		DedupeKey: fmt.Sprintf("handover.reminder:%d:%d", r.ID, r.ScheduledAt.Unix()),
	}
}

func (s *Service) isMember(familyID, userID int64) bool {
	var n int
	if err := s.DB.Get(&n, `SELECT COUNT(*) FROM family_members WHERE family_id = ? AND user_id = ?`, familyID, userID); err != nil {
		return false
	}
	return n > 0
}
