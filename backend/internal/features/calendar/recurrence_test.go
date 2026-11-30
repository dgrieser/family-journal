package calendar

import (
	"net"
	"strings"
	"testing"
	"time"
)

func berlin(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestNormalizeRRule(t *testing.T) {
	loc := berlin(t)
	start := time.Date(2026, 3, 2, 10, 0, 0, 0, loc)
	got, err := normalizeRRule("RRULE:FREQ=WEEKLY;BYDAY=MO,WE;UNTIL=20260331", start, loc)
	if err != nil {
		t.Fatal(err)
	}
	// End of 31 March in Berlin (CEST, UTC+2) is 21:59:59 UTC.
	if !strings.Contains(got, "UNTIL=20260331T215959Z") || !strings.Contains(got, "BYDAY=MO,WE") {
		t.Fatalf("unexpected rule %q", got)
	}
	for _, bad := range []string{"FREQ=HOURLY", "FREQ=DAILY;COUNT=3;UNTIL=20260401", "FREQ=DAILY;BYHOUR=3", "DTSTART:20260101T000000Z\nFREQ=DAILY", "FREQ=DAILY;UNTIL=20250101", "nonsense"} {
		if _, err := normalizeRRule(bad, start, loc); err == nil {
			t.Errorf("%q: expected error", bad)
		}
	}
}

func TestExpandAcrossDST(t *testing.T) {
	loc := berlin(t)
	rr := "FREQ=WEEKLY;BYDAY=MO"
	start := time.Date(2026, 10, 19, 10, 0, 0, 0, loc) // Monday, CEST
	ev := &Event{ID: 1, StartsAt: start.UTC(), EndsAt: start.Add(90 * time.Minute).UTC(), RRule: &rr}
	occs, err := expandEvent(ev, nil, time.Date(2026, 10, 1, 0, 0, 0, 0, loc), time.Date(2026, 11, 10, 0, 0, 0, 0, loc), loc)
	if err != nil {
		t.Fatal(err)
	}
	if len(occs) != 4 {
		t.Fatalf("got %d occurrences, want 4", len(occs))
	}
	for _, o := range occs {
		l := o.Start.In(loc)
		if l.Hour() != 10 || l.Minute() != 0 || l.Weekday() != time.Monday {
			t.Errorf("occurrence %v is not Monday 10:00 local", l)
		}
		if o.End.Sub(o.Start) != 90*time.Minute {
			t.Errorf("duration %v", o.End.Sub(o.Start))
		}
	}
	if occs[0].Start.UTC().Hour() != 8 || occs[2].Start.UTC().Hour() != 9 {
		t.Errorf("UTC hours %d / %d, want 8 (CEST) and 9 (CET)", occs[0].Start.UTC().Hour(), occs[2].Start.UTC().Hour())
	}

	// All-day daily series over the change back to CET: each day ends at the next local midnight.
	daily := "FREQ=DAILY;COUNT=3"
	d0 := time.Date(2026, 10, 24, 0, 0, 0, 0, loc)
	allDay := &Event{ID: 2, StartsAt: d0.UTC(), EndsAt: d0.AddDate(0, 0, 1).UTC(), AllDay: true, RRule: &daily}
	occs, err = expandEvent(allDay, nil, d0.AddDate(0, 0, -1), d0.AddDate(0, 0, 5), loc)
	if err != nil {
		t.Fatal(err)
	}
	if len(occs) != 3 {
		t.Fatalf("all-day: got %d occurrences", len(occs))
	}
	for _, o := range occs {
		s, e := o.Start.In(loc), o.End.In(loc)
		if s.Hour() != 0 || e.Hour() != 0 || dayDiff(s, e) != 1 {
			t.Errorf("all-day occurrence %v - %v", s, e)
		}
	}
	if occs[1].End.Sub(occs[1].Start) != 25*time.Hour {
		t.Errorf("25 October should last 25 hours, got %v", occs[1].End.Sub(occs[1].Start))
	}
}

func TestExpandExceptions(t *testing.T) {
	loc := berlin(t)
	rr := "FREQ=DAILY;COUNT=5"
	start := time.Date(2026, 5, 4, 9, 0, 0, 0, loc)
	ev := &Event{ID: 1, StartsAt: start.UTC(), EndsAt: start.Add(time.Hour).UTC(), RRule: &rr}
	moved := time.Date(2026, 5, 20, 14, 0, 0, 0, loc).UTC() // moved far outside the series
	movedEnd := moved.Add(time.Hour)
	title := "Moved"
	excs := []Exception{
		{OriginalStart: start.AddDate(0, 0, 1).UTC(), Cancelled: true},
		{OriginalStart: start.AddDate(0, 0, 2).UTC(), Title: &title, StartsAt: &moved, EndsAt: &movedEnd},
	}
	occs, err := expandEvent(ev, excs, start.AddDate(0, 0, -1), start.AddDate(0, 0, 10), loc)
	if err != nil {
		t.Fatal(err)
	}
	if len(occs) != 3 {
		t.Fatalf("window without the moved occurrence: got %d, want 3", len(occs))
	}
	occs, err = expandEvent(ev, excs, moved.Add(-time.Hour), moved.Add(2*time.Hour), loc)
	if err != nil {
		t.Fatal(err)
	}
	if len(occs) != 1 || !occs[0].Original.Equal(start.AddDate(0, 0, 2).UTC()) || occs[0].Exc == nil {
		t.Fatalf("moved occurrence not found in its new window: %+v", occs)
	}
}

func TestShiftLocal(t *testing.T) {
	loc := berlin(t)
	master := time.Date(2026, 3, 2, 10, 0, 0, 0, loc)
	occ := time.Date(2026, 4, 6, 10, 0, 0, 0, loc)
	moved := time.Date(2026, 4, 7, 11, 30, 0, 0, loc)
	got := shiftLocal(master, occ, moved, loc).In(loc)
	if got.Day() != 3 || got.Hour() != 11 || got.Minute() != 30 {
		t.Fatalf("got %v", got)
	}
}

func TestParseDuration(t *testing.T) {
	days, d, err := parseDuration("P1DT2H30M")
	if err != nil || days != 1 || d != 150*time.Minute {
		t.Fatalf("got %d %v %v", days, d, err)
	}
	if _, _, err := parseDuration("-PT1H"); err == nil {
		t.Fatal("negative duration accepted")
	}
}

func TestIsBlockedIP(t *testing.T) {
	blocked := []string{"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "0.0.0.0", "::1", "fe80::1", "fc00::1", "::ffff:127.0.0.1", "224.0.0.1", "64:ff9b::a00:1"}
	for _, s := range blocked {
		if !isBlockedIP(net.ParseIP(s)) {
			t.Errorf("%s should be blocked", s)
		}
	}
	for _, s := range []string{"1.1.1.1", "93.184.216.34", "2606:4700:4700::1111"} {
		if isBlockedIP(net.ParseIP(s)) {
			t.Errorf("%s should be allowed", s)
		}
	}
}

func TestCheckExternalURL(t *testing.T) {
	for _, bad := range []string{"http://example.com/cal.ics", "ftp://example.com/x", "https://127.0.0.1/cal.ics", "https://localhost/cal.ics",
		"https://[::1]/x", "https://169.254.169.254/latest", "webcal://10.0.0.1/x", "https:///nohost", ""} {
		if _, err := CheckExternalURL(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	got, err := CheckExternalURL("webcal://1.1.1.1/cal.ics")
	if err != nil || got != "https://1.1.1.1/cal.ics" {
		t.Fatalf("webcal: %q %v", got, err)
	}
}
