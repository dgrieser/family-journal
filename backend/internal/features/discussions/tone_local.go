package discussions

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// Tone levels.
const (
	ToneOK      = "ok"
	ToneTense   = "tense"
	ToneHostile = "hostile"
)

// ToneResult is the answer of POST /ai/tone. The checked text is never stored.
type ToneResult struct {
	Level      string   `json:"level"`
	Reasons    []string `json:"reasons"`
	Suggestion *string  `json:"suggestion"`
	Source     string   `json:"source"` // "ai" or "local"
}

// Word lists for the local check. An entry ending in "*" matches every word that starts
// with it (German inflection: "egoistisch*" matches "egoistische"); other entries match
// whole words or whole phrases.
var (
	insultWords = []string{
		// German
		"idiot*", "trottel*", "depp*", "blöd*", "bloed*", "dumm*", "doof*", "arschloch*", "arsch", "versager*",
		"unfähig*", "lächerlich*", "erbärmlich*", "peinlich*", "egoist*", "verantwortungslos*", "lügner*", "lügnerin*",
		"verlogen*", "faul", "faule*", "asozial*", "psycho*", "hysterisch*", "gestört*", "krank im kopf", "schlampe*",
		"miststück*", "scheiß*", "scheiss*", "schwachsinn*", "bescheuert*", "rabenmutter", "rabenvater", "nichtsnutz*",
		"halt die klappe", "halt den mund", "spinnst du", "du spinnst",
		// English
		"idiot", "idiots", "moron*", "stupid", "dumb", "useless", "pathetic", "liar", "liars", "selfish",
		"irresponsible", "lazy", "incompetent", "ridiculous", "crazy", "psycho", "hysterical", "asshole*", "bitch*",
		"bastard*", "shit*", "fuck*", "jerk", "loser", "worthless", "disgusting", "shut up", "deadbeat",
	}
	absoluteWords = []string{
		"immer", "nie", "niemals", "ständig", "staendig", "jedes mal", "jedesmal", "andauernd", "grundsätzlich", "kein einziges mal",
		"always", "never", "constantly", "every single time", "every time", "not once",
	}
	demandWords = []string{
		"gefälligst", "ich verlange", "du hast zu", "du musst", "ich fordere", "sonst gibt es",
		"i demand", "you must", "you have to", "you better", "you'd better", "or else",
	}
	sarcasmWords = []string{
		"na toll", "na super", "na klasse", "wie immer", "danke auch", "herzlichen dank auch", "ganz toll gemacht", "wie schön für dich",
		"oh great", "yeah right", "thanks a lot", "good job not", "as usual", "how nice of you", "big surprise",
	}
	// Words after "du bist" / "you are" that make a statement about the person.
	negativeAdjectives = []string{
		"unzuverlässig*", "rücksichtslos*", "unmöglich*", "schlecht*", "egoistisch*", "unverschämt*", "respektlos*",
		"unfair*", "kindisch*", "naiv*", "überfordert*", "gemein*", "selbstsüchtig*", "unreif*",
		"unreliable", "inconsiderate", "impossible", "terrible", "bad", "awful", "unfair", "childish", "naive",
		"mean", "rude", "immature", "careless", "hopeless",
	}
	personStarters = [][]string{{"du", "bist"}, {"sie", "sind"}, {"you", "are"}, {"you", "re"}, {"youre"}}
	judgementWords = append(slices.Clip(negativeAdjectives), insultWords...)
)

var localReasons = map[string]map[string]string{
	"de": {
		"insult":   "Beleidigende oder abwertende Worte: %s",
		"absolute": "Verallgemeinerungen wie „immer“ oder „nie“: %s",
		"demand":   "Forderungen statt Bitten: %s",
		"sarcasm":  "Möglicherweise sarkastisch: %s",
		"person":   "Bewertung der Person statt des Verhaltens: %s",
		"caps":     "Viel Großschreibung wirkt wie Schreien.",
		"exclaim":  "Viele Ausrufezeichen wirken aufgebracht.",
	},
	"en": {
		"insult":   "Insulting or belittling words: %s",
		"absolute": "Generalisations such as \"always\" or \"never\": %s",
		"demand":   "Demands instead of requests: %s",
		"sarcasm":  "Possibly sarcastic: %s",
		"person":   "Judging the person instead of the behaviour: %s",
		"caps":     "A lot of capital letters reads like shouting.",
		"exclaim":  "Many exclamation marks read as upset.",
	},
}

