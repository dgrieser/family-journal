package timetable

import (
	"database/sql"
	"fmt"
	"regexp"
	"strings"
	"time"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/services"

	"github.com/jmoiron/sqlx"
)

// Week modes and lesson weeks.
const (
	ModeNone = "none"
	ModeAB   = "ab"
	WeekAll  = "all"
	WeekA    = "a"
	WeekB    = "b"
)

// MaxLessons limits the lessons of one timetable.
const MaxLessons = 300

// Service implements timetables. Every query is limited to the family.
type Service struct {
	DB *sqlx.DB
}

// Lesson is one weekly lesson. Weekday is ISO (1 = Monday … 7 = Sunday); Starts and
// Ends are wall-clock times (HH:MM) in the family timezone.
type Lesson struct {
	ID          int64  `db:"id" json:"id,omitempty"`
	TimetableID int64  `db:"timetable_id" json:"-"`
	Weekday     int    `db:"weekday" json:"weekday"`
	Period      *int   `db:"period" json:"period"`
	Starts      string `db:"starts" json:"starts"`
	Ends        string `db:"ends" json:"ends"`
	Subject     string `db:"subject" json:"subject"`
	SubjectLong string `db:"subject_long" json:"subject_long"`
	Teacher     string `db:"teacher" json:"teacher"`
	Room        string `db:"room" json:"room"`
	Color       string `db:"color" json:"color"`
	Week        string `db:"week" json:"week"`
}

// Timetable is a weekly timetable of one child.
type Timetable struct {
	ID                int64     `db:"id" json:"id"`
	PersonID          int64     `db:"person_id" json:"person_id"`
	PersonName        string    `db:"person_name" json:"person_name"`
	Name              string    `db:"name" json:"name"`
	ValidFrom         *string   `db:"valid_from" json:"valid_from"`
	ValidTo           *string   `db:"valid_to" json:"valid_to"`
	WeekMode          string    `db:"week_mode" json:"week_mode"`
	ABReferenceMonday *string   `db:"ab_reference_monday" json:"ab_reference_monday"`
	CreatedAt         time.Time `db:"created_at" json:"created_at"`
	UpdatedAt         time.Time `db:"updated_at" json:"updated_at"`
	Lessons           []Lesson  `db:"-" json:"lessons"`
}

// Input is the body of create and update.
type Input struct {
	PersonID          int64    `json:"person_id"`
	Name              string   `json:"name"`
	ValidFrom         *string  `json:"valid_from"`
	ValidTo           *string  `json:"valid_to"`
	WeekMode          string   `json:"week_mode"`
	ABReferenceMonday *string  `json:"ab_reference_monday"`
	Lessons           []Lesson `json:"lessons"`
}

// Child identifies a child in the today view.
type Child struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// TodayEntry lists the lessons of one child on a day.
type TodayEntry struct {
	Child       Child    `json:"child"`
	TimetableID int64    `json:"timetable_id"`
	Week        *string  `json:"week"` // "a" or "b" for A/B timetables
	Lessons     []Lesson `json:"lessons"`
}

const ttCols = `t.id, t.person_id, p.name AS person_name, t.name, DATE_FORMAT(t.valid_from, '%Y-%m-%d') AS valid_from,
	DATE_FORMAT(t.valid_to, '%Y-%m-%d') AS valid_to, t.week_mode, DATE_FORMAT(t.ab_reference_monday, '%Y-%m-%d') AS ab_reference_monday,
	t.created_at, t.updated_at`

const ttFrom = ` FROM timetables t JOIN persons p ON p.id = t.person_id AND p.family_id = t.family_id`

const lessonCols = `id, timetable_id, weekday, period, starts, ends, subject, COALESCE(subject_long, '') AS subject_long,
	COALESCE(teacher, '') AS teacher, COALESCE(room, '') AS room, COALESCE(color, '') AS color, week`

// Timetables are readable by every member that may read the calendar (all roles).
func canRead(scope services.AccessScope) error {
	return scope.Require(services.CapCalendarRead)
}

