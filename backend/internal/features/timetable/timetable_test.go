package timetable

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	ics "github.com/arran4/golang-ical"
	"os"
	"strings"
	"testing"
	"time"

	"familyjournal/backend/internal/email"
	"familyjournal/backend/internal/llm/mock"
	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/platform"
	"familyjournal/backend/internal/repositories"
	"familyjournal/backend/internal/services"
	"familyjournal/backend/internal/testdb"

	"github.com/gofiber/fiber/v2"
)

var berlin = func() *time.Location {
	l, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		panic(err)
	}
	return l
}()

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func findLesson(ls []Lesson, weekday int, subject string) *Lesson {
	for i := range ls {
		if ls[i].Weekday == weekday && ls[i].Subject == subject {
			return &ls[i]
		}
	}
	return nil
}

func TestParseWebUntisRegularJSON(t *testing.T) {
	p, err := ParseWebUntis(fixture(t, "webuntis_regular.json"), berlin)
	if err != nil {
		t.Fatal(err)
	}
	if p.Source != "webuntis_json" || p.WeekMode != ModeNone || p.Weeks != 1 || p.Skipped != 3 || p.Name != "Muster Lena" {
		t.Fatalf("unexpected preview %+v", p)
	}
	if len(p.Lessons) != 6 {
		t.Fatalf("lessons = %d: %+v", len(p.Lessons), p.Lessons)
	}
	d := findLesson(p.Lessons, 1, "D")
	if d == nil || d.Starts != "07:45" || d.Ends != "08:30" || d.SubjectLong != "Deutsch" || d.Teacher != "MUE" || d.Room != "101" || d.Color != "#f4a460" || d.Period == nil || *d.Period != 1 {
		t.Fatalf("monday D = %+v", d)
	}
	if findLesson(p.Lessons, 1, "E") != nil {
		t.Fatal("cancelled lesson imported")
	}
	if findLesson(p.Lessons, 2, "AG") != nil {
		t.Fatal("additional lesson imported")
	}
	if w := findLesson(p.Lessons, 3, "D"); w == nil || w.Teacher != "MUE" {
		t.Fatalf("substitution should keep the regular teacher: %+v", w)
	}
	if k := findLesson(p.Lessons, 5, "KU"); k == nil || *k.Period != 3 {
		t.Fatalf("friday KU = %+v", k)
	}
	if err := ValidateLessons(p.Lessons, p.WeekMode); err != nil {
		t.Fatalf("preview does not validate: %v", err)
	}
}

func TestParseWebUntisABWeeks(t *testing.T) {
	p, err := ParseWebUntis(fixture(t, "webuntis_ab.json"), berlin)
	if err != nil {
		t.Fatal(err)
	}
	if p.WeekMode != ModeAB || p.ABReferenceMonday == nil || *p.ABReferenceMonday != "2026-11-30" || p.Weeks != 2 {
		t.Fatalf("unexpected preview %+v", p)
	}
	want := map[string]string{"D": WeekAll, "MU": WeekAll, "KU": WeekAll, "BIO": WeekA, "CH": WeekB}
	if len(p.Lessons) != len(want) {
		t.Fatalf("lessons = %+v", p.Lessons)
	}
	for _, l := range p.Lessons {
		if want[l.Subject] != l.Week {
			t.Errorf("%s week = %s, want %s", l.Subject, l.Week, want[l.Subject])
		}
	}
	// Without a time grid, periods follow the order of the start times.
	if l := findLesson(p.Lessons, 5, "CH"); l == nil || l.Period == nil || *l.Period != 2 {
		t.Fatalf("CH period = %+v", l)
	}
}

