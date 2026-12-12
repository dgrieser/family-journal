package llm

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
)

// secretPatterns match credentials that must never reach logs or error
// messages shown to users.
const credentialName = `(?:bearer|token|api[_-]?key|authorization|x-api-key|private-token|password|passwd|secret|access_token|refresh_token|client_secret)`

var authCredential = regexp.MustCompile(`(?i)(\b(?:bearer|basic)\s+)[^\s,"';}]+`)

var quotedCredential = regexp.MustCompile(`(?i)(\b` + credentialName + `(?:["']?\s*[:=]\s*|\s+))("(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*')`)
var assignedCredential = regexp.MustCompile(`(?i)(\b` + credentialName + `["']?\s*[:=]\s*)([^\s,"';&}]+)`)

var urlCredentials = regexp.MustCompile(`(https?://)[^/\s<>"@]+@`)

var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b(bearer|token|api[_-]?key|authorization|x-api-key|private-token|password|passwd|secret)(["':=\s]+)([A-Za-z0-9._~+/=-]{8,})`),
	regexp.MustCompile(`\b(sk-[A-Za-z0-9_-]{16,}|sk-ant-[A-Za-z0-9_-]{16,}|gh[pousr]_[A-Za-z0-9]{20,}|glpat-[A-Za-z0-9_-]{16,}|rtl_[A-Za-z0-9_]{16,}|AIza[0-9A-Za-z_-]{30,})`),
}

// Redact masks credential-looking substrings.
func Redact(s string) string {
	s = urlCredentials.ReplaceAllString(s, "${1}[redacted]@")
	s = authCredential.ReplaceAllString(s, "${1}[redacted]")
	s = quotedCredential.ReplaceAllString(s, "${1}\"[redacted]\"")
	s = assignedCredential.ReplaceAllString(s, "${1}[redacted]")
	s = secretPatterns[0].ReplaceAllString(s, "$1$2[redacted]")
	return secretPatterns[1].ReplaceAllString(s, "[redacted]")
}

func stripControl(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
}

// RedactJSON masks strings after decoding, including escaped prompt contents.
// Credential fields are removed regardless of their value's length.
func RedactJSON(raw []byte) []byte {
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return []byte(`{}`)
	}
	var scrub func(any) any
	scrub = func(v any) any {
		switch x := v.(type) {
		case string:
			// Model messages often contain JSON whose snippet values contain
			// more JSON. Decode each layer so escaped credential keys receive
			// the same treatment as top-level diagnostic fields.
			var nested any
			if json.Unmarshal([]byte(x), &nested) == nil {
				switch nested.(type) {
				case map[string]any, []any, string:
					if encoded, err := json.Marshal(scrub(nested)); err == nil {
						return string(encoded)
					}
				}
			}
			return Redact(x)
		case []any:
			for i := range x {
				x[i] = scrub(x[i])
			}
		case map[string]any:
			for k, v := range x {
				switch strings.ToLower(strings.ReplaceAll(k, "-", "_")) {
				case "authorization", "api_key", "apikey", "password", "passwd", "secret", "token", "access_token", "refresh_token", "client_secret", "private_token", "x_api_key", "cookie", "set_cookie":
					x[k] = "[redacted]"
				default:
					x[k] = scrub(v)
				}
			}
		}
		return v
	}
	out, err := json.Marshal(scrub(value))
	if err != nil {
		return []byte(`{}`)
	}
	return out
}
