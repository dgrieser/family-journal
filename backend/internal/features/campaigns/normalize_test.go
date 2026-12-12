package campaigns

import (
	"reflect"
	"strings"
	"testing"
)

func TestNormalizePhone(t *testing.T) {
	cases := map[string]string{
		"+49 (0)30 123 45-6": "030123456",
		"+49 30 123456":      "030123456",
		"0049 30 123456":     "030123456",
		"030 / 123 456":      "030123456",
		"(030) 12 34 56":     "030123456",
		"+43 1 234 56":       "0043123456",
		"0043 1 234 56":      "0043123456",
		"Tel.: 07071-12345":  "0707112345",
		"":                   "",
		"keine Nummer":       "",
		"+49 0711 9876":      "07119876",
	}
	for in, want := range cases {
		if got := NormalizePhone(in); got != want {
			t.Errorf("NormalizePhone(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWebsiteHost(t *testing.T) {
	cases := map[string]string{
		"https://www.Praxis-Mueller.de/kontakt": "praxis-mueller.de",
		"praxis-mueller.de":                     "praxis-mueller.de",
		"http://praxis-mueller.de":              "praxis-mueller.de",
		"www.example.org/x?y=1":                 "example.org",
		"":                                      "",
	}
	for in, want := range cases {
		if got := WebsiteHost(in); got != want {
			t.Errorf("WebsiteHost(%q) = %q, want %q", in, got, want)
		}
	}
	if NormalizeWebsite("praxis.de") != "https://praxis.de" || NormalizeWebsite("http://a.de") != "http://a.de" {
		t.Fatal("NormalizeWebsite")
	}
}

func TestParseHours(t *testing.T) {
	got, err := ParseHours("Mo-Fr 08:00-10:00, 14-15 Uhr; Sa 9.30-11", "phone")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 11 {
		t.Fatalf("rows = %d: %+v", len(got), got)
	}
	if got[0] != (Hours{Kind: "phone", Weekday: 1, Opens: "08:00", Closes: "10:00"}) {
		t.Fatalf("first = %+v", got[0])
	}
	if got[10] != (Hours{Kind: "phone", Weekday: 6, Opens: "09:30", Closes: "11:00"}) {
		t.Fatalf("last = %+v", got[10])
	}

	// A second weekday group after a comma must not inherit the first group's days.
	if _, err := ParseHours("Mo 09:00-11:00, Di 13:00-15:00", "phone"); err == nil {
		t.Fatal("weekday group separated by a comma must be refused")
	}

	got, err = ParseHours("Di, Do: 8-12 | Fr–Mo 10:00 – 11:00", "opening")
	if err != nil {
		t.Fatal(err)
	}
	var days []int
	for _, h := range got {
		days = append(days, h.Weekday)
	}
	if !reflect.DeepEqual(days, []int{1, 2, 4, 5, 6, 7}) {
		t.Fatalf("days = %v", days)
	}

	got, err = ParseHours("8-9", "phone")
	if err != nil || len(got) != 5 {
		t.Fatalf("days default to Mon-Fri: %v %v", got, err)
	}
	for _, bad := range []string{"Mo geschlossen", "Xy 8-9", "Mo 10-9", "Mo 25:00-26:00"} {
		if _, err := ParseHours(bad, "phone"); err == nil {
			t.Errorf("ParseHours(%q) should fail", bad)
		}
	}
}

func TestValidateHours(t *testing.T) {
	got, err := ValidateHours([]Hours{{Weekday: 3, Opens: "8", Closes: "12:30"}, {Kind: "opening", Weekday: 1, Opens: "07:00", Closes: "24:00"}})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Kind != "phone" || got[0].Opens != "08:00" || got[1].Closes != "24:00" {
		t.Fatalf("%+v", got)
	}
	for _, bad := range []Hours{{Weekday: 0, Opens: "08:00", Closes: "09:00"}, {Weekday: 1, Opens: "09:00", Closes: "09:00"}, {Kind: "x", Weekday: 1, Opens: "08:00", Closes: "09:00"}} {
		if _, err := ValidateHours([]Hours{bad}); err == nil {
			t.Errorf("ValidateHours(%+v) should fail", bad)
		}
	}
}

func TestParseCSV(t *testing.T) {
	csvText := "\xef\xbb\xbfName;Fachrichtung;Telefon;E-Mail;Webseite;Straße;PLZ;Ort;Telefonzeiten\r\n" +
		"Praxis Dr. Müller;Kinder- und Jugendpsychiatrie;030 123456 | 030 654321;info@mueller.de;mueller.de;Hauptstr. 1;10115;Berlin;Mo-Fr 8-10\r\n" +
		"\r\n" +
		";;;;;;;;\r\n" +
		"Ohne Telefonzeiten;;+49 30 999;kaputt;;;;;irgendwann\r\n" +
		";Nur Fach;;;;;;;\r\n"
	rows, err := ParseCSV(csvText)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d", len(rows))
	}
	r := rows[0]
	if r.Line != 2 || r.Contact.Name != "Praxis Dr. Müller" || len(r.Contact.Phones) != 2 || !r.Contact.Phones[0].IsPrimary ||
		r.Contact.Website != "https://mueller.de" || len(r.Contact.Hours) != 5 || len(r.Errors) != 0 {
		t.Fatalf("row 1 = %+v", r)
	}
	if len(rows[1].Errors) == 0 || !strings.Contains(rows[1].Errors[0], "email") || len(rows[1].Warnings) == 0 {
		t.Fatalf("row 2 should have an email error and an hours warning: %+v", rows[1])
	}
	if len(rows[2].Errors) == 0 {
		t.Fatal("row without name must fail")
	}

	// Without header in the default column order, comma separated.
	rows, err = ParseCSV("Praxis A,Neurologie,0711 1,,,,,Stuttgart,\nPraxis B,Neurologie,0711 2,,,,,Stuttgart,")
	if err != nil || len(rows) != 2 || rows[1].Contact.City != "Stuttgart" || rows[0].Line != 1 {
		t.Fatalf("headerless: %+v %v", rows, err)
	}
}

// Separators inside quoted values do not decide the separator.
func TestDetectSeparatorIgnoresQuotedValues(t *testing.T) {
	cases := map[string]rune{
		"\"Praxis; Dr. A; B\",030 1,a@b.de\n":       ',',
		"name;phone;email\nA;1;x\n":                 ';',
		"name\tphone\nA\t1\n":                       '\t',
		"\"kaputt;quote,x\n":                        ';', // malformed: most frequent in first line (tie keeps ';')
		"\"Ergo, Mitte\";030 1;\"Berlin, Mitte\"\n": ';',
	}
	for text, want := range cases {
		if got := detectSeparator(text); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}

// The row limit applies to data rows, with and without a header.
func TestParseCSVRowLimit(t *testing.T) {
	rows := func(n int) string { return strings.Repeat("Dr. Weber;;030 1\n", n) }
	if _, err := ParseCSV(rows(maxImportRows)); err != nil {
		t.Fatalf("limit without header: %v", err)
	}
	if _, err := ParseCSV(rows(maxImportRows + 1)); err == nil {
		t.Fatal("limit+1 without header accepted")
	}
	if _, err := ParseCSV("Name;Fachrichtung;Telefon\n" + rows(maxImportRows)); err != nil {
		t.Fatalf("limit with header: %v", err)
	}
}
