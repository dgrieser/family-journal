package export

import (
	"fmt"
	"math"
	"strings"
	"time"
)

var labels = map[string]map[string]string{
	"de": {"generated": "Erstellt am", "page": "Seite", "place_date": "Ort, Datum", "signature": "Unterschrift", "period": "Zeitraum", "author": "Erstellt von"},
	"en": {"generated": "Generated on", "page": "Page", "place_date": "Place, date", "signature": "Signature", "period": "Period", "author": "Created by"},
}

// T returns a built-in label in the locale (de or en).
func T(locale, key string) string {
	if m, ok := labels[locale]; ok {
		if v, ok := m[key]; ok {
			return v
		}
	}
	return labels["en"][key]
}

// FormatDate formats a date for the locale (de: 02.01.2006, en: 2006-01-02).
func FormatDate(t time.Time, locale string) string {
	if locale == "en" {
		return t.Format("2006-01-02")
	}
	return t.Format("02.01.2006")
}

// FormatDateTime formats date and time for the locale.
func FormatDateTime(t time.Time, locale string) string {
	if locale == "en" {
		return t.Format("2006-01-02 15:04")
	}
	return t.Format("02.01.2006 15:04")
}

// FormatMoney formats cents in the currency for the locale, e.g. "12,50 €" or "EUR 12.50".
func FormatMoney(cents int64, currency, locale string) string {
	neg := cents < 0
	v := math.Abs(float64(cents)) / 100
	s := fmt.Sprintf("%.2f", v)
	intPart, frac := s[:len(s)-3], s[len(s)-2:]
	sep, dec := ",", "."
	if locale != "en" {
		sep, dec = ".", ","
	}
	var b strings.Builder
	for i, r := range intPart {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			b.WriteString(sep)
		}
		b.WriteRune(r)
	}
	out := b.String() + dec + frac
	if neg {
		out = "-" + out
	}
	symbol := currency
	if currency == "EUR" {
		symbol = "€"
	}
	if locale == "en" {
		return symbol + " " + out
	}
	return out + " " + symbol
}

// Period formats a date range.
func Period(from, to time.Time, locale string) string {
	return FormatDate(from, locale) + " – " + FormatDate(to, locale)
}
