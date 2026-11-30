package children

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"familyjournal/backend/internal/export"
	"familyjournal/backend/internal/services"
)

var sheetLabels = map[string]map[string]string{
	"de": {
		"title": "Notfallblatt", "name": "Name", "birth_date": "Geburtsdatum", "age": "Alter", "years": "Jahre",
		"insurance": "Krankenkasse", "insurance_number": "Versichertennummer",
		"allergies": "Allergien", "medications": "Aktuelle Medikamente", "contacts": "Notfallkontakte", "doctors": "Ärzte",
		"col_name": "Name", "col_severity": "Schweregrad", "col_reaction": "Reaktion", "col_dose": "Dosis", "col_schedule": "Einnahme",
		"col_prescribed": "Verordnet von", "col_relation": "Beziehung", "col_phone": "Telefon", "col_specialty": "Fachrichtung",
		"none": "Keine Einträge", "mild": "leicht", "moderate": "mittel", "severe": "schwer",
	},
	"en": {
		"title": "Emergency sheet", "name": "Name", "birth_date": "Date of birth", "age": "Age", "years": "years",
		"insurance": "Health insurance", "insurance_number": "Insurance number",
		"allergies": "Allergies", "medications": "Current medications", "contacts": "Emergency contacts", "doctors": "Doctors",
		"col_name": "Name", "col_severity": "Severity", "col_reaction": "Reaction", "col_dose": "Dose", "col_schedule": "Schedule",
		"col_prescribed": "Prescribed by", "col_relation": "Relation", "col_phone": "Phone", "col_specialty": "Specialty",
		"none": "No entries", "mild": "mild", "moderate": "moderate", "severe": "severe",
	},
}

func sheetT(locale, key string) string {
	if m, ok := sheetLabels[locale]; ok {
		return m[key]
	}
	return sheetLabels["de"][key]
}

// age returns full years between birth (YYYY-MM-DD) and now.
func age(birth string, now time.Time) (int, bool) {
	b, err := time.Parse("2006-01-02", birth)
	if err != nil {
		return 0, false
	}
	years := now.Year() - b.Year()
	if now.Month() < b.Month() || (now.Month() == b.Month() && now.Day() < b.Day()) {
		years--
	}
	return years, years >= 0
}

// EmergencySheet renders the emergency PDF of a child: personal data, insurance,
// allergies, current medications, emergency contacts and doctors. It contains only
// data visible with emergency access, so caregivers may print it too.
func (s *Service) EmergencySheet(scope services.AccessScope, personID int64) ([]byte, string, error) {
	view, err := s.GetProfile(scope, personID)
	if err != nil {
		return nil, "", err
	}
	records, err := s.emergencyRecords(scope, personID)
	if err != nil {
		return nil, "", err
	}
	locale := scope.Locale
	if locale != "en" {
		locale = "de"
	}
	loc := scope.Location()
	doc := export.NewPDF(export.Options{Title: sheetT(locale, "title") + " – " + view.Child.Name, Locale: locale, Location: loc})
	p := view.Profile
	meta := [][2]string{{sheetT(locale, "name"), view.Child.Name}}
	if p.BirthDate != nil {
		b, _ := time.Parse("2006-01-02", *p.BirthDate)
		text := export.FormatDate(b, locale)
		if y, ok := age(*p.BirthDate, time.Now().In(loc)); ok {
			text += " (" + strconv.Itoa(y) + " " + sheetT(locale, "years") + ")"
		}
		meta = append(meta, [2]string{sheetT(locale, "birth_date"), text})
	}
	meta = append(meta, [2]string{sheetT(locale, "insurance"), deref(p.InsuranceProvider)}, [2]string{sheetT(locale, "insurance_number"), deref(p.InsuranceNumber)})
	doc.Meta(meta)

	byType := map[string][]map[string]any{}
	for _, r := range records {
		var d map[string]any
		if json.Unmarshal(r.Data, &d) == nil {
			byType[r.Type] = append(byType[r.Type], d)
		}
	}
	section := func(title string, cols []export.Column, keys []string, items []map[string]any) {
		doc.Heading(title)
		if len(items) == 0 {
			doc.Small(sheetT(locale, "none"))
			return
		}
		rows := make([][]string, 0, len(items))
		for _, it := range items {
			row := make([]string, len(keys))
			for i, k := range keys {
				v := str(it[k])
				if k == "severity" && v != "" {
					v = sheetT(locale, v)
				}
				row[i] = v
			}
			rows = append(rows, row)
		}
		doc.Table(cols, rows)
	}
	section(sheetT(locale, "allergies"), []export.Column{{Header: sheetT(locale, "col_name"), Width: 60}, {Header: sheetT(locale, "col_severity"), Width: 30}, {Header: sheetT(locale, "col_reaction")}},
		[]string{"name", "severity", "reaction"}, byType[TypeAllergy])
	section(sheetT(locale, "medications"), []export.Column{{Header: sheetT(locale, "col_name"), Width: 50}, {Header: sheetT(locale, "col_dose"), Width: 35}, {Header: sheetT(locale, "col_schedule")}, {Header: sheetT(locale, "col_prescribed"), Width: 40}},
		[]string{"name", "dose", "schedule", "prescribed_by"}, byType[TypeMedication])
	section(sheetT(locale, "contacts"), []export.Column{{Header: sheetT(locale, "col_name"), Width: 65}, {Header: sheetT(locale, "col_relation"), Width: 45}, {Header: sheetT(locale, "col_phone")}},
		[]string{"name", "relation", "phone"}, byType[TypeEmergencyContact])
	section(sheetT(locale, "doctors"), []export.Column{{Header: sheetT(locale, "col_name"), Width: 65}, {Header: sheetT(locale, "col_specialty"), Width: 45}, {Header: sheetT(locale, "col_phone")}},
		[]string{"name", "specialty", "phone"}, byType[TypeDoctor])
	data, err := doc.Bytes()
	if err != nil {
		return nil, "", err
	}
	name := strings.ToLower(sheetT(locale, "title")) + "-" + view.Child.Name + ".pdf"
	return data, strings.ReplaceAll(name, " ", "-"), nil
}

// emergencyRecords returns the records shown on the emergency sheet: the subset that
// emergency access sees (contacts, allergies, doctors, current medications).
func (s *Service) emergencyRecords(scope services.AccessScope, personID int64) ([]Record, error) {
	all, err := s.ListRecords(scope, personID, "")
	if err != nil {
		return nil, err
	}
	d := today(scope)
	out := []Record{}
	for _, r := range all {
		if !emergencyTypes[r.Type] {
			continue
		}
		if r.Type == TypeMedication && ((r.ValidTo != nil && *r.ValidTo < d) || (r.ValidFrom != nil && *r.ValidFrom > d)) {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}
