package lists

import (
	"errors"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
)

// parseTime reads an optional RFC 3339 time or a local "YYYY-MM-DDTHH:MM" /
// "YYYY-MM-DD" value in loc and returns it in UTC. Empty or nil gives nil.
func parseTime(v *string, loc *time.Location) (*time.Time, error) {
	if v == nil || strings.TrimSpace(*v) == "" {
		return nil, nil
	}
	s := strings.TrimSpace(*v)
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		u := t.UTC()
		return &u, nil
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			u := t.UTC()
			return &u, nil
		}
	}
	return nil, errInvalidTime
}

var errInvalidTime = errors.New("invalid time")

var messages = map[string]map[string]string{
	"de": {
		"assigned_title": "Neue Aufgabe in „%s“",
		"due_title":      "Fällig: %s",
		"remind_title":   "Erinnerung: %s",
	},
	"en": {
		"assigned_title": "New to-do in “%s”",
		"due_title":      "Due: %s",
		"remind_title":   "Reminder: %s",
	},
}

func msg(locale, key string) string {
	if m, ok := messages[locale]; ok {
		return m[key]
	}
	return messages["de"][key]
}

// userLocale returns the UI language of a user (default German).
func userLocale(db *sqlx.DB, userID int64) string {
	var locale string
	if err := db.Get(&locale, `SELECT locale FROM users WHERE id = ?`, userID); err != nil || locale != "en" {
		return "de"
	}
	return locale
}
