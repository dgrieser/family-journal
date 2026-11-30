package calendar

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/teambition/rrule-go"
)

const (
	// maxCount and maxInterval keep series within sensible bounds.
	maxCount    = 5000
	maxInterval = 1000
)

var untilDateOnly = regexp.MustCompile(`(^|;)UNTIL=(\d{8})(;|$)`)

// normalizeRRule validates an RRULE (without DTSTART) for a series that starts at start
// and returns its canonical form. A date-only UNTIL means "until the end of that day" in
// loc; UNTIL is always stored in UTC. Only DAILY or less frequent rules are allowed.
func normalizeRRule(raw string, start time.Time, loc *time.Location) (string, error) {
	s := strings.ToUpper(strings.TrimSpace(raw))
	s = strings.TrimPrefix(s, "RRULE:")
	if s == "" {
		return "", nil
	}
	if strings.ContainsAny(s, "\r\n") || strings.Contains(s, "DTSTART") {
		return "", errors.New("rrule must not contain DTSTART")
	}
	opt, err := rrule.StrToROptionInLocation(s, loc)
	if err != nil {
		return "", fmt.Errorf("invalid rrule: %w", err)
	}
	if m := untilDateOnly.FindStringSubmatch(s); m != nil {
		d, err := time.ParseInLocation("20060102", m[2], loc)
		if err != nil {
			return "", fmt.Errorf("invalid rrule: %w", err)
		}
		opt.Until = time.Date(d.Year(), d.Month(), d.Day(), 23, 59, 59, 0, loc)
	}
	switch opt.Freq {
	case rrule.YEARLY, rrule.MONTHLY, rrule.WEEKLY, rrule.DAILY:
	default:
		return "", errors.New("rrule frequency must be DAILY, WEEKLY, MONTHLY or YEARLY")
	}
	if opt.Interval < 0 || opt.Interval > maxInterval {
		return "", errors.New("rrule interval out of range")
	}
	if opt.Count < 0 || opt.Count > maxCount {
		return "", errors.New("rrule count out of range")
	}
	if opt.Count > 0 && !opt.Until.IsZero() {
		return "", errors.New("rrule must not have both COUNT and UNTIL")
	}
	if len(opt.Byhour) > 0 || len(opt.Byminute) > 0 || len(opt.Bysecond) > 0 {
		return "", errors.New("rrule must not use BYHOUR, BYMINUTE or BYSECOND")
	}
	if !opt.Until.IsZero() {
		opt.Until = opt.Until.UTC()
		if opt.Until.Before(start) {
			return "", errors.New("rrule ends before the event starts")
		}
	}
	opt.Dtstart = start.In(loc)
	r, err := rrule.NewRRule(*opt)
	if err != nil {
		return "", fmt.Errorf("invalid rrule: %w", err)
	}
	if r.After(start.Add(-time.Second), true).IsZero() {
		return "", errors.New("rrule has no occurrences")
	}
	opt.Dtstart = time.Time{}
	return opt.RRuleString(), nil
}

// parseRule builds the rule of a stored RRULE with the series start (in the family timezone).
func parseRule(rr string, dtstart time.Time) (*rrule.RRule, error) {
	opt, err := rrule.StrToROption(rr)
	if err != nil {
		return nil, err
	}
	opt.Dtstart = dtstart
	return rrule.NewRRule(*opt)
}

// setUntil ends a stored rule at until (inclusive) and drops COUNT.
func setUntil(rr string, until time.Time) (string, error) {
	opt, err := rrule.StrToROption(rr)
	if err != nil {
		return "", err
	}
	opt.Count = 0
	opt.Until = until.UTC()
	return opt.RRuleString(), nil
}

// ruleCount returns COUNT of a stored rule (0 if none).
func ruleCount(rr string) int {
	opt, err := rrule.StrToROption(rr)
	if err != nil {
		return 0
	}
	return opt.Count
}

