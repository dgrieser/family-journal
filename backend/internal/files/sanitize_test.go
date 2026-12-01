package files

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSanitizeNameKeepsUTF8(t *testing.T) {
	name := strings.Repeat("a", 199) + "ü.pdf" // "ü" spans bytes 199 and 200
	got := sanitizeName(name)
	if !utf8.ValidString(got) || len(got) > 200 || got != strings.Repeat("a", 199) {
		t.Fatalf("got %q (%d bytes)", got, len(got))
	}
	if got := sanitizeName("../x/\x01Bericht.pdf"); got != "Bericht.pdf" {
		t.Fatalf("got %q", got)
	}
}
