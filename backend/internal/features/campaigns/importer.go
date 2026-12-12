package campaigns

import (
	"encoding/csv"
	"errors"
	"io"
	"strings"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/services"

	"github.com/jmoiron/sqlx"
)

// maxImportRows limits one import.
const maxImportRows = 1000

// ImportRow is one parsed row of an import preview.
type ImportRow struct {
	Line       int              `json:"line"`
	Contact    ContactInput     `json:"contact"`
	Errors     []string         `json:"errors"`
	Warnings   []string         `json:"warnings"`
	Duplicates []DuplicateMatch `json:"duplicates"`
}

// DuplicateMatch is a possible duplicate of an import row: an existing contact
// (ContactID) or an earlier row of the same import (Line).
type DuplicateMatch struct {
	ContactID  int64  `json:"contact_id,omitempty"`
	Line       int    `json:"line,omitempty"`
	Name       string `json:"name"`
	Reason     string `json:"reason"` // phone | website | name
	InCampaign bool   `json:"in_campaign"`
}

// ImportRequest is the body of POST /contacts/import. Either CSV (parsed on the
// server) or Rows (parsed on the client, e.g. a pasted list) is given.
type ImportRequest struct {
	CSV        string            `json:"csv"`
	Rows       []ImportCommitRow `json:"rows"`
	CampaignID *int64            `json:"campaign_id"`
}

// ImportCommitRow is one row to import. ExistingContactID reuses a contact instead of
// creating a new one; Skip leaves the row out.
type ImportCommitRow struct {
	Contact           ContactInput `json:"contact"`
	ExistingContactID *int64       `json:"existing_contact_id"`
	Skip              bool         `json:"skip"`
}

// ImportResult summarizes a committed import.
type ImportResult struct {
	Created    int     `json:"created"`
	Reused     int     `json:"reused"`
	Added      int     `json:"added"`
	Skipped    int     `json:"skipped"`
	ContactIDs []int64 `json:"contact_ids"`
}

var headerAliases = map[string]string{
	"name": "name", "praxis": "name", "kontakt": "name", "contact": "name",
	"kind": "kind", "art": "kind", "typ": "kind", "type": "kind",
	"organization": "organization", "organisation": "organization", "einrichtung": "organization",
	"specialty": "specialty", "speciality": "specialty", "fachrichtung": "specialty", "fachgebiet": "specialty",
	"phone": "phone", "telefon": "phone", "tel": "phone", "tel.": "phone", "telephone": "phone", "telefonnummer": "phone",
	"email": "email", "e-mail": "email", "mail": "email",
	"website": "website", "webseite": "website", "homepage": "website", "url": "website", "web": "website", "internet": "website",
	"street": "street", "straße": "street", "strasse": "street", "adresse": "street", "address": "street",
	"postal_code": "postal_code", "plz": "postal_code", "zip": "postal_code", "postleitzahl": "postal_code",
	"city": "city", "ort": "city", "stadt": "city",
	"country": "country", "land": "country",
	"hours": "hours", "zeiten": "hours", "telefonzeiten": "hours", "phone_hours": "hours", "phone hours": "hours",
	"sprechzeiten": "opening", "öffnungszeiten": "opening", "opening_hours": "opening", "opening hours": "opening",
	"notes": "notes", "notiz": "notes", "notizen": "notes", "bemerkung": "notes",
}

// defaultColumns is the column order of a CSV without a header row (plan 7.6).
var defaultColumns = []string{"name", "specialty", "phone", "email", "website", "street", "postal_code", "city", "hours"}

// detectSeparator prefers the separator that yields the most fields in a validly quoted
// first record, so separators inside quoted values do not count. For a malformed first
// record it picks the most frequent of ';', ',' and tab in the first line.
func detectSeparator(text string) rune {
	best, bestN := ';', 1
	for _, sep := range []rune{';', '\t', ','} {
		r := csv.NewReader(strings.NewReader(text))
		r.Comma = sep
		r.FieldsPerRecord = -1
		r.TrimLeadingSpace = true
		if row, err := r.Read(); err == nil && len(row) > bestN {
			best, bestN = sep, len(row)
		}
	}
	if bestN > 1 {
		return best
	}
	first, _, _ := strings.Cut(text, "\n")
	bestN = -1
	for _, r := range []rune{';', '\t', ','} {
		if n := strings.Count(first, string(r)); n > bestN {
			best, bestN = r, n
		}
	}
	return best
}

