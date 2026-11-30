package calendar

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"familyjournal/backend/internal/files"
	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/notify"
	"familyjournal/backend/internal/services"

	"github.com/jmoiron/sqlx"
)

const (
	maxWindow       = 400 * 24 * time.Hour
	maxEventLength  = 366 * 24 * time.Hour
	maxReminderMins = 40320 // four weeks
	maxReminders    = 5
	maxDescription  = 20000
)

var colorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Service implements the calendar feature.
type Service struct {
	DB     *sqlx.DB
	Files  *files.Service
	Notify *notify.Service
	// BaseURL is the browser-facing origin used for feed URLs.
	BaseURL string
	// Holidays is nil when holiday import is disabled.
	Holidays *HolidayClient
	// Fetch downloads external calendars (SSRF-guarded in production).
	Fetch *http.Client
	// CheckURL validates and normalises an external calendar URL.
	CheckURL func(raw string) (string, error)
	// Now returns the current time (replaceable in tests).
	Now func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// canEdit reports whether the member may change ev.
func canEdit(scope services.AccessScope, ev *Event) bool {
	if !scope.Can(services.CapCalendarWrite) || ev.Source == SourceExternal {
		return false
	}
	return scope.CanEditOthers() || (ev.CreatedBy != nil && *ev.CreatedBy == scope.UserID)
}

// visibleWhere limits events to the family and hides private events of others.
const visibleWhere = `e.family_id = ? AND (e.visibility = 'family' OR e.created_by_user_id = ?)`

// loadEvent returns a visible event or sql.ErrNoRows.
func (s *Service) loadEvent(scope services.AccessScope, id int64) (*Event, error) {
	var ev Event
	err := s.DB.Get(&ev, `SELECT `+eventColumns+` FROM events e WHERE e.id = ? AND `+visibleWhere, id, scope.FamilyID, scope.UserID)
	if err != nil {
		return nil, err
	}
	return &ev, nil
}

// loadEditable returns a visible event the member may change.
func (s *Service) loadEditable(scope services.AccessScope, id int64) (*Event, error) {
	if err := scope.Require(services.CapCalendarWrite); err != nil {
		return nil, err
	}
	ev, err := s.loadEvent(scope, id)
	if err != nil {
		return nil, err
	}
	if ev.Source == SourceExternal {
		return nil, httpx.Invalid("events of external calendars are read-only")
	}
	if !canEdit(scope, ev) {
		return nil, services.ErrPermission
	}
	return ev, nil
}

// parseLocalTime reads an RFC 3339 time or a naive local time in loc.
func parseLocalTime(v string, loc *time.Location) (time.Time, error) {
	v = strings.TrimSpace(v)
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t.UTC(), nil
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, v, loc); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid time %q", v)
}

