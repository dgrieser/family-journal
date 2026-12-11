package calendar

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	ics "github.com/arran4/golang-ical"
	"github.com/teambition/rrule-go"
)

const (
	icsLocal = "20060102T150405"
	icsDate  = "20060102"
	icsUTC   = "20060102T150405Z"
	// maxImportEvents caps the number of events read from one file.
	maxImportEvents = 5000
)

func eventUID(id int64) string { return fmt.Sprintf("event-%d@family-journal", id) }

// buildICS renders events as an iCalendar file. Series keep their RRULE (in the zone they
// repeat in, with a VTIMEZONE); cancelled occurrences become EXDATE and changed
// occurrences become separate VEVENTs with RECURRENCE-ID.
func buildICS(name string, events []Event, excs map[int64][]Exception, loc *time.Location, now time.Time) string {
	cal := ics.NewCalendar()
	cal.SetProductId("-//Family Journal//Calendar//DE")
	cal.SetMethod(ics.MethodPublish)
	cal.SetXWRCalName(name)
	cal.SetXWRTimezone(loc.String())
	cal.SetRefreshInterval("PT1H")
	// One VTIMEZONE per zone that a timed series repeats in (family or source zone).
	minYear := map[string]int{}
	zones := map[string]*time.Location{}
	for i := range events {
		ev := &events[i]
		z := ev.zone(loc)
		if ev.IsSeries() && !ev.AllDay && !isUTC(z) {
			if y := ev.StartsAt.In(z).Year(); minYear[z.String()] == 0 || y < minYear[z.String()] {
				minYear[z.String()] = y
				zones[z.String()] = z
			}
		}
	}
	names := make([]string, 0, len(zones))
	for n := range zones {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		cal.AddVTimezone(buildVTimezone(zones[n], minYear[n], now.Year()+10))
	}
	for i := range events {
		ev := &events[i]
		series := ev.IsSeries()
		z := ev.zone(loc)
		useTZ := !isUTC(z)
		ve := cal.AddEvent(eventUID(ev.ID))
		ve.SetDtStampTime(ev.UpdatedAt)
		ve.SetCreatedTime(ev.CreatedAt)
		ve.SetModifiedAt(ev.UpdatedAt)
		setText(ve, ev.Title, ev.Description, ev.Location)
		if ev.Category != nil {
			ve.SetProperty(ics.ComponentPropertyCategories, *ev.Category)
		}
		if ev.Visibility == "private" {
			ve.SetClass(ics.ClassificationPrivate)
		}
		setTimes(&ve.ComponentBase, ev.StartsAt, ev.EndsAt, ev.AllDay, series && useTZ, z)
		if !series {
			continue
		}
		ve.AddRrule(exportRule(*ev.RRule, ev.AllDay, z))
		for _, exc := range excs[ev.ID] {
			if exc.Cancelled {
				ve.AddExdate(timeValue(exc.OriginalStart, ev.AllDay, useTZ, z), paramsOf(ev.AllDay, useTZ, z)...)
				continue
			}
			ov := cal.AddEvent(eventUID(ev.ID))
			if ev.Visibility == "private" {
				ov.SetClass(ics.ClassificationPrivate)
			}
			ov.SetDtStampTime(ev.UpdatedAt)
			ov.SetProperty(ics.ComponentPropertyRecurrenceId, timeValue(exc.OriginalStart, ev.AllDay, useTZ, z), paramsOf(ev.AllDay, useTZ, z)...)
			title, desc, place := ev.Title, ev.Description, ev.Location
			if exc.Title != nil {
				title = *exc.Title
			}
			if exc.Description != nil {
				desc = exc.Description
			}
			if exc.Location != nil {
				place = exc.Location
			}
			setText(ov, title, desc, place)
			start, end := exc.OriginalStart, occurrenceEnd(ev, exc.OriginalStart, loc)
			if exc.StartsAt != nil {
				start = *exc.StartsAt
			}
			if exc.EndsAt != nil {
				end = *exc.EndsAt
			}
			setTimes(&ov.ComponentBase, start, end, ev.AllDay, useTZ, z)
		}
	}
	return cal.Serialize()
}

func isUTC(loc *time.Location) bool { return loc == time.UTC || loc.String() == "UTC" }

func setText(ve *ics.VEvent, title string, desc, place *string) {
	ve.SetSummary(title)
	if desc != nil {
		ve.SetDescription(*desc)
	}
	if place != nil {
		ve.SetLocation(*place)
	}
}