// ParseCSV parses contact CSV text (with or without header row) into preview rows.
func ParseCSV(text string) ([]ImportRow, error) {
	text = strings.TrimPrefix(strings.ReplaceAll(text, "\r\n", "\n"), "\xef\xbb\xbf")
	if strings.TrimSpace(text) == "" {
		return nil, httpx.Invalid("empty CSV")
	}
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = detectSeparator(text)
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	r.TrimLeadingSpace = true
	var records [][]string
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, httpx.Invalid("invalid CSV: " + err.Error())
		}
		records = append(records, rec)
		if len(records) > maxImportRows+1 {
			return nil, httpx.Invalid("too many rows")
		}
	}
	columns := defaultColumns
	start := 0
	if len(records) > 0 {
		var mapped []string
		hasName := false
		for _, h := range records[0] {
			key := headerAliases[strings.ToLower(strings.TrimSpace(h))]
			mapped = append(mapped, key)
			hasName = hasName || key == "name"
		}
		if hasName {
			columns, start = mapped, 1
		}
	}
	// The read loop allows one extra record for a header; without one it is a row.
	if len(records)-start > maxImportRows {
		return nil, httpx.Invalid("too many rows")
	}
	rows := []ImportRow{}
	for i := start; i < len(records); i++ {
		rec := records[i]
		empty := true
		for _, v := range rec {
			if strings.TrimSpace(v) != "" {
				empty = false
				break
			}
		}
		if empty {
			continue
		}
		rows = append(rows, rowFromFields(i+1, columns, rec))
	}
	return rows, nil
}

// rowFromFields maps CSV fields to a contact and validates it.
func rowFromFields(line int, columns, rec []string) ImportRow {
	row := ImportRow{Line: line, Errors: []string{}, Warnings: []string{}, Duplicates: []DuplicateMatch{}}
	c := &row.Contact
	for i, v := range rec {
		if i >= len(columns) {
			break
		}
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		switch columns[i] {
		case "name":
			c.Name = v
		case "kind":
			c.Kind = strings.ToLower(v)
		case "organization":
			c.Organization = v
		case "specialty":
			c.Specialty = v
		case "phone":
			for _, p := range splitMulti(v) {
				c.Phones = append(c.Phones, Phone{Number: p})
			}
		case "email":
			for _, e := range splitMulti(v) {
				c.Emails = append(c.Emails, Email{Email: e})
			}
		case "website":
			c.Website = v
		case "street":
			c.Street = v
		case "postal_code":
			c.PostalCode = v
		case "city":
			c.City = v
		case "country":
			c.Country = v
		case "notes":
			// Keep text that earlier columns (unreadable hours) added to the notes.
			c.Notes = strings.TrimSpace(v + "\n" + c.Notes)
		case "hours", "opening":
			kind := "phone"
			if columns[i] == "opening" {
				kind = "opening"
			}
			h, err := ParseHours(v, kind)
			if err != nil {
				row.Warnings = append(row.Warnings, "hours: "+err.Error())
				c.Notes = strings.TrimSpace(c.Notes + "\n" + v)
				continue
			}
			c.Hours = append(c.Hours, h...)
		}
	}
	if c.Kind != "" && !oneOf(c.Kind, contactKinds) {
		row.Warnings = append(row.Warnings, "unknown kind "+c.Kind)
		c.Kind = ""
	}
	if err := validateContact(c); err != nil {
		row.Errors = append(row.Errors, err.Error())
	}
	return row
}

