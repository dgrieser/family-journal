package incidents

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"familyjournal/backend/internal/files"
	"familyjournal/backend/internal/llm/mock"
	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/platform"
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
	db := testdb.NewFor(t, "061_incidents.sql")
	fs := &files.Service{DB: db, Dir: t.TempDir(), MaxBytes: 1 << 20, AllowedTypes: []string{"application/pdf", "text/plain", "image/png"}}
	return &fixture{db: db, svc: &Service{DB: db, Files: fs}}
}

func (f *fixture) family(t *testing.T) *models.Family {
	t.Helper()
	res, err := f.db.Exec(`INSERT INTO families (name, llm_enabled, created_at, updated_at) VALUES ('Familie', TRUE, UTC_TIMESTAMP(), UTC_TIMESTAMP())`)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return &models.Family{ID: id, Name: "Familie", Timezone: "Europe/Berlin", LLMEnabled: true}
}

func (f *fixture) member(t *testing.T, fam *models.Family, email, role string) services.AccessScope {
	t.Helper()
	res, err := f.db.Exec(`INSERT INTO users (email, password_hash, role, active, created_at, updated_at) VALUES (?, 'x', 'user', TRUE, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, email)
	if err != nil {
		t.Fatal(err)
	}
	uid, _ := res.LastInsertId()
	if _, err := f.db.Exec(`INSERT INTO family_members (family_id, user_id, role, created_at, updated_at) VALUES (?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, fam.ID, uid, role); err != nil {
		t.Fatal(err)
	}
	return services.AccessScope{UserID: uid, Role: models.RoleUser, FamilyID: fam.ID, MemberRole: role, Family: fam, Locale: "de"}
}

func (f *fixture) person(t *testing.T, fam *models.Family, by services.AccessScope, name string, child bool) int64 {
	t.Helper()
	res, err := f.db.Exec(`INSERT INTO persons (family_id, name, is_child, created_by_user_id, created_at, updated_at) VALUES (?, ?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, fam.ID, name, child, by.UserID)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

func TestIncidentsArePrivate(t *testing.T) {
	f := newFixture(t)
	fam := f.family(t)
	dad := f.member(t, fam, "dad@example.com", models.MemberParent)
	mum := f.member(t, fam, "mum@example.com", models.MemberOwner)
	admin := f.member(t, fam, "admin@example.com", models.MemberOwner)
	admin.Role = models.RoleAdmin
	viewer := f.member(t, fam, "viewer@example.com", models.MemberViewer)
	lena := f.person(t, fam, dad, "Lena", true)
	teacher := f.person(t, fam, dad, "Frau Berg", false)

	inc, err := f.svc.Create(dad, Input{OccurredAt: "2026-11-20T17:30", Location: "Schule", PersonIDs: []int64{lena, teacher}, Category: "handover", OriginalText: "Sie kam wie immer 40 Minuten zu spät."})
	if err != nil {
		t.Fatal(err)
	}
	// 17:30 in Berlin is 16:30 UTC in November.
	if !inc.OccurredAt.Equal(time.Date(2026, 11, 20, 16, 30, 0, 0, time.UTC)) || len(inc.Persons) != 2 || inc.Location == nil {
		t.Fatalf("unexpected incident %+v", inc)
	}

	// Nobody else reads it: not the owner, not a system admin.
	for _, other := range []services.AccessScope{mum, admin, viewer} {
		if _, err := f.svc.Get(other, inc.ID); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("member %d get err = %v", other.UserID, err)
		}
		if l, err := f.svc.List(other, Filter{}); err != nil || len(l) != 0 {
			t.Fatalf("member %d sees %d entries, err %v", other.UserID, len(l), err)
		}
		if _, err := f.svc.Update(other, inc.ID, Input{OccurredAt: "2026-11-20T17:30", OriginalText: "x"}); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("member %d update err = %v", other.UserID, err)
		}
		if err := f.svc.Delete(other, inc.ID); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("member %d delete err = %v", other.UserID, err)
		}
	}
	// Viewers keep their own log.
	if _, err := f.svc.Create(viewer, Input{OccurredAt: "2026-11-21T09:00", OriginalText: "Eigene Notiz"}); err != nil {
		t.Fatalf("viewer create: %v", err)
	}

	// Files of the entry are only reachable through it.
	file, err := f.svc.Files.SaveBytes([]byte("Foto-Beschreibung"), "notiz.txt", files.Meta{FamilyID: fam.ID, OwnerType: OwnerType, OwnerID: &inc.ID, UserID: dad.UserID})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.FilePath(dad, inc.ID, file.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.FilePath(mum, inc.ID, file.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("mum file err = %v", err)
	}

	// Validation.
	if _, err := f.svc.Create(dad, Input{OccurredAt: "2026-11-20T17:30", OriginalText: "  "}); err == nil {
		t.Fatal("empty text accepted")
	}
	if _, err := f.svc.Create(dad, Input{OccurredAt: "2026-11-20T17:30", OriginalText: "x", Category: "weather"}); err == nil {
		t.Fatal("invalid category accepted")
	}

	// Filters.
	if _, err := f.svc.Create(dad, Input{OccurredAt: "2026-10-01T08:00", OriginalText: "Früher", Category: "school"}); err != nil {
		t.Fatal(err)
	}
	if l, _ := f.svc.List(dad, Filter{PersonID: lena}); len(l) != 1 {
		t.Fatalf("person filter = %d", len(l))
	}
	if l, _ := f.svc.List(dad, Filter{Category: "school"}); len(l) != 1 {
		t.Fatalf("category filter = %d", len(l))
	}
	from := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	if l, _ := f.svc.List(dad, Filter{From: &from}); len(l) != 1 || l[0].ID != inc.ID || l[0].AttachmentCount != 1 {
		t.Fatalf("period filter = %+v", l)
	}
	if l, _ := f.svc.List(dad, Filter{}); len(l) != 2 || l[0].OccurredAt.After(l[1].OccurredAt) {
		t.Fatal("list must be chronological")
	}

	// Export of selected ids with original and signature.
	pdf, err := f.svc.PDF(dad, ExportOptions{Filter: Filter{IDs: []int64{inc.ID}}, WithOriginal: true, Signature: true})
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF")) {
		t.Fatalf("pdf err %v", err)
	}
	if _, err := f.svc.PDF(mum, ExportOptions{Filter: Filter{IDs: []int64{inc.ID}}}); err == nil {
		t.Fatal("mum exported dad's entry")
	}

	// Delete removes the entry and its files.
	if err := f.svc.Delete(dad, inc.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = f.db.Get(&n, `SELECT COUNT(*) FROM files WHERE owner_type = 'incident' AND owner_id = ?`, inc.ID)
	if n != 0 {
		t.Fatal("files not deleted")
	}
}

func TestFactualize(t *testing.T) {
	f := newFixture(t)
	fam := f.family(t)
	dad := f.member(t, fam, "dad@example.com", models.MemberParent)
	mum := f.member(t, fam, "mum@example.com", models.MemberOwner)
	original := `Sie kam wie immer viel zu spät, total respektlos. Sie sagte "Das geht dich nichts an".`
	inc, err := f.svc.Create(dad, Input{OccurredAt: "2026-11-20T17:30", OriginalText: original, Category: "handover"})
	if err != nil {
		t.Fatal(err)
	}
	m := mock.New("mock")
	fz := &Factualizer{D: &platform.Deps{DB: f.db, LLM: m.Client()}, Svc: f.svc}

	m.Reply(`{"protocol":"Am 20.11.2026 um 17:30 Uhr erfolgte die Übergabe verspätet. Die Mutter sagte: \"Das geht dich nichts an\".","facts":["Übergabe verspätet","Zitat"],"omitted_judgements":["total respektlos","wie immer"]}`)
	got, res, err := fz.Factualize(context.Background(), dad, inc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.OriginalText != original || got.FactualText == nil || !strings.Contains(*got.FactualText, "Das geht dich nichts an") || len(res.OmittedJudgements) != 2 {
		t.Fatalf("unexpected result %+v / %+v", got, res)
	}
	calls := m.Calls()
	if len(calls) != 1 || !strings.Contains(mock.LastUser(&calls[0]), original) || !strings.Contains(calls[0].System, "quote them verbatim") {
		t.Fatal("prompt does not carry the note and the rules")
	}

	// Others cannot factualize the entry; no LLM call happens.
	if _, _, err := fz.Factualize(context.Background(), mum, inc.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("mum factualize err = %v", err)
	}
	// Disabled AI is reported.
	off := *fam
	off.LLMEnabled = false
	scope := dad
	scope.Family = &off
	if _, _, err := fz.Factualize(context.Background(), scope, inc.ID); !errors.Is(err, platform.ErrAIDisabled) {
		t.Fatalf("disabled err = %v", err)
	}
	// Consent revoked after the request scope was loaded: the check under the lock wins.
	if _, err := f.db.Exec(`UPDATE families SET llm_enabled = FALSE WHERE id = ?`, fam.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := fz.Factualize(context.Background(), dad, inc.ID); !errors.Is(err, platform.ErrAIDisabled) {
		t.Fatalf("revoked err = %v", err)
	}
	if len(m.Calls()) != 1 {
		t.Fatal("unexpected LLM calls")
	}
}

func TestParseOccurredAt(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/Berlin")
	got, err := ParseOccurredAt("2026-07-01T10:00", loc)
	if err != nil || !got.Equal(time.Date(2026, 7, 1, 8, 0, 0, 0, time.UTC)) {
		t.Fatalf("local summer time: %v %v", got, err)
	}
	got, err = ParseOccurredAt("2026-07-01T10:00:00Z", loc)
	if err != nil || got.Hour() != 10 {
		t.Fatalf("rfc3339: %v %v", got, err)
	}
	if _, err := ParseOccurredAt("gestern", loc); err == nil {
		t.Fatal("invalid date accepted")
	}
}
