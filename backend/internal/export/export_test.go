package export

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestPDFRendersTableAcrossPages(t *testing.T) {
	doc := NewPDF(Options{Title: "Kontaktprotokoll", Subtitle: "Test – Ümlaute ß", Locale: "de", Location: time.UTC})
	doc.Meta([][2]string{{"Kind", "Lena"}, {"Zeitraum", "01.10.2026 – 30.11.2026"}})
	var rows [][]string
	for i := 0; i < 120; i++ {
		rows = append(rows, []string{"01.10.2026 08:00", "Praxis Dr. Müller", strings.Repeat("Langer Text mit Umbruch ", 5)})
	}
	doc.Table([]Column{{Header: "Datum", Width: 30}, {Header: "Kontakt", Width: 45}, {Header: "Notiz"}}, rows)
	doc.Signature()
	data, err := doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte("%PDF")) {
		t.Fatal("not a PDF")
	}
	if doc.Fpdf().PageNo() < 3 {
		t.Fatalf("expected several pages, got %d", doc.Fpdf().PageNo())
	}
}

func TestPDFSplitsRowsTallerThanAPage(t *testing.T) {
	doc := NewPDF(Options{Title: "Long", Locale: "en"})
	doc.Table([]Column{{Header: "Date", Width: 30}, {Header: "Text"}}, [][]string{{"x", strings.Repeat("line\n", 200)}, {"y", "end"}})
	if _, err := doc.Bytes(); err != nil {
		t.Fatal(err)
	}
	if doc.Fpdf().PageNo() < 3 {
		t.Fatalf("expected the long row to span pages, got %d", doc.Fpdf().PageNo())
	}
}

func TestPDFHandlesEmoji(t *testing.T) {
	doc := NewPDF(Options{Title: "Emoji 😀", Locale: "de"})
	doc.Meta([][2]string{{"Kind 👧", "Lena 🎉"}})
	doc.Heading("Heute 😀")
	doc.Paragraph("Schöner Tag 🌞")
	doc.Small("klein 🙂")
	doc.Table([]Column{{Header: "A 🅰", Width: 30}, {Header: "B"}}, [][]string{{"😀", "Text mit 🎈 Emoji"}})
	if _, err := doc.Bytes(); err != nil {
		t.Fatal(err)
	}
}

func TestCSVEscapesFormulas(t *testing.T) {
	data, err := CSV([]string{"a", "b"}, [][]string{{"=1+1", "x;y"}}, ';')
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	if !strings.HasPrefix(s, "\xef\xbb\xbfa;b\n") || !strings.Contains(s, "'=1+1;\"x;y\"") {
		t.Fatalf("unexpected csv: %q", s)
	}
}

func TestFormatMoney(t *testing.T) {
	if got := FormatMoney(123456, "EUR", "de"); got != "1.234,56 €" {
		t.Fatal(got)
	}
	if got := FormatMoney(-50, "CHF", "en"); got != "CHF -0.50" {
		t.Fatal(got)
	}
}
