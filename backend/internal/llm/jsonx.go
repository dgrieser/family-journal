// Lenient JSON decoding for model output.

package llm

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"unicode"
)

// LenientUnmarshal tries to decode arbitrary model-generated text into v.
// It first attempts a strict json.Unmarshal, then progressively strips
// markdown fences, leading/trailing prose, and applies common repairs
// (trailing commas, single-quoted strings, line/block comments,
// Python-style True/False/None) before retrying.
//
// On total failure, the error reports both the original strict-parse failure
// and the deepest recovery failure. This keeps a leading prose character from
// hiding why an extracted JSON candidate could not be repaired.
func LenientUnmarshal(content string, v any) error {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return errors.New("empty content")
	}
	// Every attempt decodes into a fresh value and copies into v only on
	// success (see unmarshalFresh): an attempt that fails mid-decode (e.g.
	// with an UnmarshalTypeError) partially populates its target, and those
	// stray fields must not leak into the result of a later successful
	// attempt.
	strictErr := unmarshalFresh([]byte(trimmed), v)
	if strictErr == nil {
		return nil
	}

	stripped := StripCodeFences(trimmed)
	if stripped != trimmed {
		if err := unmarshalFresh([]byte(stripped), v); err == nil {
			return nil
		}
	}

	candidates := extractJSONCandidates(stripped)
	candidateErrs := make([]error, 0, len(candidates))
	for _, extracted := range candidates {
		if err := unmarshalFresh([]byte(extracted), v); err == nil {
			return nil
		}
		repaired := RepairJSON([]byte(extracted))
		err := unmarshalFresh(repaired, v)
		if err == nil {
			return nil
		}
		candidateErrs = append(candidateErrs, err)
	}

	repaired := RepairJSON([]byte(stripped))
	repairedErr := unmarshalFresh(repaired, v)
	if repairedErr == nil {
		return nil
	}

	return &jsonRecoveryError{
		strictErr:      strictErr,
		candidateErrs:  candidateErrs,
		repairedErr:    repairedErr,
		candidateCount: len(candidates),
	}
}

// unmarshalFresh decodes data into a brand-new value of v's pointed-to type
// and copies the result into v only when decoding succeeds. A failed decode
// therefore never mutates v, so successive recovery attempts in
// LenientUnmarshal cannot contaminate each other. Non-pointer or nil v falls
// back to plain json.Unmarshal, which reports the appropriate error.
func unmarshalFresh(data []byte, v any) error {
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return json.Unmarshal(data, v)
	}
	fresh := reflect.New(rv.Elem().Type())
	if err := json.Unmarshal(data, fresh.Interface()); err != nil {
		return err
	}
	rv.Elem().Set(fresh.Elem())
	return nil
}

type jsonRecoveryError struct {
	strictErr      error
	candidateErrs  []error
	repairedErr    error
	candidateCount int
}

const maxReportedJSONCandidateErrors = 10

func (e *jsonRecoveryError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "strict parse failed: %s", sanitizeJSONRecoveryError(e.strictErr))
	if e.candidateCount == 0 {
		b.WriteString("; recovery found no balanced JSON object or array")
	} else {
		fmt.Fprintf(&b, "; recovery failed for %d balanced JSON candidate(s)", e.candidateCount)
		reported := min(len(e.candidateErrs), maxReportedJSONCandidateErrors)
		for i, err := range e.candidateErrs[:reported] {
			fmt.Fprintf(&b, "; candidate %d: %s", i+1, sanitizeJSONRecoveryError(err))
		}
		if omitted := len(e.candidateErrs) - reported; omitted > 0 {
			fmt.Fprintf(&b, "; %d more candidate failures omitted", omitted)
		}
	}
	fmt.Fprintf(&b, "; final full-content repair failed: %s", sanitizeJSONRecoveryError(e.repairedErr))
	return b.String()
}

func sanitizeJSONRecoveryError(err error) string {
	if err == nil {
		return "<nil>"
	}
	return Redact(stripControl(err.Error()))
}

func (e *jsonRecoveryError) Unwrap() []error {
	errs := make([]error, 0, 2+len(e.candidateErrs))
	errs = append(errs, e.strictErr)
	errs = append(errs, e.candidateErrs...)
	errs = append(errs, e.repairedErr)
	return errs
}

// StripCodeFences removes leading and trailing markdown code fences such as
// ```json, ```javascript, or plain ``` from content. The inner payload is
// returned trimmed of surrounding whitespace.
func StripCodeFences(content string) string {
	s := strings.TrimSpace(content)
	if !strings.HasPrefix(s, "```") {
		return s
	}
	rest := strings.TrimPrefix(s, "```")
	if newline := strings.IndexByte(rest, '\n'); newline >= 0 {
		lang := strings.TrimSpace(rest[:newline])
		if lang == "" || isLanguageTag(lang) {
			rest = rest[newline+1:]
		}
	}
	if idx := strings.LastIndex(rest, "```"); idx >= 0 {
		rest = rest[:idx]
	}
	return strings.TrimSpace(rest)
}

