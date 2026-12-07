package timetable

import (
	"bytes"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"time"

	"familyjournal/backend/internal/httpx"

	ics "github.com/arran4/golang-ical"
)

// Preview is an imported weekly pattern that the client edits and then saves with
// the normal create endpoint.
type Preview struct {
	Source            string   `json:"source"` // webuntis_json | webuntis_ics | image
	Name              string   `json:"name"`
	WeekMode          string   `json:"week_mode"`
	ABReferenceMonday *string  `json:"ab_reference_monday"`
	Lessons           []Lesson `json:"lessons"`
	Weeks             int      `json:"weeks"`   // calendar weeks found in the file
	Skipped           int      `json:"skipped"` // cancelled, additional or all-day entries
}

// The structs below mirror the JSON written by `webuntis tt -o json` of web-untis-cli
// (internal/webuntis/timetable.go: Timetable, TimetableDay, Lesson, Element, TimeUnit).
type wuElement struct {
	Name     string `json:"name"`
	LongName string `json:"longName"`
	Status   string `json:"status"`
	Removed  string `json:"removed"`
}

type wuLesson struct {
	Start        time.Time   `json:"start"`
	End          time.Time   `json:"end"`
	Type         string      `json:"type"`
	Status       string      `json:"status"`
	StatusDetail string      `json:"statusDetail"`
	Name         string      `json:"name"`
	Subjects     []wuElement `json:"subjects"`
	Teachers     []wuElement `json:"teachers"`
	Rooms        []wuElement `json:"rooms"`
	Color        string      `json:"color"`
	AllDay       bool        `json:"allDay"`
}

type wuDay struct {
	Lessons []wuLesson `json:"lessons"`
}

type wuResource struct {
	ShortName   string `json:"shortName"`
	LongName    string `json:"longName"`
	DisplayName string `json:"displayName"`
}

type wuTimeUnit struct {
	UnitOfDay int `json:"unitOfDay"`
	StartTime int `json:"startTime"` // HHMM as integer, e.g. 745
	EndTime   int `json:"endTime"`
}

type wuTimetable struct {
	Resource wuResource   `json:"resource"`
	Days     []wuDay      `json:"days"`
	TimeGrid []wuTimeUnit `json:"timeGrid"`
}

// occurrence is one lesson on a concrete date.
type occurrence struct {
	date        time.Time // local date (midnight UTC)
	starts      string
	ends        string
	subject     string
	subjectLong string
	teacher     string
	room        string
	color       string
}

// ParseWebUntis reads a web-untis-cli export (JSON from `webuntis tt --regular -o json`
// or ICS from `webuntis tt -o ics`) and builds the weekly pattern. Times are converted
// to loc (the family timezone).
func ParseWebUntis(data []byte, loc *time.Location) (*Preview, error) {
	data = bytes.TrimPrefix(bytes.TrimSpace(data), []byte("\xef\xbb\xbf"))
	switch {
	case len(data) > 0 && data[0] == '{':
		return parseJSON(data, loc)
	case bytes.Contains(data[:min(len(data), 512)], []byte("BEGIN:VCALENDAR")):
		return parseICS(data, loc)
	}
	return nil, httpx.Invalid("unknown file format: expected WebUntis JSON or ICS")
}

func parseJSON(data []byte, loc *time.Location) (*Preview, error) {
	var tt wuTimetable
	if err := json.Unmarshal(data, &tt); err != nil {
		return nil, httpx.Invalid("invalid WebUntis JSON")
	}
	grid := map[string]int{}
	for _, u := range tt.TimeGrid {
		grid[hhmmFromInt(u.StartTime)] = u.UnitOfDay
	}
	var occ []occurrence
	skipped := 0
	for _, d := range tt.Days {
		for _, l := range d.Lessons {
			if l.AllDay || cancelled(l.Status+" "+l.StatusDetail) || extra(l) {
				skipped++
				continue
			}
			subject := labels(l.Subjects, false)
			if subject == "" {
				subject = l.Name
			}
			if subject == "" {
				skipped++
				continue
			}
			start, end := l.Start.In(loc), l.End.In(loc)
			color := strings.TrimSpace(l.Color)
			if !hexColor.MatchString(color) {
				color = ""
			}
			occ = append(occ, occurrence{
				date:        time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC),
				starts:      start.Format("15:04"),
				ends:        end.Format("15:04"),
				subject:     subject,
				subjectLong: labels(l.Subjects, true),
				teacher:     labels(l.Teachers, false),
				room:        labels(l.Rooms, false),
				color:       color,
			})
		}
	}
	p := buildPattern(occ, grid)
	p.Source = "webuntis_json"
	p.Skipped = skipped
	p.Name = firstNonEmpty(tt.Resource.LongName, tt.Resource.DisplayName, tt.Resource.ShortName)
	return p, nil
}