func timeValue(t time.Time, allDay, useTZ bool, loc *time.Location) string {
	switch {
	case allDay:
		return t.In(loc).Format(icsDate)
	case useTZ:
		return t.In(loc).Format(icsLocal)
	default:
		return t.UTC().Format(icsUTC)
	}
}

func paramsOf(allDay, useTZ bool, loc *time.Location) []ics.PropertyParameter {
	switch {
	case allDay:
		return []ics.PropertyParameter{ics.WithValue(string(ics.ValueDataTypeDate))}
	case useTZ:
		return []ics.PropertyParameter{ics.WithTZID(loc.String())}
	}
	return nil
}

func setTimes(cb *ics.ComponentBase, start, end time.Time, allDay, useTZ bool, loc *time.Location) {
	cb.SetProperty(ics.ComponentPropertyDtStart, timeValue(start, allDay, useTZ, loc), paramsOf(allDay, useTZ, loc)...)
	cb.SetProperty(ics.ComponentPropertyDtEnd, timeValue(end, allDay, useTZ, loc), paramsOf(allDay, useTZ, loc)...)
}

// exportRule converts UNTIL to a date for all-day series (RFC 5545 requires the value
// type of DTSTART).
func exportRule(rr string, allDay bool, loc *time.Location) string {
	if !allDay {
		return rr
	}
	opt, err := rrule.StrToROption(rr)
	if err != nil || opt.Until.IsZero() {
		return rr
	}
	until := opt.Until.In(loc).Format(icsDate)
	opt.Until = time.Time{}
	return opt.RRuleString() + ";UNTIL=" + until
}

// buildVTimezone describes loc with one observance per offset change between the years.
func buildVTimezone(loc *time.Location, fromYear, toYear int) *ics.VTimezone {
	tz := ics.NewTimezone(loc.String())
	start := time.Date(fromYear, 1, 1, 0, 0, 0, 0, loc)
	end := time.Date(toYear+1, 1, 1, 0, 0, 0, 0, loc)
	name, off := start.Zone()
	addObservance(tz, start.IsDST(), start.Format(icsLocal), off, off, name)
	for t := start; t.Before(end); {
		next := t.Add(24 * time.Hour)
		if _, o := next.Zone(); o != off {
			lo, hi := t, next
			for hi.Sub(lo) > time.Second {
				mid := lo.Add(hi.Sub(lo) / 2)
				if _, om := mid.Zone(); om == off {
					lo = mid
				} else {
					hi = mid
				}
			}
			n, o := hi.Zone()
			wall := hi.In(time.FixedZone("", off)).Format(icsLocal)
			addObservance(tz, hi.IsDST(), wall, off, o, n)
			off = o
		}
		t = next
	}
	return tz
}

func addObservance(tz *ics.VTimezone, dst bool, start string, from, to int, name string) {
	cb := ics.ComponentBase{}
	cb.SetProperty(ics.ComponentPropertyDtStart, start)
	cb.SetProperty(ics.ComponentProperty(ics.PropertyTzoffsetfrom), utcOffset(from))
	cb.SetProperty(ics.ComponentProperty(ics.PropertyTzoffsetto), utcOffset(to))
	if name != "" {
		cb.SetProperty(ics.ComponentProperty(ics.PropertyTzname), name)
	}
	if dst {
		tz.Components = append(tz.Components, &ics.Daylight{ComponentBase: cb})
	} else {
		tz.Components = append(tz.Components, &ics.Standard{ComponentBase: cb})
	}
}

func utcOffset(sec int) string {
	sign := "+"
	if sec < 0 {
		sign = "-"
		sec = -sec
	}
	return fmt.Sprintf("%s%02d%02d", sign, sec/3600, (sec%3600)/60)
}

// importedEvent is one VEVENT read from a file, with its exceptions.
type importedEvent struct {
	UID        string
	Data       eventData
	Exceptions []Exception
}

