package lists

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/notify"
	"familyjournal/backend/internal/services"
	"familyjournal/backend/internal/sharelinks"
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
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db := testdb.NewFor(t, "050_lists.sql")
	f := &fixture{db: db, s: &Service{DB: db, Notify: &notify.Service{DB: db}}}
	fam := createFamily(t, db, "A")
	f.owner = addMember(t, db, fam, "owner")
	f.parent = addMember(t, db, fam, "parent")
	f.caregiver = addMember(t, db, fam, "caregiver")
	f.viewer = addMember(t, db, fam, "viewer")
	f.stranger = addMember(t, db, createFamily(t, db, "B"), "owner")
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

func addMember(t *testing.T, db *sqlx.DB, fam *models.Family, role string) services.AccessScope {
	t.Helper()
	userSeq++
	res, err := db.Exec(`INSERT INTO users (email, password_hash, role, active, created_at, updated_at) VALUES (?, 'x', 'user', TRUE, UTC_TIMESTAMP(), UTC_TIMESTAMP())`,
		fmt.Sprintf("u%d-%s@example.com", userSeq, role))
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

func TestListFlowAndVisibility(t *testing.T) {
	f := newFixture(t)
	l, err := f.s.CreateList(f.caregiver, ListInput{Title: "Einkauf", Kind: "shopping"})
	if err != nil {
		t.Fatal(err)
	}
	milk, err := f.s.AddItem(f.caregiver, l.ID, ItemInput{Text: "Milch", Quantity: ptr("2")})
	if err != nil {
		t.Fatal(err)
	}
	bread, err := f.s.AddItem(f.parent, l.ID, ItemInput{Text: "Brot"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.SetDone(f.owner, l.ID, milk.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Reorder(f.owner, l.ID, []int64{bread.ID, milk.ID}); err != nil {
		t.Fatal(err)
	}
	got, items, err := f.s.GetList(f.viewer, l.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.OpenCount != 1 || got.TotalCount != 2 || items[0].ID != bread.ID || !items[1].Done {
		t.Fatalf("unexpected list state: %+v %+v", got, items)
	}
	if err := f.s.Reorder(f.owner, l.ID, []int64{bread.ID}); err == nil {
		t.Fatal("reorder with missing items must fail")
	}
	if err := f.s.UncheckAll(f.parent, l.ID); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := f.s.GetList(f.owner, l.ID); got.OpenCount != 2 {
		t.Fatalf("uncheck all: open %d", got.OpenCount)
	}

	// Viewer cannot write, other family cannot see.
	if _, err := f.s.AddItem(f.viewer, l.ID, ItemInput{Text: "x"}); !errors.Is(err, services.ErrPermission) {
		t.Fatalf("viewer add: %v", err)
	}
	if _, _, err := f.s.GetList(f.stranger, l.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("stranger get: %v", err)
	}

	// Parent lists are invisible to caregivers; private lists to everyone but the creator.
	pl, err := f.s.CreateList(f.parent, ListInput{Title: "Eltern", Visibility: "parents"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.CreateList(f.caregiver, ListInput{Title: "x", Visibility: "parents"}); err == nil {
		t.Fatal("caregiver must not create parent lists")
	}
	priv, err := f.s.CreateList(f.caregiver, ListInput{Title: "Privat", Visibility: "private"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.s.GetList(f.caregiver, pl.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("caregiver sees parent list: %v", err)
	}
	if _, _, err := f.s.GetList(f.owner, priv.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("owner sees private list: %v", err)
	}
	all, err := f.s.ListLists(f.owner, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 {
		t.Fatalf("owner should see 2 lists, got %d", len(all))
	}
	// Caregiver may not delete a list created by someone else.
	if err := f.s.DeleteList(f.caregiver, l.ID+0); err != nil {
		t.Fatalf("creator delete: %v", err)
	}
	if err := f.s.DeleteList(f.caregiver, pl.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("caregiver delete parent list: %v", err)
	}
}

func TestAssigneeNotificationAndSummary(t *testing.T) {
	f := newFixture(t)
	l, err := f.s.CreateList(f.owner, ListInput{Title: "Aufgaben", Kind: "todo", Pinned: true})
	if err != nil {
		t.Fatal(err)
	}
	item, err := f.s.AddItem(f.owner, l.ID, ItemInput{Text: "Anmeldung Schule", AssigneeUserID: &f.parent.UserID, DueAt: ptr("2026-12-03T10:00")})
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC); !item.DueAt.Equal(want) {
		t.Fatalf("due_at in family timezone: got %v want %v", item.DueAt, want)
	}
	if n := countNotifications(t, f.db, f.parent.UserID, "todo.assigned"); n != 1 {
		t.Fatalf("assigned notifications: %d", n)
	}
	// Editing without changing the assignee does not notify again.
	if _, err := f.s.UpdateItem(f.owner, l.ID, item.ID, ItemInput{Text: "Anmeldung Schule!", AssigneeUserID: &f.parent.UserID}); err != nil {
		t.Fatal(err)
	}
	if n := countNotifications(t, f.db, f.parent.UserID, "todo.assigned"); n != 1 {
		t.Fatalf("assigned notifications after edit: %d", n)
	}
	// Assignee must be a member of the family.
	if _, err := f.s.AddItem(f.owner, l.ID, ItemInput{Text: "x", AssigneeUserID: &f.stranger.UserID}); err == nil {
		t.Fatal("foreign assignee accepted")
	}
	sum, err := f.s.Summary(f.parent)
	if err != nil {
		t.Fatal(err)
	}
	if len(sum.Pinned) != 1 || sum.Pinned[0].OpenCount != 1 || len(sum.MyTodos) != 1 || sum.MyTodos[0].ItemID != item.ID {
		b, _ := json.Marshal(sum)
		t.Fatalf("unexpected summary %s", b)
	}
}

func TestRemindersAreIdempotent(t *testing.T) {
	f := newFixture(t)
	l, _ := f.s.CreateList(f.owner, ListInput{Title: "Aufgaben"})
	now := time.Now().UTC().Truncate(time.Second)
	due := now.Add(-10 * time.Minute).Format(time.RFC3339)
	remind := now.Add(-20 * time.Minute).Format(time.RFC3339)
	if _, err := f.s.AddItem(f.owner, l.ID, ItemInput{Text: "Termin", AssigneeUserID: &f.caregiver.UserID, DueAt: &due, RemindAt: &remind}); err != nil {
		t.Fatal(err)
	}
	old := now.Add(-72 * time.Hour).Format(time.RFC3339)
	if _, err := f.s.AddItem(f.owner, l.ID, ItemInput{Text: "Alt", DueAt: &old}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := f.s.RunReminders(context.Background(), now); err != nil {
			t.Fatal(err)
		}
	}
	if n := countNotifications(t, f.db, f.caregiver.UserID, "todo.due"); n != 2 {
		t.Fatalf("expected reminder + due notification once each, got %d", n)
	}
	if n := countNotifications(t, f.db, f.owner.UserID, "todo.due"); n != 0 {
		t.Fatalf("old item must not notify, got %d", n)
	}
}

func TestTemplates(t *testing.T) {
	f := newFixture(t)
	l, _ := f.s.CreateList(f.owner, ListInput{Title: "Wochenende", Kind: "packing"})
	_, _ = f.s.AddItem(f.owner, l.ID, ItemInput{Text: "Schlafanzug"})
	_, _ = f.s.AddItem(f.owner, l.ID, ItemInput{Text: "Zahnbürste"})
	tpl, err := f.s.SaveAsTemplate(f.owner, l.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if tpl.Title != "Wochenende" || len(tpl.Items) != 2 {
		t.Fatalf("template %+v", tpl)
	}
	nl, err := f.s.CreateList(f.parent, ListInput{Title: "Oma", Kind: "packing", TemplateID: &tpl.ID})
	if err != nil {
		t.Fatal(err)
	}
	if nl.TotalCount != 2 {
		t.Fatalf("list from template has %d items", nl.TotalCount)
	}
	if _, err := f.s.GetTemplate(f.stranger, tpl.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("stranger template: %v", err)
	}
	if err := f.s.DeleteTemplate(f.viewer, tpl.ID); !errors.Is(err, services.ErrPermission) {
		t.Fatalf("viewer delete template: %v", err)
	}
}

func TestShareResolver(t *testing.T) {
	f := newFixture(t)
	l, _ := f.s.CreateList(f.owner, ListInput{Title: "Wunschliste", Kind: "wishlist"})
	item, _ := f.s.AddItem(f.owner, l.ID, ItemInput{Text: "Lego https://example.com/lego", AssigneeUserID: &f.parent.UserID})
	priv, _ := f.s.CreateList(f.owner, ListInput{Title: "Privat", Visibility: "private"})
	r := shareResolver{s: f.s}
	if !r.Owns(f.owner.FamilyID, l.ID) || r.Owns(f.stranger.FamilyID, l.ID) || r.Owns(f.owner.FamilyID, priv.ID) {
		t.Fatal("Owns gives wrong answers")
	}
	link := sharelinks.Link{FamilyID: f.owner.FamilyID, TargetType: "list", TargetID: l.ID, Permission: "check"}
	v, err := r.View(link)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(v)
	want := fmt.Sprintf(`{"title":"Wunschliste","kind":"wishlist","items":[{"id":%d,"text":"Lego https://example.com/lego","quantity":null,"done":false}]}`, item.ID)
	if string(b) != want {
		t.Fatalf("view:\n got %s\nwant %s", b, want)
	}
	out, err := r.Action(link, []byte(fmt.Sprintf(`{"item_id":%d,"done":true}`, item.ID)))
	if err != nil {
		t.Fatal(err)
	}
	if !out.(PublicView).Items[0].Done {
		t.Fatal("action did not tick the item")
	}
	if _, err := r.Action(link, []byte(`{"item_id":999999,"done":true}`)); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("unknown item: %v", err)
	}
	// A link of another family cannot touch this list.
	foreign := sharelinks.Link{FamilyID: f.stranger.FamilyID, TargetID: l.ID, Permission: "check"}
	if _, err := r.View(foreign); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("foreign view: %v", err)
	}
}

func TestParseTime(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/Berlin")
	got, err := parseTime(ptr("2026-07-01T08:30"), loc)
	if err != nil || !got.Equal(time.Date(2026, 7, 1, 6, 30, 0, 0, time.UTC)) {
		t.Fatalf("local summer time: %v %v", got, err)
	}
	got, err = parseTime(ptr("2026-07-01T08:30:00Z"), loc)
	if err != nil || got.Hour() != 8 {
		t.Fatalf("rfc3339: %v %v", got, err)
	}
	if got, err := parseTime(ptr(""), loc); got != nil || err != nil {
		t.Fatal("empty must be nil")
	}
	if _, err := parseTime(ptr("morgen"), loc); err == nil {
		t.Fatal("garbage accepted")
	}
}

func ptr[T any](v T) *T { return &v }
