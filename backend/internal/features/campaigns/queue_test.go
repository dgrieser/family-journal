package campaigns

import (
	"reflect"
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

// at returns a wall-clock time in loc as UTC.
func at(loc *time.Location, y int, m time.Month, d, h, min int) time.Time {
	return time.Date(y, m, d, h, min, 0, 0, loc).UTC()
}

func tp(t time.Time) *time.Time { return &t }

// weekdays builds phone hours for Monday to Friday with the given ranges.
func weekdays(ranges ...[2]string) []Hours {
	var out []Hours
	for d := 1; d <= 5; d++ {
		for _, r := range ranges {
			out = append(out, Hours{Kind: "phone", Weekday: d, Opens: r[0], Closes: r[1]})
		}
	}
	return out
}

func TestReachabilityLunchBreak(t *testing.T) {
	loc := berlin(t)
	hours := weekdays([2]string{"08:00", "12:00"}, [2]string{"14:00", "16:00"})
	// Monday 30 Nov 2026.
	cases := []struct {
		name      string
		now       time.Time
		reachable bool
		closes    *time.Time
		next      *time.Time
	}{
		{"before opening", at(loc, 2026, 11, 30, 7, 30), false, nil, tp(at(loc, 2026, 11, 30, 8, 0))},
		{"morning", at(loc, 2026, 11, 30, 9, 0), true, tp(at(loc, 2026, 11, 30, 12, 0)), tp(at(loc, 2026, 11, 30, 14, 0))},
		{"lunch break", at(loc, 2026, 11, 30, 12, 30), false, nil, tp(at(loc, 2026, 11, 30, 14, 0))},
		{"closing minute is outside", at(loc, 2026, 11, 30, 16, 0), false, nil, tp(at(loc, 2026, 12, 1, 8, 0))},
		{"afternoon", at(loc, 2026, 11, 30, 15, 59), true, tp(at(loc, 2026, 11, 30, 16, 0)), tp(at(loc, 2026, 12, 1, 8, 0))},
	}
	for _, c := range cases {
		reach, closes, next := Reachability(hours, loc, c.now)
		if reach == nil || *reach != c.reachable {
			t.Errorf("%s: reachable = %v, want %v", c.name, reach, c.reachable)
		}
		if !reflect.DeepEqual(closes, c.closes) {
			t.Errorf("%s: closes = %v, want %v", c.name, closes, c.closes)
		}
		if !reflect.DeepEqual(next, c.next) {
			t.Errorf("%s: next = %v, want %v", c.name, next, c.next)
		}
	}
}

func TestReachabilityWeekendAndUnknown(t *testing.T) {
	loc := berlin(t)
	hours := weekdays([2]string{"08:00", "10:00"})
	// Saturday 5 Dec 2026, 09:00: closed, next window Monday 08:00.
	reach, _, next := Reachability(hours, loc, at(loc, 2026, 12, 5, 9, 0))
	if reach == nil || *reach {
		t.Fatalf("saturday reachable = %v", reach)
	}
	if want := at(loc, 2026, 12, 7, 8, 0); next == nil || !next.Equal(want) {
		t.Fatalf("next = %v, want %v", next, want)
	}
	// Friday after closing: next is Monday.
	_, _, next = Reachability(hours, loc, at(loc, 2026, 12, 4, 11, 0))
	if want := at(loc, 2026, 12, 7, 8, 0); next == nil || !next.Equal(want) {
		t.Fatalf("friday next = %v, want %v", next, want)
	}
	if r, c, n := Reachability(nil, loc, time.Now()); r != nil || c != nil || n != nil {
		t.Fatal("no hours must be unknown")
	}
}

func TestReachabilityAdjacentRangesMerge(t *testing.T) {
	loc := berlin(t)
	hours := weekdays([2]string{"08:00", "10:00"}, [2]string{"10:00", "12:00"})
	reach, closes, next := Reachability(hours, loc, at(loc, 2026, 11, 30, 9, 0))
	if !*reach || !closes.Equal(at(loc, 2026, 11, 30, 12, 0)) || !next.Equal(at(loc, 2026, 12, 1, 8, 0)) {
		t.Fatalf("reach %v closes %v next %v", *reach, closes, next)
	}
}

func TestReachabilityOpeningHoursFallback(t *testing.T) {
	loc := berlin(t)
	hours := []Hours{{Kind: "opening", Weekday: 1, Opens: "08:00", Closes: "18:00"}}
	reach, _, _ := Reachability(hours, loc, at(loc, 2026, 11, 30, 17, 0))
	if reach == nil || !*reach {
		t.Fatal("opening hours should be used without phone hours")
	}
	// Phone hours win over opening hours.
	hours = append(hours, Hours{Kind: "phone", Weekday: 1, Opens: "08:00", Closes: "09:00"})
	reach, _, _ = Reachability(hours, loc, at(loc, 2026, 11, 30, 17, 0))
	if reach == nil || *reach {
		t.Fatal("phone hours should win")
	}
}

func TestReachabilityTimezoneAndDST(t *testing.T) {
	loc := berlin(t)
	hours := weekdays([2]string{"08:00", "10:00"})
	// 07:30 UTC on Monday 30 Nov is 08:30 in Berlin (CET, UTC+1).
	reach, _, _ := Reachability(hours, loc, time.Date(2026, 11, 30, 7, 30, 0, 0, time.UTC))
	if !*reach {
		t.Fatal("should be reachable at 08:30 Berlin time")
	}
	// The same UTC time is 02:30 in New York: not reachable there.
	ny, _ := time.LoadLocation("America/New_York")
	reach, _, next := Reachability(hours, ny, time.Date(2026, 11, 30, 7, 30, 0, 0, time.UTC))
	if *reach || !next.Equal(time.Date(2026, 11, 30, 13, 0, 0, 0, time.UTC)) {
		t.Fatalf("new york reach %v next %v", *reach, next)
	}
	// Across the DST change (Sunday 29 Mar 2026): Monday 08:00 CEST = 06:00 UTC.
	_, _, next = Reachability(hours, loc, time.Date(2026, 3, 28, 12, 0, 0, 0, time.UTC))
	if want := time.Date(2026, 3, 30, 6, 0, 0, 0, time.UTC); !next.Equal(want) {
		t.Fatalf("dst next = %v, want %v", next, want)
	}
}

func TestHoursOn(t *testing.T) {
	loc := berlin(t)
	hours := weekdays([2]string{"14:00", "16:00"}, [2]string{"08:00", "10:00"})
	got := HoursOn(hours, loc, at(loc, 2026, 11, 30, 9, 0))
	if !reflect.DeepEqual(got, []string{"08:00–10:00", "14:00–16:00"}) {
		t.Fatal(got)
	}
	if got := HoursOn(hours, loc, at(loc, 2026, 12, 6, 9, 0)); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestOrderQueue(t *testing.T) {
	loc := berlin(t)
	now := at(loc, 2026, 11, 30, 9, 0) // Monday 09:00
	open := weekdays([2]string{"08:00", "12:00"})
	closed := weekdays([2]string{"14:00", "16:00"})
	items := []QueueInput{
		{EntryID: 1, Status: StatusOpen, Priority: 2, SortOrder: 1, Hours: closed},
		{EntryID: 2, Status: StatusCallback, Priority: 3, NextActionAt: tp(now.Add(-2 * time.Hour))},
		{EntryID: 3, Status: StatusNoAnswer, Priority: 2, Attempts: 2, Hours: open, LastAttemptAt: tp(now.Add(-48 * time.Hour))},
		{EntryID: 4, Status: StatusOpen, Priority: 1, Hours: open},
		{EntryID: 5, Status: StatusNoAnswer, Priority: 2, Attempts: 1, Hours: open},
		{EntryID: 6, Status: StatusAwaitingReply, NextActionAt: tp(now.Add(-1 * time.Hour))},
		{EntryID: 7, Status: StatusOpen, Priority: 2}, // unknown hours
		{EntryID: 8, Status: StatusAppointment, Hours: open},
		{EntryID: 9, Status: StatusWaitlist}, // no check-in date: not in queue
		{EntryID: 10, Status: StatusWaitlist, NextActionAt: tp(now.Add(72 * time.Hour))},
		{EntryID: 11, Status: StatusCallback, NextActionAt: tp(now.Add(24 * time.Hour))},
		{EntryID: 12, Status: StatusNoAnswer, Attempts: 3, Hours: closed, LastAttemptAt: tp(now.Add(-time.Hour))},
		{EntryID: 13, Status: StatusNoAnswer, Attempts: 3, Hours: closed, LastAttemptAt: tp(now.Add(-5 * time.Hour))},
		{EntryID: 14, Status: StatusOpen, Priority: 1, SortOrder: 9, Hours: closed},
		{EntryID: 15, Status: StatusDeclined},
		{EntryID: 16, Status: StatusNoAnswer, Priority: 2, Attempts: 2, Hours: open, LastAttemptAt: tp(now.Add(-24 * time.Hour))},
	}
	got := OrderQueue(items, now, loc)
	var ids []int64
	var groups []string
	for _, p := range got {
		ids = append(ids, p.EntryID)
		groups = append(groups, p.Group)
	}
	wantIDs := []int64{2, 6, 4, 5, 3, 16, 7, 14, 1, 13, 12, 11, 10}
	wantGroups := []string{GroupDue, GroupDue, GroupReachable, GroupReachable, GroupReachable, GroupReachable, GroupUnknown, GroupOpen, GroupOpen, GroupNoAnswer, GroupNoAnswer, GroupFuture, GroupFuture}
	if !reflect.DeepEqual(ids, wantIDs) {
		t.Fatalf("order = %v, want %v", ids, wantIDs)
	}
	if !reflect.DeepEqual(groups, wantGroups) {
		t.Fatalf("groups = %v, want %v", groups, wantGroups)
	}
	if !got[0].Due || got[2].Due {
		t.Fatal("due flag wrong")
	}
	if got[6].ReachableNow != nil {
		t.Fatal("unknown hours must have reachable_now nil")
	}
	if got[7].ReachableNow == nil || *got[7].ReachableNow || !got[7].NextWindow.Equal(at(loc, 2026, 11, 30, 14, 0)) {
		t.Fatalf("closed entry next window %v", got[7].NextWindow)
	}
}

func TestDefaultForOutcome(t *testing.T) {
	loc := berlin(t)
	hours := weekdays([2]string{"08:00", "10:00"})
	inWindow := at(loc, 2026, 11, 30, 9, 0)

	d := DefaultForOutcome("no_answer", StatusOpen, hours, loc, inWindow, 5)
	if d.Status != StatusNoAnswer || !d.NextActionAt.Equal(at(loc, 2026, 12, 1, 8, 0)) {
		t.Fatalf("no_answer: %+v", d)
	}
	d = DefaultForOutcome("line_closed", StatusOpen, hours, loc, at(loc, 2026, 11, 30, 7, 0), 5)
	if !d.NextActionAt.Equal(at(loc, 2026, 11, 30, 8, 0)) {
		t.Fatalf("line_closed: %+v", d)
	}
	d = DefaultForOutcome("busy", StatusOpen, hours, loc, inWindow, 5)
	if d.Status != StatusNoAnswer || !d.NextActionAt.Equal(inWindow.Add(15*time.Minute)) {
		t.Fatalf("busy in window: %+v", d)
	}
	d = DefaultForOutcome("busy", StatusOpen, hours, loc, at(loc, 2026, 11, 30, 9, 50), 5)
	if !d.NextActionAt.Equal(at(loc, 2026, 12, 1, 8, 0)) {
		t.Fatalf("busy near closing: %+v", d)
	}
	d = DefaultForOutcome("busy", StatusOpen, nil, loc, inWindow, 5)
	if !d.NextActionAt.Equal(inWindow.Add(15 * time.Minute)) {
		t.Fatalf("busy unknown hours: %+v", d)
	}
	d = DefaultForOutcome("no_answer", StatusOpen, nil, loc, inWindow, 5)
	if d.NextActionAt != nil {
		t.Fatalf("no_answer without hours: %+v", d)
	}
	d = DefaultForOutcome("sent", StatusOpen, hours, loc, inWindow, 7)
	if d.Status != StatusAwaitingReply || !d.NextActionAt.Equal(inWindow.AddDate(0, 0, 7)) {
		t.Fatalf("sent: %+v", d)
	}
	// Friday 09:00 voicemail: a day later is Saturday, so the next window is Monday 08:00.
	d = DefaultForOutcome("voicemail_left", StatusOpen, hours, loc, at(loc, 2026, 12, 4, 9, 0), 5)
	if d.Status != StatusAwaitingReply || !d.NextActionAt.Equal(at(loc, 2026, 12, 7, 8, 0)) {
		t.Fatalf("voicemail: %+v", d)
	}
	d = DefaultForOutcome("reached", StatusNoAnswer, hours, loc, inWindow, 5)
	if d.Status != StatusCallback || !d.NextActionAt.Equal(inWindow.Add(24*time.Hour)) {
		t.Fatalf("reached: %+v", d)
	}
	d = DefaultForOutcome("reply_received", StatusAwaitingReply, hours, loc, inWindow, 5)
	if d.Status != StatusAwaitingReply || d.NextActionAt != nil {
		t.Fatalf("reply_received: %+v", d)
	}
}
