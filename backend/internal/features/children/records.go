package children

import (
	"encoding/json"
	"strings"
	"time"

	"familyjournal/backend/internal/httpx"
)

// Record types of the child vault.
const (
	TypeDiagnosis        = "diagnosis"
	TypeMedication       = "medication"
	TypeAllergy          = "allergy"
	TypeVaccination      = "vaccination"
	TypeSize             = "size"
	TypeEmergencyContact = "emergency_contact"
	TypeDoctor           = "doctor"
	TypeTherapy          = "therapy"
)

// RecordTypes lists every record type.
var RecordTypes = []string{TypeDiagnosis, TypeMedication, TypeAllergy, TypeVaccination, TypeSize, TypeEmergencyContact, TypeDoctor, TypeTherapy}

// emergencyTypes are the record types visible with child.emergency.read only.
// Medications are further limited to current ones.
var emergencyTypes = map[string]bool{TypeEmergencyContact: true, TypeAllergy: true, TypeMedication: true, TypeDoctor: true}

// Per-type payloads. Unknown fields are dropped when a record is saved.
type diagnosisData struct {
	Name        string `json:"name"`
	ICD10       string `json:"icd10,omitempty"`
	DiagnosedOn string `json:"diagnosed_on,omitempty"`
	By          string `json:"by,omitempty"`
}

type medicationData struct {
	Name         string `json:"name"`
	Dose         string `json:"dose,omitempty"`
	Schedule     string `json:"schedule,omitempty"`
	Since        string `json:"since,omitempty"`
	Until        string `json:"until,omitempty"`
	PrescribedBy string `json:"prescribed_by,omitempty"`
}

type allergyData struct {
	Name     string `json:"name"`
	Severity string `json:"severity,omitempty"` // mild | moderate | severe
	Reaction string `json:"reaction,omitempty"`
}

type vaccinationData struct {
	Name  string `json:"name"`
	Date  string `json:"date,omitempty"`
	Batch string `json:"batch,omitempty"`
}

type sizeData struct {
	Date     string   `json:"date"`
	HeightCM *float64 `json:"height_cm,omitempty"`
	WeightKG *float64 `json:"weight_kg,omitempty"`
	Clothing string   `json:"clothing,omitempty"`
	Shoe     string   `json:"shoe,omitempty"`
}

type emergencyContactData struct {
	Name      string `json:"name"`
	Relation  string `json:"relation,omitempty"`
	Phone     string `json:"phone,omitempty"`
	ContactID *int64 `json:"contact_id,omitempty"`
}

type doctorData struct {
	ContactID *int64 `json:"contact_id,omitempty"`
	Name      string `json:"name"`
	Specialty string `json:"specialty,omitempty"`
	Phone     string `json:"phone,omitempty"`
}

type therapyData struct {
	Name      string `json:"name"`
	Provider  string `json:"provider,omitempty"`
	Frequency string `json:"frequency,omitempty"`
	Since     string `json:"since,omitempty"`
	Until     string `json:"until,omitempty"`
	ContactID *int64 `json:"contact_id,omitempty"`
}

// contactInfo is the part of a contact book entry that records copy.
type contactInfo struct {
	Name      string
	Phone     string
	Specialty string
}

// recordInput is the validated content of a record.
type recordInput struct {
	Type      string
	Data      json.RawMessage
	ValidFrom *string
	ValidTo   *string
	ContactID *int64
	// Name is the main label (medication name, diagnosis, ...) used for journal posts.
	Name string
}

func trim(s *string) { *s = strings.TrimSpace(*s) }

