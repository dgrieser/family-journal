package calendar

import (
	"strings"
	"testing"
	"time"

	"familyjournal/backend/internal/models"
)

const utcSeriesICS = `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//Test//EN
BEGIN:VEVENT
UID:utc-series@example.com
DTSTAMP:20261001T000000Z
DTSTART:20261019T080000Z
DTEND:20261019T090000Z
RRULE:FREQ=WEEKLY;COUNT=4
SUMMARY:UTC call
END:VEVENT
BEGIN:VEVENT
UID:ny-series@example.com
DTSTAMP:20261001T000000Z
DTSTART;TZID=America/New_York:20261026T090000
DTEND;TZID=America/New_York:20261026T100000
RRULE:FREQ=WEEKLY;COUNT=3
SUMMARY:NY call
END:VEVENT
END:VCALENDAR
`

// Imported series keep the zone of their source across DST changes of the family zone.
func TestImportedSeriesKeepSourceZone(t *testing.T) {
	e := newEnv(t)
	parent := e.member(e.family(""), models.MemberParent)
	if _, err := e.svc.Import(parent, []byte(strings.ReplaceAll(utcSeriesICS, "\n", "\r\n"))); err != nil {
		t.Fatal(err)
	}
	from, to := window(parent.Location(), 2026, 10, 1, 60)
	check := func(list []Occurrence) {
		t.Helper()
		ny, _ := time.LoadLocation("America/New_York")
		var utcN, nyN int
		for _, o := range list {
			switch o.Title {
			case "UTC call":
				utcN++
				if o.Start.UTC().Hour() != 8 {
					t.Errorf("UTC series at %v, want 08:00 UTC", o.Start.UTC())
				}
			case "NY call":
				nyN++
				// New York changes to EST on 1 November, Berlin a week earlier.
				if o.Start.In(ny).Hour() != 9 {
					t.Errorf("NY series at %v, want 09:00 New York", o.Start.In(ny))
				}
			}
		}
		if utcN != 4 || nyN != 3 {
			t.Fatalf("occurrences: utc %d ny %d", utcN, nyN)
		}
	}
	list, err := e.svc.List(parent, from, to, ListFilter{})
	if err != nil {
		t.Fatal(err)
	}
	check(list)

	body, err := e.svc.Export(parent, from, to, ListFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"DTSTART:20261019T080000Z", "TZID=America/New_York", "BEGIN:VTIMEZONE"} {
		if !strings.Contains(body, want) {
			t.Fatalf("export lacks %q:\n%s", want, body)
		}
	}
	other := e.member(e.family(""), models.MemberParent)
	if _, err := e.svc.Import(other, []byte(body)); err != nil {
		t.Fatal(err)
	}
	list, _ = e.svc.List(other, from, to, ListFilter{})
	check(list)
}