func TestParseWebUntisICS(t *testing.T) {
	p, err := ParseWebUntis(fixture(t, "webuntis.ics"), berlin)
	if err != nil {
		t.Fatal(err)
	}
	if p.Source != "webuntis_ics" || len(p.Lessons) != 2 || p.Skipped != 2 || p.Name != "Muster Lena" {
		t.Fatalf("unexpected preview %+v", p)
	}
	d := findLesson(p.Lessons, 1, "D")
	if d == nil || d.Starts != "07:45" || d.Ends != "08:30" || d.SubjectLong != "Deutsch" || d.Teacher != "MUE" || d.Room != "101" {
		t.Fatalf("D = %+v", d)
	}
	e := findLesson(p.Lessons, 2, "E")
	if e == nil || e.Teacher != "POD" || e.Room != "D105" {
		t.Fatalf("E should keep the regular teacher and room: %+v", e)
	}
	if _, err := ParseWebUntis([]byte("hello"), berlin); err == nil {
		t.Fatal("expected error for unknown format")
	}
}

func TestWeekOf(t *testing.T) {
	ref := "2026-11-30"
	tt := &Timetable{WeekMode: ModeAB, ABReferenceMonday: &ref}
	cases := map[string]string{"2026-11-30": WeekA, "2026-12-06": WeekA, "2026-12-07": WeekB, "2026-12-16": WeekA, "2026-11-27": WeekB, "2026-11-20": WeekA}
	for day, want := range cases {
		d, _ := time.Parse("2006-01-02", day)
		if got := WeekOf(tt, d); got != want {
			t.Errorf("%s: %s, want %s", day, got, want)
		}
	}
	if WeekOf(&Timetable{WeekMode: ModeNone}, time.Now()) != "" {
		t.Fatal("no week for plain timetables")
	}
}

type env struct {
	s       *Service
	owner   services.AccessScope
	other   services.AccessScope
	childID int64
}