func isLanguageTag(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-' && r != '+' {
			return false
		}
	}
	return true
}

// extractJSONCandidates locates every balanced JSON object or array in
// content, in order. Braces inside string literals are ignored, honoring the
// standard JSON escape sequences. An opening bracket that does not yield a
// balanced structure (e.g. one appearing in surrounding prose) is skipped and
// later candidates are still found.
func extractJSONCandidates(content string) []string {
	var candidates []string
	for pos := 0; pos < len(content); pos++ {
		c := content[pos]
		if c != '{' && c != '[' {
			continue
		}
		var close byte
		if c == '{' {
			close = '}'
		} else {
			close = ']'
		}
		if extracted, end, ok := scanBalanced(content, pos, c, close); ok {
			candidates = append(candidates, extracted)
			pos = end
		}
	}
	return candidates
}

func scanBalanced(content string, start int, open, close byte) (string, int, bool) {
	depth := 0
	inString := false
	escape := false
	for i := start; i < len(content); i++ {
		c := content[i]
		if escape {
			escape = false
			continue
		}
		if inString {
			if c == '\\' {
				escape = true
				continue
			}
			if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case open:
			depth++
		case close:
			depth--
			if depth == 0 {
				return content[start : i+1], i, true
			}
		}
	}
	return "", 0, false
}

// RepairJSON applies best-effort fixes to common malformations produced by
// language models: trailing commas before closing brackets, single-quoted
// string literals, // and /* */ comments, and Python-style True/False/None
// literals. The function preserves the contents of valid JSON strings.
func RepairJSON(data []byte) []byte {
	out := make([]byte, 0, len(data))
	inString := false
	stringQuote := byte(0)
	escape := false
	for i := 0; i < len(data); i++ {
		c := data[i]
		if escape {
			out = append(out, c)
			escape = false
			continue
		}
		if inString {
			if c == '\\' {
				// Single-quoted strings escape their own quote as \'. That
				// escape is invalid JSON inside the rewritten double-quoted
				// string, so emit a bare apostrophe instead.
				if stringQuote == '\'' && i+1 < len(data) && data[i+1] == '\'' {
					out = append(out, '\'')
					i++
					continue
				}
				out = append(out, c)
				escape = true
				continue
			}
			if c == stringQuote {
				inString = false
				if stringQuote == '\'' {
					out = append(out, '"')
					continue
				}
				out = append(out, c)
				continue
			}
			// Inside a single-quoted string, unescaped double quotes must be
			// escaped to keep the rewritten JSON valid.
			if stringQuote == '\'' && c == '"' {
				out = append(out, '\\', '"')
				continue
			}
			out = append(out, c)
			continue
		}

		// Strip line comments: // ... \n
		if c == '/' && i+1 < len(data) && data[i+1] == '/' {
			for i < len(data) && data[i] != '\n' {
				i++
			}
			if i < len(data) {
				out = append(out, '\n')
			}
			continue
		}
		// Strip block comments: /* ... */
		if c == '/' && i+1 < len(data) && data[i+1] == '*' {
			i += 2
			for i+1 < len(data) && (data[i] != '*' || data[i+1] != '/') {
				i++
			}
			i++ // points at '/', loop's i++ moves past it
			continue
		}

		if c == '"' {
			inString = true
			stringQuote = '"'
			out = append(out, c)
			continue
		}
		if c == '\'' {
			inString = true
			stringQuote = '\''
			out = append(out, '"')
			continue
		}

		// Trailing comma: "," followed by whitespace, then } or ]
		if c == ',' {
			j := i + 1
			for j < len(data) && isJSONSpace(data[j]) {
				j++
			}
			if j < len(data) && (data[j] == '}' || data[j] == ']') {
				continue
			}
		}

		// Replace Python-style literals when they appear as standalone tokens.
		if isIdentStart(c) {
			j := i
			for j < len(data) && isIdentPart(data[j]) {
				j++
			}
			word := string(data[i:j])
			switch word {
			case "True":
				out = append(out, []byte("true")...)
				i = j - 1
				continue
			case "False":
				out = append(out, []byte("false")...)
				i = j - 1
				continue
			case "None":
				out = append(out, []byte("null")...)
				i = j - 1
				continue
			}
		}

		out = append(out, c)
	}
	return out
}

func isJSONSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

func isIdentStart(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || c == '_'
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}
