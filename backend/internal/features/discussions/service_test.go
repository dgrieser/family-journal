package discussions

import (
	"bytes"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/notify"
	"familyjournal/backend/internal/services"
	"familyjournal/backend/internal/testdb"

	"github.com/jmoiron/sqlx"
)

type fixture struct {
	db  *sqlx.DB
	svc *Service
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db := testdb.NewFor(t, "060_discussions.sql")
	return &fixture{db: db, svc: &Service{DB: db, Notify: &notify.Service{DB: db}}}
}

func (f *fixture) family(t *testing.T, name string) *models.Family {
	t.Helper()
	res, err := f.db.Exec(`INSERT INTO families (name, created_at, updated_at) VALUES (?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, name)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return &models.Family{ID: id, Name: name, Timezone: "Europe/Berlin"}
}

func (f *fixture) member(t *testing.T, fam *models.Family, email, role string) services.AccessScope {
	t.Helper()
	res, err := f.db.Exec(`INSERT INTO users (email, password_hash, role, active, display_name, created_at, updated_at) VALUES (?, 'x', 'user', TRUE, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, email, strings.Split(email, "@")[0])
	if err != nil {
		t.Fatal(err)
	}
	uid, _ := res.LastInsertId()
	if _, err := f.db.Exec(`INSERT INTO family_members (family_id, user_id, role, created_at, updated_at) VALUES (?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, fam.ID, uid, role); err != nil {
		t.Fatal(err)
	}
	return services.AccessScope{UserID: uid, Role: models.RoleUser, FamilyID: fam.ID, MemberRole: role, Family: fam, Locale: "de"}
}

func (f *fixture) child(t *testing.T, fam *models.Family, owner services.AccessScope, name string) int64 {
	t.Helper()
	res, err := f.db.Exec(`INSERT INTO persons (family_id, name, is_child, created_by_user_id, created_at, updated_at) VALUES (?, ?, TRUE, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, fam.ID, name, owner.UserID)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

func (f *fixture) notifications(t *testing.T, userID int64) int {
	t.Helper()
	var n int
	if err := f.db.Get(&n, `SELECT COUNT(*) FROM notifications WHERE user_id = ? AND kind = 'discussion.message'`, userID); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestDiscussionFlow(t *testing.T) {
	f := newFixture(t)
	fam := f.family(t, "Familie")
	mum := f.member(t, fam, "mum@example.com", models.MemberOwner)
	dad := f.member(t, fam, "dad@example.com", models.MemberParent)
	grandma := f.member(t, fam, "grandma@example.com", models.MemberCaregiver)
	viewer := f.member(t, fam, "viewer@example.com", models.MemberViewer)
	lena := f.child(t, fam, mum, "Lena")

	// Default participants: owners and parents.
	d, err := f.svc.Create(mum, CreateInput{Title: "Schulwechsel", Topic: "school", PersonID: &lena, Message: "Wie wollen wir entscheiden?"})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Participants) != 2 || d.PersonName == nil || *d.PersonName != "Lena" || len(d.Messages) != 1 || !d.CanPost || !d.CanManage {
		t.Fatalf("unexpected discussion %+v", d)
	}
	if f.notifications(t, dad.UserID) != 1 || f.notifications(t, mum.UserID) != 0 {
		t.Fatal("dad should be notified about the first message, mum not")
	}

	// Dad has one unread message; the summary shows it.
	sum, err := f.svc.Summary(dad)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Open != 1 || sum.UnreadTotal != 1 || len(sum.Items) != 1 || sum.Items[0].Unread != 1 {
		t.Fatalf("unexpected summary %+v", sum)
	}
	if _, err := f.svc.Get(dad, d.ID); err != nil {
		t.Fatal(err)
	}
	if sum, _ = f.svc.Summary(dad); sum.UnreadTotal != 0 {
		t.Fatalf("expected read after opening, got %+v", sum)
	}

	// Dad answers; mum gets a notification and an unread count.
	if _, err := f.svc.AddMessage(dad, d.ID, "Lass uns nächste Woche telefonieren."); err != nil {
		t.Fatal(err)
	}
	list, err := f.svc.List(mum, StatusOpen)
	if err != nil || len(list) != 1 || list[0].Unread != 1 || list[0].MessageCount != 2 {
		t.Fatalf("list = %+v, err %v", list, err)
	}
	if f.notifications(t, mum.UserID) != 1 {
		t.Fatal("mum should be notified")
	}

	// The caregiver does not take part and does not see the discussion.
	if l, _ := f.svc.List(grandma, ""); len(l) != 0 {
		t.Fatalf("caregiver sees %d discussions", len(l))
	}
	if _, err := f.svc.Get(grandma, d.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("caregiver get err = %v", err)
	}
	if _, err := f.svc.AddMessage(grandma, d.ID, "Hallo"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("caregiver post err = %v", err)
	}
	// Viewers have no access at all.
	if _, err := f.svc.List(viewer, ""); !errors.Is(err, services.ErrPermission) {
		t.Fatalf("viewer list err = %v", err)
	}
	if _, err := f.svc.Create(viewer, CreateInput{Title: "x"}); !errors.Is(err, services.ErrPermission) {
		t.Fatalf("viewer create err = %v", err)
	}
	// Viewers cannot be participants.
	if _, err := f.svc.SetParticipants(mum, d.ID, []int64{mum.UserID, viewer.UserID}); err == nil {
		t.Fatal("viewer accepted as participant")
	}

	// Adding the caregiver gives access.
	if _, err := f.svc.SetParticipants(mum, d.ID, []int64{mum.UserID, dad.UserID, grandma.UserID}); err != nil {
		t.Fatal(err)
	}
	if l, _ := f.svc.List(grandma, ""); len(l) != 1 {
		t.Fatal("caregiver should see the discussion now")
	}
	// The caregiver did not create it and may not change participants.
	if _, err := f.svc.SetParticipants(grandma, d.ID, []int64{grandma.UserID}); !errors.Is(err, services.ErrPermission) {
		t.Fatalf("caregiver participants err = %v", err)
	}

	// Closing needs a note; closed threads take no messages; reopening works.
	if _, err := f.svc.Close(dad, d.ID, "  "); err == nil {
		t.Fatal("closed without result note")
	}
	closed, err := f.svc.Close(dad, d.ID, "Lena bleibt an ihrer Schule.")
	if err != nil {
		t.Fatal(err)
	}
	if closed.Status != StatusClosed || closed.ResultNote == nil || closed.Messages[len(closed.Messages)-1].Kind != KindClosed {
		t.Fatalf("unexpected closed discussion %+v", closed)
	}
	if _, err := f.svc.AddMessage(mum, d.ID, "Noch etwas"); err == nil {
		t.Fatal("message accepted in closed discussion")
	}
	if l, _ := f.svc.List(mum, StatusClosed); len(l) != 1 {
		t.Fatal("closed filter")
	}
	reopened, err := f.svc.Reopen(mum, d.ID)
	if err != nil || reopened.Status != StatusOpen || reopened.ResultNote != nil {
		t.Fatalf("reopen = %+v, err %v", reopened, err)
	}

	// Export contains the thread.
	thread, err := f.svc.Thread(mum, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	pdf, err := PDF(mum, thread, true)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF")) {
		t.Fatalf("pdf err %v", err)
	}
	csv, err := CSV(mum, thread)
	if err != nil || !strings.Contains(string(csv), "Lena bleibt an ihrer Schule.") || !strings.Contains(string(csv), "Wieder geöffnet") {
		t.Fatalf("csv = %s, err %v", csv, err)
	}
}

func TestDiscussionFamilyIsolation(t *testing.T) {
	f := newFixture(t)
	famA := f.family(t, "A")
	famB := f.family(t, "B")
	ownerA := f.member(t, famA, "a@example.com", models.MemberOwner)
	ownerB := f.member(t, famB, "b@example.com", models.MemberOwner)
	childB := f.child(t, famB, ownerB, "Max")

	d, err := f.svc.Create(ownerA, CreateInput{Title: "Ferien", Topic: "holidays"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Get(ownerB, d.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("other family get err = %v", err)
	}
	if l, _ := f.svc.List(ownerB, ""); len(l) != 0 {
		t.Fatal("other family sees discussion")
	}
	// Persons and participants of another family are rejected.
	if _, err := f.svc.Create(ownerA, CreateInput{Title: "x", PersonID: &childB}); err == nil {
		t.Fatal("child of other family accepted")
	}
	if _, err := f.svc.Create(ownerA, CreateInput{Title: "x", ParticipantIDs: []int64{ownerB.UserID}}); err == nil {
		t.Fatal("member of other family accepted")
	}
	if _, err := f.svc.Create(ownerA, CreateInput{Title: "x", Topic: "weather"}); err == nil {
		t.Fatal("invalid topic accepted")
	}
}
