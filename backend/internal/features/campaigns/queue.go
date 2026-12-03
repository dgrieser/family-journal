package campaigns

import (
	"sort"
	"time"
)

// Queue groups in display order (plan section 7.4). Entries without known hours
// ("reachable unknown") come right after the entries that are reachable now.
const (
	GroupDue       = "due"       // next_action_at reached
	GroupReachable = "reachable" // open / no_answer, inside a phone window now
	GroupUnknown   = "unknown"   // open / no_answer, no hours known
	GroupOpen      = "open"      // other open entries
	GroupNoAnswer  = "no_answer" // other no_answer entries
	GroupFuture    = "future"    // follow-up in the future (shown greyed out)
)

var groupRank = map[string]int{GroupDue: 0, GroupReachable: 1, GroupUnknown: 2, GroupOpen: 3, GroupNoAnswer: 4, GroupFuture: 5}

// Window is one phone window as absolute times.
type Window struct {
	Start time.Time
	End   time.Time
}

// reachHours returns the phone hours, or the opening hours when no phone hours exist.
func reachHours(hours []Hours) []Hours {
	var phone, opening []Hours
	for _, h := range hours {
		if h.Kind == "opening" {
			opening = append(opening, h)
		} else {
			phone = append(phone, h)
		}
	}
	if len(phone) > 0 {
		return phone
	}
	return opening
}

func isoWeekday(t time.Time) int {
	if wd := int(t.Weekday()); wd != 0 {
		return wd
	}
	return 7
}

// windows lists the windows from the day before t to eight days after t, sorted,
// with overlapping or adjacent ranges merged (08:00-10:00 + 10:00-12:00 = one
// window). Wall-clock hours are placed in loc, so DST changes are handled by time.Date.
func windows(hours []Hours, loc *time.Location, t time.Time) []Window {
	local := t.In(loc)
	var all []Window
	for off := -1; off <= 8; off++ {
		day := time.Date(local.Year(), local.Month(), local.Day()+off, 12, 0, 0, 0, loc)
		wd := isoWeekday(day)
		for _, h := range hours {
			if h.Weekday != wd {
				continue
			}
			o, c := clockMinutes(h.Opens), clockMinutes(h.Closes)
			if o < 0 || c <= o {
				continue
			}
			start := time.Date(day.Year(), day.Month(), day.Day(), o/60, o%60, 0, 0, loc)
			end := time.Date(day.Year(), day.Month(), day.Day(), c/60, c%60, 0, 0, loc)
			all = append(all, Window{Start: start.UTC(), End: end.UTC()})
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Start.Before(all[j].Start) })
	var out []Window
	for _, w := range all {
		if n := len(out); n > 0 && !w.Start.After(out[n-1].End) {
			if w.End.After(out[n-1].End) {
				out[n-1].End = w.End
			}
			continue
		}
		out = append(out, w)
	}
	return out
}

// Reachability tells whether a contact can be called at now.
//
// reachable is nil when no hours are known. closes is the end of the current window
// when reachable. next is the start of the next window that begins after now.
func Reachability(hours []Hours, loc *time.Location, now time.Time) (reachable *bool, closes, next *time.Time) {
	hours = reachHours(hours)
	if len(hours) == 0 {
		return nil, nil, nil
	}
	in := false
	for _, w := range windows(hours, loc, now) {
		if !now.Before(w.Start) && now.Before(w.End) {
			in = true
			end := w.End
			closes = &end
			continue
		}
		if w.Start.After(now) {
			s := w.Start
			next = &s
			break
		}
	}
	return &in, closes, next
}

// nextWindowStart returns the start of the first window that begins after t.
func nextWindowStart(hours []Hours, loc *time.Location, t time.Time) *time.Time {
	for _, w := range windows(reachHours(hours), loc, t) {
		if w.Start.After(t) {
			s := w.Start
			return &s
		}
	}
	return nil
}

