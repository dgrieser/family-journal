package llm

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestStripCodeFences(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"no fences", `{"a":1}`, `{"a":1}`},
		{"json fence", "```json\n{\"a\":1}\n```", `{"a":1}`},
		{"plain fence", "```\n{\"a\":1}\n```", `{"a":1}`},
		{"javascript fence", "```javascript\n{\"a\":1}\n```", `{"a":1}`},
		{"trailing whitespace", "```json\n{\"a\":1}\n```\n  \n", `{"a":1}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := StripCodeFences(tt.in); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestExtractJSONCandidates(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"prose before", "Sure! Here it is: {\"a\":1} hope it helps", []string{`{"a":1}`}},
		{"prose after", `{"a":1}\n\nLet me know.`, []string{`{"a":1}`}},
		{"nested braces", `prefix {"a":{"b":2}} suffix`, []string{`{"a":{"b":2}}`}},
		{"array", `Result:\n[1,2,3]\nDone`, []string{`[1,2,3]`}},
		{"braces in string", `{"a":"}{"} `, []string{`{"a":"}{"}`}},
		{"escaped quote", `{"a":"\"}"}`, []string{`{"a":"\"}"}`}},
		{"brace in prose before json", `Here is the configuration { as requested: {"key": "value"}`, []string{`{"key": "value"}`}},
		{"unbalanced first then balanced", `prefix { unbalanced [1,2,3]`, []string{`[1,2,3]`}},
		{"multiple candidates in order", `{"a":1} and then [2,3]`, []string{`{"a":1}`, `[2,3]`}},
		{"none", "no json here", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractJSONCandidates(tt.in)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRepairJSON(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"trailing comma object", `{"a":1,}`, `{"a":1}`},
		{"trailing comma array", `[1,2,3,]`, `[1,2,3]`},
		{"single quotes", `{'a':'b'}`, `{"a":"b"}`},
		{"line comment", "{\"a\":1 // note\n,\"b\":2}", "{\"a\":1 \n,\"b\":2}"},
		{"block comment", "{\"a\": /* skip */ 1}", `{"a":  1}`},
		{"python literals", `{"a":True,"b":False,"c":None}`, `{"a":true,"b":false,"c":null}`},
		{"preserves string contents", `{"a":"True, 'x', // comment, /* */"}`, `{"a":"True, 'x', // comment, /* */"}`},
		{"escapes embedded double quotes in single-quoted string", `{'text': 'He said "hello"'}`, `{"text": "He said \"hello\""}`},
		{"keeps already escaped double quotes in single-quoted string", `{'text': 'He said \"hi\"'}`, `{"text": "He said \"hi\""}`},
		// \' is a valid escape inside a single-quoted string but invalid JSON
		// inside the rewritten double-quoted string; it must become a bare '.
		{"unescapes escaped single quote in single-quoted string", `{'text': 'it\'s fine'}`, `{"text": "it's fine"}`},
		{"escaped single quotes do not terminate the string", `{'a': '\'quoted\' word'}`, `{"a": "'quoted' word"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := string(RepairJSON([]byte(tt.in)))
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
			var parsed any
			if err := json.Unmarshal([]byte(got), &parsed); err != nil {
				t.Fatalf("repaired JSON does not parse: %v (%q)", err, got)
			}
		})
	}
}