// parseICS reads the events of an iCalendar file. Floating times are read in loc.
// Overrides (RECURRENCE-ID) are attached to their series as exceptions.
func parseICS(data []byte, loc *time.Location) ([]importedEvent, int, error) {
	cal, err := ics.ParseCalendar(bytes.NewReader(data))
	if err != nil {
		return nil, 0, fmt.Errorf("invalid calendar file: %w", err)
	}
	var masters []importedEvent
	index := map[string]int{}
	type override struct {
		uid       string
		original  time.Time
		cancelled bool
		data      eventData
	}
	var overrides []override
	skipped := 0
	events := cal.Events()
	// RANGE=THISANDFUTURE overrides change all later occurrences, which this
	// import cannot represent: skip the whole series like other unsupported rules.
	unsupported := map[string]bool{}
	for _, ve := range events {
		rid := ve.GetProperty(ics.ComponentPropertyRecurrenceId)
		if rid == nil {
			continue
		}
		for name := range rid.ICalParameters {
			if strings.EqualFold(name, string(ics.ParameterRange)) {
				if uid := propValue(&ve.ComponentBase, ics.ComponentPropertyUniqueId); uid != "" {
					unsupported[uid] = true
				}
			}
		}
	}
	for _, ve := range events {
		if unsupported[propValue(&ve.ComponentBase, ics.ComponentPropertyUniqueId)] {
			skipped++
			continue
		}
		// A time in a zone this server does not know would be read as floating time and
		// land in the family zone at the wrong hour: skip such an event instead.
		if unknownZone(ve) {
			skipped++
			continue
		}
		uid := propValue(&ve.ComponentBase, ics.ComponentPropertyUniqueId)
		status := strings.ToUpper(propValue(&ve.ComponentBase, ics.ComponentPropertyStatus))
		if rid := ve.GetProperty(ics.ComponentPropertyRecurrenceId); rid != nil {
			orig, _, err := parseICSTime(rid.Value, rid.ICalParameters, loc)
			if err != nil || uid == "" {
				skipped++
				continue
			}
			// A cancelled override only needs its recurrence ID; it may lack DTSTART.
			if status == "CANCELLED" {
				overrides = append(overrides, override{uid: uid, original: orig, cancelled: true})
				continue
			}
			d, err := readEventData(&ve.ComponentBase, loc)
			if err != nil {
				skipped++
				continue
			}
			// An empty DESCRIPTION/LOCATION in an override clears the series value; keep
			// it as "" so it does not inherit from the master again.
			empty := ""
			if p := ve.GetProperty(ics.ComponentPropertyDescription); p != nil && strings.TrimSpace(p.Value) == "" {
				d.Description = &empty
			}
			if p := ve.GetProperty(ics.ComponentPropertyLocation); p != nil && strings.TrimSpace(p.Value) == "" {
				d.Location = &empty
			}
			overrides = append(overrides, override{uid: uid, original: orig, data: *d})
			continue
		}
		// A cancelled version of a series removes the version read before; a cancelled
		// event without an earlier version is not imported.
		if status == "CANCELLED" {
			if i, ok := index[uid]; ok && uid != "" {
				masters = append(masters[:i], masters[i+1:]...)
				delete(index, uid)
				for j := i; j < len(masters); j++ {
					if masters[j].UID != "" {
						index[masters[j].UID] = j
					}
				}
			} else {
				skipped++
			}
			continue
		}
		// The limit applies to new masters only; overrides (above) and later versions of
		// an accepted UID are still read, so cancellations after the last master apply.
		if _, known := index[uid]; len(masters) >= maxImportEvents && (uid == "" || !known) {
			skipped++
			continue
		}
		d, err := readEventData(&ve.ComponentBase, loc)
		if err != nil {
			skipped++
			continue
		}
		ev := importedEvent{UID: uid, Data: *d}
		if d.RRule != nil {
			for _, p := range ve.GetProperties(ics.ComponentPropertyExdate) {
				for _, v := range strings.Split(p.Value, ",") {
					t, _, err := parseICSTime(strings.TrimSpace(v), p.ICalParameters, loc)
					if err == nil {
						ev.Exceptions = append(ev.Exceptions, Exception{OriginalStart: t, Cancelled: true})
					}
				}
			}
		}
		if uid != "" {
			if i, ok := index[uid]; ok {
				masters[i] = ev
				continue
			}
			index[uid] = len(masters)
		}
		masters = append(masters, ev)
	}
	for _, o := range overrides {
		i, ok := index[o.uid]
		if !ok || masters[i].Data.RRule == nil {
			skipped++
			continue
		}
		exc := Exception{OriginalStart: o.original.UTC(), Cancelled: o.cancelled}
		// A private occurrence of a visible series becomes its own private event, so
		// the family does not read it through the series.
		if !o.cancelled && o.data.Visibility == "private" && masters[i].Data.Visibility != "private" {
			exc.Cancelled = true
			masters[i].Exceptions = append(masters[i].Exceptions, exc)
			if len(masters) >= maxImportEvents {
				skipped++
				continue
			}
			d := o.data
			d.RRule, d.RRuleTZ = nil, nil
			if d.Title == "" {
				d.Title = masters[i].Data.Title
			}
			if d.Description == nil {
				d.Description = masters[i].Data.Description
			}
			if d.Location == nil {
				d.Location = masters[i].Data.Location
			}
			if d.Category == nil {
				d.Category = masters[i].Data.Category
			}
			uid := o.uid + "\x00" + o.original.UTC().Format(icsUTC)
			masters = append(masters, importedEvent{UID: uid, Data: d})
			continue
		}
		if !o.cancelled {
			if o.data.Title != "" {
				title := o.data.Title
				exc.Title = &title
			}
			start, end := o.data.Start, o.data.End
			exc.Description, exc.Location = o.data.Description, o.data.Location
			exc.StartsAt, exc.EndsAt = &start, &end
		}
		masters[i].Exceptions = append(masters[i].Exceptions, exc)
	}
	return masters, skipped, nil
}

