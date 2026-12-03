package handovers

import (
	"errors"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
)

// parseTime reads an RFC 3339 time or a local "YYYY-MM-DDTHH:MM" value in loc and
// returns it in UTC.
func parseTime(v string, loc *time.Location) (time.Time, error) {
	s := strings.TrimSpace(v)
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC(), nil
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, errors.New("invalid time")
}

var messages = map[string]map[string]string{
	"de": {
		"event_title":      "Übergabe",
		"post_from_to":     "von %s an %s",
		"post_to":          "an %s",
		"post_from":        "von %s",
		"post_plain":       "abgeschlossen",
		"label_time":       "Zeit",
		"label_location":   "Ort",
		"label_sleep":      "Schlaf",
		"label_health":     "Gesundheit",
		"label_medication": "Medikamente",
		"label_homework":   "Hausaufgaben",
		"label_mood":       "Stimmung",
		"label_notes":      "Notizen",
		"label_take":       "Mitgegeben",
		"label_return":     "Zurück",
		"done_title":       "Übergabe abgeschlossen",
		"reminder_title":   "Übergabe um %s",
		"reminder_place":   "Ort: %s",
		"reminder_open":    "%d offene Punkte auf der Checkliste",
		"reminder_none":    "Checkliste vollständig",
	},
	"en": {
		"event_title":      "Handover",
		"post_from_to":     "from %s to %s",
		"post_to":          "to %s",
		"post_from":        "from %s",
		"post_plain":       "completed",
		"label_time":       "Time",
		"label_location":   "Place",
		"label_sleep":      "Sleep",
		"label_health":     "Health",
		"label_medication": "Medication",
		"label_homework":   "Homework",
		"label_mood":       "Mood",
		"label_notes":      "Notes",
		"label_take":       "Taken along",
		"label_return":     "Brought back",
		"done_title":       "Handover completed",
		"reminder_title":   "Handover at %s",
		"reminder_place":   "Place: %s",
		"reminder_open":    "%d open checklist items",
		"reminder_none":    "Checklist complete",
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
