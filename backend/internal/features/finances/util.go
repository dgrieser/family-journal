package finances

import (
	"familyjournal/backend/internal/export"

	"github.com/jmoiron/sqlx"
)

var labels = map[string]map[string]string{
	"de": {
		"notify_new":     "Neue Ausgabe",
		"paid_by_x":      "bezahlt von %s",
		"title":          "Ausgaben",
		"period":         "Zeitraum",
		"total":          "Summe",
		"count":          "Anzahl",
		"by_category":    "Nach Kategorie",
		"by_child":       "Nach Kind",
		"balance":        "Ausgleich (nur Anzeige)",
		"balance_hint":   "Saldo = bezahlt minus Anteil. Positiv heißt: hat mehr bezahlt als den eigenen Anteil.",
		"expenses":       "Ausgaben",
		"date":           "Datum",
		"expense_title":  "Titel",
		"category":       "Kategorie",
		"child":          "Kind",
		"paid_by":        "Bezahlt von",
		"split":          "Aufteilung",
		"amount":         "Betrag",
		"currency":       "Währung",
		"notes":          "Notizen",
		"person":         "Person",
		"paid":           "Bezahlt",
		"share":          "Anteil",
		"saldo":          "Saldo",
		"none":           "ohne",
		"other_currency": "%d Ausgaben in anderen Währungen sind nicht enthalten.",
		"full_self":      "nur %s",
		"file_name":      "ausgaben",
	},
	"en": {
		"notify_new":     "New expense",
		"paid_by_x":      "paid by %s",
		"title":          "Expenses",
		"period":         "Period",
		"total":          "Total",
		"count":          "Count",
		"by_category":    "By category",
		"by_child":       "By child",
		"balance":        "Balance (display only)",
		"balance_hint":   "Balance = paid minus share. Positive means: paid more than their own share.",
		"expenses":       "Expenses",
		"date":           "Date",
		"expense_title":  "Title",
		"category":       "Category",
		"child":          "Child",
		"paid_by":        "Paid by",
		"split":          "Split",
		"amount":         "Amount",
		"currency":       "Currency",
		"notes":          "Notes",
		"person":         "Person",
		"paid":           "Paid",
		"share":          "Share",
		"saldo":          "Balance",
		"none":           "none",
		"other_currency": "%d expenses in other currencies are not included.",
		"full_self":      "%s only",
		"file_name":      "expenses",
	},
}

// Translated names of the default categories for exports in English.
var categoryNamesEN = map[string]string{
	"clothing": "Clothing", "school": "School", "kindergarten": "Kindergarten", "health": "Health", "therapy": "Therapy",
	"leisure": "Leisure", "sports": "Sports", "holidays": "Holidays", "mobility": "Mobility", "other": "Other",
}

func label(locale, key string) string {
	if m, ok := labels[locale]; ok {
		return m[key]
	}
	return labels["de"][key]
}

func formatMoney(cents int64, currency, locale string) string {
	return export.FormatMoney(cents, currency, locale)
}

// userLocale returns the UI language of a user (default German).
func userLocale(db *sqlx.DB, userID int64) string {
	var locale string
	if err := db.Get(&locale, `SELECT locale FROM users WHERE id = ?`, userID); err != nil || locale != "en" {
		return "de"
	}
	return locale
}