// nextReachable returns t when a window is open at t, else the next window start.
func nextReachable(hours []Hours, loc *time.Location, t time.Time) *time.Time {
	for _, w := range windows(reachHours(hours), loc, t) {
		if !t.Before(w.Start) && t.Before(w.End) {
			return &t
		}
		if w.Start.After(t) {
			s := w.Start
			return &s
		}
	}
	return nil
}

// HoursOn lists the reach ranges of the weekday of t as "HH:MM–HH:MM".
func HoursOn(hours []Hours, loc *time.Location, t time.Time) []string {
	wd := isoWeekday(t.In(loc))
	out := []string{}
	for _, h := range reachHours(hours) {
		if h.Weekday == wd {
			out = append(out, h.Opens+"–"+h.Closes)
		}
	}
	sort.Strings(out)
	return out
}

// QueueInput is what the ordering needs to know about one entry.
type QueueInput struct {
	EntryID       int64
	Status        string
	Priority      int // 1 = high, 2 = normal, 3 = low
	SortOrder     int
	NextActionAt  *time.Time
	Attempts      int
	LastAttemptAt *time.Time
	Hours         []Hours
}

// QueuePlacement is the position and reachability of one entry in the queue.
type QueuePlacement struct {
	EntryID      int64
	Group        string
	Due          bool
	ReachableNow *bool
	WindowCloses *time.Time
	NextWindow   *time.Time
	HoursToday   []string
}

// inQueue reports whether an entry belongs in the queue at all.
func inQueue(in QueueInput) bool {
	switch in.Status {
	case StatusOpen, StatusNoAnswer, StatusCallback:
		return true
	case StatusAwaitingReply, StatusWaitlist:
		return in.NextActionAt != nil
	}
	return false
}

// OrderQueue sorts the entries of the call queue (plan section 7.4):
//
//  1. due (next_action_at <= now), oldest first;
//  2. reachable now (open / no_answer inside a phone window): priority, fewer
//     attempts, oldest last attempt;
//  3. reachable unknown (no hours): same order as 2;
//  4. other open entries by priority and sort order;
//  5. other no_answer entries by fewest attempts and oldest last attempt;
//  6. future follow-ups by date.
//
// Appointment, declined and not_suitable entries, and waitlist or awaiting_reply
// entries without a follow-up date, are left out. A callback without a date counts
// as no_answer.
func OrderQueue(items []QueueInput, now time.Time, loc *time.Location) []QueuePlacement {
	type row struct {
		in QueueInput
		p  QueuePlacement
	}
	rows := make([]row, 0, len(items))
	for _, in := range items {
		if !inQueue(in) {
			continue
		}
		reach, closes, next := Reachability(in.Hours, loc, now)
		p := QueuePlacement{EntryID: in.EntryID, ReachableNow: reach, WindowCloses: closes, NextWindow: next, HoursToday: HoursOn(in.Hours, loc, now)}
		switch {
		case in.NextActionAt != nil && !in.NextActionAt.After(now):
			p.Group, p.Due = GroupDue, true
		case in.NextActionAt != nil:
			p.Group = GroupFuture
		case reach == nil:
			p.Group = GroupUnknown
		case *reach:
			p.Group = GroupReachable
		case in.Status == StatusOpen:
			p.Group = GroupOpen
		default:
			p.Group = GroupNoAnswer
		}
		rows = append(rows, row{in: in, p: p})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if ra, rb := groupRank[a.p.Group], groupRank[b.p.Group]; ra != rb {
			return ra < rb
		}
		switch a.p.Group {
		case GroupDue, GroupFuture:
			if !a.in.NextActionAt.Equal(*b.in.NextActionAt) {
				return a.in.NextActionAt.Before(*b.in.NextActionAt)
			}
			if a.in.Priority != b.in.Priority {
				return a.in.Priority < b.in.Priority
			}
		case GroupReachable, GroupUnknown:
			if a.in.Priority != b.in.Priority {
				return a.in.Priority < b.in.Priority
			}
			if c := compareAttempts(a.in, b.in); c != 0 {
				return c < 0
			}
			if a.in.SortOrder != b.in.SortOrder {
				return a.in.SortOrder < b.in.SortOrder
			}
		case GroupOpen:
			if a.in.Priority != b.in.Priority {
				return a.in.Priority < b.in.Priority
			}
			if a.in.SortOrder != b.in.SortOrder {
				return a.in.SortOrder < b.in.SortOrder
			}
		case GroupNoAnswer:
			if c := compareAttempts(a.in, b.in); c != 0 {
				return c < 0
			}
			if a.in.Priority != b.in.Priority {
				return a.in.Priority < b.in.Priority
			}
		}
		return a.in.EntryID < b.in.EntryID
	})
	out := make([]QueuePlacement, len(rows))
	for i, r := range rows {
		out[i] = r.p
	}
	return out
}

