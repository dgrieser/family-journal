package handovers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"familyjournal/backend/internal/email"
	"familyjournal/backend/internal/features/lists"
	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/notify"
	"familyjournal/backend/internal/repositories"
	"familyjournal/backend/internal/services"
	"familyjournal/backend/internal/testdb"

	"github.com/jmoiron/sqlx"
)

type fixture struct {
	db        *sqlx.DB
	s         *Service
	owner     services.AccessScope
	parent    services.AccessScope
	caregiver services.AccessScope
	viewer    services.AccessScope
	stranger  services.AccessScope
	childID   int64
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db := testdb.NewFor(t, "050_lists.sql", "051_handovers.sql")
	repo := repositories.New(db)
	journal := services.New(repo, repo, repo, repo, repo, repo, repo, email.New(email.Config{}))
	f := &fixture{db: db, s: &Service{DB: db, Notify: &notify.Service{DB: db}, Journal: journal}}
	fam := createFamily(t, db, "A")
	f.owner = addMember(t, db, fam, "owner", "Anna")
	f.parent = addMember(t, db, fam, "parent", "Ben")
	f.caregiver = addMember(t, db, fam, "caregiver", "Oma")
	f.viewer = addMember(t, db, fam, "viewer", "Gast")
	f.stranger = addMember(t, db, createFamily(t, db, "B"), "owner", "Fremd")
	res, err := db.Exec(`INSERT INTO persons (family_id, name, is_child, created_by_user_id, created_at, updated_at) VALUES (?, 'Lena', TRUE, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, fam.ID, f.owner.UserID)
	if err != nil {
		t.Fatal(err)
	}
	f.childID, _ = res.LastInsertId()
	return f
}

func createFamily(t *testing.T, db *sqlx.DB, name string) *models.Family {
	t.Helper()
	res, err := db.Exec(`INSERT INTO families (name, created_at, updated_at) VALUES (?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, name)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return &models.Family{ID: id, Name: name, Timezone: "Europe/Berlin", Currency: "EUR"}
}

var userSeq int

func addMember(t *testing.T, db *sqlx.DB, fam *models.Family, role, name string) services.AccessScope {
	t.Helper()
	userSeq++
	res, err := db.Exec(`INSERT INTO users (email, password_hash, role, active, display_name, created_at, updated_at) VALUES (?, 'x', 'user', TRUE, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`,
		fmt.Sprintf("u%d@example.com", userSeq), name)
	if err != nil {
		t.Fatal(err)
	}
	uid, _ := res.LastInsertId()
	if _, err := db.Exec(`INSERT INTO family_members (family_id, user_id, role, created_at, updated_at) VALUES (?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, fam.ID, uid, role); err != nil {
		t.Fatal(err)
	}
	return services.AccessScope{UserID: uid, Role: "user", FamilyID: fam.ID, MemberRole: role, Family: fam, Locale: "de"}
}

func countNotifications(t *testing.T, db *sqlx.DB, userID int64, kind string) int {
	t.Helper()
	var n int
	if err := db.Get(&n, `SELECT COUNT(*) FROM notifications WHERE user_id = ? AND kind = ?`, userID, kind); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestHandoverLifecycle(t *testing.T) {
	f := newFixture(t)
	ls := &lists.Service{DB: f.db}
	tpl, err := ls.CreateTemplate(f.owner, lists.TemplateInput{Title: "Wochenende", Items: []lists.TemplateItemInput{{Text: "Schlafanzug"}, {Text: "Medikamente"}}})
	if err != nil {
		t.Fatal(err)
	}
	h, err := f.s.Create(f.owner, Input{
		PersonID: &f.childID, FromUserID: &f.owner.UserID, ToUserID: &f.parent.UserID,
		ScheduledAt: "2026-12-04T17:30", Location: ptr("Bahnhof"), AddToCalendar: true, TemplateID: &tpl.ID,
		Items: []ItemInput{{Text: "Turnbeutel", Direction: "return"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !h.ScheduledAt.Equal(time.Date(2026, 12, 4, 16, 30, 0, 0, time.UTC)) {
		t.Fatalf("scheduled_at %v", h.ScheduledAt)
	}
	if h.TotalItems != 3 || h.OpenItems != 3 || h.EventID == nil || *h.PersonName != "Lena" || *h.ToName != "Ben" {
		t.Fatalf("unexpected handover %+v", h)
	}
	var ref string
	if err := f.db.Get(&ref, `SELECT source_ref FROM events WHERE id = ? AND source = 'handover'`, *h.EventID); err != nil || ref != fmt.Sprintf("handover:%d", h.ID) {
		t.Fatalf("calendar event: %q %v", ref, err)
	}

	// Tick the first item, keep IDs stable.
	items := make([]ItemInput, 0, len(h.Items))
	for i, it := range h.Items {
		items = append(items, ItemInput{ID: it.ID, Text: it.Text, Direction: it.Direction, Checked: i == 0})
	}
	h2, err := f.s.SetItems(f.caregiver, h.ID, items)
	if err != nil {
		t.Fatal(err)
	}
	if h2.OpenItems != 2 || h2.Items[0].ID != h.Items[0].ID {
		t.Fatalf("items after tick: %+v", h2.Items)
	}

	// Viewer cannot write; other families do not see it.
	if _, err := f.s.SetItems(f.viewer, h.ID, items); !errors.Is(err, services.ErrPermission) {
		t.Fatalf("viewer: %v", err)
	}
	if _, err := f.s.Get(f.stranger, h.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("stranger: %v", err)
	}
	if next, err := f.s.Next(f.viewer, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)); err != nil || next == nil || next.ID != h.ID || next.OpenItems != 2 {
		t.Fatalf("next: %+v %v", next, err)
	}

	in := Input{PersonID: &f.childID, FromUserID: &f.owner.UserID, ToUserID: &f.parent.UserID, ScheduledAt: "2026-12-04T17:30",
		Location: ptr("Bahnhof"), Sleep: ptr("gut"), Mood: ptr("fröhlich"), AddToCalendar: true}
	if _, err := f.s.Update(f.owner, h.ID, in); err != nil {
		t.Fatal(err)
	}
	done, err := f.s.Complete(f.owner, h.ID)
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != "done" || done.PostID == nil {
		t.Fatalf("complete: %+v", done)
	}
	var text string
	if err := f.db.Get(&text, `SELECT text FROM posts WHERE id = ?`, *done.PostID); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"#Uebergabe", "@Lena", "Schlaf: gut", "Stimmung: fröhlich", "Schlafanzug ✓"} {
		if !strings.Contains(text, want) {
			t.Fatalf("journal text misses %q:\n%s", want, text)
		}
	}
	if n := countNotifications(t, f.db, f.parent.UserID, "handover.new"); n != 1 {
		t.Fatalf("parent handover.new: %d", n)
	}
	if n := countNotifications(t, f.db, f.owner.UserID, "handover.new"); n != 0 {
		t.Fatalf("actor must not be notified: %d", n)
	}

	// After completion only notes can change.
	if _, err := f.s.SetItems(f.owner, h.ID, items); err == nil {
		t.Fatal("items of a completed handover changed")
	}
	in.Location = ptr("Schule")
	in.Notes = ptr("Jacke vergessen")
	after, err := f.s.Update(f.owner, h.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	if *after.Location != "Bahnhof" || after.Notes == nil || *after.Notes != "Jacke vergessen" {
		t.Fatalf("completed handover changed beyond notes: %+v", after)
	}
	if _, err := f.s.Complete(f.owner, h.ID); err == nil {
		t.Fatal("completed twice")
	}

	// Caregiver may not delete a handover created by someone else.
	if err := f.s.Delete(f.caregiver, h.ID); !errors.Is(err, services.ErrPermission) {
		t.Fatalf("caregiver delete: %v", err)
	}
	if err := f.s.Delete(f.owner, h.ID); err != nil {
		t.Fatal(err)
	}
	var events int
	_ = f.db.Get(&events, `SELECT COUNT(*) FROM events WHERE source = 'handover'`)
	if events != 0 {
		t.Fatalf("calendar event left after delete: %d", events)
	}
}

func TestReminderDedupeAndLeadTime(t *testing.T) {
	f := newFixture(t)
	now := time.Now().UTC().Truncate(time.Minute)
	at := now.Add(2 * time.Hour).Format(time.RFC3339)
	h, err := f.s.Create(f.parent, Input{PersonID: &f.childID, FromUserID: &f.owner.UserID, ToUserID: &f.parent.UserID, ScheduledAt: at,
		Items: []ItemInput{{Text: "Jacke"}}})
	if err != nil {
		t.Fatal(err)
	}
	// Ben only wants a reminder 1 hour before.
	if _, err := f.s.SaveSettings(f.parent, Settings{RemindHours: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.SaveSettings(f.parent, Settings{RemindHours: 500}); err == nil {
		t.Fatal("invalid lead time accepted")
	}
	for i := 0; i < 3; i++ {
		if err := f.s.RunReminders(context.Background(), now); err != nil {
			t.Fatal(err)
		}
	}
	if n := countNotifications(t, f.db, f.owner.UserID, "handover.reminder"); n != 1 {
		t.Fatalf("owner reminders: %d", n)
	}
	if n := countNotifications(t, f.db, f.parent.UserID, "handover.reminder"); n != 0 {
		t.Fatalf("parent reminded too early: %d", n)
	}
	var body string
	_ = f.db.Get(&body, `SELECT body FROM notifications WHERE user_id = ? AND kind = 'handover.reminder'`, f.owner.UserID)
	if !strings.Contains(body, "1 offene Punkte") {
		t.Fatalf("reminder body: %q", body)
	}
	if err := f.s.RunReminders(context.Background(), now.Add(70*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if n := countNotifications(t, f.db, f.parent.UserID, "handover.reminder"); n != 1 {
		t.Fatalf("parent reminders: %d", n)
	}
	// Completed handovers are not reminded.
	if _, err := f.s.Complete(f.parent, h.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.s.RunReminders(context.Background(), now.Add(80*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if n := countNotifications(t, f.db, f.owner.UserID, "handover.reminder"); n != 1 {
		t.Fatalf("owner reminders after done: %d", n)
	}
}

func TestJournalTextMentionsOnlySimpleNames(t *testing.T) {
	h := &Handover{ScheduledAt: time.Date(2026, 12, 4, 16, 30, 0, 0, time.UTC), PersonName: ptr("Lena Marie"), FromName: ptr("Anna"), ToName: ptr("Ben")}
	got := journalText("de", h, time.UTC)
	if strings.Contains(got, "@") || !strings.Contains(got, "(Lena Marie)") || !strings.HasPrefix(got, "#Uebergabe von Anna an Ben") {
		t.Fatalf("unexpected text: %s", got)
	}
	h.PersonName = ptr("Lena")
	if got := journalText("en", h, time.UTC); !strings.Contains(got, "(@Lena)") || !strings.Contains(got, "Time: 2026-12-04 16:30") {
		t.Fatalf("unexpected text: %s", got)
	}
}

func ptr[T any](v T) *T { return &v }
