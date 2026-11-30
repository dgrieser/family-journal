package incidents

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"familyjournal/backend/internal/export"
	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/services"
)

// ExportOptions selects what the PDF contains.
type ExportOptions struct {
	Filter       Filter
	WithOriginal bool
	Signature    bool
}

var labels = map[string]map[string]string{
	"de": {
		"title": "Vorfallprotokoll", "children": "Kinder", "entries": "Einträge", "location": "Ort", "persons": "Beteiligte",
		"original": "Ursprüngliche Notiz", "attachments": "Anhänge", "factual_missing": "Keine sachliche Fassung – ursprüngliche Notiz:",
		"handover": "Übergabe", "communication": "Kommunikation", "agreement": "Absprache", "health": "Gesundheit", "school": "Schule",
		"behavior": "Verhalten", "safety": "Sicherheit", "other": "Sonstiges",
		"hint": "Persönliche Aufzeichnungen der unterzeichnenden Person. Zeitangaben in der Zeitzone der Familie.",
	},
	"en": {
		"title": "Incident log", "children": "Children", "entries": "Entries", "location": "Location", "persons": "Persons involved",
		"original": "Original note", "attachments": "Attachments", "factual_missing": "No factual version – original note:",
		"handover": "Handover", "communication": "Communication", "agreement": "Agreement", "health": "Health", "school": "School",
		"behavior": "Behaviour", "safety": "Safety", "other": "Other",
		"hint": "Personal records of the signing person. Times in the family timezone.",
	},
}

func label(locale, key string) string {
	if locale != "en" {
		locale = "de"
	}
	return labels[locale][key]
}

// PDF renders the selected entries of the member's own log.
func (s *Service) PDF(scope services.AccessScope, opts ExportOptions) ([]byte, error) {
	list, err := s.List(scope, opts.Filter)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, httpx.Invalid("no entries to export")
	}
	locale := scope.Locale
	loc := scope.Location()
	author := s.authorName(scope.UserID)
	doc := export.NewPDF(export.Options{Title: label(locale, "title"), Subtitle: author, Locale: locale, Location: loc, Author: author})

	var children []string
	for _, inc := range list {
		for _, p := range inc.Persons {
			if p.IsChild && !slices.Contains(children, p.Name) {
				children = append(children, p.Name)
			}
		}
	}
	doc.Meta([][2]string{
		{export.T(locale, "author"), author},
		{export.T(locale, "period"), period(opts.Filter, list, locale, loc)},
		{label(locale, "children"), strings.Join(children, ", ")},
		{label(locale, "entries"), fmt.Sprint(len(list))},
	})
	doc.Small(label(locale, "hint"))

	for _, inc := range list {
		doc.Heading(export.FormatDateTime(inc.OccurredAt.In(loc), locale) + " · " + label(locale, inc.Category))
		names := make([]string, len(inc.Persons))
		for i, p := range inc.Persons {
			names[i] = p.Name
		}
		location := ""
		if inc.Location != nil {
			location = *inc.Location
		}
		doc.Meta([][2]string{{label(locale, "location"), location}, {label(locale, "persons"), strings.Join(names, ", ")}})
		if inc.FactualText != nil && *inc.FactualText != "" {
			doc.Paragraph(*inc.FactualText)
			if opts.WithOriginal {
				doc.Small(label(locale, "original") + ":")
				doc.Paragraph(inc.OriginalText)
			}
		} else {
			if opts.WithOriginal {
				doc.Small(label(locale, "factual_missing"))
			}
			doc.Paragraph(inc.OriginalText)
		}
		if inc.AttachmentCount > 0 {
			atts, err := s.Files.ListByOwner(scope.FamilyID, OwnerType, inc.ID)
			if err != nil {
				return nil, err
			}
			fileNames := make([]string, len(atts))
			for i, a := range atts {
				fileNames[i] = a.OriginalName
			}
			doc.Small(label(locale, "attachments") + ": " + strings.Join(fileNames, ", "))
		}
	}
	if opts.Signature {
		doc.Signature()
	}
	return doc.Bytes()
}

// period describes the export range: the requested period, else first to last entry.
func period(f Filter, list []Incident, locale string, loc *time.Location) string {
	from := list[0].OccurredAt.In(loc)
	to := list[len(list)-1].OccurredAt.In(loc)
	if f.From != nil {
		from = f.From.In(loc)
	}
	if f.To != nil {
		to = f.To.In(loc).Add(-time.Second) // the filter end is exclusive
	}
	return export.Period(from, to, locale)
}
