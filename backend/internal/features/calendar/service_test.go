package calendar

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"familyjournal/backend/internal/files"
	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/notify"
	"familyjournal/backend/internal/services"
	"familyjournal/backend/internal/testdb"

	"github.com/jmoiron/sqlx"
)

type env struct {
	t   *testing.T
	db  *sqlx.DB
	svc *Service
	n   int
}

func newEnv(t *testing.T) *env {
	t.Helper()
	db := testdb.NewFor(t, "020_calendar.sql", "021_calendar_tz.sql")
	svc := &Service{
		DB:      db,
		Files:   &files.Service{DB: db, Dir: t.TempDir(), MaxBytes: 1 << 20, AllowedTypes: []string{"application/pdf", "text/plain"}},
		Notify:  &notify.Service{DB: db},
		BaseURL: "https://fj.example",
	}
	return &env{t: t, db: db, svc: svc}
}

func (e *env) family(subdivision string) *models.Family {
	e.t.Helper()
	var sub any
	if subdivision != "" {
		sub = subdivision
	}
	res, err := e.db.Exec(`INSERT INTO families (name, timezone, country, subdivision, created_at, updated_at) VALUES ('Fam', 'Europe/Berlin', 'DE', ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, sub)
	if err != nil {
		e.t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	f, err := e.svc.family(id)
	if err != nil {
		e.t.Fatal(err)
	}
	return f
}

func (e *env) member(f *models.Family, role string) services.AccessScope {
	e.t.Helper()
	e.n++
	res, err := e.db.Exec(`INSERT INTO users (email, password_hash, role, active, display_name, locale, created_at, updated_at)
		VALUES (?, 'x', 'user', TRUE, ?, 'de', UTC_TIMESTAMP(), UTC_TIMESTAMP())`, fmt.Sprintf("u%d@example.com", e.n), fmt.Sprintf("User %d", e.n))
	if err != nil {
		e.t.Fatal(err)
	}
	uid, _ := res.LastInsertId()
	if _, err := e.db.Exec(`INSERT INTO family_members (family_id, user_id, role, created_at, updated_at) VALUES (?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, f.ID, uid, role); err != nil {
		e.t.Fatal(err)
	}
	return services.AccessScope{UserID: uid, Role: models.RoleUser, FamilyID: f.ID, MemberRole: role, Family: f, Locale: "de"}
}

func (e *env) person(f *models.Family, owner services.AccessScope, name string) int64 {
	e.t.Helper()
	res, err := e.db.Exec(`INSERT INTO persons (family_id, name, is_child, created_by_user_id, created_at, updated_at) VALUES (?, ?, TRUE, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, f.ID, name, owner.UserID)
	if err != nil {
		e.t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

func (e *env) notifications(userID int64, kind string) int {
	e.t.Helper()
	var n int
	if err := e.db.Get(&n, `SELECT COUNT(*) FROM notifications WHERE user_id = ? AND kind = ?`, userID, kind); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func mustCreate(t *testing.T, svc *Service, scope services.AccessScope, in EventInput) *EventDetail {
	t.Helper()
	ev, err := svc.Create(scope, in)
	if err != nil {
		t.Fatalf("create %q: %v", in.Title, err)
	}
	return ev
}

func window(loc *time.Location, y int, m time.Month, d, days int) (time.Time, time.Time) {
	from := time.Date(y, m, d, 0, 0, 0, 0, loc)
	return from.UTC(), from.AddDate(0, 0, days).UTC()
}

func TestSeriesExceptionsAndScopes(t *testing.T) {
	e := newEnv(t)
	f := e.family("")
	parent := e.member(f, models.MemberParent)
	loc := parent.Location()
	ev := mustCreate(t, e.svc, parent, EventInput{Title: "Therapie", Start: "2026-10-19T10:00", End: "2026-10-19T11:00", RRule: "FREQ=WEEKLY;COUNT=6", Reminders: []int{30}})
	if !ev.Series || ev.Start.In(loc).Hour() != 10 || len(ev.Reminders) != 1 {
		t.Fatalf("unexpected event %+v", ev.Occurrence)
	}
	from, to := window(loc, 2026, 10, 1, 60)
	list, err := e.svc.List(parent, from, to, ListFilter{})
	if err != nil || len(list) != 6 {
		t.Fatalf("list: %d %v", len(list), err)
	}
	// Across DST all occurrences stay at 10:00 local time.
	for _, o := range list {
		if o.Start.In(loc).Hour() != 10 {
			t.Fatalf("occurrence at %v", o.Start.In(loc))
		}
	}

	// Only this: move the second occurrence (title/time only -> exception).
	second := list[1]
	upd, err := e.svc.Update(parent, ev.ID, EventInput{Title: "Therapie (verschoben)", Start: "2026-10-27T15:00", End: "2026-10-27T16:00",
		Reminders: []int{30}, Scope: ScopeThis, OccurrenceStart: second.OccurrenceStart.Format(time.RFC3339)})
	if err != nil {
		t.Fatal(err)
	}
	if upd.ID != ev.ID {
		t.Fatalf("title/time change should stay in the series")
	}
	// Only this: delete the third occurrence.
	if err := e.svc.Delete(parent, ev.ID, ScopeThis, list[2].OccurrenceStart.Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	list, _ = e.svc.List(parent, from, to, ListFilter{})
	if len(list) != 5 {
		t.Fatalf("after delete this: %d occurrences", len(list))
	}
	if !list[1].Modified || list[1].Title != "Therapie (verschoben)" || list[1].Start.In(loc).Hour() != 15 {
		t.Fatalf("exception not applied: %+v", list[1])
	}

	// This and following from the 4th original occurrence (now list[2]): new title.
	fourth := list[2]
	split, err := e.svc.Update(parent, ev.ID, EventInput{Title: "Therapie neu", Start: fourth.Start.In(loc).Format("2006-01-02") + "T09:00",
		End: fourth.Start.In(loc).Format("2006-01-02") + "T10:00", RRule: "FREQ=WEEKLY;COUNT=6", Scope: ScopeFollowing,
		OccurrenceStart: fourth.OccurrenceStart.Format(time.RFC3339)})
	if err != nil {
		t.Fatal(err)
	}
	if split.ID == ev.ID {
		t.Fatal("following should create a new series")
	}
	list, _ = e.svc.List(parent, from, to, ListFilter{})
	var oldN, newN int
	for _, o := range list {
		switch o.ID {
		case ev.ID:
			oldN++
		case split.ID:
			newN++
			if o.Title != "Therapie neu" || o.Start.In(loc).Hour() != 9 {
				t.Fatalf("new series occurrence %+v", o)
			}
		}
	}
	// Old series: 1st, moved 2nd (3rd cancelled). New series: remaining 3 of COUNT=6.
	if oldN != 2 || newN != 3 {
		t.Fatalf("old %d new %d", oldN, newN)
	}

	// Detaching one occurrence with a changed category creates a single event.
	newList := []Occurrence{}
	for _, o := range list {
		if o.ID == split.ID {
			newList = append(newList, o)
		}
	}
	cat := "school"
	det, err := e.svc.Update(parent, split.ID, EventInput{Title: "Einzeln", Start: newList[0].Start.Format(time.RFC3339), End: newList[0].End.Format(time.RFC3339),
		Category: &cat, Scope: ScopeThis, OccurrenceStart: newList[0].OccurrenceStart.Format(time.RFC3339)})
	if err != nil {
		t.Fatal(err)
	}
	if det.ID == split.ID || det.Series || det.Category == nil || *det.Category != "school" {
		t.Fatalf("detached event %+v", det.Occurrence)
	}
	list, _ = e.svc.List(parent, from, to, ListFilter{Categories: []string{"school"}})
	if len(list) != 1 || list[0].ID != det.ID {
		t.Fatalf("category filter: %+v", list)
	}

	// Following from the first occurrence equals "all"; delete all removes the series.
	if err := e.svc.Delete(parent, ev.ID, ScopeFollowing, ev.Start.Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Get(parent, ev.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("series should be gone: %v", err)
	}
	if err := e.svc.Delete(parent, split.ID, ScopeThis, "2030-01-01T00:00:00Z"); err == nil {
		t.Fatal("invalid occurrence accepted")
	}
}

func TestUpdateAllShiftsSeries(t *testing.T) {
	e := newEnv(t)
	f := e.family("")
	parent := e.member(f, models.MemberParent)
	loc := parent.Location()
	ev := mustCreate(t, e.svc, parent, EventInput{Title: "Kita", Start: "2026-03-02T08:00", End: "2026-03-02T09:00", RRule: "FREQ=WEEKLY;BYDAY=MO"})
	// Drag the occurrence of 6 April (after the DST change) to Tuesday 08:30, scope all.
	_, err := e.svc.Update(parent, ev.ID, EventInput{Title: "Kita", Start: "2026-04-07T08:30", End: "2026-04-07T09:30", RRule: "FREQ=WEEKLY;BYDAY=TU",
		Scope: ScopeAll, OccurrenceStart: time.Date(2026, 4, 6, 8, 0, 0, 0, loc).UTC().Format(time.RFC3339)})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := e.svc.Get(parent, ev.ID)
	s := got.Start.In(loc)
	if s.Day() != 3 || s.Month() != 3 || s.Hour() != 8 || s.Minute() != 30 {
		t.Fatalf("series start %v, want 3 March 08:30", s)
	}
}

func TestPermissionsAndFamilies(t *testing.T) {
	e := newEnv(t)
	f := e.family("")
	parent := e.member(f, models.MemberParent)
	caregiver := e.member(f, models.MemberCaregiver)
	viewer := e.member(f, models.MemberViewer)
	other := e.member(e.family(""), models.MemberOwner)

	in := EventInput{Title: "Arzt", Start: "2026-12-01T10:00", End: "2026-12-01T11:00"}
	if _, err := e.svc.Create(viewer, in); !errors.Is(err, services.ErrPermission) {
		t.Fatalf("viewer create: %v", err)
	}
	own := mustCreate(t, e.svc, caregiver, in)
	if !own.CanEdit {
		t.Fatal("caregiver should edit own event")
	}
	in.Title = "Arzt 2"
	if _, err := e.svc.Update(caregiver, own.ID, in); err != nil {
		t.Fatalf("caregiver update own: %v", err)
	}
	parentEv := mustCreate(t, e.svc, parent, in)
	if _, err := e.svc.Update(caregiver, parentEv.ID, in); !errors.Is(err, services.ErrPermission) {
		t.Fatalf("caregiver update other: %v", err)
	}
	if err := e.svc.Delete(caregiver, parentEv.ID, "", ""); !errors.Is(err, services.ErrPermission) {
		t.Fatalf("caregiver delete other: %v", err)
	}
	if _, err := e.svc.Update(parent, own.ID, in); err != nil {
		t.Fatalf("parent edits caregiver event: %v", err)
	}
	if got, err := e.svc.Get(viewer, own.ID); err != nil || got.CanEdit {
		t.Fatalf("viewer read: %v %+v", err, got)
	}
	if err := e.svc.Delete(viewer, own.ID, "", ""); !errors.Is(err, services.ErrPermission) {
		t.Fatalf("viewer delete: %v", err)
	}

	// Other family: invisible everywhere.
	if _, err := e.svc.Get(other, own.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("other family get: %v", err)
	}
	if _, err := e.svc.Update(other, own.ID, in); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("other family update: %v", err)
	}
	from, to := window(other.Location(), 2026, 11, 1, 60)
	if list, _ := e.svc.List(other, from, to, ListFilter{}); len(list) != 0 {
		t.Fatalf("other family sees %d events", len(list))
	}
	// Participants of another family are rejected.
	foreign := e.person(other.Family, other, "Fremd")
	in.PersonIDs = []int64{foreign}
	if _, err := e.svc.Create(parent, in); err == nil {
		t.Fatal("foreign person accepted")
	}
	in.PersonIDs = nil
	in.UserIDs = []int64{other.UserID}
	if _, err := e.svc.Create(parent, in); err == nil {
		t.Fatal("foreign member accepted")
	}
}

func TestPrivateVisibilityAndFeeds(t *testing.T) {
	e := newEnv(t)
	f := e.family("")
	a := e.member(f, models.MemberParent)
	b := e.member(f, models.MemberOwner)
	child := e.person(f, a, "Mia")
	now := time.Now().UTC()
	start := now.Add(48 * time.Hour).Truncate(time.Hour)
	priv := mustCreate(t, e.svc, a, EventInput{Title: "Privat", Start: start.Format(time.RFC3339), Visibility: "private"})
	pub := mustCreate(t, e.svc, a, EventInput{Title: "Schule", Start: start.Format(time.RFC3339), PersonIDs: []int64{child}})

	from, to := now, now.Add(7*24*time.Hour)
	if list, _ := e.svc.List(b, from, to, ListFilter{}); len(list) != 1 || list[0].ID != pub.ID {
		t.Fatalf("b should only see the family event: %+v", list)
	}
	if _, err := e.svc.Get(b, priv.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("b get private: %v", err)
	}
	if list, _ := e.svc.List(a, from, to, ListFilter{}); len(list) != 2 {
		t.Fatalf("a should see both: %d", len(list))
	}
	if list, _ := e.svc.List(a, from, to, ListFilter{PersonIDs: []int64{child}}); len(list) != 1 || list[0].ID != pub.ID {
		t.Fatalf("person filter: %+v", list)
	}
	if err := e.svc.RequestConfirmations(a, priv.ID, []int64{b.UserID}); err == nil {
		t.Fatal("confirmation on a private event accepted")
	}

	feed := func(s services.AccessScope, includePrivate bool) string {
		_, url, err := e.svc.CreateFeed(s, FeedInput{Name: "Feed", FeedFilter: FeedFilter{IncludePrivate: includePrivate}})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(url, "https://fj.example/api/v1/public/ical/") || !strings.HasSuffix(url, ".ics") {
			t.Fatalf("feed url %q", url)
		}
		body, err := e.svc.FeedICS(url[strings.LastIndex(url, "/")+1:])
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	if body := feed(a, true); !strings.Contains(body, "SUMMARY:Privat") || !strings.Contains(body, "SUMMARY:Schule") {
		t.Fatalf("owner feed with private events:\n%s", body)
	}
	if body := feed(a, false); strings.Contains(body, "Privat") {
		t.Fatal("feed without include_private contains a private event")
	}
	if body := feed(b, true); strings.Contains(body, "Privat") || !strings.Contains(body, "Schule") {
		t.Fatal("private event leaked into another member's feed")
	}
	feeds, err := e.svc.ListFeeds(a)
	if err != nil || len(feeds) != 2 {
		t.Fatalf("list feeds: %d %v", len(feeds), err)
	}
	if err := e.svc.DeleteFeed(b, feeds[0].ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("delete feed of another user: %v", err)
	}
	if _, err := e.svc.FeedICS("0000000000000000000000000000000000000000.ics"); err == nil {
		t.Fatal("unknown token accepted")
	}
}

func TestConfirmationsAndReminders(t *testing.T) {
	e := newEnv(t)
	f := e.family("")
	a := e.member(f, models.MemberParent)
	b := e.member(f, models.MemberParent)
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	e.svc.Now = func() time.Time { return now }
	ev := mustCreate(t, e.svc, a, EventInput{Title: "Elterngespräch", Start: now.Add(30 * time.Minute).Format(time.RFC3339), Reminders: []int{30, 10}})

	if err := e.svc.RequestConfirmations(a, ev.ID, []int64{b.UserID}); err != nil {
		t.Fatal(err)
	}
	if e.notifications(b.UserID, "event.confirmation") != 1 {
		t.Fatal("b should be notified")
	}
	pending, err := e.svc.PendingConfirmations(b)
	if err != nil || len(pending) != 1 || pending[0].EventID != ev.ID || pending[0].RequestedName != "User 1" {
		t.Fatalf("pending: %+v %v", pending, err)
	}
	if err := e.svc.RespondConfirmation(a, ev.ID, "accepted", nil); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("a has no request: %v", err)
	}
	comment := "Passt, ich bringe die Unterlagen mit."
	if err := e.svc.RespondConfirmation(b, ev.ID, "declined", &comment); err != nil {
		t.Fatal(err)
	}
	if e.notifications(a.UserID, "event.confirmation") != 1 {
		t.Fatal("requester should be notified of the answer")
	}
	got, _ := e.svc.Get(a, ev.ID)
	if len(got.Confirmations) != 1 || got.Confirmations[0].Status != "declined" || *got.Confirmations[0].Comment != comment {
		t.Fatalf("confirmation %+v", got.Confirmations)
	}
	if pending, _ := e.svc.PendingConfirmations(b); len(pending) != 0 {
		t.Fatal("answered request still pending")
	}

	// Reminder 30 minutes before is due now; 10 minutes before is not.
	if err := e.svc.SendDueReminders(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SendDueReminders(context.Background(), now.Add(30*time.Second)); err != nil {
		t.Fatal(err)
	}
	if n := e.notifications(a.UserID, "event.reminder"); n != 1 {
		t.Fatalf("reminders sent: %d, want 1", n)
	}
	if err := e.svc.SendDueReminders(context.Background(), now.Add(20*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if n := e.notifications(a.UserID, "event.reminder"); n != 2 {
		t.Fatalf("reminders sent: %d, want 2", n)
	}
	if n := e.notifications(b.UserID, "event.reminder"); n != 0 {
		t.Fatalf("b has no reminders but got %d", n)
	}
}

func TestICSRoundTrip(t *testing.T) {
	e := newEnv(t)
	src := e.member(e.family(""), models.MemberParent)
	loc := src.Location()
	desc := "Mit Versichertenkarte; Termin, bitte pünktlich"
	series := mustCreate(t, e.svc, src, EventInput{Title: "Logopädie", Description: &desc, Start: "2026-10-12T16:00", End: "2026-10-12T16:45", RRule: "FREQ=WEEKLY;UNTIL=20261116"})
	from, to := window(loc, 2026, 10, 1, 60)
	occs, _ := e.svc.List(src, from, to, ListFilter{})
	if err := e.svc.Delete(src, series.ID, ScopeThis, occs[1].OccurrenceStart.Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Update(src, series.ID, EventInput{Title: "Logopädie (später)", Description: &desc, Start: occs[3].Start.In(loc).Format("2006-01-02") + "T17:00",
		End: occs[3].Start.In(loc).Format("2006-01-02") + "T17:45", Scope: ScopeThis, OccurrenceStart: occs[3].OccurrenceStart.Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	mustCreate(t, e.svc, src, EventInput{Title: "Herbstferien", Start: "2026-10-26", End: "2026-10-31", AllDay: true})

	body, err := e.svc.Export(src, from, to, ListFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"BEGIN:VTIMEZONE", "TZID=Europe/Berlin", "RRULE:FREQ=WEEKLY;UNTIL=", "EXDATE;TZID=Europe/Berlin", "RECURRENCE-ID;TZID=Europe/Berlin", "DTSTART;VALUE=DATE:20261026"} {
		if !strings.Contains(body, want) {
			t.Fatalf("export lacks %q:\n%s", want, body)
		}
	}

	dst := e.member(e.family(""), models.MemberParent)
	res, err := e.svc.Import(dst, []byte(body))
	if err != nil || res.Imported != 2 {
		t.Fatalf("import: %+v %v", res, err)
	}
	want, _ := e.svc.List(src, from, to, ListFilter{})
	got, _ := e.svc.List(dst, from, to, ListFilter{})
	if len(got) != len(want) {
		t.Fatalf("round trip: %d occurrences, want %d", len(got), len(want))
	}
	for i := range want {
		if !got[i].Start.Equal(want[i].Start) || !got[i].End.Equal(want[i].End) || got[i].Title != want[i].Title || got[i].AllDay != want[i].AllDay {
			t.Errorf("occurrence %d: got %s %v-%v, want %s %v-%v", i, got[i].Title, got[i].Start, got[i].End, want[i].Title, want[i].Start, want[i].End)
		}
		if want[i].Description != nil && (got[i].Description == nil || *got[i].Description != *want[i].Description) {
			t.Errorf("description %d differs", i)
		}
	}
	if _, err := e.svc.Import(dst, []byte("not a calendar")); err == nil {
		t.Fatal("invalid file accepted")
	}
}

const holidaysJSON = `[
 {"id":"a1","startDate":"2026-01-01","endDate":"2026-01-01","type":"Public","name":[{"language":"%[1]s","text":"%[2]s"}],"regionalScope":"National","temporalScope":"FullDay","nationwide":true},
 {"id":"a2","startDate":"2026-06-04","endDate":"2026-06-04","type":"Public","name":[{"language":"%[1]s","text":"%[3]s"}],"nationwide":false,"subdivisions":[{"code":"DE-BW","shortName":"BW"}]}
]`

const schoolJSON = `[
 {"id":"s1","startDate":"2026-12-23","endDate":"2027-01-09","type":"School","name":[{"language":"%[1]s","text":"%[2]s"}],"nationwide":false,"subdivisions":[{"code":"DE-BW","shortName":"BW"}]}
]`

func TestHolidays(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		q := r.URL.Query()
		if q.Get("countryIsoCode") != "DE" || q.Get("validFrom") == "" || q.Get("validTo") == "" {
			http.Error(w, "bad query", http.StatusBadRequest)
			return
		}
		lang := q.Get("languageIsoCode")
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/PublicHolidays":
			if lang == "EN" {
				fmt.Fprintf(w, holidaysJSON, "EN", "New Year's Day", "Corpus Christi")
			} else {
				fmt.Fprintf(w, holidaysJSON, "DE", "Neujahr", "Fronleichnam")
			}
		case "/SchoolHolidays":
			if q.Get("subdivisionCode") != "DE-BW" {
				http.Error(w, "subdivision required", http.StatusBadRequest)
				return
			}
			if lang == "EN" {
				fmt.Fprintf(w, schoolJSON, "EN", "Christmas holidays")
			} else {
				fmt.Fprintf(w, schoolJSON, "DE", "Weihnachtsferien")
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	e := newEnv(t)
	e.svc.Holidays = &HolidayClient{BaseURL: srv.URL, HTTP: srv.Client()}
	e.svc.Now = func() time.Time { return time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC) }
	bw := e.member(e.family("DE-BW"), models.MemberViewer)
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	got, err := e.svc.ListHolidays(context.Background(), bw, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Name != "Neujahr" || got[1].Name != "Fronleichnam" || got[2].Type != "school" || got[2].DateTo != "2027-01-09" {
		t.Fatalf("holidays %+v", got)
	}
	first := calls
	bw.Locale = "en"
	got, _ = e.svc.ListHolidays(context.Background(), bw, from, to)
	if calls != first {
		t.Fatal("cached year fetched again")
	}
	if got[0].Name != "New Year's Day" || got[2].Name != "Christmas holidays" {
		t.Fatalf("english names %+v", got)
	}

	// Without a subdivision only nationwide public holidays, no school holidays.
	de := e.member(e.family(""), models.MemberViewer)
	got, _ = e.svc.ListHolidays(context.Background(), de, from, to)
	if len(got) != 1 || got[0].Name != "Neujahr" {
		t.Fatalf("nationwide only: %+v", got)
	}

	// Plain http is refused; the cache still answers.
	e.svc.Holidays = &HolidayClient{BaseURL: strings.Replace(srv.URL, "https://", "http://", 1), HTTP: srv.Client()}
	if _, err := e.svc.Holidays.Fetch(context.Background(), "PublicHolidays", "DE", "", "DE", from, to); err == nil {
		t.Fatal("http base URL accepted")
	}
	if err := e.svc.RefreshAllHolidays(context.Background(), e.svc.Now()); err == nil {
		t.Fatal("refresh over http should fail")
	}
	if got, _ := e.svc.ListHolidays(context.Background(), bw, from, to); len(got) != 3 {
		t.Fatalf("cache lost: %+v", got)
	}
	if _, err := parseHolidays([]byte(`[{"id":"x","startDate":"01.01.2026","endDate":"2026-01-01"}]`)); err == nil {
		t.Fatal("invalid date accepted")
	}
}

const externalICS = `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//Test//EN
BEGIN:VEVENT
UID:school-1@example.com
DTSTAMP:20261101T000000Z
DTSTART;TZID=Europe/Berlin:20261202T080000
DTEND;TZID=Europe/Berlin:20261202T130000
RRULE:FREQ=WEEKLY;COUNT=3
EXDATE;TZID=Europe/Berlin:20261209T080000
SUMMARY:%s
END:VEVENT
BEGIN:VEVENT
UID:fest@example.com
DTSTAMP:20261101T000000Z
DTSTART;VALUE=DATE:20261205
SUMMARY:Schulfest
END:VEVENT
END:VCALENDAR
`

func TestExternalCalendars(t *testing.T) {
	var mu sync.Mutex
	title := "Unterricht"
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "text/calendar")
		fmt.Fprintf(w, strings.ReplaceAll(externalICS, "\n", "\r\n"), title)
	}))
	defer srv.Close()

	e := newEnv(t)
	f := e.family("")
	parent := e.member(f, models.MemberParent)
	caregiver := e.member(f, models.MemberCaregiver)

	// The production client refuses the loopback test server (SSRF guard at dial time).
	e.svc.Fetch = GuardedClient()
	if _, _, _, err := e.svc.download(context.Background(), srv.URL, nil); !errors.Is(err, errBlockedIP) {
		t.Fatalf("guarded client reached loopback: %v", err)
	}
	if _, err := e.svc.CreateExternal(context.Background(), parent, ExternalInput{Name: "Lokal", URL: srv.URL}); err == nil {
		t.Fatal("loopback URL accepted")
	}

	e.svc.Fetch = srv.Client()
	e.svc.CheckURL = func(raw string) (string, error) { return raw, nil }
	cal, err := e.svc.CreateExternal(context.Background(), parent, ExternalInput{Name: "Schule", URL: srv.URL + "/cal.ics"})
	if err != nil {
		t.Fatal(err)
	}
	if cal.LastError != nil || cal.EventCount != 2 {
		t.Fatalf("first sync: %+v", cal)
	}
	loc := parent.Location()
	from, to := window(loc, 2026, 12, 1, 30)
	list, _ := e.svc.List(parent, from, to, ListFilter{})
	if len(list) != 3 {
		t.Fatalf("external occurrences: %d", len(list))
	}
	for _, o := range list {
		if o.Source != SourceExternal || !o.ReadOnly || o.CanEdit {
			t.Fatalf("external event not read-only: %+v", o)
		}
	}
	if _, err := e.svc.Update(parent, list[0].ID, EventInput{Title: "x", Start: "2026-12-02T08:00"}); err == nil {
		t.Fatal("external event edited")
	}
	ids := map[int64]bool{}
	for _, o := range list {
		ids[o.ID] = true
	}

	mu.Lock()
	title = "Unterricht (neu)"
	mu.Unlock()
	if err := e.svc.SyncAllExternal(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	list, _ = e.svc.List(parent, from, to, ListFilter{})
	if len(list) != 3 || list[0].Title != "Unterricht (neu)" || !ids[list[0].ID] {
		t.Fatalf("after resync: %+v", list)
	}

	if err := e.svc.DeleteExternal(caregiver, cal.ID); !errors.Is(err, services.ErrPermission) {
		t.Fatalf("caregiver deleted parent's calendar: %v", err)
	}
	cals, _ := e.svc.ListExternal(caregiver)
	if len(cals) != 1 || cals[0].URL != "" {
		t.Fatalf("other members must not see the URL: %+v", cals)
	}
	if err := e.svc.DeleteExternal(parent, cal.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := e.svc.List(parent, from, to, ListFilter{}); len(list) != 0 {
		t.Fatalf("events of a deleted calendar remain: %d", len(list))
	}
}

// A family-visible external calendar keeps events marked CLASS:PRIVATE private.
func TestExternalCalendarKeepsPrivateEvents(t *testing.T) {
	const body = `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//Test//EN
BEGIN:VEVENT
UID:public@example.com
DTSTAMP:20261101T000000Z
DTSTART:20261203T080000Z
DTEND:20261203T090000Z
SUMMARY:Elternabend
END:VEVENT
BEGIN:VEVENT
UID:private@example.com
DTSTAMP:20261101T000000Z
DTSTART:20261204T080000Z
DTEND:20261204T090000Z
CLASS:PRIVATE
SUMMARY:Arzt
END:VEVENT
END:VCALENDAR
`
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/calendar")
		fmt.Fprint(w, strings.ReplaceAll(body, "\n", "\r\n"))
	}))
	defer srv.Close()

	e := newEnv(t)
	f := e.family("")
	parent := e.member(f, models.MemberParent)
	other := e.member(f, models.MemberParent)
	e.svc.Fetch = srv.Client()
	e.svc.CheckURL = func(raw string) (string, error) { return raw, nil }
	if _, err := e.svc.CreateExternal(context.Background(), parent, ExternalInput{Name: "Privat", URL: srv.URL + "/cal.ics", Visibility: "family"}); err != nil {
		t.Fatal(err)
	}
	from, to := window(parent.Location(), 2026, 12, 1, 30)
	if list, _ := e.svc.List(parent, from, to, ListFilter{}); len(list) != 2 {
		t.Fatalf("owner sees %d events, want 2", len(list))
	}
	list, _ := e.svc.List(other, from, to, ListFilter{})
	if len(list) != 1 || list[0].Title != "Elternabend" {
		t.Fatalf("other member sees %+v, want only the public event", list)
	}
}
