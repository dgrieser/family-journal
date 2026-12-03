package discussions

import (
	"context"
	"errors"
	"strings"
	"testing"

	"familyjournal/backend/internal/llm"
	"familyjournal/backend/internal/llm/mock"
	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/platform"
)

func TestLocalTone(t *testing.T) {
	cases := []struct {
		text, locale, level string
		reason              string
	}{
		{"Kannst du Lena am Freitag um 16 Uhr abholen?", "de", ToneOK, ""},
		{"Thanks, see you on Friday.", "en", ToneOK, ""},
		{"Du kommst immer zu spät.", "de", ToneTense, "immer"},
		{"Du bist so unzuverlässig.", "de", ToneTense, "du bist so unzuverlässig"},
		{"You are so careless with her medication.", "en", ToneTense, "you are so careless"},
		{"Du bist ein Idiot.", "de", ToneHostile, "idiot"},
		{"That is ridiculous and you know it", "en", ToneHostile, "ridiculous"},
		{"WARUM HAST DU DAS NICHT GEMACHT", "de", ToneTense, "Großschreibung"},
		{"Das geht so nicht!!", "de", ToneTense, "Ausrufezeichen"},
		{"Na toll, wie immer vergessen. Du musst gefälligst pünktlich sein!!!", "de", ToneHostile, "gefälligst"},
		// "nie" only matches the whole word, not "niemand" or "Niere".
		{"Niemand hat die Niere untersucht.", "de", ToneOK, ""},
	}
	for _, c := range cases {
		res := LocalTone(c.text, c.locale)
		if res.Level != c.level {
			t.Errorf("%q: level %s, want %s (reasons %v)", c.text, res.Level, c.level, res.Reasons)
			continue
		}
		if res.Source != "local" || res.Suggestion != nil {
			t.Errorf("%q: local result must have source local and no suggestion", c.text)
		}
		if c.reason != "" && !strings.Contains(strings.Join(res.Reasons, " | "), c.reason) {
			t.Errorf("%q: reasons %v do not mention %q", c.text, res.Reasons, c.reason)
		}
		if c.level == ToneOK && len(res.Reasons) != 0 {
			t.Errorf("%q: ok with reasons %v", c.text, res.Reasons)
		}
	}
}

func TestLocalToneEnglishReasons(t *testing.T) {
	res := LocalTone("You never answer.", "en")
	if res.Level != ToneTense || len(res.Reasons) != 1 || !strings.Contains(res.Reasons[0], "Generalisations") {
		t.Fatalf("unexpected %+v", res)
	}
}

func TestToneCheckAI(t *testing.T) {
	f := newFixture(t)
	fam := f.family(t, "Familie")
	fam.LLMEnabled = true
	if _, err := f.db.Exec(`UPDATE families SET llm_enabled = TRUE WHERE id = ?`, fam.ID); err != nil {
		t.Fatal(err)
	}
	owner := f.member(t, fam, "mum@example.com", models.MemberOwner)
	viewer := f.member(t, fam, "viewer@example.com", models.MemberViewer)

	m := mock.New("mock")
	tc := &ToneChecker{D: &platform.Deps{DB: f.db, LLM: m.Client()}}
	text := "Du bringst sie IMMER zu spät!!"

	m.Reply(`{"level":"tense","reasons":["Verallgemeinerung „immer“"],"suggestion":"Mir ist aufgefallen, dass sie am Freitag später kam. Kannst du sie bitte um 16 Uhr bringen?"}`)
	res, err := tc.Check(context.Background(), owner, text, "de")
	if err != nil {
		t.Fatal(err)
	}
	if res.Source != "ai" || res.Level != ToneTense || res.Suggestion == nil || len(res.Reasons) != 1 {
		t.Fatalf("unexpected AI result %+v", res)
	}
	calls := m.Calls()
	if len(calls) != 1 || !strings.Contains(mock.LastUser(&calls[0]), text) || !strings.Contains(calls[0].System, "Never add facts") {
		t.Fatal("prompt does not contain the message or the rules")
	}
	var usage int
	if err := f.db.Get(&usage, `SELECT COUNT(*) FROM llm_usage WHERE family_id = ? AND purpose = 'tone_check'`, fam.ID); err != nil || usage != 1 {
		t.Fatalf("usage rows = %d, err %v", usage, err)
	}

	// An "ok" reply never carries a suggestion.
	m.Reply(`{"level":"ok","reasons":[],"suggestion":"Hallo"}`)
	if res, _ = tc.Check(context.Background(), owner, "Hallo, alles gut.", "de"); res.Level != ToneOK || res.Suggestion != nil {
		t.Fatalf("unexpected ok result %+v", res)
	}

	// Provider errors fall back to the local check.
	m.Fail(errors.New("boom"))
	if res, _ = tc.Check(context.Background(), owner, text, "de"); res.Source != "local" || res.Level == ToneOK {
		t.Fatalf("expected local fallback, got %+v", res)
	}

	// Viewers may not use AI: local check without an LLM call.
	before := len(m.Calls())
	if res, _ = tc.Check(context.Background(), viewer, text, "de"); res.Source != "local" || len(m.Calls()) != before {
		t.Fatalf("viewer used AI: %+v", res)
	}

	// Family without AI opt-in: local check.
	off := *fam
	off.LLMEnabled = false
	scope := owner
	scope.Family = &off
	if res, _ = tc.Check(context.Background(), scope, text, "de"); res.Source != "local" {
		t.Fatalf("disabled family used AI: %+v", res)
	}

	// Server without LLM: local check.
	plain := &ToneChecker{D: &platform.Deps{DB: f.db, LLM: llm.NewClient(nil)}}
	if res, _ = plain.Check(context.Background(), owner, text, "en"); res.Source != "local" || !strings.Contains(strings.Join(res.Reasons, " "), "exclamation") {
		t.Fatalf("unexpected unconfigured result %+v", res)
	}

	if _, err := tc.Check(context.Background(), owner, "   ", "de"); err == nil {
		t.Fatal("empty text accepted")
	}
}
