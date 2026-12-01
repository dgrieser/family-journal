package campaigns

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"familyjournal/backend/internal/export"
	"familyjournal/backend/internal/services"
)

var exportText = map[string]map[string]string{
	"de": {
		"title": "Kontaktprotokoll", "campaign": "Terminsuche", "goal": "Ziel", "child": "Kind", "born": "geb.",
		"status": "Status", "result": "Ergebnis der Suche",
		"date": "Datum / Zeit", "contact": "Kontakt", "channel": "Kanal", "used": "Nummer / Adresse", "direction": "Richtung",
		"outcome": "Ergebnis", "spoken_with": "Gesprächspartner", "notes": "Notizen", "new_status": "Neuer Status",
		"duration": "Dauer (min)", "appointment": "Termin", "edited": "(bearbeitet)", "author": "Erfasst von",
		"time": "Uhrzeit", "specialty": "Fachrichtung", "city": "Ort", "edited_col": "Bearbeitet", "yes": "ja",
		"appointments": "Termine", "kind": "Art", "location": "Ort", "deleted": "im Kalender gelöscht",
		"totals": "Summen", "contacts": "Kontakte", "attempts": "Kontaktversuche", "none": "Keine Kontaktversuche im Zeitraum.",
	},
	"en": {
		"title": "Contact protocol", "campaign": "Appointment search", "goal": "Goal", "child": "Child", "born": "born",
		"status": "Status", "result": "Result",
		"date": "Date / time", "contact": "Contact", "channel": "Channel", "used": "Number / address", "direction": "Direction",
		"outcome": "Outcome", "spoken_with": "Spoken with", "notes": "Notes", "new_status": "New status",
		"duration": "Duration (min)", "appointment": "Appointment", "edited": "(edited)", "author": "Logged by",
		"time": "Time", "specialty": "Specialty", "city": "City", "edited_col": "Edited", "yes": "yes",
		"appointments": "Appointments", "kind": "Type", "location": "Location", "deleted": "deleted in the calendar",
		"totals": "Totals", "contacts": "Contacts", "attempts": "Contact attempts", "none": "No contact attempts in this period.",
	},
}

var valueText = map[string]map[string]string{
	"de": {
		"phone": "Telefon", "email": "E-Mail", "letter": "Brief", "fax": "Fax", "web_form": "Webformular", "in_person": "Persönlich", "other": "Sonstiges",
		"outbound": "ausgehend", "inbound": "eingehend",
		"reached": "erreicht", "no_answer": "niemand erreicht", "busy": "besetzt", "voicemail_left": "AB besprochen",
		"line_closed": "außerhalb der Telefonzeit", "wrong_number": "falsche Nummer", "sent": "gesendet",
		"reply_received": "Antwort erhalten", "bounced": "unzustellbar",
		"status.open": "offen", "status.no_answer": "nicht erreicht", "status.callback": "Rückruf", "status.awaiting_reply": "wartet auf Antwort",
		"status.waitlist": "Warteliste", "status.appointment": "Termin", "status.declined": "abgelehnt", "status.not_suitable": "nicht passend",
		"campaign.active": "aktiv", "campaign.paused": "pausiert", "campaign.done": "abgeschlossen", "campaign.cancelled": "abgebrochen",
	},
	"en": {
		"phone": "Phone", "email": "Email", "letter": "Letter", "fax": "Fax", "web_form": "Web form", "in_person": "In person", "other": "Other",
		"outbound": "outbound", "inbound": "inbound",
		"reached": "reached", "no_answer": "no answer", "busy": "busy", "voicemail_left": "voicemail left",
		"line_closed": "outside phone hours", "wrong_number": "wrong number", "sent": "sent",
		"reply_received": "reply received", "bounced": "bounced",
		"status.open": "open", "status.no_answer": "no answer", "status.callback": "call back", "status.awaiting_reply": "awaiting reply",
		"status.waitlist": "waiting list", "status.appointment": "appointment", "status.declined": "declined", "status.not_suitable": "not suitable",
		"campaign.active": "active", "campaign.paused": "paused", "campaign.done": "done", "campaign.cancelled": "cancelled",
	},
}

func locKey(locale string) string {
	if locale == "en" {
		return "en"
	}
	return "de"
}

func lbl(locale, key string) string { return exportText[locKey(locale)][key] }

func val(locale, key string) string {
	if v, ok := valueText[locKey(locale)][key]; ok {
		return v
	}
	return key
}

// protocol is the data of an export.
type protocol struct {
	campaign     *Campaign
	attempts     []Attempt
	appointments []Appointment
	contacts     int
	birthDate    *time.Time
	author       string
}