// compareAttempts orders by fewer attempts, then oldest last attempt (none first).
func compareAttempts(a, b QueueInput) int {
	if a.Attempts != b.Attempts {
		if a.Attempts < b.Attempts {
			return -1
		}
		return 1
	}
	switch {
	case a.LastAttemptAt == nil && b.LastAttemptAt == nil:
		return 0
	case a.LastAttemptAt == nil:
		return -1
	case b.LastAttemptAt == nil:
		return 1
	case a.LastAttemptAt.Before(*b.LastAttemptAt):
		return -1
	case b.LastAttemptAt.Before(*a.LastAttemptAt):
		return 1
	}
	return 0
}

// AttemptDefault is the suggested entry status and next action after an outcome.
type AttemptDefault struct {
	Status       string     `json:"status"`
	NextActionAt *time.Time `json:"next_action_at"`
}

// busyRetry is how long to wait before calling a busy line again.
const busyRetry = 15 * time.Minute

// DefaultForOutcome returns the defaults of plan section 7.3:
//
//   - no_answer / line_closed: status no_answer, next phone window;
//   - busy: status no_answer, again in 15 minutes if the window is still open, else
//     the next window;
//   - voicemail_left: status awaiting_reply, first reachable time a day later;
//   - sent: status awaiting_reply, now + followupDays;
//   - reached: status callback, first reachable time a day later (the user picks the
//     real result: appointment, waitlist, declined, ...);
//   - wrong_number, bounced, reply_received: status unchanged, no next action.
func DefaultForOutcome(outcome, current string, hours []Hours, loc *time.Location, now time.Time, followupDays int) AttemptDefault {
	dayLater := func() *time.Time {
		t := now.Add(24 * time.Hour)
		if n := nextReachable(hours, loc, t); n != nil {
			return n
		}
		return &t
	}
	switch outcome {
	case "no_answer", "line_closed":
		return AttemptDefault{Status: StatusNoAnswer, NextActionAt: nextWindowStart(hours, loc, now)}
	case "busy":
		retry := now.Add(busyRetry)
		reach, closes, _ := Reachability(hours, loc, now)
		if reach == nil || (*reach && closes != nil && retry.Before(*closes)) {
			return AttemptDefault{Status: StatusNoAnswer, NextActionAt: &retry}
		}
		return AttemptDefault{Status: StatusNoAnswer, NextActionAt: nextWindowStart(hours, loc, now)}
	case "voicemail_left":
		return AttemptDefault{Status: StatusAwaitingReply, NextActionAt: dayLater()}
	case "sent":
		if followupDays <= 0 {
			followupDays = 5
		}
		t := now.AddDate(0, 0, followupDays)
		return AttemptDefault{Status: StatusAwaitingReply, NextActionAt: &t}
	case "reached":
		return AttemptDefault{Status: StatusCallback, NextActionAt: dayLater()}
	}
	return AttemptDefault{Status: current}
}

// isFinal reports statuses that end the work on an entry (no next action).
func isFinal(status string) bool {
	return status == StatusAppointment || status == StatusDeclined || status == StatusNotSuitable
}