// "This and following" keeps later cancellations and moved occurrences.
func TestFollowingKeepsExceptions(t *testing.T) {
	e := newEnv(t)
	parent := e.member(e.family(""), models.MemberParent)
	loc := parent.Location()
	ev := mustCreate(t, e.svc, parent, EventInput{Title: "Kurs", Start: "2026-10-05T10:00", End: "2026-10-05T11:00", RRule: "FREQ=WEEKLY;COUNT=6"})
	from, to := window(loc, 2026, 10, 1, 60)
	occs, _ := e.svc.List(parent, from, to, ListFilter{})
	if err := e.svc.Delete(parent, ev.ID, ScopeThis, occs[3].OccurrenceStart.Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	day5 := occs[4].Start.In(loc).Format("2006-01-02")
	if _, err := e.svc.Update(parent, ev.ID, EventInput{Title: "Kurs (Raum 2)", Start: day5 + "T14:00", End: day5 + "T15:00",
		Scope: ScopeThis, OccurrenceStart: occs[4].OccurrenceStart.Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	// Split at the 2nd occurrence, moving the series one hour later.
	day2 := occs[1].Start.In(loc).Format("2006-01-02")
	split, err := e.svc.Update(parent, ev.ID, EventInput{Title: "Kurs neu", Start: day2 + "T11:00", End: day2 + "T12:00", RRule: "FREQ=WEEKLY;COUNT=6",
		Scope: ScopeFollowing, OccurrenceStart: occs[1].OccurrenceStart.Format(time.RFC3339)})
	if err != nil {
		t.Fatal(err)
	}
	list, _ := e.svc.List(parent, from, to, ListFilter{})
	var titles []string
	for _, o := range list {
		titles = append(titles, o.Title+"@"+o.Start.In(loc).Format("01-02T15:04"))
	}
	want := []string{"Kurs@10-05T10:00", "Kurs neu@10-12T11:00", "Kurs neu@10-19T11:00", "Kurs (Raum 2)@11-02T14:00", "Kurs neu@11-09T11:00"}
	if strings.Join(titles, " ") != strings.Join(want, " ") {
		t.Fatalf("after split:\n got %v\nwant %v", titles, want)
	}
	for _, o := range list[1:] {
		if o.ID != split.ID {
			t.Fatalf("occurrence %+v not in the new series", o)
		}
	}
}

// Exports keep a series whose only occurrence in the range was moved there.
func TestExportIncludesMovedOccurrence(t *testing.T) {
	e := newEnv(t)
	parent := e.member(e.family(""), models.MemberParent)
	loc := parent.Location()
	ev := mustCreate(t, e.svc, parent, EventInput{Title: "Termin", Start: "2026-10-05T10:00", End: "2026-10-05T11:00", RRule: "FREQ=WEEKLY;COUNT=3"})
	if _, err := e.svc.Update(parent, ev.ID, EventInput{Title: "Termin (verlegt)", Start: "2026-12-10T10:00", End: "2026-12-10T11:00",
		Scope: ScopeThis, OccurrenceStart: time.Date(2026, 10, 12, 10, 0, 0, 0, loc).UTC().Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	from, to := window(loc, 2026, 12, 1, 31)
	body, err := e.svc.Export(parent, from, to, ListFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "SUMMARY:Termin (verlegt)") || !strings.Contains(body, "RECURRENCE-ID") {
		t.Fatalf("moved occurrence missing from export:\n%s", body)
	}
	_, url, err := e.svc.CreateFeed(parent, FeedInput{Name: "Feed"})
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Now = func() time.Time { return time.Date(2028, 6, 1, 0, 0, 0, 0, time.UTC) } // series start is outside the feed window
	feed, err := e.svc.FeedICS(url[strings.LastIndex(url, "/")+1:])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(feed, "Termin") {
		t.Fatal("series without occurrences in the feed window was exported")
	}
}

// Confirmation requests and the pending list use the next actual occurrence:
// cancelled occurrences are skipped and moved ones count at their new start.
func TestPendingConfirmationUsesExceptions(t *testing.T) {
	e := newEnv(t)
	f := e.family("")
	a := e.member(f, models.MemberParent)
	b := e.member(f, models.MemberParent)
	loc := a.Location()
	e.svc.Now = func() time.Time { return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC) }
	ev := mustCreate(t, e.svc, a, EventInput{Title: "Hilfeplangespräch", Start: "2026-12-07T10:00", End: "2026-12-07T11:00", RRule: "FREQ=WEEKLY;COUNT=4"})
	occ := func(day int) string { return time.Date(2026, 12, day, 10, 0, 0, 0, loc).UTC().Format(time.RFC3339) }

	// First occurrence cancelled: the next one is 14 December.
	if err := e.svc.Delete(a, ev.ID, ScopeThis, occ(7)); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.RequestConfirmations(a, ev.ID, []int64{b.UserID}); err != nil {
		t.Fatal(err)
	}
	var body string
	if err := e.db.Get(&body, `SELECT body FROM notifications WHERE user_id = ? AND kind = 'event.confirmation'`, b.UserID); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "14.12.2026 10:00") {
		t.Fatalf("notification should name 14 December: %q", body)
	}
	pending, err := e.svc.PendingConfirmations(b)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending: %+v %v", pending, err)
	}
	if got := pending[0].Start.In(loc); got.Day() != 14 || got.Hour() != 10 {
		t.Fatalf("pending start %v, want 14 December 10:00", got)
	}

	// The 21 December occurrence moved before 14 December becomes the next one.
	if _, err := e.svc.Update(a, ev.ID, EventInput{Title: "Hilfeplangespräch", Start: "2026-12-10T15:00", End: "2026-12-10T16:30",
		Scope: ScopeThis, OccurrenceStart: occ(21)}); err != nil {
		t.Fatal(err)
	}
	pending, _ = e.svc.PendingConfirmations(b)
	if got, end := pending[0].Start.In(loc), pending[0].End.In(loc); got.Day() != 10 || got.Hour() != 15 || end.Hour() != 16 || end.Minute() != 30 {
		t.Fatalf("pending %v - %v, want 10 December 15:00-16:30", got, end)
	}
}

// Editing only the title of a moved occurrence with scope "all" keeps the series timing.
func TestEditAllFromMovedOccurrenceKeepsTiming(t *testing.T) {
	e := newEnv(t)
	parent := e.member(e.family(""), models.MemberParent)
	loc := parent.Location()
	ev := mustCreate(t, e.svc, parent, EventInput{Title: "Kurs", Start: "2026-10-05T10:00", End: "2026-10-05T11:00", RRule: "FREQ=WEEKLY;COUNT=4"})
	from, to := window(loc, 2026, 10, 1, 40)
	occs, _ := e.svc.List(parent, from, to, ListFilter{})
	day2 := occs[1].Start.In(loc).Format("2006-01-02")
	if _, err := e.svc.Update(parent, ev.ID, EventInput{Title: "Kurs", Start: day2 + "T14:00", End: day2 + "T15:00",
		Scope: ScopeThis, OccurrenceStart: occs[1].OccurrenceStart.Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	// The dialog sends the moved slot together with the original occurrence start.
	if _, err := e.svc.Update(parent, ev.ID, EventInput{Title: "Kurs neu", Start: day2 + "T14:00", End: day2 + "T15:00", RRule: "FREQ=WEEKLY;COUNT=4",
		Scope: ScopeAll, OccurrenceStart: occs[1].OccurrenceStart.Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	list, _ := e.svc.List(parent, from, to, ListFilter{})
	var got []string
	for _, o := range list {
		got = append(got, o.Start.In(loc).Format("01-02T15:04"))
	}
	want := []string{"10-05T10:00", "10-12T14:00", "10-19T10:00", "10-26T10:00"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("series timing changed:\n got %v\nwant %v", got, want)
	}
}

// A private occurrence of a family-visible series is imported as its own private event.
func TestImportPrivateOverrideStaysPrivate(t *testing.T) {
	const body = `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//Test//EN
BEGIN:VEVENT
UID:series@example.com
DTSTAMP:20261101T000000Z
DTSTART:20261207T090000Z
DTEND:20261207T100000Z
RRULE:FREQ=WEEKLY;COUNT=3
SUMMARY:Training
END:VEVENT
BEGIN:VEVENT
UID:series@example.com
DTSTAMP:20261101T000000Z
RECURRENCE-ID:20261214T090000Z
DTSTART:20261214T090000Z
DTEND:20261214T100000Z
CLASS:PRIVATE
SUMMARY:Arzttermin statt Training
END:VEVENT
END:VCALENDAR
`
	e := newEnv(t)
	f := e.family("")
	parent := e.member(f, models.MemberParent)
	other := e.member(f, models.MemberParent)
	if _, err := e.svc.Import(parent, []byte(strings.ReplaceAll(body, "\n", "\r\n"))); err != nil {
		t.Fatal(err)
	}
	from, to := window(parent.Location(), 2026, 12, 1, 31)
	titles := func(list []Occurrence) string {
		var out []string
		for _, o := range list {
			out = append(out, o.Title)
		}
		return strings.Join(out, ",")
	}
	mine, _ := e.svc.List(parent, from, to, ListFilter{})
	if got := titles(mine); got != "Training,Arzttermin statt Training,Training" {
		t.Fatalf("importer sees %s", got)
	}
	theirs, _ := e.svc.List(other, from, to, ListFilter{})
	if got := titles(theirs); got != "Training,Training" {
		t.Fatalf("other member sees %s", got)
	}
}