// validDate accepts "" or YYYY-MM-DD.
func validDate(s string) bool {
	if s == "" {
		return true
	}
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

func optDate(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func checkDates(fields map[string]string) error {
	for name, v := range fields {
		if !validDate(v) {
			return httpx.Invalid(name + " must be a date (YYYY-MM-DD)")
		}
	}
	return nil
}

// normalizeRecord validates data for the record type and returns the stored form.
// validFrom/validTo/contactID from the request take precedence; for medications and
// therapies they default to since/until, and contact_id inside data and the column
// are kept in sync.
//
// lookup resolves a contact book entry; it fills empty name, phone and specialty of
// contact-linked records (nil when no contact book is available).
func normalizeRecord(typ string, raw json.RawMessage, validFrom, validTo *string, contactID *int64, lookup func(int64) (contactInfo, bool)) (*recordInput, error) {
	fill := func(id *int64, name, phone, specialty *string) {
		if id == nil || lookup == nil {
			return
		}
		c, ok := lookup(*id)
		if !ok {
			return
		}
		for _, f := range [][2]*string{{name, &c.Name}, {phone, &c.Phone}, {specialty, &c.Specialty}} {
			if f[0] != nil && *f[0] == "" {
				*f[0] = *f[1]
			}
		}
	}
	in := &recordInput{Type: typ, ContactID: contactID}
	if len(raw) == 0 || string(raw) == "null" {
		return nil, httpx.Invalid("data is required")
	}
	decode := func(v any) error {
		if err := json.Unmarshal(raw, v); err != nil {
			return httpx.Invalid("invalid data for " + typ)
		}
		return nil
	}
	var out any
	var since, until string
	switch typ {
	case TypeDiagnosis:
		var d diagnosisData
		if err := decode(&d); err != nil {
			return nil, err
		}
		trim(&d.Name)
		trim(&d.ICD10)
		trim(&d.DiagnosedOn)
		trim(&d.By)
		if err := checkDates(map[string]string{"diagnosed_on": d.DiagnosedOn}); err != nil {
			return nil, err
		}
		d.ICD10 = strings.ToUpper(d.ICD10)
		in.Name, out, since = d.Name, d, d.DiagnosedOn
	case TypeMedication:
		var d medicationData
		if err := decode(&d); err != nil {
			return nil, err
		}
		for _, p := range []*string{&d.Name, &d.Dose, &d.Schedule, &d.Since, &d.Until, &d.PrescribedBy} {
			trim(p)
		}
		if err := checkDates(map[string]string{"since": d.Since, "until": d.Until}); err != nil {
			return nil, err
		}
		in.Name, out, since, until = d.Name, d, d.Since, d.Until
	case TypeAllergy:
		var d allergyData
		if err := decode(&d); err != nil {
			return nil, err
		}
		trim(&d.Name)
		trim(&d.Severity)
		trim(&d.Reaction)
		if d.Severity != "" && d.Severity != "mild" && d.Severity != "moderate" && d.Severity != "severe" {
			return nil, httpx.Invalid("severity must be mild, moderate or severe")
		}
		in.Name, out = d.Name, d
	case TypeVaccination:
		var d vaccinationData
		if err := decode(&d); err != nil {
			return nil, err
		}
		trim(&d.Name)
		trim(&d.Date)
		trim(&d.Batch)
		if err := checkDates(map[string]string{"date": d.Date}); err != nil {
			return nil, err
		}
		in.Name, out, since = d.Name, d, d.Date
	case TypeSize:
		var d sizeData
		if err := decode(&d); err != nil {
			return nil, err
		}
		trim(&d.Date)
		trim(&d.Clothing)
		trim(&d.Shoe)
		if d.Date == "" {
			return nil, httpx.Invalid("date is required")
		}
		if err := checkDates(map[string]string{"date": d.Date}); err != nil {
			return nil, err
		}
		if d.HeightCM == nil && d.WeightKG == nil && d.Clothing == "" && d.Shoe == "" {
			return nil, httpx.Invalid("enter at least one measurement")
		}
		if (d.HeightCM != nil && (*d.HeightCM <= 0 || *d.HeightCM > 250)) || (d.WeightKG != nil && (*d.WeightKG <= 0 || *d.WeightKG > 300)) {
			return nil, httpx.Invalid("height or weight out of range")
		}
		in.Name, out, since = d.Date, d, d.Date
	case TypeEmergencyContact:
		var d emergencyContactData
		if err := decode(&d); err != nil {
			return nil, err
		}
		trim(&d.Name)
		trim(&d.Relation)
		trim(&d.Phone)
		in.ContactID = syncContact(in.ContactID, &d.ContactID)
		fill(d.ContactID, &d.Name, &d.Phone, nil)
		in.Name, out = d.Name, d
	case TypeDoctor:
		var d doctorData
		if err := decode(&d); err != nil {
			return nil, err
		}
		trim(&d.Name)
		trim(&d.Specialty)
		trim(&d.Phone)
		in.ContactID = syncContact(in.ContactID, &d.ContactID)
		fill(d.ContactID, &d.Name, &d.Phone, &d.Specialty)
		in.Name, out = d.Name, d
	case TypeTherapy:
		var d therapyData
		if err := decode(&d); err != nil {
			return nil, err
		}
		for _, p := range []*string{&d.Name, &d.Provider, &d.Frequency, &d.Since, &d.Until} {
			trim(p)
		}
		if err := checkDates(map[string]string{"since": d.Since, "until": d.Until}); err != nil {
			return nil, err
		}
		in.ContactID = syncContact(in.ContactID, &d.ContactID)
		fill(d.ContactID, &d.Provider, nil, nil)
		in.Name, out, since, until = d.Name, d, d.Since, d.Until
	default:
		return nil, httpx.Invalid("invalid record type")
	}
	if typ != TypeSize && in.Name == "" {
		return nil, httpx.Invalid("name is required")
	}
	in.ValidFrom, in.ValidTo = cleanDate(validFrom), cleanDate(validTo)
	if in.ValidFrom == nil {
		in.ValidFrom = optDate(since)
	}
	if in.ValidTo == nil {
		in.ValidTo = optDate(until)
	}
	for _, v := range []*string{in.ValidFrom, in.ValidTo} {
		if v != nil && !validDate(*v) {
			return nil, httpx.Invalid("valid_from and valid_to must be dates (YYYY-MM-DD)")
		}
	}
	if in.ValidFrom != nil && in.ValidTo != nil && *in.ValidTo < *in.ValidFrom {
		return nil, httpx.Invalid("valid_to must not be before valid_from")
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	in.Data = b
	return in, nil
}

func cleanDate(v *string) *string {
	if v == nil {
		return nil
	}
	s := strings.TrimSpace(*v)
	if s == "" {
		return nil
	}
	return &s
}

// syncContact prefers the explicit column value and mirrors it into data.
func syncContact(column *int64, inData **int64) *int64 {
	if column != nil && *column <= 0 {
		column = nil
	}
	if *inData != nil && **inData <= 0 {
		*inData = nil
	}
	if column == nil {
		column = *inData
	}
	*inData = column
	return column
}
