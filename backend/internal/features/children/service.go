package children

import (
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/services"

	"github.com/jmoiron/sqlx"
)

// Service holds the child vault logic. Every query is limited to the family of the scope.
type Service struct {
	DB   *sqlx.DB
	Core *services.Service

	contactsOnce sync.Once
	hasContacts  bool
	hasPhones    bool
}

// Child is a person with is_child.
type Child struct {
	ID   int64  `db:"id" json:"id"`
	Name string `db:"name" json:"name"`
}

// Summary is one child in the overview.
type Summary struct {
	Child
	BirthDate    *string `db:"birth_date" json:"birth_date"`
	CareLevel    *int    `db:"care_level" json:"care_level"`
	SchoolOrKita *string `db:"school_or_kita" json:"school_or_kita"`
	ClassName    *string `db:"class_name" json:"class_name"`
}

// Profile is the child profile. Fields not visible with emergency access are nil.
type Profile struct {
	BirthDate         *string `db:"birth_date" json:"birth_date"`
	CareLevel         *int    `db:"care_level" json:"care_level"`
	CareLevelSince    *string `db:"care_level_since" json:"care_level_since"`
	InsuranceProvider *string `db:"insurance_provider" json:"insurance_provider"`
	InsuranceNumber   *string `db:"insurance_number" json:"insurance_number"`
	SchoolOrKita      *string `db:"school_or_kita" json:"school_or_kita"`
	ClassName         *string `db:"class_name" json:"class_name"`
	Notes             *string `db:"notes" json:"notes"`
}

// ProfileView is the response of GET /children/:id/profile.
type ProfileView struct {
	Child      Child   `json:"child"`
	Profile    Profile `json:"profile"`
	Restricted bool    `json:"restricted"` // emergency access only
}

// Record is one vault entry.
type Record struct {
	ID        int64           `db:"id" json:"id"`
	PersonID  int64           `db:"person_id" json:"person_id"`
	Type      string          `db:"type" json:"type"`
	RawData   string          `db:"data" json:"-"`
	Data      json.RawMessage `db:"-" json:"data"`
	ValidFrom *string         `db:"valid_from" json:"valid_from"`
	ValidTo   *string         `db:"valid_to" json:"valid_to"`
	ContactID *int64          `db:"contact_id" json:"contact_id"`
	CreatedBy *int64          `db:"created_by_user_id" json:"created_by_user_id"`
	CreatedAt time.Time       `db:"created_at" json:"created_at"`
	UpdatedAt time.Time       `db:"updated_at" json:"updated_at"`
}

// RecordRequest is the body of record create and update.
type RecordRequest struct {
	Type      string          `json:"type"`
	Data      json.RawMessage `json:"data"`
	ValidFrom *string         `json:"valid_from"`
	ValidTo   *string         `json:"valid_to"`
	ContactID *int64          `json:"contact_id"`
	// CreatePost also writes a journal post (medication and diagnosis on create only).
	CreatePost bool `json:"create_post"`
}

// access returns true for full access and false for emergency access only.
func access(scope services.AccessScope) (bool, error) {
	if scope.Can(services.CapChildRead) {
		return true, nil
	}
	if scope.Can(services.CapChildEmergency) {
		return false, nil
	}
	return false, services.ErrPermission
}

func (s *Service) child(scope services.AccessScope, id int64) (*Child, error) {
	var c Child
	if err := s.DB.Get(&c, `SELECT id, name FROM persons WHERE id = ? AND family_id = ? AND is_child = TRUE`, id, scope.FamilyID); err != nil {
		return nil, err
	}
	return &c, nil
}

func dcol(col string) string {
	return "DATE_FORMAT(" + col + ", '%Y-%m-%d') AS " + col[strings.LastIndex(col, ".")+1:]
}