func propValue(cb *ics.ComponentBase, p ics.ComponentProperty) string {
	if prop := cb.GetProperty(p); prop != nil {
		return strings.TrimSpace(prop.Value)
	}
	return ""
}

// readEventData maps one VEVENT to validated event data. An unsupported RRULE turns the
// event into a single event.
func readEventData(cb *ics.ComponentBase, loc *time.Location) (*eventData, error) {
	sp := cb.GetProperty(ics.ComponentPropertyDtStart)
	if sp == nil {
		return nil, errors.New("missing DTSTART")
	}
	start, allDay, err := parseICSTime(sp.Value, sp.ICalParameters, loc)
	if err != nil {
		return nil, err
	}
	var end time.Time
	if ep := cb.GetProperty(ics.ComponentPropertyDtEnd); ep != nil {
		if end, _, err = parseICSTime(ep.Value, ep.ICalParameters, loc); err != nil {
			return nil, err
		}
	} else if dur := propValue(cb, ics.ComponentPropertyDuration); dur != "" {
		days, d, err := parseDuration(dur)
		if err != nil {
			return nil, err
		}
		// Calendar days count in the DTSTART zone (UTC for "Z", the TZID, else the family zone).
		zone := loc
		if strings.HasSuffix(strings.TrimSpace(sp.Value), "Z") {
			zone = time.UTC
		} else if z := tzidZone(sp.ICalParameters); z != nil && !allDay {
			zone = z
		}
		l := start.In(zone)
		end = time.Date(l.Year(), l.Month(), l.Day()+days, l.Hour(), l.Minute(), l.Second(), 0, zone).Add(d).UTC()
	} else if allDay {
		l := start.In(loc)
		end = time.Date(l.Year(), l.Month(), l.Day()+1, 0, 0, 0, 0, loc).UTC()
	} else {
		end = start
	}
	if !end.After(start) {
		if allDay {
			l := start.In(loc)
			end = time.Date(l.Year(), l.Month(), l.Day()+1, 0, 0, 0, 0, loc).UTC()
		} else {
			end = start
		}
	}
	if end.Sub(start) > maxEventLength {
		return nil, errors.New("event too long")
	}
	title := strings.TrimSpace(propValue(cb, ics.ComponentPropertySummary))
	// An override (RECURRENCE-ID) without SUMMARY keeps an empty title, so it
	// inherits the series title; an explicitly empty SUMMARY gets the placeholder.
	if title == "" && (cb.GetProperty(ics.ComponentPropertyRecurrenceId) == nil || cb.GetProperty(ics.ComponentPropertySummary) != nil) {
		title = "–"
	}
	d := &eventData{Title: truncate(title, 255), Start: start, End: end, AllDay: allDay, Visibility: "family", PersonIDs: []int64{}, UserIDs: []int64{}, Reminders: []int{}}
	if v := propValue(cb, ics.ComponentPropertyDescription); v != "" {
		d.Description = trimPtr(&v, maxDescription)
	}
	if v := propValue(cb, ics.ComponentPropertyLocation); v != "" {
		d.Location = trimPtr(&v, 500)
	}
	if v := propValue(cb, ics.ComponentPropertyCategories); v != "" {
		first := strings.TrimSpace(strings.Split(v, ",")[0])
		d.Category = trimPtr(&first, 60)
	}
	// CONFIDENTIAL is at least as restricted as PRIVATE; both stay with the owner.
	if class := propValue(cb, ics.ComponentPropertyClass); strings.EqualFold(class, "PRIVATE") || strings.EqualFold(class, "CONFIDENTIAL") {
		d.Visibility = "private"
	}
	// Extra dates (RDATE) are not supported; like an unsupported RRULE the event is
	// skipped instead of silently losing occurrences.
	if cb.GetProperty(ics.ComponentPropertyRdate) != nil {
		return nil, errors.New("unsupported RDATE")
	}
	if rr := propValue(cb, ics.ComponentPropertyRrule); rr != "" {
		// A timed series repeats in the zone of its DTSTART (UTC or TZID), even when it
		// equals the family timezone today; floating times and all-day series repeat in
		// the family timezone.
		ruleLoc := loc
		if !allDay {
			if z := sourceZone(sp.Value, sp.ICalParameters); z != nil {
				ruleLoc = z
				name := z.String()
				d.RRuleTZ = &name
			}
		}
		// An unsupported rule skips the event: importing only its first occurrence would
		// silently turn the series into a single event.
		norm, err := normalizeRRule(rr, start, ruleLoc)
		if err != nil {
			return nil, err
		}
		d.RRule = &norm
	}
	return d, nil
}