func cancelled(status string) bool {
	s := strings.ToUpper(status)
	return strings.Contains(s, "CANCEL") || strings.Contains(s, "REMOVED")
}

// extra reports entries that are not part of the regular timetable (same rule as
// web-untis-cli's WithoutChanges).
func extra(l wuLesson) bool {
	t := strings.ToUpper(l.Type)
	return l.Status == "ADDITIONAL" || t == "ADDITIONAL_PERIOD" || t == "EVENT"
}

// labels joins the regular names of elements: a substituted element counts as the
// one it replaced, added elements are ignored. long uses the long names.
func labels(el []wuElement, long bool) string {
	var out []string
	for _, e := range el {
		name, longName := e.Name, e.LongName
		switch {
		case e.Removed != "" && e.Removed != e.Name:
			name, longName = e.Removed, ""
		case e.Status == "ADDED":
			continue
		}
		if long && longName != "" {
			name = longName
		}
		if name != "" {
			out = append(out, name)
		}
	}
	return strings.Join(out, ", ")
}

func hhmmFromInt(v int) string {
	h, m := v/100, v%100
	return time.Date(2000, 1, 1, h, m, 0, 0, time.UTC).Format("15:04")
}

var (
	icsSubject = regexp.MustCompile(`^(.*?) \((.*)\)$`)
	statt      = regexp.MustCompile(`^(.+?) \(statt (.+)\)$`)
)

func parseICS(data []byte, loc *time.Location) (*Preview, error) {
	cal, err := ics.ParseCalendar(bytes.NewReader(data))
	if err != nil {
		return nil, httpx.Invalid("invalid ICS file")
	}
	var occ []occurrence
	skipped := 0
	for _, ev := range cal.Events() {
		summary := propText(ev.GetProperty(ics.ComponentPropertySummary))
		status := propText(ev.GetProperty(ics.ComponentPropertyStatus))
		if cancelled(status) || strings.HasPrefix(summary, "Entfall:") {
			skipped++
			continue
		}
		start, okStart := icsTime(ev.GetProperty(ics.ComponentPropertyDtStart), loc)
		end, okEnd := icsTime(ev.GetProperty(ics.ComponentPropertyDtEnd), loc)
		if !okStart || !okEnd {
			skipped++ // all-day or unreadable
			continue
		}
		summary = strings.TrimSpace(strings.TrimPrefix(summary, "Änderung:"))
		subject, long := summary, ""
		if m := icsSubject.FindStringSubmatch(summary); m != nil {
			subject, long = m[1], m[2]
		}
		if subject == "" {
			skipped++
			continue
		}
		teacher := ""
		desc := strings.ReplaceAll(propText(ev.GetProperty(ics.ComponentPropertyDescription)), `\n`, "\n")
		for _, line := range strings.Split(desc, "\n") {
			if v, ok := strings.CutPrefix(strings.TrimSpace(line), "Lehrkraft:"); ok {
				teacher = regularLabel(v)
			}
		}
		occ = append(occ, occurrence{
			date:        time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC),
			starts:      start.Format("15:04"),
			ends:        end.Format("15:04"),
			subject:     subject,
			subjectLong: long,
			teacher:     teacher,
			room:        regularLabel(propText(ev.GetProperty(ics.ComponentPropertyLocation))),
		})
	}
	p := buildPattern(occ, nil)
	p.Source = "webuntis_ics"
	p.Skipped = skipped
	for _, cp := range cal.CalendarProperties {
		if cp.IANAToken == string(ics.PropertyXWRCalName) || cp.IANAToken == string(ics.PropertyName) {
			p.Name = strings.TrimSpace(strings.TrimPrefix(cp.Value, "WebUntis"))
		}
	}
	return p, nil
}