// loadProtocol gathers the export data for [from, to).
func (s *Service) loadProtocol(scope services.AccessScope, campaignID int64, from, to *time.Time) (*protocol, error) {
	attempts, err := s.ListCampaignAttempts(scope, campaignID, from, to)
	if err != nil {
		return nil, err
	}
	c, err := s.campaign(scope.FamilyID, campaignID)
	if err != nil {
		return nil, err
	}
	p := &protocol{campaign: c, attempts: attempts, author: s.memberName(scope.UserID)}
	// Appointments count for the period in which they were obtained.
	where := `e.campaign_id = ?`
	args := []any{campaignID}
	if from != nil {
		where += ` AND ca.created_at >= ?`
		args = append(args, from.UTC())
	}
	if to != nil {
		where += ` AND ca.created_at < ?`
		args = append(args, to.UTC())
	}
	if p.appointments, err = s.appointments(scope, where, args...); err != nil {
		return nil, err
	}
	if err := s.DB.Get(&p.contacts, `SELECT COUNT(*) FROM campaign_entries WHERE campaign_id = ? AND family_id = ?`, campaignID, scope.FamilyID); err != nil {
		return nil, err
	}
	// The birth date is child data: only members who may read it get it in the export.
	if scope.Can(services.CapChildRead) || scope.Can(services.CapChildEmergency) {
		p.birthDate = s.childBirthDate(scope.FamilyID, c.PersonID)
	}
	return p, nil
}

// childBirthDate reads the birth date from the child profile of the children feature.
// The table belongs to another feature, so a missing table or column means "unknown".
func (s *Service) childBirthDate(familyID int64, personID *int64) *time.Time {
	if personID == nil {
		return nil
	}
	var d *time.Time
	if err := s.DB.Get(&d, `SELECT cp.birth_date FROM child_profiles cp JOIN persons p ON p.id = cp.person_id WHERE cp.person_id = ? AND p.family_id = ?`, *personID, familyID); err != nil {
		return nil
	}
	return d
}

// appointmentsByAttempt maps attempt IDs to the appointment text shown in their row.
func appointmentsByAttempt(p *protocol, locale string, loc *time.Location) map[int64]string {
	out := map[int64]string{}
	for _, a := range p.appointments {
		if a.AttemptID == nil {
			continue
		}
		text := appointmentText(a, locale, loc)
		if prev, ok := out[*a.AttemptID]; ok {
			text = prev + "; " + text
		}
		out[*a.AttemptID] = text
	}
	return out
}

func appointmentText(a Appointment, locale string, loc *time.Location) string {
	text := export.FormatDateTime(a.StartsAt.In(loc), locale) + " (" + appointmentKindLabel(locKey(locale), a.Kind) + ")"
	if a.EventDeleted {
		text += " – " + lbl(locale, "deleted")
	}
	return text
}

func contactCell(a Attempt) string {
	parts := []string{a.ContactName}
	if a.ContactSpecialty != "" {
		parts = append(parts, a.ContactSpecialty)
	}
	if a.ContactCity != "" {
		parts = append(parts, a.ContactCity)
	}
	return strings.Join(parts, "\n")
}

func statusText(locale string, st *string) string {
	if st == nil {
		return ""
	}
	return val(locale, "status."+*st)
}

func periodText(p *protocol, from, to *time.Time, locale string, loc *time.Location) string {
	var a, b time.Time
	switch {
	case from != nil && to != nil:
		a, b = *from, to.Add(-time.Second)
	case len(p.attempts) > 0:
		a, b = p.attempts[0].OccurredAt, p.attempts[len(p.attempts)-1].OccurredAt
		if from != nil {
			a = *from
		}
		if to != nil {
			b = to.Add(-time.Second)
		}
	default:
		return ""
	}
	return export.Period(a.In(loc), b.In(loc), locale)
}