// words splits text into lower-case words (letters and digits; apostrophes split words).
func words(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// matchEntry reports whether entry matches the words starting at position i and returns
// the number of words it covers.
func matchEntry(ws []string, i int, entry string) int {
	parts := strings.Fields(strings.ToLower(strings.ReplaceAll(entry, "'", " ")))
	if i+len(parts) > len(ws) {
		return 0
	}
	for k, p := range parts {
		w := ws[i+k]
		if prefix, ok := strings.CutSuffix(p, "*"); ok {
			if !strings.HasPrefix(w, prefix) {
				return 0
			}
		} else if w != p {
			return 0
		}
	}
	return len(parts)
}

// findAll returns the matched phrases of list in the words, without duplicates.
func findAll(ws []string, list []string) []string {
	var out []string
	for i := range ws {
		for _, e := range list {
			if n := matchEntry(ws, i, e); n > 0 {
				found := strings.Join(ws[i:i+n], " ")
				if !slices.Contains(out, found) {
					out = append(out, found)
				}
				break
			}
		}
	}
	return out
}

// personJudgements finds "du bist (so) unzuverlässig" / "you are (so) careless": a
// negative word within three words after the starter.
func personJudgements(ws []string) []string {
	var out []string
	for i := range ws {
		for _, starter := range personStarters {
			if i+len(starter) > len(ws) || !slices.Equal(ws[i:i+len(starter)], starter) {
				continue
			}
			if j := judgementAfter(ws, i+len(starter)); j >= 0 {
				found := strings.Join(ws[i:j+1], " ")
				if !slices.Contains(out, found) {
					out = append(out, found)
				}
			}
		}
	}
	return out
}

// judgementAfter returns the index of the first negative word in ws[start:start+3], or -1.
func judgementAfter(ws []string, start int) int {
	for j := start; j < min(len(ws), start+3); j++ {
		for _, adj := range judgementWords {
			if matchEntry(ws, j, adj) > 0 {
				return j
			}
		}
	}
	return -1
}

// shouting reports text that is mostly in capital letters, or has several words in caps.
func shouting(text string) bool {
	letters, upper := 0, 0
	for _, r := range text {
		if unicode.IsLetter(r) {
			letters++
			if unicode.IsUpper(r) {
				upper++
			}
		}
	}
	if letters >= 8 && float64(upper)/float64(letters) > 0.6 {
		return true
	}
	capsWords := 0
	for _, w := range strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) }) {
		if len([]rune(w)) >= 3 && strings.ToUpper(w) == w && strings.ToLower(w) != w {
			capsWords++
		}
	}
	return capsWords >= 3
}

// exclaiming reports "!!" (or "?!") sequences or more than three exclamation marks.
func exclaiming(text string) bool {
	return strings.Contains(text, "!!") || strings.Contains(text, "?!") || strings.Contains(text, "!?") || strings.Count(text, "!") > 3
}

func quoteList(items []string, locale string) string {
	q := make([]string, len(items))
	for i, it := range items {
		if locale == "de" {
			q[i] = "„" + it + "“"
		} else {
			q[i] = "\"" + it + "\""
		}
	}
	return strings.Join(q, ", ")
}

// LocalTone checks text with word lists and patterns. It gives reasons but no
// suggestion. locale selects the language of the reasons ("de" or "en").
func LocalTone(text, locale string) ToneResult {
	if locale != "en" {
		locale = "de"
	}
	msg := localReasons[locale]
	ws := words(text)
	res := ToneResult{Level: ToneOK, Reasons: []string{}, Source: "local"}
	score := 0
	hostile := false

	if found := findAll(ws, insultWords); len(found) > 0 {
		res.Reasons = append(res.Reasons, fmt.Sprintf(msg["insult"], quoteList(found, locale)))
		hostile = true
	}
	if found := personJudgements(ws); len(found) > 0 {
		res.Reasons = append(res.Reasons, fmt.Sprintf(msg["person"], quoteList(found, locale)))
		score += 2
	}
	if found := findAll(ws, absoluteWords); len(found) > 0 {
		res.Reasons = append(res.Reasons, fmt.Sprintf(msg["absolute"], quoteList(found, locale)))
		score++
	}
	if found := findAll(ws, demandWords); len(found) > 0 {
		res.Reasons = append(res.Reasons, fmt.Sprintf(msg["demand"], quoteList(found, locale)))
		score++
	}
	if found := findAll(ws, sarcasmWords); len(found) > 0 {
		res.Reasons = append(res.Reasons, fmt.Sprintf(msg["sarcasm"], quoteList(found, locale)))
		score++
	}
	if shouting(text) {
		res.Reasons = append(res.Reasons, msg["caps"])
		score++
	}
	if exclaiming(text) {
		res.Reasons = append(res.Reasons, msg["exclaim"])
		score++
	}

	switch {
	case hostile || score >= 4:
		res.Level = ToneHostile
	case score > 0:
		res.Level = ToneTense
	}
	return res
}