func splitMulti(v string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(v, func(r rune) bool { return r == '|' || r == ',' || r == '\n' }) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// knownContact is the data used for duplicate detection.
type knownContact struct {
	ID    int64
	Name  string
	Phone map[string]bool
	Host  string
	Norm  string
}

// loadKnown loads phone numbers, hosts and names of all contacts of the family.
func (s *Service) loadKnown(familyID int64) ([]*knownContact, error) {
	var rows []struct {
		ID   int64  `db:"id"`
		Name string `db:"name"`
		Host string `db:"website_host"`
	}
	if err := s.DB.Select(&rows, `SELECT id, name, COALESCE(website_host,'') AS website_host FROM contacts WHERE family_id = ?`, familyID); err != nil {
		return nil, err
	}
	byID := map[int64]*knownContact{}
	out := make([]*knownContact, 0, len(rows))
	for _, r := range rows {
		k := &knownContact{ID: r.ID, Name: r.Name, Phone: map[string]bool{}, Host: r.Host, Norm: NormalizeName(r.Name)}
		byID[r.ID] = k
		out = append(out, k)
	}
	var phones []struct {
		ContactID int64  `db:"contact_id"`
		Number    string `db:"number_normalized"`
	}
	if err := s.DB.Select(&phones, `SELECT p.contact_id, p.number_normalized FROM contact_phones p JOIN contacts c ON c.id = p.contact_id WHERE c.family_id = ?`, familyID); err != nil {
		return nil, err
	}
	for _, p := range phones {
		if k := byID[p.ContactID]; k != nil {
			k.Phone[p.Number] = true
		}
	}
	return out, nil
}

// matchKnown returns the duplicates of a contact among known contacts.
func matchKnown(c ContactInput, known []*knownContact) []DuplicateMatch {
	out := []DuplicateMatch{}
	host := WebsiteHost(c.Website)
	norm := NormalizeName(c.Name)
	for _, k := range known {
		reason := ""
		for _, p := range c.Phones {
			if n := NormalizePhone(p.Number); n != "" && k.Phone[n] {
				reason = "phone"
				break
			}
		}
		if reason == "" && host != "" && host == k.Host {
			reason = "website"
		}
		if reason == "" && norm != "" && norm == k.Norm {
			reason = "name"
		}
		if reason != "" {
			out = append(out, DuplicateMatch{ContactID: k.ID, Line: 0, Name: k.Name, Reason: reason})
		}
	}
	return out
}

// PreviewImport parses CSV (or takes client rows) and marks duplicates against the
// contact book, the campaign and earlier rows of the same import.
func (s *Service) PreviewImport(scope services.AccessScope, req ImportRequest) ([]ImportRow, error) {
	if err := scope.Require(services.CapContactsWrite); err != nil {
		return nil, err
	}
	rows, err := importRows(req)
	if err != nil {
		return nil, err
	}
	known, err := s.loadKnown(scope.FamilyID)
	if err != nil {
		return nil, err
	}
	inCampaign := map[int64]bool{}
	if req.CampaignID != nil {
		if _, err := s.campaign(scope.FamilyID, *req.CampaignID); err != nil {
			return nil, err
		}
		var ids []int64
		if err := s.DB.Select(&ids, `SELECT contact_id FROM campaign_entries WHERE campaign_id = ? AND family_id = ?`, *req.CampaignID, scope.FamilyID); err != nil {
			return nil, err
		}
		for _, id := range ids {
			inCampaign[id] = true
		}
	}
	var earlier []*knownContact
	for i := range rows {
		dups := matchKnown(rows[i].Contact, known)
		for j := range dups {
			dups[j].InCampaign = inCampaign[dups[j].ContactID]
		}
		for _, m := range matchKnown(rows[i].Contact, earlier) {
			m.Line, m.ContactID = int(m.ContactID), 0
			dups = append(dups, m)
		}
		rows[i].Duplicates = dups
		// Rows that will not be imported must not mark later rows as duplicates.
		if len(rows[i].Errors) > 0 {
			continue
		}
		k := &knownContact{ID: int64(rows[i].Line), Name: rows[i].Contact.Name, Phone: map[string]bool{}, Host: WebsiteHost(rows[i].Contact.Website), Norm: NormalizeName(rows[i].Contact.Name)}
		for _, p := range rows[i].Contact.Phones {
			if n := NormalizePhone(p.Number); n != "" {
				k.Phone[n] = true
			}
		}
		earlier = append(earlier, k)
	}
	return rows, nil
}

// importRows turns the request into validated preview rows.
func importRows(req ImportRequest) ([]ImportRow, error) {
	if strings.TrimSpace(req.CSV) != "" {
		return ParseCSV(req.CSV)
	}
	if len(req.Rows) == 0 {
		return nil, httpx.Invalid("csv or rows is required")
	}
	if len(req.Rows) > maxImportRows {
		return nil, httpx.Invalid("too many rows")
	}
	out := make([]ImportRow, 0, len(req.Rows))
	for i, r := range req.Rows {
		row := ImportRow{Line: i + 1, Contact: r.Contact, Errors: []string{}, Warnings: []string{}, Duplicates: []DuplicateMatch{}}
		if err := validateContact(&row.Contact); err != nil {
			row.Errors = append(row.Errors, err.Error())
		}
		out = append(out, row)
	}
	return out, nil
}

// CommitImport creates the contacts (or reuses existing ones) and adds them to the
// campaign if CampaignID is set. CSV rows that match an existing contact by phone or
// website reuse that contact; rows with errors are skipped.
func (s *Service) CommitImport(scope services.AccessScope, req ImportRequest) (*ImportResult, error) {
	if err := scope.Require(services.CapContactsWrite); err != nil {
		return nil, err
	}
	if req.CampaignID != nil {
		if err := scope.Require(services.CapCampaignsWrite); err != nil {
			return nil, err
		}
		if _, err := s.campaign(scope.FamilyID, *req.CampaignID); err != nil {
			return nil, err
		}
	}
	var commit []ImportCommitRow
	if strings.TrimSpace(req.CSV) != "" {
		rows, err := ParseCSV(req.CSV)
		if err != nil {
			return nil, err
		}
		known, err := s.loadKnown(scope.FamilyID)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			cr := ImportCommitRow{Contact: r.Contact, Skip: len(r.Errors) > 0}
			for _, d := range matchKnown(r.Contact, known) {
				if d.Reason == "name" {
					continue
				}
				if d.ContactID == 0 {
					// Same phone or website as a new contact earlier in this CSV.
					cr.Skip = true
				} else {
					id := d.ContactID
					cr.ExistingContactID = &id
				}
				break
			}
			if !cr.Skip && cr.ExistingContactID == nil {
				// ID zero marks a new contact accepted from this CSV.
				k := &knownContact{Host: WebsiteHost(r.Contact.Website), Phone: map[string]bool{}}
				for _, p := range r.Contact.Phones {
					if n := NormalizePhone(p.Number); n != "" {
						k.Phone[n] = true
					}
				}
				known = append(known, k)
			}
			commit = append(commit, cr)
		}
	} else {
		if len(req.Rows) == 0 {
			return nil, httpx.Invalid("csv or rows is required")
		}
		if len(req.Rows) > maxImportRows {
			return nil, httpx.Invalid("too many rows")
		}
		commit = req.Rows
	}
	res := &ImportResult{ContactIDs: []int64{}}
	err := s.inTx(func(tx *sqlx.Tx) error {
		now := s.now()
		for _, r := range commit {
			if r.Skip {
				res.Skipped++
				continue
			}
			if r.ExistingContactID != nil {
				var n int
				if err := tx.Get(&n, `SELECT COUNT(*) FROM contacts WHERE id = ? AND family_id = ?`, *r.ExistingContactID, scope.FamilyID); err != nil {
					return err
				}
				if n == 0 {
					return httpx.Invalid("unknown contact")
				}
				res.Reused++
				res.ContactIDs = append(res.ContactIDs, *r.ExistingContactID)
				continue
			}
			c := r.Contact
			if err := validateContact(&c); err != nil {
				return httpx.Invalid(c.Name + ": " + err.Error())
			}
			id, err := insertContact(tx, scope, c, now)
			if err != nil {
				return err
			}
			res.Created++
			res.ContactIDs = append(res.ContactIDs, id)
		}
		if req.CampaignID != nil {
			ids, err := s.insertEntries(tx, scope.FamilyID, *req.CampaignID, res.ContactIDs, 2)
			if err != nil {
				return err
			}
			res.Added = len(ids)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}