func propText(p *ics.IANAProperty) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(p.Value)
}

// icsTime parses a DTSTART/DTEND with time of day. UTC and TZID values are converted
// to loc, floating times are taken as times in loc. All-day values return false.
func icsTime(p *ics.IANAProperty, loc *time.Location) (time.Time, bool) {
	if p == nil {
		return time.Time{}, false
	}
	v := strings.TrimSpace(p.Value)
	if len(v) == 8 {
		return time.Time{}, false
	}
	// A TZID that cannot be resolved skips the lesson instead of reading it in loc.
	for key, values := range p.ICalParameters {
		if !strings.EqualFold(key, "TZID") {
			continue
		}
		if len(values) != 1 {
			return time.Time{}, false
		}
		name := strings.Trim(values[0], `"`)
		if name == "" || name == "Local" {
			return time.Time{}, false
		}
		zone, err := time.LoadLocation(name)
		if err != nil {
			zone = ics.WindowsTimezoneToIANA(name)
			if zone == nil {
				return time.Time{}, false
			}
		}
		t, err := time.ParseInLocation("20060102T150405", v, zone)
		return t.In(loc), err == nil
	}
	if strings.HasSuffix(v, "Z") {
		if t, err := time.Parse("20060102T150405Z", v); err == nil {
			return t.In(loc), true
		}
		return time.Time{}, false
	}
	t, err := time.ParseInLocation("20060102T150405", v, loc)
	return t, err == nil
}

// regularLabel turns change markers of web-untis-cli labels into the regular value:
// "LER (statt POD)" becomes "POD" and "~D104~" becomes "D104".
func regularLabel(v string) string {
	var out []string
	for _, part := range strings.Split(v, ", ") {
		part = strings.TrimSpace(part)
		if m := statt.FindStringSubmatch(part); m != nil {
			part = m[2]
		}
		part = strings.Trim(part, "~")
		if part != "" {
			out = append(out, part)
		}
	}
	return strings.Join(out, ", ")
}

type patternKey struct {
	weekday int
	starts  string
	subject string
}