// List returns the children of the family with a profile summary.
func (s *Service) List(scope services.AccessScope) ([]Summary, error) {
	full, err := access(scope)
	if err != nil {
		return nil, err
	}
	out := []Summary{}
	err = s.DB.Select(&out, `SELECT p.id, p.name, `+dcol("cp.birth_date")+`, cp.care_level, cp.school_or_kita, cp.class_name
		FROM persons p LEFT JOIN child_profiles cp ON cp.person_id = p.id AND cp.family_id = p.family_id
		WHERE p.family_id = ? AND p.is_child = TRUE ORDER BY p.name`, scope.FamilyID)
	if err != nil {
		return nil, err
	}
	if !full {
		for i := range out {
			out[i].CareLevel, out[i].SchoolOrKita, out[i].ClassName = nil, nil, nil
		}
	}
	return out, nil
}

// GetProfile returns the profile; emergency access sees birth date and insurance only.
func (s *Service) GetProfile(scope services.AccessScope, personID int64) (*ProfileView, error) {
	full, err := access(scope)
	if err != nil {
		return nil, err
	}
	c, err := s.child(scope, personID)
	if err != nil {
		return nil, err
	}
	p, err := s.profile(scope, personID)
	if err != nil {
		return nil, err
	}
	if !full {
		p = Profile{BirthDate: p.BirthDate, InsuranceProvider: p.InsuranceProvider, InsuranceNumber: p.InsuranceNumber}
	}
	return &ProfileView{Child: *c, Profile: p, Restricted: !full}, nil
}

func (s *Service) profile(scope services.AccessScope, personID int64) (Profile, error) {
	var p Profile
	err := s.DB.Get(&p, `SELECT `+dcol("birth_date")+`, care_level, `+dcol("care_level_since")+`, insurance_provider, insurance_number,
		school_or_kita, class_name, notes FROM child_profiles WHERE person_id = ? AND family_id = ?`, personID, scope.FamilyID)
	if errors.Is(err, sql.ErrNoRows) {
		return Profile{}, nil
	}
	return p, err
}

func nullable(p *string) *string {
	if p == nil {
		return nil
	}
	v := strings.TrimSpace(*p)
	if v == "" {
		return nil
	}
	return &v
}

// SaveProfile creates or replaces the profile of a child.
func (s *Service) SaveProfile(scope services.AccessScope, personID int64, in Profile) (*ProfileView, error) {
	if err := scope.Require(services.CapChildWrite); err != nil {
		return nil, err
	}
	if _, err := s.child(scope, personID); err != nil {
		return nil, err
	}
	for _, p := range []**string{&in.BirthDate, &in.CareLevelSince, &in.InsuranceProvider, &in.InsuranceNumber, &in.SchoolOrKita, &in.ClassName, &in.Notes} {
		*p = nullable(*p)
	}
	for name, v := range map[string]*string{"birth_date": in.BirthDate, "care_level_since": in.CareLevelSince} {
		if v != nil && !validDate(*v) {
			return nil, httpx.Invalid(name + " must be a date (YYYY-MM-DD)")
		}
	}
	if in.CareLevel != nil && (*in.CareLevel < 1 || *in.CareLevel > 5) {
		return nil, httpx.Invalid("care_level must be between 1 and 5")
	}
	if in.CareLevel == nil {
		in.CareLevelSince = nil
	}
	_, err := s.DB.Exec(`INSERT INTO child_profiles (family_id, person_id, birth_date, care_level, care_level_since, insurance_provider,
			insurance_number, school_or_kita, class_name, notes, updated_by_user_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())
		ON DUPLICATE KEY UPDATE birth_date = VALUES(birth_date), care_level = VALUES(care_level), care_level_since = VALUES(care_level_since),
			insurance_provider = VALUES(insurance_provider), insurance_number = VALUES(insurance_number), school_or_kita = VALUES(school_or_kita),
			class_name = VALUES(class_name), notes = VALUES(notes), updated_by_user_id = VALUES(updated_by_user_id), updated_at = UTC_TIMESTAMP()`,
		scope.FamilyID, personID, in.BirthDate, in.CareLevel, in.CareLevelSince, in.InsuranceProvider, in.InsuranceNumber,
		in.SchoolOrKita, in.ClassName, in.Notes, scope.UserID)
	if err != nil {
		return nil, err
	}
	return s.GetProfile(scope, personID)
}