func newEnv(t *testing.T) env {
	t.Helper()
	conn := testdb.NewFor(t, "042_timetable.sql")
	repo := repositories.New(conn)
	core := services.New(repo, repo, repo, repo, repo, repo, repo, email.New(email.Config{}))
	scope := func(addr string) services.AccessScope {
		u, err := core.Register(addr, "secret1", "")
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.UpdateUserActive(u.ID, true); err != nil {
			t.Fatal(err)
		}
		sc, err := core.ResolveScope(u)
		if err != nil {
			t.Fatal(err)
		}
		return sc
	}
	e := env{s: &Service{DB: conn}, owner: scope("owner@example.com"), other: scope("other@example.com")}
	child, err := core.CreatePerson(e.owner, "Lena", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	e.childID = child.ID
	return e
}

func day(s string) time.Time {
	d, _ := time.Parse("2006-01-02", s)
	return d
}

func TestTimetableCRUDTodayAndPermissions(t *testing.T) {
	e := newEnv(t)
	ref := "2026-12-02" // a Wednesday: normalized to Monday 2026-11-30
	one := 1
	in := Input{PersonID: e.childID, Name: "6c", WeekMode: ModeAB, ABReferenceMonday: &ref, Lessons: []Lesson{
		{Weekday: 1, Period: &one, Starts: "7:45", Ends: "08:30", Subject: "D", Color: "#3366ff"},
		{Weekday: 1, Starts: "08:35", Ends: "09:20", Subject: "BIO", Week: WeekA},
		{Weekday: 1, Starts: "08:35", Ends: "09:20", Subject: "CH", Week: WeekB},
	}}
	tt, err := e.s.Create(e.owner, in)
	if err != nil {
		t.Fatal(err)
	}
	if *tt.ABReferenceMonday != "2026-11-30" || len(tt.Lessons) != 3 || tt.Lessons[0].Starts != "07:45" || tt.PersonName != "Lena" {
		t.Fatalf("unexpected timetable %+v", tt)
	}
	today, err := e.s.Today(e.owner, day("2026-12-07"))
	if err != nil {
		t.Fatal(err)
	}
	if len(today) != 1 || *today[0].Week != WeekB || len(today[0].Lessons) != 2 || today[0].Lessons[1].Subject != "CH" || today[0].Child.Name != "Lena" {
		t.Fatalf("today (B week) = %+v", today)
	}
	if out, _ := e.s.Today(e.owner, day("2026-12-08")); len(out) != 0 {
		t.Fatalf("tuesday should have no entry: %+v", out)
	}
	b, _ := json.MarshalIndent(today, "", "  ")
	t.Logf("GET /timetables/today:\n%s", b)

	// A newer timetable valid from January replaces the old one from then on.
	from := "2027-01-01"
	if _, err := e.s.Create(e.owner, Input{PersonID: e.childID, Name: "Halbjahr 2", ValidFrom: &from, Lessons: []Lesson{{Weekday: 1, Starts: "08:00", Ends: "08:45", Subject: "M"}}}); err != nil {
		t.Fatal(err)
	}
	if out, _ := e.s.Today(e.owner, day("2027-01-04")); len(out) != 1 || out[0].Lessons[0].Subject != "M" {
		t.Fatalf("new timetable not chosen: %+v", out)
	}

	// Validation.
	bad := []Lesson{{Weekday: 8, Starts: "08:00", Ends: "08:45", Subject: "M"}}
	if _, err := e.s.Create(e.owner, Input{PersonID: e.childID, Name: "x", Lessons: bad}); err == nil {
		t.Fatal("invalid weekday accepted")
	}
	if _, err := e.s.Create(e.owner, Input{PersonID: e.childID, Name: "x", Lessons: []Lesson{{Weekday: 1, Starts: "09:00", Ends: "08:45", Subject: "M"}}}); err == nil {
		t.Fatal("end before start accepted")
	}

	// Viewers read, but do not write; other families see nothing.
	viewer := e.owner
	viewer.MemberRole = models.MemberViewer
	if _, err := e.s.Get(viewer, tt.ID); err != nil {
		t.Fatalf("viewer read: %v", err)
	}
	if _, err := e.s.Update(viewer, tt.ID, in); !errors.Is(err, services.ErrPermission) {
		t.Fatalf("viewer update err = %v", err)
	}
	if _, err := e.s.Get(e.other, tt.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("other family err = %v", err)
	}
	if _, err := e.s.Create(e.other, Input{PersonID: e.childID, Name: "x"}); err == nil {
		t.Fatal("other family may use foreign child")
	}
	if out, _ := e.s.Today(e.other, day("2026-12-07")); len(out) != 0 {
		t.Fatalf("other family today = %+v", out)
	}

	// Update replaces lessons; plain timetables force week "all".
	in.WeekMode = ModeNone
	upd, err := e.s.Update(e.owner, tt.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range upd.Lessons {
		if l.Week != WeekAll {
			t.Fatalf("week not reset: %+v", l)
		}
	}
	if upd.ABReferenceMonday != nil {
		t.Fatal("reference monday kept")
	}
	if err := e.s.Delete(e.owner, tt.ID); err != nil {
		t.Fatal(err)
	}
	list, err := e.s.List(e.owner, e.childID)
	if err != nil || len(list) != 1 {
		t.Fatalf("list after delete = %v %v", list, err)
	}
}

func TestImportImage(t *testing.T) {
	e := newEnv(t)
	m := mock.New("mock")
	m.Reply(`{"lessons":[{"weekday":1,"period":1,"starts":"7:45","ends":"08:30","subject":"D","teacher":"MUE","room":"101"},
		{"weekday":2,"period":null,"starts":"08:35","ends":"09:20","subject":"M","teacher":"","room":""}]}`)
	d := &platform.Deps{DB: e.s.DB, LLM: m.Client()}
	scope := e.owner
	fam := *scope.Family
	fam.LLMEnabled = true
	scope.Family = &fam
	if _, err := e.s.DB.Exec(`UPDATE families SET llm_enabled = TRUE WHERE id = ?`, fam.ID); err != nil {
		t.Fatal(err)
	}
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x02\x00\x00\x00\x90wS\xde\x00\x00\x00\x0cIDATx\x9cc\xf8\x0f\x00\x00\x01\x01\x00\x05\x18\xd8N\x00\x00\x00\x00IEND\xaeB`\x82")
	p, err := ImportImage(context.Background(), d, scope, "plan.png", png)
	if err != nil {
		t.Fatal(err)
	}
	if p.Source != "image" || len(p.Lessons) != 2 || p.Lessons[0].Starts != "07:45" || p.Lessons[0].Teacher != "MUE" {
		t.Fatalf("unexpected preview %+v", p)
	}
	calls := m.Calls()
	if len(calls) != 1 || calls[0].Schema == nil || !strings.Contains(calls[0].System, "timetables") {
		t.Fatalf("unexpected llm calls %+v", calls)
	}
	var n int
	if err := e.s.DB.Get(&n, `SELECT COUNT(*) FROM llm_usage WHERE family_id = ? AND purpose = 'timetable.image'`, scope.FamilyID); err != nil || n != 1 {
		t.Fatalf("llm usage = %d %v", n, err)
	}
	// Family without AI opt-in.
	_, err = ImportImage(context.Background(), d, e.owner, "plan.png", png)
	var fe *fiber.Error
	if !errors.As(err, &fe) || fe.Code != fiber.StatusForbidden {
		t.Fatalf("disabled AI err = %v", err)
	}
	// Caregivers may not import.
	cg := scope
	cg.MemberRole = models.MemberCaregiver
	if _, err := ImportImage(context.Background(), d, cg, "plan.png", png); !errors.Is(err, services.ErrPermission) {
		t.Fatalf("caregiver err = %v", err)
	}
}

// Rooms and teachers that alternate between A and B weeks are kept apart; a one-off
// substitution does not add a lesson.
func TestBuildPatternKeepsVariants(t *testing.T) {
	mon := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC) // a Monday
	var occ []occurrence
	for w := 0; w < 4; w++ {
		d := mon.AddDate(0, 0, 7*w)
		room, teacher := "101", "Ma"
		if w%2 == 1 {
			room, teacher = "Halle", "Sp"
		}
		occ = append(occ, occurrence{date: d, starts: "08:00", ends: "08:45", subject: "Sport", room: room, teacher: teacher})
		// Mathe every week, once in another room (substitution).
		mroom := "201"
		if w == 2 {
			mroom = "305"
		}
		occ = append(occ, occurrence{date: d, starts: "09:00", ends: "09:45", subject: "Mathe", room: mroom, teacher: "Mü"})
	}
	p := buildPattern(occ, nil)
	if p.WeekMode != ModeAB {
		t.Fatalf("week mode = %s", p.WeekMode)
	}
	got := map[string]string{}
	for _, l := range p.Lessons {
		got[l.Subject+"/"+l.Week] = l.Room
	}
	want := map[string]string{"Sport/" + WeekA: "101", "Sport/" + WeekB: "Halle", "Mathe/" + WeekAll: "201"}
	if len(got) != len(want) || len(p.Lessons) != 3 {
		t.Fatalf("lessons = %+v", p.Lessons)
	}
	for k, room := range want {
		if got[k] != room {
			t.Fatalf("%s: room %q, want %q (all: %v)", k, got[k], room, got)
		}
	}
}

// An unknown TZID skips the lesson; a Windows zone name is resolved.
func TestICSTimeZones(t *testing.T) {
	prop := func(tz string) *ics.IANAProperty {
		return &ics.IANAProperty{BaseProperty: ics.BaseProperty{Value: "20261203T080000", ICalParameters: map[string][]string{"TZID": {tz}}}}
	}
	if _, ok := icsTime(prop("Customized Time Zone"), berlin); ok {
		t.Fatal("unknown TZID was read")
	}
	got, ok := icsTime(prop("GMT Standard Time"), berlin)
	if !ok || got.Hour() != 9 {
		t.Fatalf("Windows zone: %v %v", got, ok)
	}
}