// ExportPDF renders the contact protocol (plan section 7.8).
func (s *Service) ExportPDF(scope services.AccessScope, campaignID int64, from, to *time.Time) ([]byte, string, error) {
	p, err := s.loadProtocol(scope, campaignID, from, to)
	if err != nil {
		return nil, "", err
	}
	locale, loc := locKey(scope.Locale), scope.Location()
	doc := export.NewPDF(export.Options{Title: lbl(locale, "title"), Subtitle: p.campaign.Title, Landscape: true, Locale: locale, Location: loc, Author: p.author})
	child := ""
	if p.campaign.PersonName != nil {
		child = *p.campaign.PersonName
		if p.birthDate != nil {
			child += " (" + lbl(locale, "born") + " " + export.FormatDate(*p.birthDate, locale) + ")"
		}
	}
	doc.Meta([][2]string{
		{lbl(locale, "campaign"), p.campaign.Title},
		{lbl(locale, "goal"), p.campaign.Goal},
		{lbl(locale, "child"), child},
		{lbl(locale, "status"), val(locale, "campaign."+p.campaign.Status)},
		{lbl(locale, "result"), p.campaign.ResultNote},
		{export.T(locale, "period"), periodText(p, from, to, locale, loc)},
		{export.T(locale, "author"), p.author},
	})
	byAttempt := appointmentsByAttempt(p, locale, loc)
	if len(p.attempts) == 0 {
		doc.Paragraph(lbl(locale, "none"))
	} else {
		rows := make([][]string, 0, len(p.attempts))
		for _, a := range p.attempts {
			rows = append(rows, []string{
				export.FormatDateTime(a.OccurredAt.In(loc), locale),
				contactCell(a),
				val(locale, a.Channel),
				a.UsedValue,
				val(locale, a.Direction),
				val(locale, a.Outcome),
				a.SpokenWith,
				attemptNotes(a, byAttempt, locale),
				statusText(locale, a.NewStatus),
			})
		}
		doc.Table([]export.Column{
			{Header: lbl(locale, "date"), Width: 25},
			{Header: lbl(locale, "contact"), Width: 44},
			{Header: lbl(locale, "channel"), Width: 18},
			{Header: lbl(locale, "used"), Width: 30},
			{Header: lbl(locale, "direction"), Width: 20},
			{Header: lbl(locale, "outcome"), Width: 26},
			{Header: lbl(locale, "spoken_with"), Width: 30},
			{Header: lbl(locale, "notes")},
			{Header: lbl(locale, "new_status"), Width: 24},
		}, rows)
	}
	if len(p.appointments) > 0 {
		doc.Heading(lbl(locale, "appointments"))
		rows := make([][]string, 0, len(p.appointments))
		for _, a := range p.appointments {
			when := export.FormatDateTime(a.StartsAt.In(loc), locale)
			if a.EventDeleted {
				when += "\n" + lbl(locale, "deleted")
			}
			rows = append(rows, []string{when, a.ContactName, appointmentKindLabel(locale, a.Kind), a.Location, a.Notes})
		}
		doc.Table([]export.Column{
			{Header: lbl(locale, "date"), Width: 34},
			{Header: lbl(locale, "contact"), Width: 60},
			{Header: lbl(locale, "kind"), Width: 32},
			{Header: lbl(locale, "location"), Width: 70},
			{Header: lbl(locale, "notes")},
		}, rows)
	}
	doc.Meta([][2]string{{lbl(locale, "totals"), fmt.Sprintf("%s: %d · %s: %d · %s: %d",
		lbl(locale, "contacts"), p.contacts, lbl(locale, "attempts"), len(p.attempts), lbl(locale, "appointments"), len(p.appointments))}})
	doc.Signature()
	data, err := doc.Bytes()
	if err != nil {
		return nil, "", err
	}
	return data, exportName(locale, p.campaign, loc, "pdf"), nil
}

func attemptNotes(a Attempt, byAttempt map[int64]string, locale string) string {
	notes := a.Notes
	if appt, ok := byAttempt[a.ID]; ok {
		notes = strings.TrimSpace(lbl(locale, "appointment") + ": " + appt + "\n" + notes)
	}
	if a.DurationMinutes != nil && *a.DurationMinutes > 0 {
		notes = strings.TrimSpace(notes + fmt.Sprintf("\n%d min", *a.DurationMinutes))
	}
	if a.Edited {
		notes = strings.TrimSpace(notes + " " + lbl(locale, "edited"))
	}
	return notes
}

// ExportCSV returns the protocol rows as CSV, one row per attempt.
func (s *Service) ExportCSV(scope services.AccessScope, campaignID int64, from, to *time.Time) ([]byte, string, error) {
	p, err := s.loadProtocol(scope, campaignID, from, to)
	if err != nil {
		return nil, "", err
	}
	locale, loc := locKey(scope.Locale), scope.Location()
	byAttempt := appointmentsByAttempt(p, locale, loc)
	header := []string{
		lbl(locale, "date"), lbl(locale, "contact"), lbl(locale, "specialty"), lbl(locale, "city"), lbl(locale, "channel"),
		lbl(locale, "used"), lbl(locale, "direction"), lbl(locale, "outcome"), lbl(locale, "spoken_with"), lbl(locale, "duration"),
		lbl(locale, "notes"), lbl(locale, "new_status"), lbl(locale, "appointment"), lbl(locale, "author"), lbl(locale, "edited_col"),
	}
	rows := make([][]string, 0, len(p.attempts))
	for _, a := range p.attempts {
		dur := ""
		if a.DurationMinutes != nil {
			dur = strconv.Itoa(*a.DurationMinutes)
		}
		edited := ""
		if a.Edited {
			edited = lbl(locale, "yes")
		}
		author := ""
		if a.AuthorName != nil {
			author = *a.AuthorName
		}
		rows = append(rows, []string{
			export.FormatDateTime(a.OccurredAt.In(loc), locale), a.ContactName, a.ContactSpecialty, a.ContactCity,
			val(locale, a.Channel), a.UsedValue, val(locale, a.Direction), val(locale, a.Outcome), a.SpokenWith, dur,
			a.Notes, statusText(locale, a.NewStatus), byAttempt[a.ID], author, edited,
		})
	}
	data, err := export.CSV(header, rows, export.Separator(locale))
	if err != nil {
		return nil, "", err
	}
	return data, exportName(locale, p.campaign, loc, "csv"), nil
}

func exportName(locale string, c *Campaign, loc *time.Location, ext string) string {
	base := "kontaktprotokoll"
	if locale == "en" {
		base = "contact-protocol"
	}
	return fmt.Sprintf("%s-%d-%s.%s", base, c.ID, time.Now().In(loc).Format("2006-01-02"), ext)
}