func TestLenientUnmarshal(t *testing.T) {
	type payload struct {
		A int            `json:"a"`
		B string         `json:"b"`
		C map[string]any `json:"c"`
	}
	tests := []struct {
		name string
		in   string
		want payload
	}{
		{
			"strict json",
			`{"a":1,"b":"hi","c":{"k":"v"}}`,
			payload{A: 1, B: "hi", C: map[string]any{"k": "v"}},
		},
		{
			"prose around",
			"Sure thing! Here is your JSON:\n\n{\"a\":1,\"b\":\"hi\",\"c\":{\"k\":\"v\"}}\n\nLet me know if you need anything else.",
			payload{A: 1, B: "hi", C: map[string]any{"k": "v"}},
		},
		{
			"json fenced",
			"```json\n{\"a\":1,\"b\":\"hi\",\"c\":{\"k\":\"v\"}}\n```",
			payload{A: 1, B: "hi", C: map[string]any{"k": "v"}},
		},
		{
			"trailing comma + single quotes",
			`{'a':1,'b':'hi','c':{'k':'v'},}`,
			payload{A: 1, B: "hi", C: map[string]any{"k": "v"}},
		},
		{
			"python literals",
			`{"a":1,"b":"hi","c":{"flag":True}}`,
			payload{A: 1, B: "hi", C: map[string]any{"flag": true}},
		},
		{
			"line comments",
			"{\n  \"a\": 1, // primary key\n  \"b\": \"hi\",\n  \"c\": {\"k\":\"v\"}\n}",
			payload{A: 1, B: "hi", C: map[string]any{"k": "v"}},
		},
		{
			"single quotes around embedded double quotes",
			`{'a': 1, 'b': 'He said "hi"', 'c': {'k': 'v'}}`,
			payload{A: 1, B: `He said "hi"`, C: map[string]any{"k": "v"}},
		},
		{
			"prose with stray opening brace before valid json",
			`Sure! Here is the configuration { as requested: {"a":1,"b":"hi","c":{"k":"v"}}`,
			payload{A: 1, B: "hi", C: map[string]any{"k": "v"}},
		},
		{
			"markdown heading and bracketed prose before json",
			"# Review\n\n[P1] Finding summary\n\n```json\n{\"a\":1,\"b\":\"hi\",\"c\":{\"k\":\"v\"}}\n```\n\nDone.",
			payload{A: 1, B: "hi", C: map[string]any{"k": "v"}},
		},
		{
			"fenced markdown before json",
			"```markdown\n[P1] Finding summary\n\n{\"a\":1,\"b\":\"hi\",\"c\":{\"k\":\"v\"}}\n```",
			payload{A: 1, B: "hi", C: map[string]any{"k": "v"}},
		},
		{
			"priority label before json",
			"[P1] Finding summary\n\n{\"a\":1,\"b\":\"hi\",\"c\":{\"k\":\"v\"}}",
			payload{A: 1, B: "hi", C: map[string]any{"k": "v"}},
		},
		{
			"non-ascii prose before json",
			"å{\"a\":1,\"b\":\"hi\",\"c\":{\"k\":\"v\"}}",
			payload{A: 1, B: "hi", C: map[string]any{"k": "v"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got payload
			if err := LenientUnmarshal(tt.in, &got); err != nil {
				t.Fatalf("LenientUnmarshal error: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestLenientUnmarshalEmpty(t *testing.T) {
	var v any
	if err := LenientUnmarshal("   ", &v); err == nil {
		t.Fatalf("expected error for empty content")
	}
}

func TestLenientUnmarshalReturnsErrorOnGarbage(t *testing.T) {
	var v any
	if err := LenientUnmarshal("absolutely no json at all", &v); err == nil {
		t.Fatalf("expected error for non-JSON content")
	}
}

func TestLenientUnmarshalReportsRecoveryFailure(t *testing.T) {
	var v map[string]any
	err := LenientUnmarshal(`å{"value":tru}`, &v)
	if err == nil {
		t.Fatal("expected malformed candidate to fail")
	}
	for _, want := range []string{
		"strict parse failed: invalid character",
		"recovery failed for 1 balanced JSON candidate(s)",
		"candidate 1:",
		"invalid character '}' in literal true",
		"final full-content repair failed:",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want substring %q", err, want)
		}
	}
	var syntaxErr *json.SyntaxError
	if !errors.As(err, &syntaxErr) {
		t.Fatalf("error chain lacks json.SyntaxError: %v", err)
	}
}

func TestLenientUnmarshalReportsMissingBalancedCandidate(t *testing.T) {
	var v map[string]any
	err := LenientUnmarshal(`å{"value":`, &v)
	if err == nil {
		t.Fatal("expected truncated candidate to fail")
	}
	if !strings.Contains(err.Error(), "recovery found no balanced JSON object or array") {
		t.Fatalf("error = %q, want missing-balanced-candidate diagnostic", err)
	}
	if !strings.Contains(err.Error(), "final full-content repair failed:") {
		t.Fatalf("error = %q, want final-repair diagnostic", err)
	}
	recoveryErr, ok := err.(*jsonRecoveryError)
	if !ok {
		t.Fatalf("error type = %T, want *jsonRecoveryError", err)
	}
	if got, want := len(recoveryErr.Unwrap()), 2; got != want {
		t.Fatalf("unwrapped errors = %d, want strict + final repair (%d)", got, want)
	}
}

func TestLenientUnmarshalReportsEveryCandidateFailure(t *testing.T) {
	var v map[string]any
	err := LenientUnmarshal(`prefix {"first":tru} middle {"second":nul} suffix`, &v)
	if err == nil {
		t.Fatal("expected malformed candidates to fail")
	}
	recoveryErr, ok := err.(*jsonRecoveryError)
	if !ok {
		t.Fatalf("error type = %T, want *jsonRecoveryError", err)
	}
	if got, want := len(recoveryErr.candidateErrs), 2; got != want {
		t.Fatalf("candidate errors = %d, want %d", got, want)
	}
	for _, want := range []string{"candidate 1:", "candidate 2:", "final full-content repair failed:"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want substring %q", err, want)
		}
	}
	if got, want := len(recoveryErr.Unwrap()), 4; got != want {
		t.Fatalf("unwrapped errors = %d, want strict + 2 candidates + final repair (%d)", got, want)
	}
}

func TestLenientUnmarshalCapsReportedCandidateFailures(t *testing.T) {
	const candidateCount = 25
	var v map[string]any
	err := LenientUnmarshal(strings.Repeat(`{"value":tru} `, candidateCount), &v)
	if err == nil {
		t.Fatal("expected malformed candidates to fail")
	}
	recoveryErr, ok := err.(*jsonRecoveryError)
	if !ok {
		t.Fatalf("error type = %T, want *jsonRecoveryError", err)
	}
	for _, want := range []string{
		"recovery failed for 25 balanced JSON candidate(s)",
		"candidate 10:",
		"15 more candidate failures omitted",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want substring %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "candidate 11:") {
		t.Fatalf("error reports candidate beyond cap: %q", err)
	}
	if got, want := len(recoveryErr.Unwrap()), candidateCount+2; got != want {
		t.Fatalf("unwrapped errors = %d, want full error chain (%d)", got, want)
	}
}

type secretJSONErrorTarget struct{}

func (*secretJSONErrorTarget) UnmarshalJSON([]byte) error {
	return errors.New("custom decoder failed password=hunter123\x1b")
}

func TestLenientUnmarshalSanitizesRecoveryErrorText(t *testing.T) {
	var v secretJSONErrorTarget
	err := LenientUnmarshal(`{"value":1}`, &v)
	if err == nil {
		t.Fatal("expected custom decoder failure")
	}
	if strings.Contains(err.Error(), "hunter123") || strings.ContainsRune(err.Error(), '\x1b') {
		t.Fatalf("error leaks secret or control character: %q", err)
	}
	if !strings.Contains(err.Error(), `password=[redacted]`) {
		t.Fatalf("error = %q, want redacted custom decoder failure", err)
	}
}

func TestLenientUnmarshalFailedCandidateDoesNotContaminateResult(t *testing.T) {
	type payload struct {
		A string `json:"a"`
		B int    `json:"b"`
	}
	// Candidate 1 is syntactically valid but fails mid-decode with an
	// UnmarshalTypeError after already populating A; candidate 2 succeeds.
	// The stray A from the failed attempt must not survive into the result.
	content := `{"a":"x","b":"notint"} {}`
	var got payload
	if err := LenientUnmarshal(content, &got); err != nil {
		t.Fatalf("LenientUnmarshal: %v", err)
	}
	if got.A != "" || got.B != 0 {
		t.Fatalf("result = %+v, want zero value (no contamination from failed candidate)", got)
	}
}
