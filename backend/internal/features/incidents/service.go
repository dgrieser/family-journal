package incidents

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"familyjournal/backend/internal/files"
	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/services"

	"github.com/jmoiron/sqlx"
)

const (
	maxTextLen     = 20000
	maxLocationLen = 255
	maxPersons     = 30
)

// Service holds the incident log. Every query filters by family AND author: entries are
// private to the member who wrote them. There is no bypass for owners or admins.
type Service struct {
	DB    *sqlx.DB
	Files *files.Service
}

const selectColumns = `SELECT i.id, i.family_id, i.user_id, i.occurred_at, i.location, i.persons, i.category, i.original_text, i.factual_text, i.created_at, i.updated_at,
	(SELECT COUNT(*) FROM files f WHERE f.family_id = i.family_id AND f.owner_type = 'incident' AND f.owner_id = i.id) AS attachment_count
	FROM incidents i WHERE i.family_id = ? AND i.user_id = ?`

// List returns the member's own entries in chronological order.
func (s *Service) List(scope services.AccessScope, f Filter) ([]Incident, error) {
	if err := scope.Require(services.CapIncidents); err != nil {
		return nil, err
	}
	q := selectColumns
	args := []any{scope.FamilyID, scope.UserID}
	if f.From != nil {
		q += ` AND i.occurred_at >= ?`
		args = append(args, f.From.UTC())
	}
	if f.To != nil {
		q += ` AND i.occurred_at < ?`
		args = append(args, f.To.UTC())
	}
	if f.PersonID > 0 {
		q += ` AND JSON_CONTAINS(i.persons, ?)`
		args = append(args, strconv.FormatInt(f.PersonID, 10))
	}
	if f.Category != "" {
		q += ` AND i.category = ?`
		args = append(args, f.Category)
	}
	if len(f.IDs) > 0 {
		q += ` AND i.id IN (?)`
		args = append(args, f.IDs)
	}
	q += ` ORDER BY i.occurred_at, i.id`
	q, args, err := sqlx.In(q, args...)
	if err != nil {
		return nil, err
	}
	out := []Incident{}
	if err := s.DB.Select(&out, q, args...); err != nil {
		return nil, err
	}
	return out, s.resolvePersons(scope.FamilyID, out)
}

// Get returns one of the member's own entries with its attachments.
func (s *Service) Get(scope services.AccessScope, id int64) (*Incident, error) {
	if err := scope.Require(services.CapIncidents); err != nil {
		return nil, err
	}
	var inc Incident
	if err := s.DB.Get(&inc, selectColumns+` AND i.id = ?`, scope.FamilyID, scope.UserID, id); err != nil {
		return nil, err
	}
	list := []Incident{inc}
	if err := s.resolvePersons(scope.FamilyID, list); err != nil {
		return nil, err
	}
	atts, err := s.Files.ListByOwner(scope.FamilyID, OwnerType, id)
	if err != nil {
		return nil, err
	}
	list[0].Attachments = atts
	return &list[0], nil
}

// resolvePersons decodes the person IDs and loads their names (persons of the family only;
// deleted persons are left out).
func (s *Service) resolvePersons(familyID int64, list []Incident) error {
	var all []int64
	for i := range list {
		list[i].PersonIDs = []int64{}
		list[i].Persons = []PersonRef{}
		if len(list[i].PersonsRaw) > 0 {
			if err := json.Unmarshal(list[i].PersonsRaw, &list[i].PersonIDs); err != nil {
				return fmt.Errorf("decode persons of incident %d: %w", list[i].ID, err)
			}
		}
		all = append(all, list[i].PersonIDs...)
	}
	if len(all) == 0 {
		return nil
	}
	q, args, err := sqlx.In(`SELECT id, name, is_child FROM persons WHERE family_id = ? AND id IN (?)`, familyID, all)
	if err != nil {
		return err
	}
	var persons []PersonRef
	if err := s.DB.Select(&persons, q, args...); err != nil {
		return err
	}
	byID := map[int64]PersonRef{}
	for _, p := range persons {
		byID[p.ID] = p
	}
	for i := range list {
		ids := []int64{}
		for _, id := range list[i].PersonIDs {
			if p, ok := byID[id]; ok {
				list[i].Persons = append(list[i].Persons, p)
				ids = append(ids, id)
			}
		}
		list[i].PersonIDs = ids
	}
	return nil
}

// ParseOccurredAt accepts RFC 3339 or a local "YYYY-MM-DDTHH:MM[:SS]" in loc.
func ParseOccurredAt(v string, loc *time.Location) (time.Time, error) {
	v = strings.TrimSpace(v)
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t.UTC(), nil
	}
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, v, loc); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, httpx.Invalid("invalid date/time")
}

type validated struct {
	occurredAt time.Time
	location   *string
	persons    []byte
	category   string
	original   string
}

