package calendar

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"familyjournal/backend/internal/files"
	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/notify"
	"familyjournal/backend/internal/testdb"
)

// A departed or deactivated member's subscription must not keep importing events into
// the family, neither from the scheduled job nor on a manual sync.
func TestExternalSyncStopsWhenOwnerLeaves(t *testing.T) {
	var (
		mu    sync.Mutex
		hits  int
		extra string
	)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		hits++
		w.Header().Set("Content-Type", "text/calendar")
		body := "BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//Test//EN\n" +
			"BEGIN:VEVENT\nUID:a@example.com\nDTSTAMP:20261101T000000Z\nDTSTART:20261203T080000Z\nDTEND:20261203T090000Z\nSUMMARY:A\nEND:VEVENT\n" +
			extra + "END:VCALENDAR\n"
		fmt.Fprint(w, strings.ReplaceAll(body, "\n", "\r\n"))
	}))
	defer srv.Close()

	e := newEnv(t)
	f := e.family("")
	owner := e.member(f, models.MemberParent)
	other := e.member(f, models.MemberParent)
	e.svc.Fetch = srv.Client()
	e.svc.CheckURL = func(raw string) (string, error) { return raw, nil }
	cal, err := e.svc.CreateExternal(context.Background(), owner, ExternalInput{Name: "Privat", URL: srv.URL + "/cal.ics"})
	if err != nil || cal.EventCount != 1 {
		t.Fatalf("create: %+v %v", cal, err)
	}
	mu.Lock()
	extra = "BEGIN:VEVENT\nUID:b@example.com\nDTSTAMP:20261101T000000Z\nDTSTART:20261204T080000Z\nDTEND:20261204T090000Z\nSUMMARY:B\nEND:VEVENT\n"
	before := hits
	mu.Unlock()

	check := func(stage string) {
		t.Helper()
		if err := e.svc.SyncAllExternal(context.Background(), time.Now()); err != nil {
			t.Fatalf("%s: scheduled sync must skip the calendar, got %v", stage, err)
		}
		if err := e.svc.syncExternal(context.Background(), cal.ID); !errors.Is(err, errOwnerNotMember) {
			t.Fatalf("%s: manual sync: %v", stage, err)
		}
		mu.Lock()
		n := hits
		mu.Unlock()
		if n != before {
			t.Fatalf("%s: calendar fetched %d times after the owner left", stage, n-before)
		}
		var count int
		if err := e.db.Get(&count, `SELECT COUNT(*) FROM events WHERE external_calendar_id = ?`, cal.ID); err != nil || count != 1 {
			t.Fatalf("%s: %d events (%v), want 1", stage, count, err)
		}
		cals, _ := e.svc.ListExternal(other)
		if len(cals) != 1 || cals[0].LastError == nil {
			t.Fatalf("%s: missing error on the calendar: %+v", stage, cals)
		}
	}

	if _, err := e.db.Exec(`DELETE FROM family_members WHERE family_id = ? AND user_id = ?`, f.ID, owner.UserID); err != nil {
		t.Fatal(err)
	}
	check("left family")

	if _, err := e.db.Exec(`INSERT INTO family_members (family_id, user_id, role, created_at, updated_at) VALUES (?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`,
		f.ID, owner.UserID, models.MemberParent); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`UPDATE users SET active = FALSE WHERE id = ?`, owner.UserID); err != nil {
		t.Fatal(err)
	}
	check("deactivated")

	// Back as an active member, syncing resumes.
	if _, err := e.db.Exec(`UPDATE users SET active = TRUE WHERE id = ?`, owner.UserID); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SyncAllExternal(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := e.db.Get(&count, `SELECT COUNT(*) FROM events WHERE external_calendar_id = ?`, cal.ID); err != nil || count != 2 {
		t.Fatalf("after rejoin: %d events (%v), want 2", count, err)
	}
}

