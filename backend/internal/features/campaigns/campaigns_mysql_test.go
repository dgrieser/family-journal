package campaigns

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/notify"
	"familyjournal/backend/internal/services"
	"familyjournal/backend/internal/testdb"

	"github.com/jmoiron/sqlx"
)

type fixture struct {
	db        *sqlx.DB
	s         *Service
	now       time.Time
	owner     services.AccessScope
	caregiver services.AccessScope
	viewer    services.AccessScope
	other     services.AccessScope
	childID   int64
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db := testdb.NewFor(t, "030_contacts_campaigns.sql")
	f := &fixture{db: db}
	loc, _ := time.LoadLocation("Europe/Berlin")
	f.now = time.Date(2026, 11, 30, 9, 0, 0, 0, loc).UTC() // Monday 09:00
	f.s = &Service{DB: db, Notify: &notify.Service{DB: db}, Now: func() time.Time { return f.now }}

	mustExec := func(q string, args ...any) int64 {
		t.Helper()
		res, err := db.Exec(q, args...)
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	family := func(name string) *models.Family {
		id := mustExec(`INSERT INTO families (name, timezone, created_at, updated_at) VALUES (?, 'Europe/Berlin', NOW(), NOW())`, name)
		return &models.Family{ID: id, Name: name, Timezone: "Europe/Berlin"}
	}
	member := func(fam *models.Family, email, role string) services.AccessScope {
		uid := mustExec(`INSERT INTO users (email, password_hash, role, active, display_name, locale, created_at, updated_at) VALUES (?, 'x', 'user', TRUE, ?, 'de', NOW(), NOW())`, email, strings.Split(email, "@")[0])
		mustExec(`INSERT INTO family_members (family_id, user_id, role, created_at, updated_at) VALUES (?, ?, ?, NOW(), NOW())`, fam.ID, uid, role)
		return services.AccessScope{UserID: uid, Role: models.RoleUser, FamilyID: fam.ID, MemberRole: role, Family: fam, Locale: "de"}
	}
	fam := family("Familie A")
	f.owner = member(fam, "owner@example.com", models.MemberOwner)
	f.caregiver = member(fam, "oma@example.com", models.MemberCaregiver)
	f.viewer = member(fam, "viewer@example.com", models.MemberViewer)
	f.other = member(family("Familie B"), "other@example.com", models.MemberOwner)
	f.childID = mustExec(`INSERT INTO persons (family_id, name, is_child, created_by_user_id, created_at, updated_at) VALUES (?, 'Lena', TRUE, ?, NOW(), NOW())`, fam.ID, f.owner.UserID)
	return f
}

func practice(name, phone, website string) ContactInput {
	return ContactInput{
		Name: name, Specialty: "Kinder- und Jugendpsychiatrie", Website: website, Street: "Hauptstr. 1", PostalCode: "10115", City: "Berlin",
		Phones: []Phone{{Number: phone}}, Emails: []Email{{Email: "info@example.com"}},
		Hours: weekdays([2]string{"08:00", "10:00"}),
	}
}

func TestCampaignFullFlow(t *testing.T) {
	f := newFixture(t)
	s := f.s
	camp, err := s.CreateCampaign(f.owner, CampaignInput{Title: "ADHS-Diagnostik für Lena", Goal: "Termin zur Diagnostik", PersonID: &f.childID})
	if err != nil {
		t.Fatal(err)
	}
	if camp.Status != CampaignActive || camp.FollowupDaysEmail != 5 || camp.PersonName == nil || *camp.PersonName != "Lena" {
		t.Fatalf("campaign = %+v", camp.Campaign)
	}
	a, err := s.CreateContact(f.owner, practice("Praxis Dr. Müller", "+49 30 111111", "www.mueller.de"))
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Phones) != 1 || !a.Phones[0].IsPrimary || len(a.Hours) != 5 || a.Website != "https://www.mueller.de" {
		t.Fatalf("contact = %+v", a)
	}
	// The caregiver adds a second practice inline and the first from the contact book.
	added, err := s.AddEntries(f.caregiver, camp.ID, AddEntriesInput{ContactIDs: []int64{a.ID}, Contact: &ContactInput{Name: "MVZ Kinderneurologie", Phones: []Phone{{Number: "030 222222"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(added) != 2 {
		t.Fatalf("added = %d", len(added))
	}
	// Adding the same contact again is skipped.
	again, err := s.AddEntries(f.owner, camp.ID, AddEntriesInput{ContactID: a.ID})
	if err != nil || len(again) != 0 {
		t.Fatalf("again = %v, %v", again, err)
	}
	entryA, entryB := added[0], added[1]
	if entryA.ContactID != a.ID {
		entryA, entryB = entryB, entryA
	}

	// Queue at Monday 09:00: A is reachable now, B has no hours (unknown).
	q, err := s.Queue(f.owner, camp.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(q) != 2 || q[0].EntryID != entryA.ID || q[0].Group != GroupReachable || q[1].Group != GroupUnknown || q[1].ReachableNow != nil {
		t.Fatalf("queue = %+v", q)
	}
	if q[0].CampaignTitle != camp.Title || len(q[0].HoursToday) != 1 || q[0].WindowCloses == nil {
		t.Fatalf("queue item = %+v", q[0])
	}

	// No answer: default status no_answer and next phone window (Tuesday 08:00).
	att, entry, err := s.LogAttempt(f.caregiver, entryA.ID, AttemptInput{Outcome: "no_answer", UsedValue: "+49 30 111111"})
	if err != nil {
		t.Fatal(err)
	}
	loc := f.owner.Location()
	if entry.Status != StatusNoAnswer || entry.NextActionAt == nil || !entry.NextActionAt.Equal(time.Date(2026, 12, 1, 8, 0, 0, 0, loc)) {
		t.Fatalf("entry after no_answer = %+v", entry)
	}
	if att.Channel != "phone" || att.Direction != "outbound" || att.ContactName != "Praxis Dr. Müller" || att.Edited || entry.Attempts != 1 {
		t.Fatalf("attempt = %+v", att)
	}
	defaults, err := s.AttemptDefaults(f.viewer, entryA.ID)
	if err != nil || defaults["sent"].Status != StatusAwaitingReply {
		t.Fatalf("defaults = %v, %v", defaults, err)
	}

	// Email sent to B with an explicit "no next action" override.
	_, entry, err = s.LogAttempt(f.owner, entryB.ID, AttemptInput{Channel: "email", Outcome: "sent", NextActionAt: OptTime{Set: true}})
	if err != nil {
		t.Fatal(err)
	}
	if entry.Status != StatusAwaitingReply || entry.NextActionAt != nil {
		t.Fatalf("entry B = %+v", entry)
	}

	// Edit by the author marks the row as edited; the viewer and other members may not.
	f.now = f.now.Add(10 * time.Minute)
	if _, err := s.UpdateAttempt(f.viewer, att.ID, AttemptInput{Outcome: "busy"}); !errors.Is(err, services.ErrPermission) {
		t.Fatalf("viewer edit err = %v", err)
	}
	edited, err := s.UpdateAttempt(f.caregiver, att.ID, AttemptInput{Outcome: "busy", Notes: "Besetzt, später nochmal"})
	if err != nil {
		t.Fatal(err)
	}
	if !edited.Edited || edited.Outcome != "busy" || !edited.OccurredAt.Equal(att.OccurredAt) {
		t.Fatalf("edited = %+v", edited)
	}

	// Reached: appointment. The appointment creates a calendar event.
	f.now = time.Date(2026, 12, 1, 8, 5, 0, 0, loc).UTC()
	reached, entry, err := s.LogAttempt(f.caregiver, entryA.ID, AttemptInput{Outcome: "reached", SpokenWith: "Frau Schmidt", NewStatus: StatusAppointment})
	if err != nil {
		t.Fatal(err)
	}
	if entry.Status != StatusAppointment || entry.NextActionAt != nil {
		t.Fatalf("entry after appointment = %+v", entry)
	}
	appt, err := s.CreateAppointment(f.caregiver, entryA.ID, AppointmentInput{Date: "2027-01-12", Time: "09:30", DurationMinutes: 90, Kind: "diagnostics", AttemptID: &reached.ID, FinishCampaign: true, ResultNote: "Termin am 12.01."})
	if err != nil {
		t.Fatal(err)
	}
	if appt.EventID == nil || appt.Location != "Hauptstr. 1, 10115 Berlin" || !appt.StartsAt.Equal(time.Date(2027, 1, 12, 9, 30, 0, 0, loc)) {
		t.Fatalf("appointment = %+v", appt)
	}
	// A retry with the same attempt (lost response) returns the booked appointment.
	retried, err := s.CreateAppointment(f.caregiver, entryA.ID, AppointmentInput{Date: "2027-01-12", Time: "09:30", DurationMinutes: 90, Kind: "diagnostics", AttemptID: &reached.ID})
	if err != nil || retried.ID != appt.ID {
		t.Fatalf("retry = %+v, %v; want appointment %d", retried, err, appt.ID)
	}
	var apptCount int
	if err := f.db.Get(&apptCount, `SELECT COUNT(*) FROM campaign_appointments WHERE attempt_id = ?`, reached.ID); err != nil || apptCount != 1 {
		t.Fatalf("appointments for attempt = %d, %v", apptCount, err)
	}
	var ev struct {
		Title     string        `db:"title"`
		Source    string        `db:"source"`
		SourceRef string        `db:"source_ref"`
		ContactID sql.NullInt64 `db:"contact_id"`
		EndsAt    time.Time     `db:"ends_at"`
	}
	if err := f.db.Get(&ev, `SELECT title, source, source_ref, contact_id, ends_at FROM events WHERE id = ?`, *appt.EventID); err != nil {
		t.Fatal(err)
	}
	if ev.Source != "campaign" || ev.SourceRef != "campaign_entry:"+itoa(entryA.ID) || ev.ContactID.Int64 != a.ID || ev.Title != "Diagnostik: Praxis Dr. Müller" ||
		!ev.EndsAt.Equal(time.Date(2027, 1, 12, 11, 0, 0, 0, loc)) {
		t.Fatalf("event = %+v", ev)
	}
	var participant int64
	if err := f.db.Get(&participant, `SELECT person_id FROM event_participants WHERE event_id = ?`, *appt.EventID); err != nil || participant != f.childID {
		t.Fatalf("participant = %d, %v", participant, err)
	}
	detail, err := s.GetCampaign(f.viewer, camp.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Status != CampaignDone || detail.ClosedAt == nil || detail.ResultNote != "Termin am 12.01." || detail.AppointmentCount != 1 ||
		detail.Counts[StatusAppointment] != 1 || detail.Counts[StatusAwaitingReply] != 1 || detail.Attempts != 3 {
		t.Fatalf("detail = %+v", detail.CampaignSummary)
	}

	// A move in the calendar shows up; a deletion keeps the row as "deleted in calendar".
	if _, err := f.db.Exec(`UPDATE events SET starts_at = ? WHERE id = ?`, time.Date(2027, 1, 14, 8, 0, 0, 0, time.UTC), *appt.EventID); err != nil {
		t.Fatal(err)
	}
	detail, _ = s.GetCampaign(f.owner, camp.ID)
	if !detail.Appointments[0].StartsAt.Equal(time.Date(2027, 1, 14, 8, 0, 0, 0, time.UTC)) || detail.Appointments[0].EventDeleted {
		t.Fatalf("moved = %+v", detail.Appointments[0])
	}

	// Exports.
	pdf, name, err := s.ExportPDF(f.viewer, camp.ID, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF")) || !strings.HasSuffix(name, ".pdf") {
		t.Fatalf("pdf %q", name)
	}
	csvData, _, err := s.ExportCSV(f.owner, camp.ID, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(strings.TrimPrefix(string(csvData), "\xef\xbb\xbf")), "\n")
	if len(lines) != 4 {
		t.Fatalf("csv lines = %d: %s", len(lines), csvData)
	}
	wantHeader := "Datum / Zeit;Kontakt;Fachrichtung;Ort;Kanal;Nummer / Adresse;Richtung;Ergebnis;Gesprächspartner;Dauer (min);Notizen;Neuer Status;Termin;Erfasst von;Bearbeitet"
	if lines[0] != wantHeader {
		t.Fatalf("csv header = %q", lines[0])
	}
	if !strings.Contains(lines[1], "besetzt") || !strings.HasSuffix(lines[1], ";ja") || !strings.Contains(lines[3], "Frau Schmidt") || !strings.Contains(lines[3], "Diagnostik") {
		t.Fatalf("csv rows = %q", lines[1:])
	}
	en := f.owner
	en.Locale = "en"
	csvEn, _, _ := s.ExportCSV(en, camp.ID, nil, nil)
	if !strings.Contains(string(csvEn), "Date / time,Contact,") {
		t.Fatalf("english csv = %s", csvEn)
	}
	// The period filter leaves out attempts outside the range.
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, loc)
	to := from.AddDate(0, 0, 1)
	csvPeriod, _, _ := s.ExportCSV(f.owner, camp.ID, &from, &to)
	if n := len(strings.Split(strings.TrimSpace(string(csvPeriod)), "\n")); n != 2 {
		t.Fatalf("period rows = %d", n)
	}

	if _, err := f.db.Exec(`DELETE FROM events WHERE id = ?`, *appt.EventID); err != nil {
		t.Fatal(err)
	}
	detail, _ = s.GetCampaign(f.owner, camp.ID)
	if !detail.Appointments[0].EventDeleted || detail.Appointments[0].EventID != nil {
		t.Fatalf("deleted = %+v", detail.Appointments[0])
	}

	// A contact in use cannot be deleted; the contact lists its campaign.
	if err := s.DeleteContact(f.owner, a.ID); !errors.Is(err, ErrContactInUse) {
		t.Fatalf("delete in use err = %v", err)
	}
	got, err := s.GetContact(f.viewer, a.ID)
	if err != nil || len(got.Campaigns) != 1 || got.Campaigns[0].Title != camp.Title || got.Campaigns[0].EntryStatus != StatusAppointment {
		t.Fatalf("contact campaigns = %+v, %v", got, err)
	}
	found, err := s.ListContacts(f.owner, "111 111", "")
	if err != nil || len(found) != 1 || found[0].ID != a.ID {
		t.Fatalf("search by phone = %v, %v", found, err)
	}

	// Archived filter.
	list, err := s.ListCampaigns(f.owner, "archived")
	if err != nil || len(list) != 1 || list[0].Counts[StatusAppointment] != 1 {
		t.Fatalf("archived = %+v, %v", list, err)
	}
	if list, _ := s.ListCampaigns(f.owner, ""); len(list) != 0 {
		t.Fatalf("active = %+v", list)
	}
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

func TestCampaignPermissionsAndIsolation(t *testing.T) {
	f := newFixture(t)
	s := f.s
	camp, err := s.CreateCampaign(f.owner, CampaignInput{Title: "Logopädie"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateContact(f.owner, practice("Praxis Sprachlos", "0711 1234", ""))
	if err != nil {
		t.Fatal(err)
	}
	entries, err := s.AddEntries(f.owner, camp.ID, AddEntriesInput{ContactID: c.ID})
	if err != nil {
		t.Fatal(err)
	}
	entryID := entries[0].ID

	// Viewer: read only.
	if _, err := s.GetCampaign(f.viewer, camp.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Queue(f.viewer, camp.ID); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"create campaign": second(s.CreateCampaign(f.viewer, CampaignInput{Title: "x"})),
		"create contact":  second(s.CreateContact(f.viewer, practice("x", "1", ""))),
		"add entries":     second(s.AddEntries(f.viewer, camp.ID, AddEntriesInput{ContactID: c.ID})),
		"log attempt":     third(s.LogAttempt(f.viewer, entryID, AttemptInput{Outcome: "no_answer"})),
		"update entry":    second(s.UpdateEntry(f.viewer, entryID, EntryUpdate{Note: ptr("x")})),
		"appointment":     second(s.CreateAppointment(f.viewer, entryID, AppointmentInput{Date: "2027-01-01", Time: "10:00"})),
		"import":          second(s.PreviewImport(f.viewer, ImportRequest{CSV: "Name\nA"})),
		"delete campaign": s.DeleteCampaign(f.viewer, camp.ID),
	} {
		if !errors.Is(err, services.ErrPermission) {
			t.Errorf("viewer %s: err = %v", name, err)
		}
	}
	// Caregiver may not delete a campaign of another member.
	if err := s.DeleteCampaign(f.caregiver, camp.ID); !errors.Is(err, services.ErrPermission) {
		t.Errorf("caregiver delete err = %v", err)
	}

	// Other family: invisible.
	if _, err := s.GetCampaign(f.other, camp.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("other get campaign err = %v", err)
	}
	if _, err := s.GetContact(f.other, c.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("other get contact err = %v", err)
	}
	if _, _, err := s.LogAttempt(f.other, entryID, AttemptInput{Outcome: "no_answer"}); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("other log attempt err = %v", err)
	}
	if _, err := s.AddEntries(f.other, camp.ID, AddEntriesInput{ContactID: c.ID}); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("other add entries err = %v", err)
	}
	otherCamp, err := s.CreateCampaign(f.other, CampaignInput{Title: "B"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddEntries(f.other, otherCamp.ID, AddEntriesInput{ContactID: c.ID}); err == nil {
		t.Error("other family must not add a foreign contact")
	}
	if list, _ := s.ListContacts(f.other, "", ""); len(list) != 0 {
		t.Errorf("other contacts = %d", len(list))
	}
	if list, _ := s.ListCampaigns(f.other, "all"); len(list) != 1 {
		t.Errorf("other campaigns = %d", len(list))
	}
	if q, _ := s.CrossQueue(f.other); len(q) != 0 {
		t.Errorf("other cross queue = %d", len(q))
	}
	if err := s.DeleteEntry(f.other, entryID); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("other delete entry err = %v", err)
	}
	if _, _, err := s.ExportPDF(f.other, camp.ID, nil, nil); err == nil {
		t.Error("other export must fail")
	}
	if _, err := s.CreateCampaign(f.other, CampaignInput{Title: "x", PersonID: &f.childID}); err == nil {
		t.Error("other family must not link a foreign child")
	}
}

func second[T any](_ T, err error) error        { return err }
func third[T, U any](_ T, _ U, err error) error { return err }
func ptr[T any](v T) *T                         { return &v }

func TestImportDryRunDuplicatesAndCommit(t *testing.T) {
	f := newFixture(t)
	s := f.s
	existing, err := s.CreateContact(f.owner, practice("Praxis Dr. Müller", "030 111111", "https://www.mueller.de/kontakt"))
	if err != nil {
		t.Fatal(err)
	}
	camp, _ := s.CreateCampaign(f.owner, CampaignInput{Title: "Ergotherapie"})
	if _, err := s.AddEntries(f.owner, camp.ID, AddEntriesInput{ContactID: existing.ID}); err != nil {
		t.Fatal(err)
	}
	csvText := "name;specialty;phone;email;website;street;postal_code;city;hours\n" +
		"Dr. Müller (neu);Ergo;+49 (0)30 111 111;;;;;Berlin;Mo-Fr 8-10\n" +
		"Ergo Mitte;Ergo;030 999;;http://mueller.de;;;Berlin;\n" +
		"Ergo Nord;Ergo;030 555;;;;;Berlin;Di 14-16\n" +
		"Ergo Nord Filiale;Ergo;0049 30 555;;;;;Berlin;\n" +
		";Ergo;;;;;;;\n"
	cid := camp.ID
	rows, err := s.PreviewImport(f.owner, ImportRequest{CSV: csvText, CampaignID: &cid})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 5 {
		t.Fatalf("rows = %d", len(rows))
	}
	if d := rows[0].Duplicates; len(d) != 1 || d[0].ContactID != existing.ID || d[0].Reason != "phone" || !d[0].InCampaign {
		t.Fatalf("row 1 duplicates = %+v", d)
	}
	if d := rows[1].Duplicates; len(d) != 1 || d[0].Reason != "website" {
		t.Fatalf("row 2 duplicates = %+v", d)
	}
	if len(rows[2].Duplicates) != 0 || len(rows[2].Contact.Hours) != 1 {
		t.Fatalf("row 3 = %+v", rows[2])
	}
	if d := rows[3].Duplicates; len(d) != 1 || d[0].Line != rows[2].Line || d[0].ContactID != 0 || d[0].Reason != "phone" {
		t.Fatalf("row 4 duplicates = %+v", d)
	}
	if len(rows[4].Errors) == 0 {
		t.Fatal("row 5 needs a name")
	}

	// Commit of the CSV: duplicates by phone/website reuse the contact; error rows and
	// rows that repeat a new contact of the same CSV (row 4) are skipped.
	res, err := s.CommitImport(f.owner, ImportRequest{CSV: csvText, CampaignID: &cid})
	if err != nil {
		t.Fatal(err)
	}
	if res.Created != 1 || res.Reused != 2 || res.Skipped != 2 || res.Added != 1 {
		t.Fatalf("result = %+v", res)
	}

	// Client rows (pasted list) with explicit choices.
	res, err = s.CommitImport(f.owner, ImportRequest{Rows: []ImportCommitRow{
		{Contact: ContactInput{Name: "Neu aus Liste", Phones: []Phone{{Number: "089 1"}}}},
		{Contact: ContactInput{Name: "Müller"}, ExistingContactID: &existing.ID},
		{Contact: ContactInput{Name: "Weg"}, Skip: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Created != 1 || res.Reused != 1 || res.Skipped != 1 || res.Added != 0 {
		t.Fatalf("rows result = %+v", res)
	}
	if _, err := s.CommitImport(f.other, ImportRequest{Rows: []ImportCommitRow{{ExistingContactID: &existing.ID}}}); err == nil {
		t.Fatal("other family must not reuse a foreign contact")
	}
}

func TestFollowupNotificationsAndCrossQueue(t *testing.T) {
	f := newFixture(t)
	s := f.s
	camp, _ := s.CreateCampaign(f.owner, CampaignInput{Title: "Diagnostik"})
	paused, _ := s.CreateCampaign(f.owner, CampaignInput{Title: "Pausiert", Status: CampaignPaused})
	c1, _ := s.CreateContact(f.owner, practice("Praxis Eins", "030 1", ""))
	c2, _ := s.CreateContact(f.owner, ContactInput{Name: "Praxis Zwei"})
	e1, _ := s.AddEntries(f.owner, camp.ID, AddEntriesInput{ContactID: c1.ID})
	e2, _ := s.AddEntries(f.owner, camp.ID, AddEntriesInput{ContactID: c2.ID})
	ep, _ := s.AddEntries(f.owner, paused.ID, AddEntriesInput{ContactID: c2.ID})
	due := f.now.Add(-time.Minute)
	if _, err := s.UpdateEntry(f.owner, e2[0].ID, EntryUpdate{Status: ptr(StatusCallback), NextActionAt: OptTime{Set: true, Value: &due}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateEntry(f.owner, ep[0].ID, EntryUpdate{Status: ptr(StatusCallback), NextActionAt: OptTime{Set: true, Value: &due}}); err != nil {
		t.Fatal(err)
	}

	q, err := s.CrossQueue(f.viewer)
	if err != nil {
		t.Fatal(err)
	}
	if len(q) != 2 || q[0].EntryID != e2[0].ID || !q[0].Due || q[1].EntryID != e1[0].ID || q[1].Group != GroupReachable || q[0].CampaignTitle != "Diagnostik" {
		t.Fatalf("cross queue = %+v", q)
	}

	for i := 0; i < 2; i++ {
		if err := s.RunFollowups(context.Background(), f.now); err != nil {
			t.Fatal(err)
		}
	}
	var n []struct {
		UserID int64  `db:"user_id"`
		Title  string `db:"title"`
		Link   string `db:"link"`
	}
	if err := f.db.Select(&n, `SELECT user_id, title, link FROM notifications WHERE kind = 'campaign.followup' ORDER BY user_id`); err != nil {
		t.Fatal(err)
	}
	// Owner and caregiver (campaigns.write), once each; not the viewer; not for the paused campaign.
	if len(n) != 2 || n[0].UserID != f.owner.UserID || n[1].UserID != f.caregiver.UserID || n[0].Title != "Wiedervorlage: Praxis Zwei" || n[0].Link != "/campaigns/"+itoa(camp.ID) {
		t.Fatalf("notifications = %+v", n)
	}
	// A new due date notifies again.
	later := f.now.Add(time.Hour)
	if _, err := s.UpdateEntry(f.owner, e2[0].ID, EntryUpdate{NextActionAt: OptTime{Set: true, Value: &later}}); err != nil {
		t.Fatal(err)
	}
	if err := s.RunFollowups(context.Background(), later.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	var count int
	_ = f.db.Get(&count, `SELECT COUNT(*) FROM notifications WHERE kind = 'campaign.followup'`)
	if count != 4 {
		t.Fatalf("notifications after new due date = %d", count)
	}
}

// A caregiver may delete an entry with only their own attempts, but not one that holds
// attempts of others.
func TestDeleteEntryProtectsOthersAttempts(t *testing.T) {
	f := newFixture(t)
	s := f.s
	camp, err := s.CreateCampaign(f.owner, CampaignInput{Title: "Logopädie"})
	if err != nil {
		t.Fatal(err)
	}
	var entryIDs []int64
	for _, name := range []string{"Praxis A", "Praxis B"} {
		c, err := s.CreateContact(f.owner, practice(name, "", ""))
		if err != nil {
			t.Fatal(err)
		}
		entries, err := s.AddEntries(f.owner, camp.ID, AddEntriesInput{ContactID: c.ID})
		if err != nil {
			t.Fatal(err)
		}
		entryIDs = append(entryIDs, entries[0].ID)
	}
	if _, _, err := s.LogAttempt(f.owner, entryIDs[0], AttemptInput{Channel: "email", Outcome: "sent"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.LogAttempt(f.caregiver, entryIDs[1], AttemptInput{Channel: "email", Outcome: "sent"}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteEntry(f.caregiver, entryIDs[0]); !errors.Is(err, services.ErrPermission) {
		t.Fatalf("caregiver deleted others' attempts: %v", err)
	}
	if err := s.DeleteEntry(f.caregiver, entryIDs[1]); err != nil {
		t.Fatalf("caregiver could not delete own entry: %v", err)
	}
	if err := s.DeleteEntry(f.owner, entryIDs[0]); err != nil {
		t.Fatalf("owner delete: %v", err)
	}
}

// A caregiver may delete their own campaign only while it holds no attempts of others.
func TestDeleteCampaignProtectsOthersAttempts(t *testing.T) {
	f := newFixture(t)
	s := f.s
	camp, err := s.CreateCampaign(f.caregiver, CampaignInput{Title: "Ergo"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateContact(f.owner, practice("Praxis C", "", ""))
	if err != nil {
		t.Fatal(err)
	}
	entries, err := s.AddEntries(f.caregiver, camp.ID, AddEntriesInput{ContactID: c.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.LogAttempt(f.owner, entries[0].ID, AttemptInput{Channel: "email", Outcome: "sent"}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteCampaign(f.caregiver, camp.ID); !errors.Is(err, services.ErrPermission) {
		t.Fatalf("caregiver deleted others' attempts: %v", err)
	}
	own, err := s.CreateCampaign(f.caregiver, CampaignInput{Title: "Eigene"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteCampaign(f.caregiver, own.ID); err != nil {
		t.Fatalf("own empty campaign: %v", err)
	}
}
