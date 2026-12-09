package campaigns

import (
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// NormalizePhone reduces a phone number to digits for duplicate detection. German
// numbers in international form (+49, 0049) become national ("030 ..."), a "(0)"
// after the country code is dropped, other international prefixes become "00".
//
//	"+49 (0)30 123 45-6" -> "030123456"
//	"0049 30 1234"       -> "0301234"
//	"+43 1 234"          -> "00431234"
func NormalizePhone(s string) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "(0)", "")
	var b strings.Builder
	for i, r := range s {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' && b.Len() == 0 && i < 3:
			b.WriteString("00")
		}
	}
	d := b.String()
	if strings.HasPrefix(d, "0049") {
		d = "0" + strings.TrimLeft(d[4:], "0")
	}
	return d
}

// WebsiteHost returns the lower-case host of a website without "www.", or "".
func WebsiteHost(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	h := strings.ToLower(u.Hostname())
	return strings.TrimPrefix(h, "www.")
}

// NormalizeWebsite adds https:// to a bare host so the link works.
func NormalizeWebsite(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.Contains(s, "://") {
		return s
	}
	return "https://" + s
}

// NormalizeName lower-cases and collapses whitespace for name comparisons.
func NormalizeName(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}

var clockRe = regexp.MustCompile(`^(\d{1,2})(?::|\.|h)?(\d{2})?$`)

// parseClock parses "8", "08:00", "8.30" or "0830"-like values to "HH:MM".
func parseClock(s string) (string, bool) {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "Uhr"))
	if len(s) == 4 && !strings.ContainsAny(s, ":.h") {
		s = s[:2] + ":" + s[2:]
	}
	m := clockRe.FindStringSubmatch(s)
	if m == nil {
		return "", false
	}
	h, _ := strconv.Atoi(m[1])
	mi := 0
	if m[2] != "" {
		mi, _ = strconv.Atoi(m[2])
	}
	if h > 24 || mi > 59 || (h == 24 && mi != 0) {
		return "", false
	}
	return fmt.Sprintf("%02d:%02d", h, mi), true
}

// clockMinutes converts "HH:MM" to minutes after midnight.
func clockMinutes(s string) int {
	if len(s) != 5 {
		return -1
	}
	h, err1 := strconv.Atoi(s[:2])
	m, err2 := strconv.Atoi(s[3:])
	if err1 != nil || err2 != nil {
		return -1
	}
	return h*60 + m
}

// ValidateHours normalizes and checks hour rows: weekday 1-7, opens before closes.
func ValidateHours(in []Hours) ([]Hours, error) {
	out := make([]Hours, 0, len(in))
	for _, h := range in {
		if h.Kind == "" {
			h.Kind = "phone"
		}
		if h.Kind != "phone" && h.Kind != "opening" {
			return nil, fmt.Errorf("invalid hours kind %q", h.Kind)
		}
		if h.Weekday < 1 || h.Weekday > 7 {
			return nil, fmt.Errorf("invalid weekday %d", h.Weekday)
		}
		o, ok1 := parseClock(h.Opens)
		c, ok2 := parseClock(h.Closes)
		if !ok1 || !ok2 || clockMinutes(o) >= clockMinutes(c) {
			return nil, fmt.Errorf("invalid time range %s-%s", h.Opens, h.Closes)
		}
		h.Opens, h.Closes = o, c
		h.Note = strings.TrimSpace(h.Note)
		out = append(out, h)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind == "phone"
		}
		if out[i].Weekday != out[j].Weekday {
			return out[i].Weekday < out[j].Weekday
		}
		return out[i].Opens < out[j].Opens
	})
	return out, nil
}

var weekdayNames = map[string]int{
	"mo": 1, "mon": 1, "montag": 1, "monday": 1,
	"di": 2, "tu": 2, "tue": 2, "dienstag": 2, "tuesday": 2,
	"mi": 3, "we": 3, "wed": 3, "mittwoch": 3, "wednesday": 3,
	"do": 4, "th": 4, "thu": 4, "donnerstag": 4, "thursday": 4,
	"fr": 5, "fri": 5, "freitag": 5, "friday": 5,
	"sa": 6, "sat": 6, "samstag": 6, "saturday": 6,
	"so": 7, "su": 7, "sun": 7, "sonntag": 7, "sunday": 7,
}

var (
	rangeRe = regexp.MustCompile(`\b(\d{1,2}(?:[:.h]\d{2})?)\s*(?:Uhr)?\s*[-–—]\s*(\d{1,2}(?:[:.h]\d{2})?)`)
	dayRe   = regexp.MustCompile(`(?i)^[a-zäöü]+\.?$`)
)

// ParseHours reads hour texts such as "Mo-Fr 08:00-10:00, 14-15 Uhr; Sa 9-11" into
// rows of the given kind. Day groups are separated by ";", "|", "/" or new lines; a
// group without days applies to Monday to Friday.
func ParseHours(text, kind string) ([]Hours, error) {
	var out []Hours
	groups := regexp.MustCompile(`[;|/\n]`).Split(text, -1)
	for _, g := range groups {
		g = strings.TrimSpace(g)
		if g == "" {
			continue
		}
		firstDigit := strings.IndexFunc(g, func(r rune) bool { return r >= '0' && r <= '9' })
		if firstDigit < 0 {
			return nil, fmt.Errorf("no time range in %q", g)
		}
		days, err := parseDays(g[:firstDigit])
		if err != nil {
			return nil, err
		}
		// A weekday after the first time starts another group: refuse it instead
		// of giving its times to the first group's days.
		times := g[firstDigit:]
		for _, word := range strings.FieldsFunc(strings.ToLower(times), func(r rune) bool { return r < 'a' || r > 'z' }) {
			if _, ok := weekdayNames[word]; ok {
				return nil, fmt.Errorf("separate weekday groups with ';' in %q", g)
			}
		}
		ranges := rangeRe.FindAllStringSubmatch(times, -1)
		if len(ranges) == 0 {
			return nil, fmt.Errorf("no time range in %q", g)
		}
		for _, d := range days {
			for _, r := range ranges {
				out = append(out, Hours{Kind: kind, Weekday: d, Opens: r[1], Closes: r[2]})
			}
		}
	}
	return ValidateHours(out)
}

// parseDays reads "Mo-Fr", "Mo, Mi, Fr", "Di + Do" or "" (= Monday to Friday).
func parseDays(s string) ([]int, error) {
	s = strings.NewReplacer("–", "-", "—", "-").Replace(s)
	s = strings.TrimSpace(strings.TrimRight(strings.TrimSpace(s), ":"))
	if s == "" {
		return []int{1, 2, 3, 4, 5}, nil
	}
	var out []int
	for _, part := range regexp.MustCompile(`[,+&]|\bund\b|\band\b`).Split(s, -1) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if a, b, ok := strings.Cut(part, "-"); ok {
			from, err1 := dayNumber(a)
			to, err2 := dayNumber(b)
			if err1 != nil || err2 != nil {
				return nil, fmt.Errorf("invalid day range %q", part)
			}
			for d := from; ; d = d%7 + 1 {
				out = append(out, d)
				if d == to {
					break
				}
			}
			continue
		}
		d, err := dayNumber(part)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

func dayNumber(s string) (int, error) {
	s = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), ".")))
	if !dayRe.MatchString(s) {
		return 0, fmt.Errorf("invalid weekday %q", s)
	}
	if d, ok := weekdayNames[s]; ok {
		return d, nil
	}
	return 0, fmt.Errorf("invalid weekday %q", s)
}
