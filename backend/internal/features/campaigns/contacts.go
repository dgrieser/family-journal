package campaigns

import (
	"database/sql"
	"net/mail"
	"strings"
	"time"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"github.com/jmoiron/sqlx"
)

const contactCols = `c.id, c.family_id, c.kind, c.name, COALESCE(c.organization,'') AS organization,
	COALESCE(c.specialty,'') AS specialty, COALESCE(c.website,'') AS website, COALESCE(c.street,'') AS street,
	COALESCE(c.postal_code,'') AS postal_code, COALESCE(c.city,'') AS city, COALESCE(c.country,'') AS country,
	COALESCE(c.notes,'') AS notes, c.created_at, c.updated_at`

// ErrContactInUse is returned when a contact that a campaign uses is deleted.
var ErrContactInUse = fiber.NewError(fiber.StatusConflict, "contact is used in a campaign")

func nullStr(s string) any {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	return s
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// validateContact cleans the input and returns a client-visible error if it is invalid.
func validateContact(in *ContactInput) error {
	// Empty lists instead of null, also when validation stops early (import previews).
	if in.Phones == nil {
		in.Phones = []Phone{}
	}
	if in.Emails == nil {
		in.Emails = []Email{}
	}
	if in.Hours == nil {
		in.Hours = []Hours{}
	}
	in.Name = clip(in.Name, 200)
	if in.Name == "" {
		return httpx.Invalid("name is required")
	}
	if in.Kind == "" {
		in.Kind = "practice"
	}
	if !oneOf(in.Kind, contactKinds) {
		return httpx.Invalid("invalid kind")
	}
	in.Organization = clip(in.Organization, 200)
	in.Specialty = clip(in.Specialty, 200)
	in.Website = clip(NormalizeWebsite(in.Website), 500)
	in.Street = clip(in.Street, 200)
	in.PostalCode = clip(in.PostalCode, 20)
	in.City = clip(in.City, 120)
	in.Country = clip(in.Country, 80)
	in.Notes = strings.TrimSpace(in.Notes)

	phones := make([]Phone, 0, len(in.Phones))
	primary := -1
	for _, p := range in.Phones {
		p.Number = clip(p.Number, 60)
		p.Label = clip(p.Label, 60)
		if p.Number == "" {
			continue
		}
		if NormalizePhone(p.Number) == "" {
			return httpx.Invalid("invalid phone number " + p.Number)
		}
		if p.IsPrimary && primary < 0 {
			primary = len(phones)
		}
		p.IsPrimary = false
		phones = append(phones, p)
	}
	if len(phones) > 0 {
		if primary < 0 {
			primary = 0
		}
		phones[primary].IsPrimary = true
	}
	in.Phones = phones

	emails := make([]Email, 0, len(in.Emails))
	for _, e := range in.Emails {
		e.Email = clip(e.Email, 255)
		e.Label = clip(e.Label, 60)
		if e.Email == "" {
			continue
		}
		if a, err := mail.ParseAddress(e.Email); err != nil || a.Address != e.Email {
			return httpx.Invalid("invalid email address " + e.Email)
		}
		emails = append(emails, e)
	}
	in.Emails = emails

	hours, err := ValidateHours(in.Hours)
	if err != nil {
		return httpx.Invalid(err.Error())
	}
	in.Hours = hours
	return nil
}

// ListContacts returns contacts of the family, optionally filtered by a search text
// (name, organization, specialty, city, phone number) and kind.
func (s *Service) ListContacts(scope services.AccessScope, search, kind string) ([]Contact, error) {
	if err := scope.Require(services.CapCampaignsRead); err != nil {
		return nil, err
	}
	q := `SELECT ` + contactCols + ` FROM contacts c WHERE c.family_id = ?`
	args := []any{scope.FamilyID}
	if kind != "" {
		q += ` AND c.kind = ?`
		args = append(args, kind)
	}
	if search = strings.TrimSpace(search); search != "" {
		like := "%" + strings.ReplaceAll(strings.ReplaceAll(search, `\`, `\\`), "%", `\%`) + "%"
		q += ` AND (c.name LIKE ? OR c.organization LIKE ? OR c.specialty LIKE ? OR c.city LIKE ? OR c.postal_code LIKE ?`
		args = append(args, like, like, like, like, like)
		if digits := NormalizePhone(search); len(digits) >= 3 {
			q += ` OR EXISTS (SELECT 1 FROM contact_phones p WHERE p.contact_id = c.id AND p.number_normalized LIKE ?)`
			args = append(args, "%"+digits+"%")
		}
		q += `)`
	}
	q += ` ORDER BY c.name, c.id LIMIT 1000`
	out := []Contact{}
	if err := s.DB.Select(&out, q, args...); err != nil {
		return nil, err
	}
	if err := s.loadContactDetails(scope.FamilyID, out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetContact returns one contact with phones, emails, hours and campaigns.
func (s *Service) GetContact(scope services.AccessScope, id int64) (*Contact, error) {
	if err := scope.Require(services.CapCampaignsRead); err != nil {
		return nil, err
	}
	return s.contact(scope.FamilyID, id)
}

func (s *Service) contact(familyID, id int64) (*Contact, error) {
	var c Contact
	if err := s.DB.Get(&c, `SELECT `+contactCols+` FROM contacts c WHERE c.id = ? AND c.family_id = ?`, id, familyID); err != nil {
		return nil, err
	}
	list := []Contact{c}
	if err := s.loadContactDetails(familyID, list); err != nil {
		return nil, err
	}
	return &list[0], nil
}

// contactsByID loads contacts with details, keyed by ID.
func (s *Service) contactsByID(familyID int64, ids []int64) (map[int64]*Contact, error) {
	out := map[int64]*Contact{}
	if len(ids) == 0 {
		return out, nil
	}
	q, args, err := sqlx.In(`SELECT `+contactCols+` FROM contacts c WHERE c.family_id = ? AND c.id IN (?)`, familyID, ids)
	if err != nil {
		return nil, err
	}
	var list []Contact
	if err := s.DB.Select(&list, s.DB.Rebind(q), args...); err != nil {
		return nil, err
	}
	if err := s.loadContactDetails(familyID, list); err != nil {
		return nil, err
	}
	for i := range list {
		out[list[i].ID] = &list[i]
	}
	return out, nil
}

// loadContactDetails fills phones, emails, hours and campaigns of the contacts.
func (s *Service) loadContactDetails(familyID int64, list []Contact) error {
	if len(list) == 0 {
		return nil
	}
	ids := make([]int64, len(list))
	idx := map[int64]int{}
	for i := range list {
		ids[i] = list[i].ID
		idx[list[i].ID] = i
		list[i].Phones = []Phone{}
		list[i].Emails = []Email{}
		list[i].Hours = []Hours{}
		list[i].Campaigns = []ContactCampaign{}
	}
	sel := func(dest any, query string) error {
		q, args, err := sqlx.In(query, ids)
		if err != nil {
			return err
		}
		return s.DB.Select(dest, s.DB.Rebind(q), args...)
	}
	var phones []Phone
	if err := sel(&phones, `SELECT id, contact_id, COALESCE(label,'') AS label, number, is_primary FROM contact_phones WHERE contact_id IN (?) ORDER BY is_primary DESC, sort_order, id`); err != nil {
		return err
	}
	for _, p := range phones {
		c := &list[idx[p.ContactID]]
		c.Phones = append(c.Phones, p)
	}
	var emails []Email
	if err := sel(&emails, `SELECT id, contact_id, COALESCE(label,'') AS label, email FROM contact_emails WHERE contact_id IN (?) ORDER BY sort_order, id`); err != nil {
		return err
	}
	for _, e := range emails {
		c := &list[idx[e.ContactID]]
		c.Emails = append(c.Emails, e)
	}
	var hours []Hours
	if err := sel(&hours, `SELECT contact_id, kind, weekday, opens, closes, COALESCE(note,'') AS note FROM contact_hours WHERE contact_id IN (?) ORDER BY kind, weekday, opens`); err != nil {
		return err
	}
	for _, h := range hours {
		c := &list[idx[h.ContactID]]
		c.Hours = append(c.Hours, h)
	}
	q, args, err := sqlx.In(`SELECT e.contact_id, k.id, k.title, k.status, e.id AS entry_id, e.status AS entry_status
		FROM campaign_entries e JOIN campaigns k ON k.id = e.campaign_id
		WHERE e.family_id = ? AND e.contact_id IN (?) ORDER BY k.started_at DESC, k.id DESC`, familyID, ids)
	if err != nil {
		return err
	}
	var camps []ContactCampaign
	if err := s.DB.Select(&camps, s.DB.Rebind(q), args...); err != nil {
		return err
	}
	for _, cc := range camps {
		c := &list[idx[cc.ContactID]]
		c.Campaigns = append(c.Campaigns, cc)
	}
	return nil
}

// CreateContact adds a contact to the family contact book.
func (s *Service) CreateContact(scope services.AccessScope, in ContactInput) (*Contact, error) {
	if err := scope.Require(services.CapContactsWrite); err != nil {
		return nil, err
	}
	if err := validateContact(&in); err != nil {
		return nil, err
	}
	var id int64
	err := s.inTx(func(tx *sqlx.Tx) error {
		var err error
		id, err = insertContact(tx, scope, in, s.now())
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.contact(scope.FamilyID, id)
}

// insertContact writes a validated contact and its child rows.
func insertContact(tx *sqlx.Tx, scope services.AccessScope, in ContactInput, now time.Time) (int64, error) {
	res, err := tx.Exec(`INSERT INTO contacts (family_id, kind, name, organization, specialty, website, website_host, street, postal_code, city, country, notes, created_by_user_id, updated_by_user_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		scope.FamilyID, in.Kind, in.Name, nullStr(in.Organization), nullStr(in.Specialty), nullStr(in.Website), nullStr(WebsiteHost(in.Website)),
		nullStr(in.Street), nullStr(in.PostalCode), nullStr(in.City), nullStr(in.Country), nullStr(in.Notes), scope.UserID, scope.UserID, now, now)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	return id, writeContactChildren(tx, id, in)
}

func writeContactChildren(tx *sqlx.Tx, id int64, in ContactInput) error {
	for _, q := range []string{`DELETE FROM contact_phones WHERE contact_id = ?`, `DELETE FROM contact_emails WHERE contact_id = ?`, `DELETE FROM contact_hours WHERE contact_id = ?`} {
		if _, err := tx.Exec(q, id); err != nil {
			return err
		}
	}
	for i, p := range in.Phones {
		if _, err := tx.Exec(`INSERT INTO contact_phones (contact_id, label, number, number_normalized, is_primary, sort_order) VALUES (?, ?, ?, ?, ?, ?)`,
			id, nullStr(p.Label), p.Number, NormalizePhone(p.Number), p.IsPrimary, i); err != nil {
			return err
		}
	}
	for i, e := range in.Emails {
		if _, err := tx.Exec(`INSERT INTO contact_emails (contact_id, label, email, sort_order) VALUES (?, ?, ?, ?)`, id, nullStr(e.Label), e.Email, i); err != nil {
			return err
		}
	}
	for _, h := range in.Hours {
		if _, err := tx.Exec(`INSERT INTO contact_hours (contact_id, kind, weekday, opens, closes, note) VALUES (?, ?, ?, ?, ?, ?)`,
			id, h.Kind, h.Weekday, h.Opens, h.Closes, nullStr(h.Note)); err != nil {
			return err
		}
	}
	return nil
}

// UpdateContact replaces a contact including phones, emails and hours.
func (s *Service) UpdateContact(scope services.AccessScope, id int64, in ContactInput) (*Contact, error) {
	if err := scope.Require(services.CapContactsWrite); err != nil {
		return nil, err
	}
	if err := validateContact(&in); err != nil {
		return nil, err
	}
	err := s.inTx(func(tx *sqlx.Tx) error {
		res, err := tx.Exec(`UPDATE contacts SET kind = ?, name = ?, organization = ?, specialty = ?, website = ?, website_host = ?, street = ?, postal_code = ?, city = ?, country = ?, notes = ?, updated_by_user_id = ?, updated_at = ?
			WHERE id = ? AND family_id = ?`,
			in.Kind, in.Name, nullStr(in.Organization), nullStr(in.Specialty), nullStr(in.Website), nullStr(WebsiteHost(in.Website)), nullStr(in.Street),
			nullStr(in.PostalCode), nullStr(in.City), nullStr(in.Country), nullStr(in.Notes), scope.UserID, s.now(), id, scope.FamilyID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			var exists int
			if err := tx.Get(&exists, `SELECT COUNT(*) FROM contacts WHERE id = ? AND family_id = ?`, id, scope.FamilyID); err != nil {
				return err
			}
			if exists == 0 {
				return sql.ErrNoRows
			}
		}
		return writeContactChildren(tx, id, in)
	})
	if err != nil {
		return nil, err
	}
	return s.contact(scope.FamilyID, id)
}

// DeleteContact removes a contact that no campaign uses. Calendar events that point
// to it keep their data and lose the link.
func (s *Service) DeleteContact(scope services.AccessScope, id int64) error {
	if err := scope.Require(services.CapContactsWrite); err != nil {
		return err
	}
	return s.inTx(func(tx *sqlx.Tx) error {
		var exists int
		if err := tx.Get(&exists, `SELECT COUNT(*) FROM contacts WHERE id = ? AND family_id = ? FOR UPDATE`, id, scope.FamilyID); err != nil {
			return err
		}
		if exists == 0 {
			return sql.ErrNoRows
		}
		var used int
		if err := tx.Get(&used, `SELECT COUNT(*) FROM campaign_entries WHERE contact_id = ? AND family_id = ?`, id, scope.FamilyID); err != nil {
			return err
		}
		if used > 0 {
			return ErrContactInUse
		}
		if _, err := tx.Exec(`UPDATE events SET contact_id = NULL WHERE contact_id = ? AND family_id = ?`, id, scope.FamilyID); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM contacts WHERE id = ? AND family_id = ?`, id, scope.FamilyID)
		return err
	})
}

// inTx runs fn in a transaction.
func (s *Service) inTx(fn func(tx *sqlx.Tx) error) error {
	tx, err := s.DB.Beginx()
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}