func (s *Service) attachLessons(list []Timetable) error {
	if len(list) == 0 {
		return nil
	}
	ids := make([]int64, len(list))
	idx := map[int64]int{}
	for i := range list {
		ids[i] = list[i].ID
		idx[list[i].ID] = i
		list[i].Lessons = []Lesson{}
	}
	q, args, err := sqlx.In(`SELECT `+lessonCols+` FROM timetable_lessons WHERE timetable_id IN (?) ORDER BY weekday, starts, week, id`, ids)
	if err != nil {
		return err
	}
	var lessons []Lesson
	if err := s.DB.Select(&lessons, s.DB.Rebind(q), args...); err != nil {
		return err
	}
	for _, l := range lessons {
		i := idx[l.TimetableID]
		list[i].Lessons = append(list[i].Lessons, l)
	}
	return nil
}

// List returns the timetables of the family, optionally of one child.
func (s *Service) List(scope services.AccessScope, personID int64) ([]Timetable, error) {
	if err := canRead(scope); err != nil {
		return nil, err
	}
	q := `SELECT ` + ttCols + ttFrom + ` WHERE t.family_id = ?`
	args := []any{scope.FamilyID}
	if personID > 0 {
		q += ` AND t.person_id = ?`
		args = append(args, personID)
	}
	out := []Timetable{}
	if err := s.DB.Select(&out, q+` ORDER BY p.name, t.valid_from IS NULL, t.valid_from DESC, t.id DESC`, args...); err != nil {
		return nil, err
	}
	return out, s.attachLessons(out)
}

// Get returns one timetable with its lessons.
func (s *Service) Get(scope services.AccessScope, id int64) (*Timetable, error) {
	if err := canRead(scope); err != nil {
		return nil, err
	}
	var t Timetable
	if err := s.DB.Get(&t, `SELECT `+ttCols+ttFrom+` WHERE t.id = ? AND t.family_id = ?`, id, scope.FamilyID); err != nil {
		return nil, err
	}
	list := []Timetable{t}
	if err := s.attachLessons(list); err != nil {
		return nil, err
	}
	return &list[0], nil
}