// parseLocalDate reads "YYYY-MM-DD" (or an RFC 3339 time, read as a date in loc) and
// returns local midnight.
func parseLocalDate(v string, loc *time.Location) (time.Time, error) {
	v = strings.TrimSpace(v)
	if len(v) >= 10 {
		if d, err := time.ParseInLocation("2006-01-02", v[:10], loc); err == nil && (len(v) == 10 || v[10] == 'T') {
			if len(v) > 10 {
				if t, err := time.Parse(time.RFC3339, v); err == nil {
					l := t.In(loc)
					return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc), nil
				}
			}
			return d, nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid date %q", v)
}

// eventData is validated input.
type eventData struct {
	Title       string
	Description *string
	Location    *string
	Start, End  time.Time
	AllDay      bool
	RRule       *string
	// RRuleTZ is the zone of an imported series when it differs from the family timezone.
	RRuleTZ    *string
	Category   *string
	Color      *string
	Visibility string
	PersonIDs  []int64
	UserIDs    []int64
	Reminders  []int
}

func trimPtr(p *string, max int) *string {
	if p == nil {
		return nil
	}
	v := strings.TrimSpace(*p)
	if v == "" {
		return nil
	}
	if utf8.RuneCountInString(v) > max {
		v = string([]rune(v)[:max])
	}
	return &v
}

func uniqueIDs(ids []int64) []int64 {
	seen := map[int64]bool{}
	out := []int64{}
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// normalize validates input in the family timezone.
func (s *Service) normalize(scope services.AccessScope, in EventInput) (*eventData, error) {
	loc := scope.Location()
	d := &eventData{AllDay: in.AllDay}
	d.Title = strings.TrimSpace(in.Title)
	if d.Title == "" {
		return nil, httpx.Invalid("title is required")
	}
	if utf8.RuneCountInString(d.Title) > 255 {
		return nil, httpx.Invalid("title is too long")
	}
	d.Description = trimPtr(in.Description, maxDescription)
	d.Location = trimPtr(in.Location, 500)
	if in.AllDay {
		start, err := parseLocalDate(in.Start, loc)
		if err != nil {
			return nil, httpx.Invalid("invalid start")
		}
		end := time.Date(start.Year(), start.Month(), start.Day()+1, 0, 0, 0, 0, loc)
		if strings.TrimSpace(in.End) != "" {
			e, err := parseLocalDate(in.End, loc)
			if err != nil {
				return nil, httpx.Invalid("invalid end")
			}
			if e.After(start) {
				end = e
			}
		}
		d.Start, d.End = start.UTC(), end.UTC()
	} else {
		start, err := parseLocalTime(in.Start, loc)
		if err != nil {
			return nil, httpx.Invalid("invalid start")
		}
		end := start.Add(time.Hour)
		if strings.TrimSpace(in.End) != "" {
			if end, err = parseLocalTime(in.End, loc); err != nil {
				return nil, httpx.Invalid("invalid end")
			}
		}
		if end.Before(start) {
			return nil, httpx.Invalid("end must not be before start")
		}
		d.Start, d.End = start, end
	}
	if d.End.Sub(d.Start) > maxEventLength {
		return nil, httpx.Invalid("event is too long")
	}
	if strings.TrimSpace(in.RRule) != "" {
		rr, err := normalizeRRule(in.RRule, d.Start, loc)
		if err != nil {
			return nil, httpx.Invalid(err.Error())
		}
		d.RRule = &rr
	}
	d.Category = trimPtr(in.Category, 60)
	if c := trimPtr(in.Color, 20); c != nil {
		if !colorPattern.MatchString(*c) {
			return nil, httpx.Invalid("color must be #rrggbb")
		}
		lower := strings.ToLower(*c)
		d.Color = &lower
	}
	switch in.Visibility {
	case "", "family":
		d.Visibility = "family"
	case "private":
		d.Visibility = "private"
	default:
		return nil, httpx.Invalid("invalid visibility")
	}
	d.PersonIDs = uniqueIDs(in.PersonIDs)
	d.UserIDs = uniqueIDs(in.UserIDs)
	if err := s.checkPersons(scope.FamilyID, d.PersonIDs); err != nil {
		return nil, err
	}
	if err := s.checkMembers(scope.FamilyID, d.UserIDs); err != nil {
		return nil, err
	}
	seen := map[int]bool{}
	d.Reminders = []int{}
	for _, m := range in.Reminders {
		if m < 0 || m > maxReminderMins {
			return nil, httpx.Invalid("reminder out of range")
		}
		if !seen[m] {
			seen[m] = true
			d.Reminders = append(d.Reminders, m)
		}
	}
	if len(d.Reminders) > maxReminders {
		return nil, httpx.Invalid("too many reminders")
	}
	sort.Ints(d.Reminders)
	return d, nil
}

func (s *Service) checkPersons(familyID int64, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	q, args, err := sqlx.In(`SELECT COUNT(*) FROM persons WHERE family_id = ? AND id IN (?)`, familyID, ids)
	if err != nil {
		return err
	}
	var n int
	if err := s.DB.Get(&n, s.DB.Rebind(q), args...); err != nil {
		return err
	}
	if n != len(ids) {
		return httpx.Invalid("unknown person")
	}
	return nil
}

func (s *Service) checkMembers(familyID int64, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	q, args, err := sqlx.In(`SELECT COUNT(*) FROM family_members WHERE family_id = ? AND user_id IN (?)`, familyID, ids)
	if err != nil {
		return err
	}
	var n int
	if err := s.DB.Get(&n, s.DB.Rebind(q), args...); err != nil {
		return err
	}
	if n != len(ids) {
		return httpx.Invalid("unknown member")
	}
	return nil
}

// memberScope builds the scope of a user for background work and public feeds. It
// fails with sql.ErrNoRows when the user is inactive or has no family.
func (s *Service) memberScope(userID int64) (services.AccessScope, error) {
	var row struct {
		FamilyID   int64  `db:"family_id"`
		MemberRole string `db:"role"`
		Locale     string `db:"locale"`
	}
	err := s.DB.Get(&row, `SELECT fm.family_id, fm.role, u.locale FROM family_members fm JOIN users u ON u.id = fm.user_id
		WHERE fm.user_id = ? AND u.active = TRUE`, userID)
	if err != nil {
		return services.AccessScope{}, err
	}
	fam, err := s.family(row.FamilyID)
	if err != nil {
		return services.AccessScope{}, err
	}
	return services.AccessScope{UserID: userID, Role: models.RoleUser, FamilyID: row.FamilyID, MemberRole: row.MemberRole, Family: fam, Locale: row.Locale}, nil
}

func (s *Service) family(id int64) (*models.Family, error) {
	var f models.Family
	if err := s.DB.Get(&f, `SELECT id, name, timezone, currency, country, subdivision, llm_enabled, created_at, updated_at FROM families WHERE id = ?`, id); err != nil {
		return nil, err
	}
	return &f, nil
}

// userInfo returns the display name and locale of a user.
func (s *Service) userInfo(userID int64) (name, locale string) {
	var row struct {
		Email       string  `db:"email"`
		DisplayName *string `db:"display_name"`
		Locale      string  `db:"locale"`
	}
	if err := s.DB.Get(&row, `SELECT email, display_name, locale FROM users WHERE id = ?`, userID); err != nil {
		return "", "de"
	}
	name = row.Email
	if row.DisplayName != nil && *row.DisplayName != "" {
		name = *row.DisplayName
	}
	return name, row.Locale
}

func nullableTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC()
}

func isNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }
