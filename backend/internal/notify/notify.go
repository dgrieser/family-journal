// Package notify writes in-app notifications and sends them by email when the user
// enabled email for that kind.
//
//	deps.Notify.Send(notify.Message{
//	    FamilyID: scope.FamilyID, UserIDs: []int64{assignee},
//	    Kind: "todo.assigned", Title: "Neue Aufgabe", Body: item.Text,
//	    Link: "/lists/12", DedupeKey: "todo.assigned:345",
//	})
//
// A DedupeKey makes Send idempotent per user (the scheduler may run a job twice).
package notify

import (
	"fmt"
	"log"
	"strings"
	"time"

	"familyjournal/backend/internal/email"

	"github.com/jmoiron/sqlx"
)

// Known kinds; features may use other kinds as well. The UI lists these for preferences.
var Kinds = []string{
	"event.reminder", "event.confirmation", "campaign.followup", "todo.assigned", "todo.due",
	"handover.reminder", "handover.new", "discussion.message", "document.new", "expense.new", "digest",
}

// Message is one notification for one or more users.
type Message struct {
	FamilyID  int64
	UserIDs   []int64
	Kind      string
	Title     string
	Body      string
	Link      string // app path, e.g. "/campaigns/3"
	DedupeKey string
}

// Notification is a stored notification.
type Notification struct {
	ID        int64      `db:"id" json:"id"`
	Kind      string     `db:"kind" json:"kind"`
	Title     string     `db:"title" json:"title"`
	Body      *string    `db:"body" json:"body"`
	Link      *string    `db:"link" json:"link"`
	ReadAt    *time.Time `db:"read_at" json:"read_at"`
	CreatedAt time.Time  `db:"created_at" json:"created_at"`
}

// Pref is a per-kind delivery preference.
type Pref struct {
	Kind  string `db:"kind" json:"kind"`
	InApp bool   `db:"in_app" json:"in_app"`
	Email bool   `db:"email" json:"email"`
}

// Service stores and delivers notifications.
type Service struct {
	DB      *sqlx.DB
	Email   email.Sender
	BaseURL string
	// Async sends emails in goroutines (true in production, false in tests).
	Async bool
}

