package discussions

import (
	"fmt"
	"strings"
	"time"

	"familyjournal/backend/internal/export"
	"familyjournal/backend/internal/services"
)

var exportLabels = map[string]map[string]string{
	"de": {
		"doc": "Besprechung", "topic": "Thema", "child": "Kind", "participants": "Teilnehmende", "status": "Status",
		"result": "Ergebnis", "started": "Begonnen", "closed_at": "Abgeschlossen am", "family": "Familie",
		"date": "Datum", "author": "Von", "text": "Nachricht", "kind": "Art", "messages": "Verlauf",
		"open": "Offen", "closed": "Abgeschlossen", "ev_message": "Nachricht", "ev_closed": "Abgeschlossen", "ev_reopened": "Wieder geöffnet",
		"no_messages": "Noch keine Nachrichten.", "school": "Schule", "health": "Gesundheit", "holidays": "Ferien", "money": "Geld", "other": "Sonstiges",
		"former": "ehemaliges Mitglied", "hint": "Nachrichten können nach dem Senden nicht geändert oder gelöscht werden.",
	},
	"en": {
		"doc": "Discussion", "topic": "Topic", "child": "Child", "participants": "Participants", "status": "Status",
		"result": "Result", "started": "Started", "closed_at": "Closed on", "family": "Family",
		"date": "Date", "author": "From", "text": "Message", "kind": "Type", "messages": "Thread",
		"open": "Open", "closed": "Closed", "ev_message": "Message", "ev_closed": "Closed", "ev_reopened": "Reopened",
		"no_messages": "No messages yet.", "school": "School", "health": "Health", "holidays": "Holidays", "money": "Money", "other": "Other",
		"former": "former member", "hint": "Messages cannot be changed or deleted after sending.",
	},
}

func label(locale, key string) string {
	if locale != "en" {
		locale = "de"
	}
	return exportLabels[locale][key]
}

func participantNames(d *Detail) string {
	names := make([]string, 0, len(d.Participants))
	for _, p := range d.Participants {
		names = append(names, p.Name())
	}
	return strings.Join(names, ", ")
}

func messageAuthor(m Message, locale string) string {
	if m.Author != "" {
		return m.Author
	}
	return label(locale, "former")
}

func messageText(m Message, locale string) string {
	switch m.Kind {
	case KindClosed:
		return label(locale, "ev_closed") + ": " + m.Text
	case KindReopened:
		return label(locale, "ev_reopened")
	}
	return m.Text
}

func statusText(d *Detail, locale string, loc *time.Location) string {
	if d.Status == StatusClosed && d.ClosedAt != nil {
		return label(locale, "closed") + " (" + export.FormatDateTime(d.ClosedAt.In(loc), locale) + ")"
	}
	return label(locale, d.Status)
}

func exportFileName(d *Detail, ext string) string {
	return fmt.Sprintf("discussion-%d.%s", d.ID, ext)
}

// PDF renders one thread with header data and all messages in order.
func PDF(scope services.AccessScope, d *Detail, signature bool) ([]byte, error) {
	locale := scope.Locale
	loc := scope.Location()
	subtitle := label(locale, "doc")
	if scope.Family != nil && scope.Family.Name != "" {
		subtitle += " · " + scope.Family.Name
	}
	doc := export.NewPDF(export.Options{Title: d.Title, Subtitle: subtitle, Locale: locale, Location: loc})
	child := ""
	if d.PersonName != nil {
		child = *d.PersonName
	}
	result := ""
	if d.ResultNote != nil {
		result = *d.ResultNote
	}
	doc.Meta([][2]string{
		{label(locale, "topic"), label(locale, d.Topic)},
		{label(locale, "child"), child},
		{label(locale, "participants"), participantNames(d)},
		{label(locale, "started"), export.FormatDateTime(d.CreatedAt.In(loc), locale)},
		{label(locale, "status"), statusText(d, locale, loc)},
		{label(locale, "result"), result},
	})
	doc.Heading(label(locale, "messages"))
	if len(d.Messages) == 0 {
		doc.Paragraph(label(locale, "no_messages"))
	} else {
		rows := make([][]string, 0, len(d.Messages))
		for _, m := range d.Messages {
			rows = append(rows, []string{export.FormatDateTime(m.CreatedAt.In(loc), locale), messageAuthor(m, locale), messageText(m, locale)})
		}
		doc.Table([]export.Column{{Header: label(locale, "date"), Width: 30}, {Header: label(locale, "author"), Width: 38}, {Header: label(locale, "text")}}, rows)
	}
	doc.Small(label(locale, "hint"))
	if signature {
		doc.Signature()
	}
	return doc.Bytes()
}

// CSV renders the messages of one thread.
func CSV(scope services.AccessScope, d *Detail) ([]byte, error) {
	locale := scope.Locale
	loc := scope.Location()
	header := []string{label(locale, "date"), label(locale, "author"), label(locale, "kind"), label(locale, "text")}
	rows := make([][]string, 0, len(d.Messages))
	for _, m := range d.Messages {
		rows = append(rows, []string{export.FormatDateTime(m.CreatedAt.In(loc), locale), messageAuthor(m, locale), label(locale, "ev_"+m.Kind), m.Text})
	}
	return export.CSV(header, rows, export.Separator(locale))
}