// withCount replaces COUNT of a stored rule.
func withCount(rr string, count int) (string, error) {
	opt, err := rrule.StrToROption(rr)
	if err != nil {
		return "", err
	}
	opt.Count = count
	return opt.RRuleString(), nil
}

// dayDiff returns the number of calendar days from a to b (both read in their own location).
func dayDiff(a, b time.Time) int {
	da := time.Date(a.Year(), a.Month(), a.Day(), 0, 0, 0, 0, time.UTC)
	db := time.Date(b.Year(), b.Month(), b.Day(), 0, 0, 0, 0, time.UTC)
	return int(db.Sub(da).Hours() / 24)
}

// occurrenceEnd returns the end of an occurrence starting at start. All-day events keep
// their number of days (a day can have 23 or 25 hours); timed events keep their duration.
func occurrenceEnd(ev *Event, start time.Time, loc *time.Location) time.Time {
	loc = ev.zone(loc)
	if ev.AllDay {
		days := dayDiff(ev.StartsAt.In(loc), ev.EndsAt.In(loc))
		s := start.In(loc)
		return time.Date(s.Year(), s.Month(), s.Day()+days, 0, 0, 0, 0, loc).UTC()
	}
	return start.Add(ev.EndsAt.Sub(ev.StartsAt)).UTC()
}

// occurrence is one expanded appearance of an event.
type occurrence struct {
	Original time.Time // start without exception (key for exceptions), UTC
	Start    time.Time
	End      time.Time
	Exc      *Exception
}

func overlaps(start, end, from, to time.Time) bool {
	if !start.Before(to) {
		return false
	}
	if end.After(from) {
		return true
	}
	// Zero-length events count when they start inside the window.
	return !end.After(start) && !start.Before(from)
}

func excKey(t time.Time) int64 { return t.UTC().Unix() }