const recordCols = `id, person_id, type, CAST(data AS CHAR) AS data, DATE_FORMAT(valid_from, '%Y-%m-%d') AS valid_from,
	DATE_FORMAT(valid_to, '%Y-%m-%d') AS valid_to, contact_id, created_by_user_id, created_at, updated_at`

func today(scope services.AccessScope) string {
	return time.Now().In(scope.Location()).Format("2006-01-02")
}

func validType(t string) bool {
	for _, x := range RecordTypes {
		if x == t {
			return true
		}
	}
	return false
}

// ListRecords lists records of a child, optionally of one type. Emergency access sees
// emergency contacts, allergies, doctors and current medications only.
func (s *Service) ListRecords(scope services.AccessScope, personID int64, typ string) ([]Record, error) {
	full, err := access(scope)
	if err != nil {
		return nil, err
	}
	if typ != "" && !validType(typ) {
		return nil, httpx.Invalid("invalid record type")
	}
	if _, err := s.child(scope, personID); err != nil {
		return nil, err
	}
	q := `SELECT ` + recordCols + ` FROM child_records WHERE family_id = ? AND person_id = ?`
	args := []any{scope.FamilyID, personID}
	if typ != "" {
		q += ` AND type = ?`
		args = append(args, typ)
	}
	if !full {
		q += ` AND type IN ('emergency_contact','allergy','doctor','medication')
			AND (type <> 'medication' OR ((valid_to IS NULL OR valid_to >= ?) AND (valid_from IS NULL OR valid_from <= ?)))`
		d := today(scope)
		args = append(args, d, d)
	}
	q += ` ORDER BY type, COALESCE(valid_from, DATE(created_at)) DESC, id DESC`
	out := []Record{}
	if err := s.DB.Select(&out, q, args...); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Data = json.RawMessage(out[i].RawData)
	}
	return out, nil
}

func (s *Service) record(scope services.AccessScope, id int64) (*Record, error) {
	var r Record
	if err := s.DB.Get(&r, `SELECT `+recordCols+` FROM child_records WHERE id = ? AND family_id = ?`, id, scope.FamilyID); err != nil {
		return nil, err
	}
	r.Data = json.RawMessage(r.RawData)
	return &r, nil
}

// CreateResult is the response of record creation.
type CreateResult struct {
	Record *Record `json:"record"`
	PostID *int64  `json:"post_id,omitempty"`
}

// CreateRecord adds a record and, on request, a journal post for medications and diagnoses.
func (s *Service) CreateRecord(scope services.AccessScope, personID int64, req RecordRequest) (*CreateResult, error) {
	if err := scope.Require(services.CapChildWrite); err != nil {
		return nil, err
	}
	c, err := s.child(scope, personID)
	if err != nil {
		return nil, err
	}
	in, err := normalizeRecord(req.Type, req.Data, req.ValidFrom, req.ValidTo, req.ContactID, s.contactLookup(scope))
	if err != nil {
		return nil, err
	}
	res, err := s.DB.Exec(`INSERT INTO child_records (family_id, person_id, type, data, valid_from, valid_to, contact_id, created_by_user_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`,
		scope.FamilyID, personID, in.Type, string(in.Data), in.ValidFrom, in.ValidTo, in.ContactID, scope.UserID)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	rec, err := s.record(scope, id)
	if err != nil {
		return nil, err
	}
	out := &CreateResult{Record: rec}
	if req.CreatePost && (in.Type == TypeMedication || in.Type == TypeDiagnosis) {
		post := &models.Post{Date: localNow(scope), Text: postText(scope.Locale, c.Name, in)}
		if err := s.Core.CreateOrUpdatePost(scope, post); err != nil {
			return nil, err
		}
		out.PostID = &post.ID
	}
	return out, nil
}