var (
	hhmm     = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
	hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

func parseDate(name string, v *string) (*string, error) {
	if v == nil || strings.TrimSpace(*v) == "" {
		return nil, nil
	}
	s := strings.TrimSpace(*v)
	if _, err := time.Parse("2006-01-02", s); err != nil {
		return nil, httpx.Invalid(name + " must be a date (YYYY-MM-DD)")
	}
	return &s, nil
}

// normalizeTime accepts H:MM or HH:MM and returns HH:MM.
func normalizeTime(v string) string {
	v = strings.TrimSpace(v)
	if len(v) == 4 && v[1] == ':' {
		v = "0" + v
	}
	return v
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// ValidateLessons checks and normalizes lessons in place.
func ValidateLessons(lessons []Lesson, weekMode string) error {
	if len(lessons) > MaxLessons {
		return httpx.Invalid(fmt.Sprintf("at most %d lessons", MaxLessons))
	}
	for i := range lessons {
		l := &lessons[i]
		l.Starts, l.Ends = normalizeTime(l.Starts), normalizeTime(l.Ends)
		l.Subject = clip(l.Subject, 80)
		l.SubjectLong, l.Teacher, l.Room = clip(l.SubjectLong, 160), clip(l.Teacher, 120), clip(l.Room, 80)
		l.Color = strings.TrimSpace(l.Color)
		switch {
		case l.Weekday < 1 || l.Weekday > 7:
			return httpx.Invalid(fmt.Sprintf("lesson %d: weekday must be 1 (Monday) to 7 (Sunday)", i+1))
		case !hhmm.MatchString(l.Starts) || !hhmm.MatchString(l.Ends):
			return httpx.Invalid(fmt.Sprintf("lesson %d: times must be HH:MM", i+1))
		case l.Ends <= l.Starts:
			return httpx.Invalid(fmt.Sprintf("lesson %d: end must be after start", i+1))
		case l.Subject == "":
			return httpx.Invalid(fmt.Sprintf("lesson %d: subject is required", i+1))
		case l.Color != "" && !hexColor.MatchString(l.Color):
			return httpx.Invalid(fmt.Sprintf("lesson %d: color must be #rrggbb", i+1))
		case l.Period != nil && (*l.Period < 0 || *l.Period > 20):
			return httpx.Invalid(fmt.Sprintf("lesson %d: period must be 0 to 20", i+1))
		}
		if l.Week == "" || weekMode != ModeAB {
			l.Week = WeekAll
		}
		if l.Week != WeekAll && l.Week != WeekA && l.Week != WeekB {
			return httpx.Invalid(fmt.Sprintf("lesson %d: week must be all, a or b", i+1))
		}
	}
	return nil
}

func (s *Service) validate(scope services.AccessScope, in *Input) error {
	var n int
	if err := s.DB.Get(&n, `SELECT COUNT(*) FROM persons WHERE id = ? AND family_id = ? AND is_child = TRUE`, in.PersonID, scope.FamilyID); err != nil {
		return err
	}
	if n == 0 {
		return httpx.Invalid("person_id must be a child of the family")
	}
	in.Name = clip(in.Name, 160)
	if in.Name == "" {
		return httpx.Invalid("name is required")
	}
	var err error
	if in.ValidFrom, err = parseDate("valid_from", in.ValidFrom); err != nil {
		return err
	}
	if in.ValidTo, err = parseDate("valid_to", in.ValidTo); err != nil {
		return err
	}
	if in.ValidFrom != nil && in.ValidTo != nil && *in.ValidTo < *in.ValidFrom {
		return httpx.Invalid("valid_to must not be before valid_from")
	}
	if in.WeekMode == "" {
		in.WeekMode = ModeNone
	}
	if in.WeekMode != ModeNone && in.WeekMode != ModeAB {
		return httpx.Invalid("week_mode must be none or ab")
	}
	if in.ABReferenceMonday, err = parseDate("ab_reference_monday", in.ABReferenceMonday); err != nil {
		return err
	}
	if in.WeekMode != ModeAB {
		in.ABReferenceMonday = nil
	} else if in.ABReferenceMonday != nil {
		d, _ := time.Parse("2006-01-02", *in.ABReferenceMonday)
		m := monday(d).Format("2006-01-02")
		in.ABReferenceMonday = &m
	}
	return ValidateLessons(in.Lessons, in.WeekMode)
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func insertLessons(tx *sqlx.Tx, timetableID int64, lessons []Lesson) error {
	for _, l := range lessons {
		if _, err := tx.Exec(`INSERT INTO timetable_lessons (timetable_id, weekday, period, starts, ends, subject, subject_long, teacher, room, color, week)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, timetableID, l.Weekday, l.Period, l.Starts, l.Ends, l.Subject,
			nullIfEmpty(l.SubjectLong), nullIfEmpty(l.Teacher), nullIfEmpty(l.Room), nullIfEmpty(l.Color), l.Week); err != nil {
			return err
		}
	}
	return nil
}

// Create adds a timetable with its lessons.
func (s *Service) Create(scope services.AccessScope, in Input) (*Timetable, error) {
	if err := scope.Require(services.CapTimetableWrite); err != nil {
		return nil, err
	}
	if err := s.validate(scope, &in); err != nil {
		return nil, err
	}
	tx, err := s.DB.Beginx()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(`INSERT INTO timetables (family_id, person_id, name, valid_from, valid_to, week_mode, ab_reference_monday, created_by_user_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`,
		scope.FamilyID, in.PersonID, in.Name, in.ValidFrom, in.ValidTo, in.WeekMode, in.ABReferenceMonday, scope.UserID)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	if err := insertLessons(tx, id, in.Lessons); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.Get(scope, id)
}

// Update replaces the timetable and all its lessons.
func (s *Service) Update(scope services.AccessScope, id int64, in Input) (*Timetable, error) {
	if err := scope.Require(services.CapTimetableWrite); err != nil {
		return nil, err
	}
	if _, err := s.Get(scope, id); err != nil {
		return nil, err
	}
	if err := s.validate(scope, &in); err != nil {
		return nil, err
	}
	tx, err := s.DB.Beginx()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`UPDATE timetables SET person_id = ?, name = ?, valid_from = ?, valid_to = ?, week_mode = ?, ab_reference_monday = ?, updated_at = UTC_TIMESTAMP()
		WHERE id = ? AND family_id = ?`, in.PersonID, in.Name, in.ValidFrom, in.ValidTo, in.WeekMode, in.ABReferenceMonday, id, scope.FamilyID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM timetable_lessons WHERE timetable_id = ?`, id); err != nil {
		return nil, err
	}
	if err := insertLessons(tx, id, in.Lessons); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.Get(scope, id)
}

// Delete removes a timetable.
func (s *Service) Delete(scope services.AccessScope, id int64) error {
	if err := scope.Require(services.CapTimetableWrite); err != nil {
		return err
	}
	res, err := s.DB.Exec(`DELETE FROM timetables WHERE id = ? AND family_id = ?`, id, scope.FamilyID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// monday returns the Monday of the ISO week of d (date only).
func monday(d time.Time) time.Time {
	d = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
	wd := int(d.Weekday())
	if wd == 0 {
		wd = 7
	}
	return d.AddDate(0, 0, 1-wd)
}

// isoWeekday returns 1 (Monday) … 7 (Sunday).
func isoWeekday(d time.Time) int {
	wd := int(d.Weekday())
	if wd == 0 {
		return 7
	}
	return wd
}

// WeekOf returns "a" or "b" for the week of date in an A/B timetable. With a
// reference Monday, that week and every second week after (or before) it are A
// weeks; without one, odd ISO weeks are A weeks.
func WeekOf(t *Timetable, date time.Time) string {
	if t.WeekMode != ModeAB {
		return ""
	}
	m := monday(date)
	if t.ABReferenceMonday != nil {
		if ref, err := time.Parse("2006-01-02", *t.ABReferenceMonday); err == nil {
			weeks := int(m.Sub(monday(ref)).Hours()/24) / 7
			if weeks%2 == 0 {
				return WeekA
			}
			return WeekB
		}
	}
	if _, w := m.ISOWeek(); w%2 == 1 {
		return WeekA
	}
	return WeekB
}

// LessonsOn returns the lessons of a timetable on date (weekday and A/B week).
func LessonsOn(t *Timetable, date time.Time) ([]Lesson, string) {
	week := WeekOf(t, date)
	wd := isoWeekday(date)
	out := []Lesson{}
	for _, l := range t.Lessons {
		if l.Weekday == wd && (l.Week == WeekAll || l.Week == week) {
			out = append(out, l)
		}
	}
	return out, week
}

// Today returns, for every child with lessons on date (in the family timezone), the
// lessons of the timetable valid on that day. When several timetables are valid, the
// one with the latest valid_from wins.
func (s *Service) Today(scope services.AccessScope, date time.Time) ([]TodayEntry, error) {
	if err := canRead(scope); err != nil {
		return nil, err
	}
	day := date.Format("2006-01-02")
	var list []Timetable
	if err := s.DB.Select(&list, `SELECT `+ttCols+ttFrom+` WHERE t.family_id = ?
		AND (t.valid_from IS NULL OR t.valid_from <= ?) AND (t.valid_to IS NULL OR t.valid_to >= ?)
		ORDER BY p.name, t.person_id, t.valid_from IS NULL, t.valid_from DESC, t.id DESC`, scope.FamilyID, day, day); err != nil {
		return nil, err
	}
	var chosen []Timetable
	seen := map[int64]bool{}
	for _, t := range list {
		if !seen[t.PersonID] {
			seen[t.PersonID] = true
			chosen = append(chosen, t)
		}
	}
	if err := s.attachLessons(chosen); err != nil {
		return nil, err
	}
	out := []TodayEntry{}
	for i := range chosen {
		lessons, week := LessonsOn(&chosen[i], date)
		if len(lessons) == 0 {
			continue
		}
		e := TodayEntry{Child: Child{ID: chosen[i].PersonID, Name: chosen[i].PersonName}, TimetableID: chosen[i].ID, Lessons: lessons}
		if week != "" {
			e.Week = &week
		}
		out = append(out, e)
	}
	return out, nil
}