// buildPattern groups occurrences into a weekly pattern by weekday, start time and
// subject. With two or more calendar weeks it detects an A/B rhythm: a lesson that
// takes place in every week whose weekday has data is weekly; one that only takes
// place in weeks of the same parity belongs to the A weeks (parity of the first week)
// or the B weeks. grid maps start times to period numbers (WebUntis time grid);
// without it, periods follow the order of the distinct start times.
func buildPattern(occ []occurrence, grid map[string]int) *Preview {
	p := &Preview{WeekMode: ModeNone, Lessons: []Lesson{}}
	if len(occ) == 0 {
		return p
	}
	first := monday(occ[0].date)
	for _, o := range occ {
		if m := monday(o.date); m.Before(first) {
			first = m
		}
	}
	weekIdx := func(d time.Time) int { return int(monday(d).Sub(first).Hours()/24) / 7 }

	type group struct {
		lesson Lesson
		weeks  map[int]bool
	}
	// Occurrences of one slot that differ in end, room or teacher are kept apart, so an
	// A/B rhythm of rooms or teachers survives; one-off deviations are dropped below.
	type variantKey struct {
		patternKey
		ends, room, teacher string
	}
	groups := map[variantKey]*group{}
	var order []variantKey
	dayWeeks := map[int]map[int]bool{} // weekday -> weeks with data on that weekday
	allWeeks := map[int]bool{}
	starts := map[string]bool{}
	for _, o := range occ {
		wd, w := isoWeekday(o.date), weekIdx(o.date)
		allWeeks[w] = true
		if dayWeeks[wd] == nil {
			dayWeeks[wd] = map[int]bool{}
		}
		dayWeeks[wd][w] = true
		starts[o.starts] = true
		k := variantKey{patternKey{wd, o.starts, o.subject}, o.ends, o.room, o.teacher}
		g := groups[k]
		if g == nil {
			g = &group{weeks: map[int]bool{}, lesson: Lesson{Weekday: wd, Starts: o.starts, Ends: o.ends, Subject: clip(o.subject, 80),
				SubjectLong: clip(o.subjectLong, 160), Teacher: clip(o.teacher, 120), Room: clip(o.room, 80), Color: o.color, Week: WeekAll}}
			groups[k] = g
			order = append(order, k)
		}
		g.weeks[w] = true
	}
	p.Weeks = len(allWeeks)

	periods := map[string]int{}
	var sortedStarts []string
	for s := range starts {
		sortedStarts = append(sortedStarts, s)
	}
	sort.Strings(sortedStarts)
	for i, s := range sortedStarts {
		periods[s] = i + 1
	}

	// weekOf classifies the weeks of a lesson within the weeks that have data on its
	// weekday: every week, all A weeks or all B weeks; ok is false for irregular weeks.
	weekOf := func(weeks, relevant map[int]bool) (string, bool) {
		if len(weeks) == len(relevant) {
			return WeekAll, true
		}
		parity := -1
		for w := range weeks {
			if parity == -1 {
				parity = w % 2
			} else if w%2 != parity {
				return WeekAll, false
			}
		}
		hasOther := false
		for w := range relevant {
			if w%2 == parity && !weeks[w] {
				return WeekAll, false
			}
			hasOther = hasOther || w%2 != parity
		}
		if !hasOther {
			return WeekAll, false
		}
		if parity == 1 {
			return WeekB, true
		}
		return WeekA, true
	}

	ab := false
	for _, k := range order {
		g := groups[k]
		if n, ok := grid[k.starts]; ok {
			n := n
			g.lesson.Period = &n
		} else if len(grid) == 0 {
			n := periods[k.starts]
			g.lesson.Period = &n
		}
	}
	// Per slot (weekday, start, subject): variants that are regular on their own (every
	// week, or all A or all B weeks) are kept when together they cover every week. If
	// not (substitutions, single room changes), the slot becomes one lesson with the
	// details of its most frequent variant, classified by all its weeks.
	if p.Weeks >= 2 {
		slots := map[patternKey][]variantKey{}
		var slotOrder []patternKey
		for _, k := range order {
			if _, ok := slots[k.patternKey]; !ok {
				slotOrder = append(slotOrder, k.patternKey)
			}
			slots[k.patternKey] = append(slots[k.patternKey], k)
		}
		var kept []variantKey
		for _, sk := range slotOrder {
			relevant := dayWeeks[sk.weekday]
			var regular []variantKey
			hasAll, hasA, hasB := false, false, false
			union := map[int]bool{}
			best := slots[sk][0]
			for _, k := range slots[sk] {
				g := groups[k]
				for w := range g.weeks {
					union[w] = true
				}
				if len(g.weeks) > len(groups[best].weeks) {
					best = k
				}
				if week, ok := weekOf(g.weeks, relevant); ok {
					g.lesson.Week = week
					regular = append(regular, k)
					hasAll = hasAll || week == WeekAll
					hasA = hasA || week == WeekA
					hasB = hasB || week == WeekB
				}
			}
			if hasAll || (hasA && hasB) {
				kept = append(kept, regular...)
				ab = ab || hasA || hasB
				continue
			}
			week, _ := weekOf(union, relevant)
			groups[best].lesson.Week = week
			ab = ab || week != WeekAll
			kept = append(kept, best)
		}
		order = kept
	}
	if ab {
		p.WeekMode = ModeAB
		ref := first.Format("2006-01-02")
		p.ABReferenceMonday = &ref
	}
	for _, k := range order {
		p.Lessons = append(p.Lessons, groups[k].lesson)
	}
	sort.SliceStable(p.Lessons, func(i, j int) bool {
		a, b := p.Lessons[i], p.Lessons[j]
		if a.Weekday != b.Weekday {
			return a.Weekday < b.Weekday
		}
		if a.Starts != b.Starts {
			return a.Starts < b.Starts
		}
		return a.Week < b.Week
	})
	return p
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