// parseICSTime reads a DATE or DATE-TIME value. It reports whether the value is a date.
func parseICSTime(v string, params map[string][]string, loc *time.Location) (time.Time, bool, error) {
	v = strings.TrimSpace(v)
	isDate := len(v) == 8
	if vals, ok := params[string(ics.ParameterValue)]; ok && len(vals) > 0 && strings.EqualFold(vals[0], "DATE") {
		isDate = true
	}
	if isDate {
		if len(v) < 8 {
			return time.Time{}, false, fmt.Errorf("invalid date %q", v)
		}
		t, err := time.ParseInLocation(icsDate, v[:8], loc)
		return t.UTC(), true, err
	}
	if strings.HasSuffix(v, "Z") {
		t, err := time.Parse(icsUTC, v)
		return t.UTC(), false, err
	}
	tl := loc
	if l := tzidZone(params); l != nil {
		tl = l
	}
	t, err := time.ParseInLocation(icsLocal, v, tl)
	return t.UTC(), false, err
}

// tzidZone resolves the TZID parameter (IANA or Windows name); nil if absent or unknown.
// unknownZone reports whether a time property of the event names a TZID that is
// neither an IANA nor a Windows zone name.
func unknownZone(ve *ics.VEvent) bool {
	for _, prop := range ve.Properties {
		switch ics.ComponentProperty(prop.IANAToken) {
		case ics.ComponentPropertyDtStart, ics.ComponentPropertyDtEnd, ics.ComponentPropertyRecurrenceId, ics.ComponentPropertyExdate:
			if tz := prop.ICalParameters[string(ics.ParameterTzid)]; len(tz) > 0 && tzidZone(prop.ICalParameters) == nil {
				return true
			}
		}
	}
	return false
}

func tzidZone(params map[string][]string) *time.Location {
	tz, ok := params[string(ics.ParameterTzid)]
	if !ok || len(tz) == 0 {
		return nil
	}
	name := strings.Trim(tz[0], `"`)
	if l := loadZone(name); l != nil {
		return l
	}
	return ics.WindowsTimezoneToIANA(name)
}

// sourceZone returns the zone a DATE-TIME value is defined in: UTC for "Z" values, the
// TZID zone, or nil for floating times.
func sourceZone(v string, params map[string][]string) *time.Location {
	if strings.HasSuffix(strings.TrimSpace(v), "Z") {
		return time.UTC
	}
	return tzidZone(params)
}

var durationPattern = regexp.MustCompile(`^([+-])?P(?:(\d+)W)?(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?)?$`)

// parseDuration reads an RFC 5545 duration into calendar days and a clock duration.
func parseDuration(v string) (int, time.Duration, error) {
	m := durationPattern.FindStringSubmatch(strings.ToUpper(strings.TrimSpace(v)))
	if m == nil || m[1] == "-" {
		return 0, 0, fmt.Errorf("invalid duration %q", v)
	}
	n := func(s string) int {
		x, _ := strconv.Atoi(s)
		return x
	}
	days := n(m[2])*7 + n(m[3])
	d := time.Duration(n(m[4]))*time.Hour + time.Duration(n(m[5]))*time.Minute + time.Duration(n(m[6]))*time.Second
	return days, d, nil
}