// expandEvent returns the occurrences of ev that overlap [from, to), with exceptions
// applied, sorted by start.
func expandEvent(ev *Event, excs []Exception, from, to time.Time, loc *time.Location) ([]occurrence, error) {
	loc = ev.zone(loc)
	if !ev.IsSeries() {
		if overlaps(ev.StartsAt, ev.EndsAt, from, to) {
			return []occurrence{{Original: ev.StartsAt.UTC(), Start: ev.StartsAt.UTC(), End: ev.EndsAt.UTC()}}, nil
		}
		return nil, nil
	}
	rule, err := parseRule(*ev.RRule, ev.StartsAt.In(loc))
	if err != nil {
		return nil, fmt.Errorf("event %d: %w", ev.ID, err)
	}
	byKey := make(map[int64]*Exception, len(excs))
	for i := range excs {
		byKey[excKey(excs[i].OriginalStart)] = &excs[i]
	}
	span := ev.EndsAt.Sub(ev.StartsAt)
	if ev.AllDay {
		span += 2 * time.Hour // DST days can be longer than 24 hours
	}
	seen := map[int64]bool{}
	var out []occurrence
	for _, t := range rule.Between(from.Add(-span-time.Second), to, true) {
		o := occurrence{Original: t.UTC(), Start: t.UTC(), End: occurrenceEnd(ev, t, loc)}
		seen[excKey(t)] = true
		if exc := byKey[excKey(t)]; exc != nil {
			if exc.Cancelled {
				continue
			}
			o = applyException(o, exc)
		}
		if overlaps(o.Start, o.End, from, to) {
			out = append(out, o)
		}
	}
	// Occurrences moved into the window from outside.
	for i := range excs {
		exc := &excs[i]
		if exc.Cancelled || exc.StartsAt == nil || seen[excKey(exc.OriginalStart)] {
			continue
		}
		o := occurrence{Original: exc.OriginalStart.UTC(), Start: exc.OriginalStart.UTC(), End: occurrenceEnd(ev, exc.OriginalStart, loc)}
		o = applyException(o, exc)
		if overlaps(o.Start, o.End, from, to) && isRuleOccurrence(rule, exc.OriginalStart) {
			out = append(out, o)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}

func applyException(o occurrence, exc *Exception) occurrence {
	o.Exc = exc
	if exc.StartsAt != nil {
		o.Start = exc.StartsAt.UTC()
	}
	if exc.EndsAt != nil {
		o.End = exc.EndsAt.UTC()
	}
	return o
}

func isRuleOccurrence(rule *rrule.RRule, t time.Time) bool {
	for _, x := range rule.Between(t.Add(-time.Second), t.Add(time.Second), true) {
		if x.Equal(t) {
			return true
		}
	}
	return false
}

// isOccurrence reports whether t is the original start of an occurrence of ev.
func isOccurrence(ev *Event, t time.Time, loc *time.Location) bool {
	loc = ev.zone(loc)
	if !ev.IsSeries() {
		return t.Equal(ev.StartsAt)
	}
	rule, err := parseRule(*ev.RRule, ev.StartsAt.In(loc))
	if err != nil {
		return false
	}
	return isRuleOccurrence(rule, t)
}

// nextOccurrence returns the first actual occurrence of ev that starts at or after t,
// with exceptions applied: cancelled occurrences are skipped and moved ones count at
// their new start. ok is false when the series has no such occurrence.
func nextOccurrence(ev *Event, excs []Exception, t time.Time, loc *time.Location) (occurrence, bool) {
	loc = ev.zone(loc)
	if !ev.IsSeries() {
		return occurrence{Original: ev.StartsAt.UTC(), Start: ev.StartsAt.UTC(), End: ev.EndsAt.UTC()}, true
	}
	rule, err := parseRule(*ev.RRule, ev.StartsAt.In(loc))
	if err != nil {
		return occurrence{}, false
	}
	byKey := make(map[int64]*Exception, len(excs))
	for i := range excs {
		byKey[excKey(excs[i].OriginalStart)] = &excs[i]
	}
	var best occurrence
	found := false
	// The first regular occurrence without an exception.
	cur, inc := t, true
	for i := 0; i < maxCount+len(excs); i++ {
		n := rule.After(cur, inc)
		if n.IsZero() {
			break
		}
		if byKey[excKey(n)] == nil {
			best = occurrence{Original: n.UTC(), Start: n.UTC(), End: occurrenceEnd(ev, n, loc)}
			found = true
			break
		}
		cur, inc = n, false
	}
	// Moved occurrences (from any original date) that now start at or after t.
	for i := range excs {
		exc := &excs[i]
		if exc.Cancelled {
			continue
		}
		o := applyException(occurrence{Original: exc.OriginalStart.UTC(), Start: exc.OriginalStart.UTC(), End: occurrenceEnd(ev, exc.OriginalStart, loc)}, exc)
		if o.Start.Before(t) || (found && !o.Start.Before(best.Start)) || !isRuleOccurrence(rule, exc.OriginalStart) {
			continue
		}
		best, found = o, true
	}
	return best, found
}

// countBefore returns the number of occurrences of ev before t.
func countBefore(ev *Event, t time.Time, loc *time.Location) int {
	loc = ev.zone(loc)
	rule, err := parseRule(*ev.RRule, ev.StartsAt.In(loc))
	if err != nil {
		return 0
	}
	return len(rule.Between(ev.StartsAt.Add(-time.Second), t, false))
}

// shiftLocal moves t by the same calendar-day and wall-clock change that turned
// oldRef into newRef (all read in loc). It keeps wall-clock times across DST changes.
func shiftLocal(t, oldRef, newRef time.Time, loc *time.Location) time.Time {
	o, n, l := oldRef.In(loc), newRef.In(loc), t.In(loc)
	return time.Date(l.Year(), l.Month(), l.Day()+dayDiff(o, n),
		l.Hour()+n.Hour()-o.Hour(), l.Minute()+n.Minute()-o.Minute(), l.Second()+n.Second()-o.Second(), 0, loc).UTC()
}