func (s *Service) validate(scope services.AccessScope, in Input) (validated, error) {
	var v validated
	t, err := ParseOccurredAt(in.OccurredAt, scope.Location())
	if err != nil {
		return v, err
	}
	if t.After(time.Now().UTC().Add(24 * time.Hour)) {
		return v, httpx.Invalid("the date lies in the future")
	}
	v.occurredAt = t.Truncate(time.Second)
	if loc := strings.TrimSpace(in.Location); loc != "" {
		if utf8.RuneCountInString(loc) > maxLocationLen {
			return v, httpx.Invalid("location is too long")
		}
		v.location = &loc
	}
	v.category = in.Category
	if v.category == "" {
		v.category = "other"
	}
	if !slices.Contains(Categories, v.category) {
		return v, httpx.Invalid("invalid category")
	}
	v.original = strings.TrimSpace(in.OriginalText)
	if v.original == "" {
		return v, httpx.Invalid("text is required")
	}
	if utf8.RuneCountInString(v.original) > maxTextLen {
		return v, httpx.Invalid("text is too long")
	}
	ids := []int64{}
	for _, id := range in.PersonIDs {
		if id > 0 && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) > maxPersons {
		return v, httpx.Invalid("too many persons")
	}
	if len(ids) > 0 {
		q, args, err := sqlx.In(`SELECT COUNT(*) FROM persons WHERE family_id = ? AND id IN (?)`, scope.FamilyID, ids)
		if err != nil {
			return v, err
		}
		var n int
		if err := s.DB.Get(&n, q, args...); err != nil {
			return v, err
		}
		if n != len(ids) {
			return v, httpx.Invalid("unknown person")
		}
	}
	v.persons, err = json.Marshal(ids)
	return v, err
}

// Create adds an entry to the member's log.
func (s *Service) Create(scope services.AccessScope, in Input) (*Incident, error) {
	if err := scope.Require(services.CapIncidents); err != nil {
		return nil, err
	}
	v, err := s.validate(scope, in)
	if err != nil {
		return nil, err
	}
	res, err := s.DB.Exec(`INSERT INTO incidents (family_id, user_id, occurred_at, location, persons, category, original_text, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`,
		scope.FamilyID, scope.UserID, v.occurredAt, v.location, string(v.persons), v.category, v.original)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return s.Get(scope, id)
}

// Update changes an entry. The factual text is only changed when given.
func (s *Service) Update(scope services.AccessScope, id int64, in Input) (*Incident, error) {
	if _, err := s.Get(scope, id); err != nil {
		return nil, err
	}
	v, err := s.validate(scope, in)
	if err != nil {
		return nil, err
	}
	q := `UPDATE incidents SET occurred_at = ?, location = ?, persons = ?, category = ?, original_text = ?, updated_at = UTC_TIMESTAMP()`
	args := []any{v.occurredAt, v.location, string(v.persons), v.category, v.original}
	if in.FactualText != nil {
		factual := strings.TrimSpace(*in.FactualText)
		if utf8.RuneCountInString(factual) > maxTextLen {
			return nil, httpx.Invalid("factual text is too long")
		}
		q += `, factual_text = ?`
		if factual == "" {
			args = append(args, nil)
		} else {
			args = append(args, factual)
		}
	}
	q += ` WHERE id = ? AND family_id = ? AND user_id = ?`
	args = append(args, id, scope.FamilyID, scope.UserID)
	if _, err := s.DB.Exec(q, args...); err != nil {
		return nil, err
	}
	return s.Get(scope, id)
}

// SetFactual stores the factual version next to the original.
func (s *Service) SetFactual(scope services.AccessScope, id int64, text string) error {
	res, err := s.DB.Exec(`UPDATE incidents SET factual_text = ?, updated_at = UTC_TIMESTAMP() WHERE id = ? AND family_id = ? AND user_id = ?`,
		text, id, scope.FamilyID, scope.UserID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// Delete removes an entry and its attachments.
func (s *Service) Delete(scope services.AccessScope, id int64) error {
	if _, err := s.Get(scope, id); err != nil {
		return err
	}
	if err := s.Files.DeleteByOwner(scope.FamilyID, OwnerType, id); err != nil {
		return err
	}
	_, err := s.DB.Exec(`DELETE FROM incidents WHERE id = ? AND family_id = ? AND user_id = ?`, id, scope.FamilyID, scope.UserID)
	return err
}

// AddFile stores an attachment of an entry.
func (s *Service) AddFile(scope services.AccessScope, id int64, fh *multipart.FileHeader) (*files.File, error) {
	if _, err := s.Get(scope, id); err != nil {
		return nil, err
	}
	f, err := s.Files.SaveUpload(fh, files.Meta{FamilyID: scope.FamilyID, OwnerType: OwnerType, OwnerID: &id, UserID: scope.UserID})
	if files.IsClientError(err) {
		return nil, httpx.Invalid(files.Describe(err))
	}
	return f, err
}

// FilePath returns the path of an attachment after checking that the entry is the
// member's own and the file belongs to it.
func (s *Service) FilePath(scope services.AccessScope, id, fileID int64) (string, *files.File, error) {
	if _, err := s.Get(scope, id); err != nil {
		return "", nil, err
	}
	path, f, err := s.Files.Path(fileID, scope.FamilyID)
	if err != nil {
		return "", nil, err
	}
	if f.OwnerType != OwnerType || f.OwnerID == nil || *f.OwnerID != id {
		return "", nil, sql.ErrNoRows
	}
	return path, f, nil
}

// DeleteFile removes an attachment of an entry.
func (s *Service) DeleteFile(scope services.AccessScope, id, fileID int64) error {
	if _, _, err := s.FilePath(scope, id, fileID); err != nil {
		return err
	}
	return s.Files.Delete(fileID, scope.FamilyID)
}

// authorName returns the display name or email of the member.
func (s *Service) authorName(userID int64) string {
	var row struct {
		Email       string  `db:"email"`
		DisplayName *string `db:"display_name"`
	}
	if err := s.DB.Get(&row, `SELECT email, display_name FROM users WHERE id = ?`, userID); err != nil {
		return ""
	}
	if row.DisplayName != nil && *row.DisplayName != "" {
		return *row.DisplayName
	}
	return row.Email
}