// Send stores the notification for every user and emails those who opted in.
// Errors for single users are logged and do not stop the others.
func (s *Service) Send(m Message) error {
	var firstErr error
	for _, uid := range m.UserIDs {
		if err := s.sendOne(uid, m); err != nil {
			log.Printf("notify %s user %d: %v", m.Kind, uid, err)
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

func (s *Service) sendOne(userID int64, m Message) error {
	// Never deliver family information to users who left the family or were deactivated.
	var member bool
	if err := s.DB.Get(&member, `SELECT EXISTS(SELECT 1 FROM family_members fm JOIN users u ON u.id = fm.user_id
		WHERE fm.user_id = ? AND fm.family_id = ? AND u.active = TRUE)`, userID, m.FamilyID); err != nil {
		return err
	}
	if !member {
		return nil
	}
	pref := s.pref(userID, m.Kind)
	var dedupe any
	if m.DedupeKey != "" {
		dedupe = m.DedupeKey
	}
	if pref.InApp {
		res, err := s.DB.Exec(`INSERT IGNORE INTO notifications (user_id, family_id, kind, title, body, link, dedupe_key, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP())`, userID, m.FamilyID, m.Kind, truncate(m.Title, 255), m.Body, nullable(m.Link), dedupe)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 && m.DedupeKey != "" {
			return nil // already delivered
		}
	} else if m.DedupeKey != "" {
		// Still record the key so that email is not sent twice.
		res, err := s.DB.Exec(`INSERT IGNORE INTO notifications (user_id, family_id, kind, title, body, link, dedupe_key, hidden, read_at, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, TRUE, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, userID, m.FamilyID, m.Kind, truncate(m.Title, 255), m.Body, nullable(m.Link), dedupe)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
	}
	if !pref.Email || s.Email == nil {
		return nil
	}
	var addr string
	if err := s.DB.Get(&addr, `SELECT email FROM users WHERE id = ? AND active = TRUE`, userID); err != nil {
		return nil
	}
	body := m.Body
	if m.Link != "" {
		body += "\r\n\r\n" + strings.TrimRight(s.BaseURL, "/") + m.Link
	}
	body += "\r\n\r\nFamily Journal"
	send := func() {
		if err := s.Email.Send(addr, m.Title, body); err != nil {
			log.Printf("notify email to user %d: %v", userID, err)
		}
	}
	if s.Async {
		go send()
	} else {
		send()
	}
	return nil
}

func (s *Service) pref(userID int64, kind string) Pref {
	p := Pref{Kind: kind, InApp: true, Email: false}
	_ = s.DB.Get(&p, `SELECT kind, in_app, email FROM notification_prefs WHERE user_id = ? AND kind = ?`, userID, kind)
	return p
}

// List returns the newest notifications of a user in their current family.
func (s *Service) List(userID int64, unreadOnly bool, limit int) ([]Notification, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := `SELECT id, kind, title, body, link, read_at, created_at FROM notifications WHERE user_id = ? AND hidden = FALSE AND family_id = (SELECT family_id FROM family_members WHERE user_id = notifications.user_id)`
	if unreadOnly {
		q += ` AND read_at IS NULL`
	}
	q += ` ORDER BY created_at DESC, id DESC LIMIT ?`
	out := []Notification{}
	if err := s.DB.Select(&out, q, userID, limit); err != nil {
		return nil, 0, err
	}
	var unread int
	if err := s.DB.Get(&unread, `SELECT COUNT(*) FROM notifications WHERE user_id = ? AND hidden = FALSE AND read_at IS NULL AND family_id = (SELECT family_id FROM family_members WHERE user_id = notifications.user_id)`, userID); err != nil {
		return nil, 0, err
	}
	return out, unread, nil
}

// MarkRead marks one notification (id > 0) or all notifications (id == 0) as read.
func (s *Service) MarkRead(userID, id int64) error {
	if id == 0 {
		_, err := s.DB.Exec(`UPDATE notifications SET read_at = UTC_TIMESTAMP() WHERE user_id = ? AND read_at IS NULL`, userID)
		return err
	}
	_, err := s.DB.Exec(`UPDATE notifications SET read_at = UTC_TIMESTAMP() WHERE user_id = ? AND id = ?`, userID, id)
	return err
}

// Prefs returns the preferences of all known kinds (defaults where not stored).
func (s *Service) Prefs(userID int64) ([]Pref, error) {
	var stored []Pref
	if err := s.DB.Select(&stored, `SELECT kind, in_app, email FROM notification_prefs WHERE user_id = ?`, userID); err != nil {
		return nil, err
	}
	byKind := map[string]Pref{}
	for _, p := range stored {
		byKind[p.Kind] = p
	}
	out := make([]Pref, 0, len(Kinds))
	for _, k := range Kinds {
		if p, ok := byKind[k]; ok {
			out = append(out, p)
		} else {
			out = append(out, Pref{Kind: k, InApp: true})
		}
	}
	return out, nil
}

// SetPrefs stores preferences for known kinds.
func (s *Service) SetPrefs(userID int64, prefs []Pref) error {
	known := map[string]bool{}
	for _, k := range Kinds {
		known[k] = true
	}
	for _, p := range prefs {
		if !known[p.Kind] {
			return fmt.Errorf("unknown kind %q", p.Kind)
		}
		if _, err := s.DB.Exec(`INSERT INTO notification_prefs (user_id, kind, in_app, email) VALUES (?, ?, ?, ?)
			ON DUPLICATE KEY UPDATE in_app = VALUES(in_app), email = VALUES(email)`, userID, p.Kind, p.InApp, p.Email); err != nil {
			return err
		}
	}
	return nil
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
