package lists

import (
	"context"
	"fmt"
	"time"

	"familyjournal/backend/internal/notify"
)

// reminderWindow limits reminders to recently reached times, so items that were due
// long ago do not trigger a flood of notifications (for example after a downtime).
const reminderWindow = 24 * time.Hour

type dueRow struct {
	ItemID     int64      `db:"item_id"`
	ListID     int64      `db:"list_id"`
	FamilyID   int64      `db:"family_id"`
	ListTitle  string     `db:"list_title"`
	Text       string     `db:"text"`
	Assignee   *int64     `db:"assignee_user_id"`
	Creator    *int64     `db:"created_by_user_id"`
	Visibility string     `db:"visibility"`
	DueAt      *time.Time `db:"due_at"`
	RemindAt   *time.Time `db:"remind_at"`
}

// RunReminders notifies about open items whose reminder or due time was reached.
// The assignee gets the notification, otherwise the creator of the list. It is
// idempotent through the DedupeKey (item and time).
func (s *Service) RunReminders(ctx context.Context, now time.Time) error {
	now = now.UTC()
	since := now.Add(-reminderWindow)
	var rows []dueRow
	if err := s.DB.SelectContext(ctx, &rows, `SELECT i.id AS item_id, l.id AS list_id, l.family_id, l.title AS list_title, i.text,
			i.assignee_user_id, l.created_by_user_id, l.visibility, i.due_at, i.remind_at
		FROM list_items i JOIN lists l ON l.id = i.list_id
		WHERE i.done = FALSE AND ((i.remind_at <= ? AND i.remind_at > ?) OR (i.due_at <= ? AND i.due_at > ?))`,
		now, since, now, since); err != nil {
		return err
	}
	for _, r := range rows {
		uid := r.Creator
		if r.Assignee != nil {
			uid = r.Assignee
		}
		if uid == nil || !s.canSeeList(r.FamilyID, *uid, r.Visibility, r.Creator) {
			continue
		}
		locale := userLocale(s.DB, *uid)
		link := fmt.Sprintf("/lists/%d", r.ListID)
		if r.RemindAt != nil && !r.RemindAt.After(now) && r.RemindAt.After(since) {
			_ = s.Notify.Send(notify.Message{
				FamilyID: r.FamilyID, UserIDs: []int64{*uid}, Kind: "todo.due",
				Title: fmt.Sprintf(msg(locale, "remind_title"), r.Text), Body: r.ListTitle, Link: link,
				DedupeKey: fmt.Sprintf("todo.remind:%d:%d", r.ItemID, r.RemindAt.Unix()),
			})
		}
		if r.DueAt != nil && !r.DueAt.After(now) && r.DueAt.After(since) {
			_ = s.Notify.Send(notify.Message{
				FamilyID: r.FamilyID, UserIDs: []int64{*uid}, Kind: "todo.due",
				Title: fmt.Sprintf(msg(locale, "due_title"), r.Text), Body: r.ListTitle, Link: link,
				DedupeKey: fmt.Sprintf("todo.due:%d:%d", r.ItemID, r.DueAt.Unix()),
			})
		}
	}
	return nil
}

// canSeeList applies the current list visibility to a notification recipient, so
// reminders never reveal lists the user can no longer open.
func (s *Service) canSeeList(familyID, userID int64, visibility string, creator *int64) bool {
	var role string
	if err := s.DB.Get(&role, `SELECT fm.role FROM family_members fm JOIN users u ON u.id = fm.user_id
		WHERE fm.family_id = ? AND fm.user_id = ? AND u.active = TRUE`, familyID, userID); err != nil {
		return false
	}
	switch visibility {
	case "private":
		return creator != nil && *creator == userID
	case "parents":
		return role == "owner" || role == "parent"
	default:
		return true
	}
}