// UpdateRecord replaces the data of a record; the type cannot change.
func (s *Service) UpdateRecord(scope services.AccessScope, id int64, req RecordRequest) (*Record, error) {
	if err := scope.Require(services.CapChildWrite); err != nil {
		return nil, err
	}
	existing, err := s.record(scope, id)
	if err != nil {
		return nil, err
	}
	in, err := normalizeRecord(existing.Type, req.Data, req.ValidFrom, req.ValidTo, req.ContactID, s.contactLookup(scope))
	if err != nil {
		return nil, err
	}
	if _, err := s.DB.Exec(`UPDATE child_records SET data = ?, valid_from = ?, valid_to = ?, contact_id = ?, updated_at = UTC_TIMESTAMP()
		WHERE id = ? AND family_id = ?`, string(in.Data), in.ValidFrom, in.ValidTo, in.ContactID, id, scope.FamilyID); err != nil {
		return nil, err
	}
	return s.record(scope, id)
}

// DeleteRecord removes a record.
func (s *Service) DeleteRecord(scope services.AccessScope, id int64) error {
	if err := scope.Require(services.CapChildWrite); err != nil {
		return err
	}
	res, err := s.DB.Exec(`DELETE FROM child_records WHERE id = ? AND family_id = ?`, id, scope.FamilyID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// localNow returns the current wall-clock time of the family as a naive time, the way
// journal posts store their date.
func localNow(scope services.AccessScope) time.Time {
	n := time.Now().In(scope.Location())
	return time.Date(n.Year(), n.Month(), n.Day(), n.Hour(), n.Minute(), 0, 0, time.UTC)
}

var mentionable = regexp.MustCompile(`^[\pL\d_]+$`)

// postText builds the journal text for a new medication or diagnosis. The child is
// mentioned with @Name when the name fits the mention syntax (no spaces or dashes).
func postText(locale, childName string, in *recordInput) string {
	who := childName
	if mentionable.MatchString(childName) {
		who = "@" + childName
	}
	var d map[string]string
	_ = json.Unmarshal(in.Data, &d)
	detail := d["name"]
	var tag, lead string
	if in.Type == TypeMedication {
		var parts []string
		for _, k := range []string{"dose", "schedule"} {
			if d[k] != "" {
				parts = append(parts, d[k])
			}
		}
		if len(parts) > 0 {
			detail += " (" + strings.Join(parts, ", ") + ")"
		}
		tag = "#Medikation"
		lead = map[bool]string{true: "New medication for", false: "Neue Medikation für"}[locale == "en"]
	} else {
		if d["icd10"] != "" {
			detail += " (" + d["icd10"] + ")"
		}
		tag = "#Arzt"
		lead = map[bool]string{true: "New diagnosis for", false: "Neue Diagnose für"}[locale == "en"]
	}
	return lead + " " + who + ": " + detail + " " + tag
}

// contactLookup returns a resolver for contact book entries of the family, or nil when
// the contacts table does not exist (the contact book is a separate feature).
func (s *Service) contactLookup(scope services.AccessScope) func(int64) (contactInfo, bool) {
	s.contactsOnce.Do(func() {
		var n int
		_ = s.DB.Get(&n, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'contacts'`)
		s.hasContacts = n > 0
		n = 0
		_ = s.DB.Get(&n, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'contact_phones'`)
		s.hasPhones = n > 0
	})
	if !s.hasContacts {
		return nil
	}
	return func(id int64) (contactInfo, bool) {
		var c contactInfo
		var row struct {
			Name      string  `db:"name"`
			Specialty *string `db:"specialty"`
		}
		if err := s.DB.Get(&row, `SELECT name, specialty FROM contacts WHERE id = ? AND family_id = ?`, id, scope.FamilyID); err != nil {
			// Older contact tables may lack specialty; fall back to the name.
			if err := s.DB.Get(&row.Name, `SELECT name FROM contacts WHERE id = ? AND family_id = ?`, id, scope.FamilyID); err != nil {
				return c, false
			}
		}
		c.Name = row.Name
		if row.Specialty != nil {
			c.Specialty = *row.Specialty
		}
		if s.hasPhones {
			_ = s.DB.Get(&c.Phone, `SELECT number FROM contact_phones WHERE contact_id = ? ORDER BY is_primary DESC, id LIMIT 1`, id)
		}
		return c, true
	}
}