// A handover event cannot become private: its time and place are copied into the
// handover, which every member can read.
func TestHandoverEventCannotBePrivate(t *testing.T) {
	db := testdb.NewFor(t, "020_calendar.sql", "021_calendar_tz.sql", "050_lists.sql", "051_handovers.sql")
	e := &env{t: t, db: db, svc: &Service{
		DB:      db,
		Files:   &files.Service{DB: db, Dir: t.TempDir(), MaxBytes: 1 << 20, AllowedTypes: []string{"text/plain"}},
		Notify:  &notify.Service{DB: db},
		BaseURL: "https://fj.example",
	}}
	f := e.family("")
	parent := e.member(f, models.MemberParent)
	loc := parent.Location()
	at := time.Date(2026, 12, 3, 17, 0, 0, 0, loc).UTC()
	res, err := db.Exec(`INSERT INTO handovers (family_id, scheduled_at, location, status, created_by_user_id, created_at, updated_at)
		VALUES (?, ?, 'Schule', 'planned', ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, f.ID, at, parent.UserID)
	if err != nil {
		t.Fatal(err)
	}
	hid, _ := res.LastInsertId()
	res, err = db.Exec(`INSERT INTO events (family_id, title, location, starts_at, ends_at, all_day, visibility, source, source_ref,
			created_by_user_id, updated_by_user_id, created_at, updated_at)
		VALUES (?, 'Übergabe', 'Schule', ?, ?, FALSE, 'family', 'handover', ?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`,
		f.ID, at, at.Add(30*time.Minute), fmt.Sprintf("handover:%d", hid), parent.UserID, parent.UserID)
	if err != nil {
		t.Fatal(err)
	}
	eid, _ := res.LastInsertId()
	if _, err := db.Exec(`UPDATE handovers SET event_id = ? WHERE id = ?`, eid, hid); err != nil {
		t.Fatal(err)
	}

	secret := "Geheimer Ort"
	if _, err := e.svc.Update(parent, eid, EventInput{Title: "Übergabe", Start: "2026-12-03T19:00", End: "2026-12-03T19:30",
		Location: &secret, Visibility: "private"}); err == nil {
		t.Fatal("handover event made private")
	}
	var h struct {
		At       time.Time `db:"scheduled_at"`
		Location *string   `db:"location"`
	}
	if err := db.Get(&h, `SELECT scheduled_at, location FROM handovers WHERE id = ?`, hid); err != nil {
		t.Fatal(err)
	}
	if !h.At.Equal(at) || h.Location == nil || *h.Location != "Schule" {
		t.Fatalf("private edit reached the handover: %+v", h)
	}
	var vis string
	if err := db.Get(&vis, `SELECT visibility FROM events WHERE id = ?`, eid); err != nil || vis != "family" {
		t.Fatalf("event visibility %q (%v)", vis, err)
	}

	// A family-visible edit still moves the handover.
	place := "Bahnhof"
	if _, err := e.svc.Update(parent, eid, EventInput{Title: "Übergabe", Start: "2026-12-03T19:00", End: "2026-12-03T19:30", Location: &place}); err != nil {
		t.Fatal(err)
	}
	if err := db.Get(&h, `SELECT scheduled_at, location FROM handovers WHERE id = ?`, hid); err != nil {
		t.Fatal(err)
	}
	if h.At.In(loc).Hour() != 19 || h.Location == nil || *h.Location != place {
		t.Fatalf("handover not moved: %+v", h)
	}
}

// CLASS:CONFIDENTIAL is imported as private, for masters and for overrides of a
// family-visible series.
func TestImportConfidentialStaysPrivate(t *testing.T) {
	const body = `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//Test//EN
BEGIN:VEVENT
UID:conf@example.com
DTSTAMP:20261101T000000Z
DTSTART:20261203T080000Z
DTEND:20261203T090000Z
CLASS:CONFIDENTIAL
SUMMARY:Anwalt
END:VEVENT
BEGIN:VEVENT
UID:series@example.com
DTSTAMP:20261101T000000Z
DTSTART:20261207T080000Z
DTEND:20261207T090000Z
RRULE:FREQ=WEEKLY;COUNT=3
SUMMARY:Training
END:VEVENT
BEGIN:VEVENT
UID:series@example.com
DTSTAMP:20261101T000000Z
RECURRENCE-ID:20261214T080000Z
DTSTART:20261214T100000Z
DTEND:20261214T110000Z
CLASS:confidential
SUMMARY:Therapie
END:VEVENT
END:VCALENDAR
`
	e := newEnv(t)
	f := e.family("")
	owner := e.member(f, models.MemberParent)
	other := e.member(f, models.MemberParent)
	if _, err := e.svc.Import(owner, []byte(strings.ReplaceAll(body, "\n", "\r\n"))); err != nil {
		t.Fatal(err)
	}
	from, to := window(owner.Location(), 2026, 12, 1, 30)
	mine, _ := e.svc.List(owner, from, to, ListFilter{})
	if len(mine) != 4 {
		t.Fatalf("owner sees %d events, want 4", len(mine))
	}
	theirs, _ := e.svc.List(other, from, to, ListFilter{})
	if len(theirs) != 2 {
		t.Fatalf("other member sees %d events, want 2: %+v", len(theirs), theirs)
	}
	for _, o := range theirs {
		if o.Title != "Training" || o.Start.UTC().Day() == 14 {
			t.Fatalf("confidential event leaked: %+v", o)
		}
	}
}

// Renaming one occurrence stores its original slot; when an earlier occurrence moves
// "this and following", the renamed one follows the new time, while a genuinely
// rescheduled occurrence keeps its own time.
func TestFollowingSplitMovesRenamedOccurrence(t *testing.T) {
	e := newEnv(t)
	parent := e.member(e.family(""), models.MemberParent)
	loc := parent.Location()
	ev := mustCreate(t, e.svc, parent, EventInput{Title: "Kurs", Start: "2026-11-02T10:00", End: "2026-11-02T11:00", RRule: "FREQ=WEEKLY;COUNT=4"})
	from, to := window(loc, 2026, 11, 1, 30)
	list, err := e.svc.List(parent, from, to, ListFilter{})
	if err != nil || len(list) != 4 {
		t.Fatalf("list: %d %v", len(list), err)
	}
	occ := func(i int) string { return list[i].OccurrenceStart.Format(time.RFC3339) }
	// Rename the third occurrence only (same slot).
	if _, err := e.svc.Update(parent, ev.ID, EventInput{Title: "Kurs (Prüfung)", Start: "2026-11-16T10:00", End: "2026-11-16T11:00",
		Scope: ScopeThis, OccurrenceStart: occ(2)}); err != nil {
		t.Fatal(err)
	}
	// Reschedule the fourth occurrence to noon.
	if _, err := e.svc.Update(parent, ev.ID, EventInput{Title: "Kurs", Start: "2026-11-23T12:00", End: "2026-11-23T13:00",
		Scope: ScopeThis, OccurrenceStart: occ(3)}); err != nil {
		t.Fatal(err)
	}
	// Move the second and all following occurrences to 15:00.
	if _, err := e.svc.Update(parent, ev.ID, EventInput{Title: "Kurs", Start: "2026-11-09T15:00", End: "2026-11-09T16:00",
		RRule: "FREQ=WEEKLY;COUNT=4", Scope: ScopeFollowing, OccurrenceStart: occ(1)}); err != nil {
		t.Fatal(err)
	}
	list, err = e.svc.List(parent, from, to, ListFilter{})
	if err != nil || len(list) != 4 {
		t.Fatalf("after split: %d %v", len(list), err)
	}
	want := []struct {
		day, hour int
		title     string
	}{{2, 10, "Kurs"}, {9, 15, "Kurs"}, {16, 15, "Kurs (Prüfung)"}, {23, 12, "Kurs"}}
	for i, w := range want {
		s := list[i].Start.In(loc)
		if s.Day() != w.day || s.Hour() != w.hour || list[i].Title != w.title {
			t.Errorf("occurrence %d: %v %q, want day %d %02d:00 %q", i, s, list[i].Title, w.day, w.hour, w.title)
		}
		if e := list[i].End.Sub(list[i].Start); e != time.Hour {
			t.Errorf("occurrence %d lasts %v", i, e)
		}
	}
}

// Overrides after the last accepted master still apply when the master limit is reached;
// further new masters are skipped.
func TestImportOverridesAtMasterLimit(t *testing.T) {
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Test//EN\r\n")
	b.WriteString("BEGIN:VEVENT\r\nUID:series@example.com\r\nDTSTAMP:20261101T000000Z\r\nDTSTART:20261207T080000Z\r\nDTEND:20261207T090000Z\r\nRRULE:FREQ=WEEKLY;COUNT=4\r\nSUMMARY:Serie\r\nEND:VEVENT\r\n")
	for i := 1; i < maxImportEvents; i++ {
		fmt.Fprintf(&b, "BEGIN:VEVENT\r\nUID:single-%d@example.com\r\nDTSTAMP:20261101T000000Z\r\nDTSTART:20261203T080000Z\r\nDTEND:20261203T090000Z\r\nSUMMARY:E%d\r\nEND:VEVENT\r\n", i, i)
	}
	b.WriteString("BEGIN:VEVENT\r\nUID:extra@example.com\r\nDTSTAMP:20261101T000000Z\r\nDTSTART:20261203T080000Z\r\nDTEND:20261203T090000Z\r\nSUMMARY:Zu viel\r\nEND:VEVENT\r\n")
	b.WriteString("BEGIN:VEVENT\r\nUID:series@example.com\r\nDTSTAMP:20261101T000000Z\r\nRECURRENCE-ID:20261214T080000Z\r\nSTATUS:CANCELLED\r\nEND:VEVENT\r\n")
	b.WriteString("BEGIN:VEVENT\r\nUID:series@example.com\r\nDTSTAMP:20261101T000000Z\r\nRECURRENCE-ID:20261221T080000Z\r\nDTSTART:20261221T120000Z\r\nDTEND:20261221T130000Z\r\nSUMMARY:Serie (später)\r\nEND:VEVENT\r\n")
	b.WriteString("END:VCALENDAR\r\n")

	events, skipped, err := parseICS([]byte(b.String()), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != maxImportEvents || skipped != 1 {
		t.Fatalf("got %d events, %d skipped; want %d and 1", len(events), skipped, maxImportEvents)
	}
	excs := events[0].Exceptions
	if events[0].UID != "series@example.com" || len(excs) != 2 {
		t.Fatalf("series exceptions: %+v", excs)
	}
	if !excs[0].Cancelled || excs[1].Cancelled || excs[1].StartsAt == nil || excs[1].StartsAt.Hour() != 12 {
		t.Fatalf("overrides not applied: %+v", excs)
	}
}

// A later cancelled version of an event removes the version read before it.
func TestImportLaterCancellationRemovesEvent(t *testing.T) {
	ics := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Test//EN\r\n" +
		"BEGIN:VEVENT\r\nUID:a@example.com\r\nDTSTAMP:20261101T000000Z\r\nDTSTART:20261203T080000Z\r\nDTEND:20261203T090000Z\r\nSUMMARY:A\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:b@example.com\r\nDTSTAMP:20261101T000000Z\r\nDTSTART:20261207T080000Z\r\nDTEND:20261207T090000Z\r\nRRULE:FREQ=WEEKLY;COUNT=3\r\nSUMMARY:B\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:a@example.com\r\nDTSTAMP:20261102T000000Z\r\nSEQUENCE:1\r\nSTATUS:CANCELLED\r\nDTSTART:20261203T080000Z\r\nSUMMARY:A\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:b@example.com\r\nDTSTAMP:20261101T000000Z\r\nRECURRENCE-ID:20261214T080000Z\r\nSTATUS:CANCELLED\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:c@example.com\r\nDTSTAMP:20261101T000000Z\r\nSTATUS:CANCELLED\r\nDTSTART:20261203T080000Z\r\nSUMMARY:C\r\nEND:VEVENT\r\n" +
		"END:VCALENDAR\r\n"
	events, skipped, err := parseICS([]byte(ics), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].UID != "b@example.com" || skipped != 1 {
		t.Fatalf("got %+v, %d skipped; want only b and 1 skipped", events, skipped)
	}
	if len(events[0].Exceptions) != 1 || !events[0].Exceptions[0].Cancelled {
		t.Fatalf("override of b lost after re-indexing: %+v", events[0].Exceptions)
	}
}

// An event in a zone the server does not know is skipped instead of being read as
// floating time; Windows zone names still work.
func TestImportSkipsUnknownZone(t *testing.T) {
	ics := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Test//EN\r\n" +
		"BEGIN:VEVENT\r\nUID:a@example.com\r\nDTSTAMP:20261101T000000Z\r\nDTSTART;TZID=Customized Time Zone:20261203T080000\r\nDTEND;TZID=Customized Time Zone:20261203T090000\r\nSUMMARY:A\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:b@example.com\r\nDTSTAMP:20261101T000000Z\r\nDTSTART;TZID=W. Europe Standard Time:20261203T080000\r\nDTEND;TZID=W. Europe Standard Time:20261203T090000\r\nSUMMARY:B\r\nEND:VEVENT\r\n" +
		"END:VCALENDAR\r\n"
	events, skipped, err := parseICS([]byte(ics), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].UID != "b@example.com" || skipped != 1 {
		t.Fatalf("got %+v, %d skipped", events, skipped)
	}
	if h := events[0].Data.Start.UTC().Hour(); h != 7 {
		t.Fatalf("Windows zone start hour (UTC) = %d, want 7", h)
	}
}

// Lengthening a whole series also lengthens a renamed occurrence (same slot).
func TestLongerSeriesLengthensRenamedOccurrence(t *testing.T) {
	e := newEnv(t)
	parent := e.member(e.family(""), models.MemberParent)
	loc := parent.Location()
	ev := mustCreate(t, e.svc, parent, EventInput{Title: "Kurs", Start: "2026-11-02T10:00", End: "2026-11-02T11:00", RRule: "FREQ=WEEKLY;COUNT=3"})
	from, to := window(loc, 2026, 11, 1, 30)
	list, err := e.svc.List(parent, from, to, ListFilter{})
	if err != nil || len(list) != 3 {
		t.Fatalf("list: %d %v", len(list), err)
	}
	if _, err := e.svc.Update(parent, ev.ID, EventInput{Title: "Kurs (Prüfung)", Start: "2026-11-09T10:00", End: "2026-11-09T11:00",
		Scope: ScopeThis, OccurrenceStart: list[1].OccurrenceStart.Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Update(parent, ev.ID, EventInput{Title: "Kurs", Start: "2026-11-02T10:00", End: "2026-11-02T12:00",
		RRule: "FREQ=WEEKLY;COUNT=3", Scope: ScopeAll}); err != nil {
		t.Fatal(err)
	}
	list, err = e.svc.List(parent, from, to, ListFilter{})
	if err != nil || len(list) != 3 {
		t.Fatalf("after update: %d %v", len(list), err)
	}
	for i, o := range list {
		if d := o.End.Sub(o.Start); d != 2*time.Hour {
			t.Errorf("occurrence %d (%q) lasts %v, want 2h", i, o.Title, d)
		}
	}
	if list[1].Title != "Kurs (Prüfung)" {
		t.Fatalf("rename lost: %q", list[1].Title)
	}
}

// A series with an unsupported rule is skipped instead of becoming a single event.
func TestImportSkipsUnsupportedRRule(t *testing.T) {
	ics := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Test//EN\r\n" +
		"BEGIN:VEVENT\r\nUID:a@example.com\r\nDTSTAMP:20261101T000000Z\r\nDTSTART:20261203T080000Z\r\nDTEND:20261203T090000Z\r\nRRULE:FREQ=HOURLY\r\nSUMMARY:A\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:b@example.com\r\nDTSTAMP:20261101T000000Z\r\nDTSTART:20261203T080000Z\r\nDTEND:20261203T090000Z\r\nRRULE:FREQ=WEEKLY;COUNT=3\r\nSUMMARY:B\r\nEND:VEVENT\r\n" +
		"END:VCALENDAR\r\n"
	events, skipped, err := parseICS([]byte(ics), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].UID != "b@example.com" || events[0].Data.RRule == nil || skipped != 1 {
		t.Fatalf("got %+v, %d skipped", events, skipped)
	}
}

// An event with extra dates (RDATE) is skipped instead of losing them.
func TestImportSkipsRDate(t *testing.T) {
	ics := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Test//EN\r\n" +
		"BEGIN:VEVENT\r\nUID:a@example.com\r\nDTSTAMP:20261101T000000Z\r\nDTSTART:20261203T080000Z\r\nDTEND:20261203T090000Z\r\nRDATE:20261210T080000Z\r\nSUMMARY:A\r\nEND:VEVENT\r\n" +
		"END:VCALENDAR\r\n"
	events, skipped, err := parseICS([]byte(ics), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 0 || skipped != 1 {
		t.Fatalf("got %+v, %d skipped", events, skipped)
	}
}

// A RANGE=THISANDFUTURE override skips its whole series (master and overrides).
func TestImportSkipsThisAndFutureRange(t *testing.T) {
	ics := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Test//EN\r\n" +
		"BEGIN:VEVENT\r\nUID:s@example.com\r\nDTSTAMP:20261101T000000Z\r\nDTSTART:20261203T080000Z\r\nDTEND:20261203T090000Z\r\nRRULE:FREQ=WEEKLY;COUNT=4\r\nSUMMARY:S\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:s@example.com\r\nDTSTAMP:20261101T000000Z\r\nRECURRENCE-ID;RANGE=THISANDFUTURE:20261210T080000Z\r\nDTSTART:20261210T100000Z\r\nDTEND:20261210T110000Z\r\nSUMMARY:S\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:b@example.com\r\nDTSTAMP:20261101T000000Z\r\nDTSTART:20261204T080000Z\r\nDTEND:20261204T090000Z\r\nSUMMARY:B\r\nEND:VEVENT\r\n" +
		"END:VCALENDAR\r\n"
	events, skipped, err := parseICS([]byte(ics), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].UID != "b@example.com" || skipped != 2 {
		t.Fatalf("got %+v, %d skipped", events, skipped)
	}
}

// storeExternal keeps a newer version stored by a concurrent refresh and refuses to
// store when the owner left during the download.
func TestStoreExternalChecksETagAndOwner(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/calendar")
		w.Header().Set("ETag", `"v1"`)
		fmt.Fprint(w, "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Test//EN\r\nBEGIN:VEVENT\r\nUID:a@example.com\r\nDTSTAMP:20261101T000000Z\r\nDTSTART:20261203T080000Z\r\nDTEND:20261203T090000Z\r\nSUMMARY:A\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	}))
	defer srv.Close()
	e := newEnv(t)
	f := e.family("")
	owner := e.member(f, models.MemberParent)
	e.svc.Fetch = srv.Client()
	e.svc.CheckURL = func(raw string) (string, error) { return raw, nil }
	cal, err := e.svc.CreateExternal(context.Background(), owner, ExternalInput{Name: "Privat", URL: srv.URL + "/cal.ics"})
	if err != nil {
		t.Fatal(err)
	}
	old := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Test//EN\r\nBEGIN:VEVENT\r\nUID:old@example.com\r\nDTSTAMP:20261101T000000Z\r\nDTSTART:20261203T080000Z\r\nDTEND:20261203T090000Z\r\nSUMMARY:Alt\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	stale, v0 := `"v0"`, `"v0b"`
	// A download that started from v0 must not replace the stored v1.
	if err := e.svc.storeExternal(cal.ID, f.ID, owner.UserID, nil, "family", []byte(old), time.UTC, &stale, &v0); err != nil {
		t.Fatal(err)
	}
	var titles []string
	if err := e.db.Select(&titles, `SELECT title FROM events WHERE external_calendar_id = ?`, cal.ID); err != nil || len(titles) != 1 || titles[0] != "A" {
		t.Fatalf("stale version stored: %v %v", titles, err)
	}
	// The owner left during the download: nothing is stored.
	if _, err := e.db.Exec(`DELETE FROM family_members WHERE user_id = ?`, owner.UserID); err != nil {
		t.Fatal(err)
	}
	v1, v2 := `"v1"`, `"v2"`
	if err := e.svc.storeExternal(cal.ID, f.ID, owner.UserID, nil, "family", []byte(old), time.UTC, &v1, &v2); !errors.Is(err, errOwnerNotMember) {
		t.Fatalf("owner left: %v", err)
	}
}

// A download parsed with the timezone from before a change is stored in the
// family's current timezone.
func TestStoreExternalUsesCurrentTimezone(t *testing.T) {
	e := newEnv(t)
	f := e.family("")
	owner := e.member(f, models.MemberParent)
	res, err := e.db.Exec(`INSERT INTO external_calendars (family_id, user_id, name, url, visibility, created_at)
		VALUES (?, ?, 'Privat', 'https://example.com/cal.ics', 'family', UTC_TIMESTAMP())`, f.ID, owner.UserID)
	if err != nil {
		t.Fatal(err)
	}
	calID, _ := res.LastInsertId()
	floating := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Test//EN\r\nBEGIN:VEVENT\r\nUID:f@example.com\r\nDTSTAMP:20261101T000000Z\r\nDTSTART:20261203T080000\r\nDTEND:20261203T090000\r\nSUMMARY:F\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	tag := `"t1"`
	// Parsed with UTC (old timezone); the family is in Europe/Berlin now.
	if err := e.svc.storeExternal(calID, f.ID, owner.UserID, nil, "family", []byte(floating), time.UTC, nil, &tag); err != nil {
		t.Fatal(err)
	}
	var start time.Time
	if err := e.db.Get(&start, `SELECT starts_at FROM events WHERE external_calendar_id = ?`, calID); err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 12, 3, 7, 0, 0, 0, time.UTC); !start.Equal(want) {
		t.Fatalf("starts_at = %v, want %v", start, want)
	}
}

// A moved occurrence without SUMMARY keeps the series title.
func TestImportOverrideWithoutSummaryKeepsTitle(t *testing.T) {
	body := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//Test//EN
BEGIN:VEVENT
UID:series@example.com
DTSTAMP:20261101T000000Z
DTSTART:20261207T080000Z
DTEND:20261207T090000Z
RRULE:FREQ=WEEKLY;COUNT=3
SUMMARY:Training
END:VEVENT
BEGIN:VEVENT
UID:series@example.com
DTSTAMP:20261101T000000Z
RECURRENCE-ID:20261214T080000Z
DTSTART:20261214T100000Z
DTEND:20261214T110000Z
END:VEVENT
END:VCALENDAR
`
	e := newEnv(t)
	owner := e.member(e.family(""), models.MemberParent)
	if _, err := e.svc.Import(owner, []byte(strings.ReplaceAll(body, "\n", "\r\n"))); err != nil {
		t.Fatal(err)
	}
	from, to := window(owner.Location(), 2026, 12, 1, 30)
	list, _ := e.svc.List(owner, from, to, ListFilter{})
	if len(list) != 3 {
		t.Fatalf("events = %d, want 3", len(list))
	}
	for _, o := range list {
		if o.Title != "Training" {
			t.Fatalf("occurrence title = %q, want Training: %+v", o.Title, o)
		}
	}
}

// A feed without ETag gets a local revision, so an older download cannot replace
// a newer one, and the local revision is never sent as If-None-Match.
func TestExternalWithoutETagUsesLocalRevision(t *testing.T) {
	var sawConditional atomic.Bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") != "" {
			sawConditional.Store(true)
		}
		w.Header().Set("Content-Type", "text/calendar")
		fmt.Fprint(w, "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Test//EN\r\nBEGIN:VEVENT\r\nUID:a@example.com\r\nDTSTAMP:20261101T000000Z\r\nDTSTART:20261203T080000Z\r\nDTEND:20261203T090000Z\r\nSUMMARY:A\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	}))
	defer srv.Close()
	e := newEnv(t)
	f := e.family("")
	owner := e.member(f, models.MemberParent)
	e.svc.Fetch = srv.Client()
	e.svc.CheckURL = func(raw string) (string, error) { return raw, nil }
	cal, err := e.svc.CreateExternal(context.Background(), owner, ExternalInput{Name: "Privat", URL: srv.URL + "/cal.ics"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.syncExternal(context.Background(), cal.ID); err != nil {
		t.Fatal(err)
	}
	var tag *string
	if err := e.db.Get(&tag, `SELECT etag FROM external_calendars WHERE id = ?`, cal.ID); err != nil || tag == nil || !strings.HasPrefix(*tag, localRevisionPrefix) {
		t.Fatalf("etag = %v, %v; want a local revision", tag, err)
	}
	if sawConditional.Load() {
		t.Fatal("local revision sent as If-None-Match")
	}
	// A download that started before the last store (no revision yet) is dropped.
	old := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Test//EN\r\nBEGIN:VEVENT\r\nUID:old@example.com\r\nDTSTAMP:20261101T000000Z\r\nDTSTART:20261203T080000Z\r\nDTEND:20261203T090000Z\r\nSUMMARY:Alt\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	stale := localRevisionPrefix + "stale"
	if err := e.svc.storeExternal(cal.ID, f.ID, owner.UserID, nil, "family", []byte(old), time.UTC, nil, &stale); err != nil {
		t.Fatal(err)
	}
	var titles []string
	if err := e.db.Select(&titles, `SELECT title FROM events WHERE external_calendar_id = ?`, cal.ID); err != nil || len(titles) != 1 || titles[0] != "A" {
		t.Fatalf("older download stored: %v %v", titles, err)
	}
}
