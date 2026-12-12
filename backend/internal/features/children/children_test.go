package children

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"familyjournal/backend/internal/email"
	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/repositories"
	"familyjournal/backend/internal/services"
	"familyjournal/backend/internal/testdb"
)

func TestNormalizeRecordValidation(t *testing.T) {
	cases := []struct {
		typ, data string
		ok        bool
	}{
		{TypeMedication, `{"name":"Methylphenidat","dose":"10 mg","since":"2026-01-02","extra":"x"}`, true},
		{TypeMedication, `{"name":""}`, false},
		{TypeMedication, `{"name":"X","since":"02.01.2026"}`, false},
		{TypeAllergy, `{"name":"Erdnuss","severity":"severe"}`, true},
		{TypeAllergy, `{"name":"Erdnuss","severity":"deadly"}`, false},
		{TypeSize, `{"date":"2026-05-01","height_cm":121.5}`, true},
		{TypeSize, `{"date":"2026-05-01"}`, false},
		{TypeSize, `{"height_cm":120}`, false},
		{TypeDoctor, `{"name":"Dr. Weber","specialty":"Kinderarzt"}`, true},
		{"unknown", `{"name":"x"}`, false},
		{TypeDiagnosis, `null`, false},
	}
	for _, c := range cases {
		_, err := normalizeRecord(c.typ, json.RawMessage(c.data), nil, nil, nil, nil)
		if (err == nil) != c.ok {
			t.Errorf("%s %s: err = %v, want ok=%v", c.typ, c.data, err, c.ok)
		}
	}
	in, err := normalizeRecord(TypeMedication, json.RawMessage(`{"name":" Ritalin ","since":"2026-01-02","until":"2026-06-30","extra":1}`), nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if *in.ValidFrom != "2026-01-02" || *in.ValidTo != "2026-06-30" || strings.Contains(string(in.Data), "extra") || !strings.Contains(string(in.Data), `"name":"Ritalin"`) {
		t.Fatalf("unexpected normalized record %+v %s", in, in.Data)
	}
	// contact_id from data moves into the column; lookup fills missing details.
	lookup := func(id int64) (contactInfo, bool) { return contactInfo{Name: "Praxis Weber", Phone: "0711 1"}, id == 7 }
	in, err = normalizeRecord(TypeDoctor, json.RawMessage(`{"contact_id":7}`), nil, nil, nil, lookup)
	if err != nil || in.ContactID == nil || *in.ContactID != 7 || !strings.Contains(string(in.Data), "Praxis Weber") {
		t.Fatalf("contact fill: %v %+v", err, in)
	}
}

func TestPostTextMention(t *testing.T) {
	in, _ := normalizeRecord(TypeMedication, json.RawMessage(`{"name":"Ritalin","dose":"10 mg","schedule":"morgens"}`), nil, nil, nil, nil)
	if got := postText("de", "Lena", in); got != "Neue Medikation für @Lena: Ritalin (10 mg, morgens) #Medikation" {
		t.Fatal(got)
	}
	in, _ = normalizeRecord(TypeDiagnosis, json.RawMessage(`{"name":"ADHS","icd10":"f90.0"}`), nil, nil, nil, nil)
	if got := postText("en", "Anna Lena", in); got != "New diagnosis for Anna Lena: ADHS (F90.0) #Arzt" {
		t.Fatal(got)
	}
}

type fixture struct {
	s       *Service
	core    *services.Service
	owner   services.AccessScope
	other   services.AccessScope
	childID int64
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	conn := testdb.NewFor(t, "040_children.sql")
	repo := repositories.New(conn)
	core := services.New(repo, repo, repo, repo, repo, repo, repo, email.New(email.Config{}))
	scope := func(addr string) services.AccessScope {
		u, err := core.Register(addr, "secret1", "")
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.UpdateUserActive(u.ID, true); err != nil {
			t.Fatal(err)
		}
		sc, err := core.ResolveScope(u)
		if err != nil {
			t.Fatal(err)
		}
		return sc
	}
	f := fixture{s: &Service{DB: conn, Core: core}, core: core, owner: scope("owner@example.com"), other: scope("other@example.com")}
	child, err := core.CreatePerson(f.owner, "Lena", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	f.childID = child.ID
	return f
}

func withRole(s services.AccessScope, role string) services.AccessScope {
	s.MemberRole = role
	return s
}

func TestChildVaultPermissionsAndIsolation(t *testing.T) {
	f := newFixture(t)
	level := 3
	insurer, notes := "AOK", "Mag keine lauten Räume"
	if _, err := f.s.SaveProfile(f.owner, f.childID, Profile{CareLevel: &level, InsuranceProvider: &insurer, Notes: &notes}); err != nil {
		t.Fatal(err)
	}
	add := func(typ, data string) *CreateResult {
		t.Helper()
		res, err := f.s.CreateRecord(f.owner, f.childID, RecordRequest{Type: typ, Data: json.RawMessage(data)})
		if err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
		return res
	}
	add(TypeDiagnosis, `{"name":"ADHS","icd10":"F90.0"}`)
	add(TypeMedication, `{"name":"Ritalin","dose":"10 mg"}`)
	add(TypeMedication, `{"name":"Alt","since":"2020-01-01","until":"2021-01-01"}`)
	add(TypeAllergy, `{"name":"Erdnuss","severity":"severe"}`)
	add(TypeEmergencyContact, `{"name":"Oma","phone":"0711 123"}`)
	add(TypeDoctor, `{"name":"Dr. Weber","phone":"0711 999"}`)

	all, err := f.s.ListRecords(f.owner, f.childID, "")
	if err != nil || len(all) != 6 {
		t.Fatalf("owner records = %d, %v", len(all), err)
	}
	caregiver := withRole(f.owner, models.MemberCaregiver)
	limited, err := f.s.ListRecords(caregiver, f.childID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(limited) != 4 {
		t.Fatalf("caregiver should see 4 records, got %d", len(limited))
	}
	for _, r := range limited {
		if r.Type == TypeDiagnosis || strings.Contains(r.RawData, "Alt") {
			t.Fatalf("caregiver sees %s %s", r.Type, r.RawData)
		}
	}
	view, err := f.s.GetProfile(caregiver, f.childID)
	if err != nil || !view.Restricted || view.Profile.Notes != nil || view.Profile.CareLevel != nil || deref(view.Profile.InsuranceProvider) != "AOK" {
		t.Fatalf("caregiver profile %+v %v", view, err)
	}
	if _, err := f.s.CreateRecord(caregiver, f.childID, RecordRequest{Type: TypeAllergy, Data: json.RawMessage(`{"name":"x"}`)}); !errors.Is(err, services.ErrPermission) {
		t.Fatalf("caregiver write err = %v", err)
	}
	if _, err := f.s.ListRecords(withRole(f.owner, models.MemberViewer), f.childID, ""); !errors.Is(err, services.ErrPermission) {
		t.Fatalf("viewer err = %v", err)
	}
	if _, err := f.s.ListRecords(f.other, f.childID, ""); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("other family err = %v", err)
	}
	if err := f.s.DeleteRecord(f.other, all[0].ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("other family delete err = %v", err)
	}
	list, err := f.s.List(f.other)
	if err != nil || len(list) != 0 {
		t.Fatalf("other family children = %v %v", list, err)
	}

	pdf, name, err := f.s.EmergencySheet(caregiver, f.childID)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF")) || !strings.HasSuffix(name, ".pdf") {
		t.Fatalf("emergency sheet: %v %q", err, name)
	}
}

func TestRecordUpdateAndJournalPost(t *testing.T) {
	f := newFixture(t)
	res, err := f.s.CreateRecord(f.owner, f.childID, RecordRequest{Type: TypeMedication, Data: json.RawMessage(`{"name":"Ritalin","dose":"10 mg"}`), CreatePost: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.PostID == nil {
		t.Fatal("expected a journal post")
	}
	post, err := f.core.GetPost(f.owner, *res.PostID)
	if err != nil || !strings.Contains(post.Text, "@Lena") || !strings.Contains(post.Text, "#Medikation") {
		t.Fatalf("post %v %v", post, err)
	}
	upd, err := f.s.UpdateRecord(f.owner, res.Record.ID, RecordRequest{Type: TypeAllergy, Data: json.RawMessage(`{"name":"Ritalin","dose":"20 mg","until":"2026-01-31"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if upd.Type != TypeMedication || !strings.Contains(string(upd.Data), "20 mg") || deref(upd.ValidTo) != "2026-01-31" {
		t.Fatalf("update %+v %s", upd, upd.Data)
	}
	if err := f.s.DeleteRecord(f.owner, upd.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.CreateRecord(f.owner, 999999, RecordRequest{Type: TypeAllergy, Data: json.RawMessage(`{"name":"x"}`)}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("unknown child err = %v", err)
	}
}

// Deleting a person cascades to the child vault. Without child.write a person with
// vault data stays protected even after the child flag was removed.
func TestDeletePersonKeepsVaultWithoutChildWrite(t *testing.T) {
	f := newFixture(t)
	if _, err := f.s.CreateRecord(f.owner, f.childID, RecordRequest{Type: TypeAllergy, Data: json.RawMessage(`{"name":"Erdnuss"}`)}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.DB.Exec(`UPDATE persons SET is_child = FALSE WHERE id = ?`, f.childID); err != nil {
		t.Fatal(err)
	}
	repo := repositories.New(f.s.DB)
	if err := repo.DeletePerson(f.childID, f.owner.FamilyID, nil, false); !errors.Is(err, models.ErrForbidden) {
		t.Fatalf("delete without child.write = %v, want ErrForbidden", err)
	}
	var n int
	if err := f.s.DB.Get(&n, `SELECT COUNT(*) FROM child_records WHERE person_id = ?`, f.childID); err != nil || n != 1 {
		t.Fatalf("records after refused delete = %d, %v", n, err)
	}
	if err := repo.DeletePerson(f.childID, f.owner.FamilyID, nil, true); err != nil {
		t.Fatalf("delete with child.write: %v", err)
	}
}
