package finances

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"familyjournal/backend/internal/files"
	"familyjournal/backend/internal/llm/mock"
	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/notify"
	"familyjournal/backend/internal/platform"
	"familyjournal/backend/internal/services"
	"familyjournal/backend/internal/testdb"

	"github.com/jmoiron/sqlx"
)

// ---- pure logic ----

func TestEqualSharesSumToFullShare(t *testing.T) {
	got := EqualShares([]int64{3, 1, 2})
	sum := 0
	for _, s := range got {
		sum += s.BasisPoints
	}
	if sum != FullShare || got[0].UserID != 1 || got[0].BasisPoints != 3334 || got[2].BasisPoints != 3333 {
		t.Fatalf("unexpected shares %+v", got)
	}
}

func TestValidateShares(t *testing.T) {
	members := []int64{1, 2}
	if _, err := ValidateShares([]Share{{UserID: 1, BasisPoints: 7000}, {UserID: 2, BasisPoints: 3000}}, members); err != nil {
		t.Fatal(err)
	}
	cases := map[string][]Share{
		"sum too low":  {{UserID: 1, BasisPoints: 5000}, {UserID: 2, BasisPoints: 4000}},
		"sum too high": {{UserID: 1, BasisPoints: 6000}, {UserID: 2, BasisPoints: 5000}},
		"not a member": {{UserID: 1, BasisPoints: 5000}, {UserID: 9, BasisPoints: 5000}},
		"duplicate":    {{UserID: 1, BasisPoints: 5000}, {UserID: 1, BasisPoints: 5000}},
		"negative":     {{UserID: 1, BasisPoints: 11000}, {UserID: 2, BasisPoints: -1000}},
		"empty":        {},
	}
	for name, shares := range cases {
		if _, err := ValidateShares(shares, members); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	got, err := ValidateShares([]Share{{UserID: 1, BasisPoints: 10000}, {UserID: 2, BasisPoints: 0}}, members)
	if err != nil || len(got) != 1 {
		t.Fatalf("zero share must be dropped: %+v %v", got, err)
	}
}

func TestResolveSharesUsesCategoryDefault(t *testing.T) {
	members := []int64{1, 2}
	mode, shares, err := ResolveShares("", nil, 1, members, []Share{{UserID: 1, BasisPoints: 7000}, {UserID: 2, BasisPoints: 3000}})
	if err != nil || mode != SplitCustom || shares[0].BasisPoints != 7000 {
		t.Fatalf("%s %+v %v", mode, shares, err)
	}
	// A default naming a former member falls back to an equal split.
	mode, shares, _ = ResolveShares("", nil, 1, members, []Share{{UserID: 1, BasisPoints: 7000}, {UserID: 5, BasisPoints: 3000}})
	if mode != SplitEqual || shares[0].BasisPoints != 5000 {
		t.Fatalf("%s %+v", mode, shares)
	}
	mode, shares, _ = ResolveShares(SplitFullSelf, nil, 2, members, nil)
	if mode != SplitFullSelf || len(shares) != 1 || shares[0].UserID != 2 {
		t.Fatalf("%s %+v", mode, shares)
	}
}

func TestSplitAmountAddsUp(t *testing.T) {
	for _, amount := range []int64{1, 100, 999, 1001, 123457} {
		parts := SplitAmount(amount, []Share{{BasisPoints: 3334}, {BasisPoints: 3333}, {BasisPoints: 3333}})
		if parts[0]+parts[1]+parts[2] != amount {
			t.Fatalf("amount %d split into %v", amount, parts)
		}
	}
}

func TestFirstOccurrenceFrom(t *testing.T) {
	d := func(s string) time.Time { v, _ := ParseDate(s); return v.Time }
	got := FirstOccurrenceFrom(d("2026-01-31"), nil, "monthly", 1, d("2026-02-10"))
	if got == nil || got.Format("2006-01-02") != "2026-02-28" {
		t.Fatalf("clamped month end: %v", got)
	}
	got = FirstOccurrenceFrom(d("2026-01-31"), nil, "monthly", 1, d("2026-03-01"))
	if got.Format("2006-01-02") != "2026-03-31" {
		t.Fatalf("month after clamp keeps the day: %v", got)
	}
	got = FirstOccurrenceFrom(d("2026-11-02"), nil, "weekly", 2, d("2026-11-30"))
	if got.Format("2006-01-02") != "2026-11-30" {
		t.Fatalf("every 2 weeks: %v", got)
	}
	end := d("2026-06-01")
	if got := FirstOccurrenceFrom(d("2026-01-15"), &end, "monthly", 1, d("2026-07-01")); got != nil {
		t.Fatalf("ended plan returned %v", got)
	}
	got = FirstOccurrenceFrom(d("2024-02-29"), nil, "yearly", 1, d("2025-01-01"))
	if got.Format("2006-01-02") != "2025-02-28" {
		t.Fatalf("leap day yearly: %v", got)
	}
}

// ---- database ----

type fixture struct {
	db        *sqlx.DB
	d         *platform.Deps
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
	db := testdb.NewFor(t, "052_finances.sql")
	d := &platform.Deps{
		DB:     db,
		Files:  &files.Service{DB: db, Dir: t.TempDir(), MaxBytes: 5 << 20, AllowedTypes: []string{"image/png"}},
		Notify: &notify.Service{DB: db},
	}
	f := &fixture{db: db, d: d, s: NewService(d)}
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

func TestCaregiverAndViewerAreDenied(t *testing.T) {
	f := newFixture(t)
	from, to := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	for _, scope := range []services.AccessScope{f.caregiver, f.viewer} {
		checks := map[string]error{}
		_, checks["categories"] = f.s.Categories(scope)
		_, checks["expenses"] = f.s.Expenses(scope, ExpenseFilter{})
		_, checks["create"] = f.s.CreateExpense(scope, ExpenseInput{Title: "x", AmountCents: 100, SpentOn: "2026-11-30"})
		_, checks["plans"] = f.s.Plans(scope)
		_, checks["report"] = f.s.BuildReport(scope, from, to, "month", "total")
		_, _, checks["pdf"] = f.s.ExportPDF(scope, from, to)
		_, _, checks["csv"] = f.s.ExportCSV(scope, from, to)
		for name, err := range checks {
			if !errors.Is(err, services.ErrPermission) {
				t.Errorf("%s %s: %v", scope.MemberRole, name, err)
			}
		}
	}
}

func TestExpenseSplitAndReport(t *testing.T) {
	f := newFixture(t)
	cats, err := f.s.Categories(f.owner)
	if err != nil {
		t.Fatal(err)
	}
	if len(cats) != len(defaultCategories) || *cats[0].Key != "clothing" || cats[0].Name != "Kleidung" {
		t.Fatalf("default categories: %+v", cats[0])
	}
	// A change of case only is a rename: the name is no longer translated by key.
	renamed, err := f.s.UpdateCategory(f.owner, cats[1].ID, CategoryInput{Name: strings.ToUpper(cats[1].Name)})
	if err != nil || renamed.Key != nil || renamed.Name != strings.ToUpper(cats[1].Name) {
		t.Fatalf("case-only rename = %+v, %v", renamed, err)
	}
	health := cats[3]
	if _, err := f.s.UpdateCategory(f.owner, health.ID, CategoryInput{Name: health.Name, DefaultShares: []Share{{UserID: f.owner.UserID, BasisPoints: 7000}, {UserID: f.parent.UserID, BasisPoints: 3000}}}); err != nil {
		t.Fatal(err)
	}

	// Equal split, paid by Anna.
	e1, err := f.s.CreateExpense(f.owner, ExpenseInput{Title: "Winterjacke", AmountCents: 8001, SpentOn: "2026-10-05", SplitMode: SplitEqual, CategoryID: &cats[0].ID, PersonID: &f.childID})
	if err != nil {
		t.Fatal(err)
	}
	if len(e1.Shares) != 2 || e1.Shares[0].AmountCents+e1.Shares[1].AmountCents != 8001 || e1.Currency != "EUR" {
		t.Fatalf("equal split: %+v", e1.Shares)
	}
	// Category default 70/30, paid by Ben.
	e2, err := f.s.CreateExpense(f.parent, ExpenseInput{Title: "Brille", AmountCents: 10000, SpentOn: "2026-11-10", CategoryID: &health.ID})
	if err != nil {
		t.Fatal(err)
	}
	if e2.SplitMode != SplitCustom || e2.Shares[0].BasisPoints != 7000 {
		t.Fatalf("category default not used: %+v", e2)
	}
	// Full self: no share for the other parent.
	if _, err := f.s.CreateExpense(f.parent, ExpenseInput{Title: "Kino", AmountCents: 2000, SpentOn: "2026-11-12", SplitMode: SplitFullSelf}); err != nil {
		t.Fatal(err)
	}
	// Invalid custom split and foreign payer are rejected.
	if _, err := f.s.CreateExpense(f.owner, ExpenseInput{Title: "x", AmountCents: 100, SpentOn: "2026-11-12", SplitMode: SplitCustom,
		Shares: []Share{{UserID: f.owner.UserID, BasisPoints: 5000}, {UserID: f.caregiver.UserID, BasisPoints: 5000}}}); err == nil {
		t.Fatal("caregiver share accepted")
	}
	if _, err := f.s.CreateExpense(f.owner, ExpenseInput{Title: "x", AmountCents: 100, SpentOn: "2026-11-12", PaidByUserID: &f.stranger.UserID}); err == nil {
		t.Fatal("foreign payer accepted")
	}
	if _, err := f.s.Expense(f.stranger, e1.ID); err == nil {
		t.Fatal("other family sees the expense")
	}
	var notified int
	_ = f.db.Get(&notified, `SELECT COUNT(*) FROM notifications WHERE user_id = ? AND kind = 'expense.new'`, f.parent.UserID)
	if notified != 1 {
		t.Fatalf("parent expense.new: %d", notified)
	}
	_ = f.db.Get(&notified, `SELECT COUNT(*) FROM notifications WHERE user_id = ? AND kind = 'expense.new'`, f.caregiver.UserID)
	if notified != 0 {
		t.Fatal("caregiver must not be notified about finances")
	}

	from, to := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	r, err := f.s.BuildReport(f.owner, from, to, "month", "total")
	if err != nil {
		t.Fatal(err)
	}
	if r.TotalCents != 20001 || len(r.Groups) != 3 || r.Groups[0].AmountCents != 0 || r.Groups[2].AmountCents != 12000 {
		t.Fatalf("month report: %+v", r)
	}
	bal := map[int64]BalanceRow{}
	for _, b := range r.Balance {
		bal[b.UserID] = b
	}
	// Anna paid 80.01, share 40.01 + 70.00 = 110.01 -> -30.00. Ben paid 120.00, share 40.00 + 30.00 + 20.00 = 90.00 -> +30.00.
	if bal[f.owner.UserID].BalanceCents != -3000 || bal[f.parent.UserID].BalanceCents != 3000 {
		t.Fatalf("balance: %+v", r.Balance)
	}
	own, err := f.s.BuildReport(f.parent, from, to, "category", "own")
	if err != nil {
		t.Fatal(err)
	}
	if own.TotalCents != 9000 {
		t.Fatalf("own share total: %d", own.TotalCents)
	}
	pdf, _, err := f.s.ExportPDF(f.owner, from, to)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF")) {
		t.Fatalf("pdf: %v", err)
	}
	csv, name, err := f.s.ExportCSV(f.owner, from, to)
	if err != nil || !strings.Contains(string(csv), "Winterjacke") || !strings.Contains(string(csv), "80,01") || !strings.HasSuffix(name, ".csv") {
		t.Fatalf("csv: %v\n%s", err, csv)
	}
}

func TestPlanGenerationIsIdempotent(t *testing.T) {
	f := newFixture(t)
	created := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	p, err := f.s.CreatePlan(f.owner, PlanInput{Title: "Musikschule", AmountCents: 4500, Interval: "monthly", EveryN: 1, StartOn: "2026-01-15"}, created)
	if err != nil {
		t.Fatal(err)
	}
	if p.NextRun == nil || p.NextRun.String() != "2026-12-15" {
		t.Fatalf("plan must not book the past: next_run %v", p.NextRun)
	}
	count := func() int {
		var n int
		_ = f.db.Get(&n, `SELECT COUNT(*) FROM expenses WHERE plan_id = ?`, p.ID)
		return n
	}
	if err := f.s.RunPlans(context.Background(), created); err != nil {
		t.Fatal(err)
	}
	if count() != 0 {
		t.Fatal("expenses booked at creation")
	}
	day := time.Date(2026, 12, 15, 6, 0, 0, 0, time.UTC)
	for i := 0; i < 3; i++ {
		if err := f.s.RunPlans(context.Background(), day); err != nil {
			t.Fatal(err)
		}
	}
	if count() != 1 {
		t.Fatalf("expected 1 expense, got %d", count())
	}
	// Resetting next_run (as after a crash) does not book twice thanks to the unique key.
	if _, err := f.db.Exec(`UPDATE expense_plans SET next_run = '2026-12-15' WHERE id = ?`, p.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.s.RunPlans(context.Background(), day); err != nil {
		t.Fatal(err)
	}
	if count() != 1 {
		t.Fatalf("double booking after reset: %d", count())
	}
	if err := f.s.RunPlans(context.Background(), time.Date(2027, 2, 20, 6, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if count() != 3 {
		t.Fatalf("expected Dec, Jan, Feb, got %d", count())
	}
	exps, _ := f.s.Expenses(f.owner, ExpenseFilter{})
	if len(exps[0].Shares) != 2 || exps[0].SplitMode != SplitEqual {
		t.Fatalf("generated expense shares: %+v", exps[0])
	}
	// A plan expense keeps its due date: moving it would block that date's booking.
	gen := exps[0]
	if _, err := f.s.UpdateExpense(f.owner, gen.ID, ExpenseInput{Title: gen.Title, AmountCents: gen.AmountCents, SpentOn: "2027-03-15", SplitMode: SplitEqual}); err == nil {
		t.Fatal("moving a plan expense to another date must fail")
	}
	if _, err := f.s.UpdateExpense(f.owner, gen.ID, ExpenseInput{Title: "Musikschule (Feb)", AmountCents: gen.AmountCents, SpentOn: gen.SpentOn.String(), SplitMode: SplitEqual}); err != nil {
		t.Fatalf("editing a plan expense on its date: %v", err)
	}
	if err := f.s.DeletePlan(f.owner, p.ID, false); err != nil {
		t.Fatal(err)
	}
	var kept int
	_ = f.db.Get(&kept, `SELECT COUNT(*) FROM expenses WHERE family_id = ? AND plan_id IS NULL`, f.owner.FamilyID)
	if kept != 3 {
		t.Fatalf("kept expenses: %d", kept)
	}

	p2, _ := f.s.CreatePlan(f.owner, PlanInput{Title: "Taschengeld", AmountCents: 1000, Interval: "weekly", StartOn: "2026-11-30"}, created)
	_ = f.s.RunPlans(context.Background(), created.Add(8*24*time.Hour))
	if err := f.s.DeletePlan(f.owner, p2.ID, true); err != nil {
		t.Fatal(err)
	}
	var left int
	_ = f.db.Get(&left, `SELECT COUNT(*) FROM expenses WHERE family_id = ? AND title = 'Taschengeld'`, f.owner.FamilyID)
	if left != 0 {
		t.Fatalf("generated expenses not deleted: %d", left)
	}
}

func uploadHeader(t *testing.T, name string, data []byte) *multipart.FileHeader {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, _ := w.CreateFormFile("file", name)
	_, _ = part.Write(data)
	_ = w.Close()
	req := httptest.NewRequest("POST", "/", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	if err := req.ParseMultipartForm(10 << 20); err != nil {
		t.Fatal(err)
	}
	return req.MultipartForm.File["file"][0]
}

var pngBytes = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)

func TestReceiptUpload(t *testing.T) {
	f := newFixture(t)
	// Without an LLM the file is stored and the error is reported.
	res, err := f.s.UploadReceipt(context.Background(), f.owner, uploadHeader(t, "bon.png", pngBytes))
	if err != nil {
		t.Fatal(err)
	}
	if res.FileID == 0 || res.Suggestion != nil || res.AIError == nil || *res.AIError != "unavailable" {
		t.Fatalf("no AI: %+v", res)
	}
	if _, err := f.s.UploadReceipt(context.Background(), f.owner, uploadHeader(t, "x.txt", []byte("hello world, not an image"))); err == nil {
		t.Fatal("text file accepted as receipt")
	}
	// PDF is a receipt type, but the operator allows only PNG here.
	if _, err := f.s.UploadReceipt(context.Background(), f.owner, uploadHeader(t, "bon.pdf", []byte("%PDF-1.4\n%âãÏÓ\n1 0 obj\n<<>>\nendobj\n"))); err == nil {
		t.Fatal("type disabled by the operator accepted as receipt")
	}
	if _, err := f.s.UploadReceipt(context.Background(), f.caregiver, uploadHeader(t, "bon.png", pngBytes)); !errors.Is(err, services.ErrPermission) {
		t.Fatalf("caregiver upload: %v", err)
	}

	m := mock.New("mock")
	m.Reply(`{"merchant":"Drogerie","date":"2026-11-28","total_cents":1299,"currency":"eur","category_guess":"health"}`)
	f.d.LLM = m.Client()
	f.owner.Family.LLMEnabled = true
	if _, err := f.d.DB.Exec(`UPDATE families SET llm_enabled = TRUE WHERE id = ?`, f.owner.FamilyID); err != nil {
		t.Fatal(err)
	}
	res, err = f.s.UploadReceipt(context.Background(), f.owner, uploadHeader(t, "bon.png", pngBytes))
	if err != nil {
		t.Fatal(err)
	}
	if res.AIError != nil || res.Suggestion == nil || res.Suggestion.TotalCents != 1299 || res.Suggestion.Currency != "EUR" || res.Suggestion.CategoryID == nil {
		t.Fatalf("AI suggestion: %+v %+v", res, res.Suggestion)
	}
	var usage int
	_ = f.db.Get(&usage, `SELECT COUNT(*) FROM llm_usage WHERE family_id = ? AND purpose = 'receipt'`, f.owner.FamilyID)
	if usage != 1 {
		t.Fatalf("llm usage rows: %d", usage)
	}
	// Attach the receipt to an expense; another expense cannot take it.
	e, err := f.s.CreateExpense(f.owner, ExpenseInput{Title: "Drogerie", AmountCents: 1299, SpentOn: "2026-11-28", ReceiptFileID: &res.FileID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.CreateExpense(f.owner, ExpenseInput{Title: "x", AmountCents: 1, SpentOn: "2026-11-28", ReceiptFileID: &res.FileID}); err == nil {
		t.Fatal("receipt attached twice")
	}
	if _, _, _, err := f.s.ReceiptPath(f.owner, e.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.s.DeleteExpense(f.owner, e.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.d.Files.Get(res.FileID, f.owner.FamilyID); err == nil {
		t.Fatal("receipt file left after deleting the expense")
	}
}

func TestInactiveMembersAreNotSplit(t *testing.T) {
	f := newFixture(t)
	clara := addMember(t, f.db, f.owner.Family, "parent", "Clara")
	// Booked while Clara was active: split between three.
	old, err := f.s.CreateExpense(f.owner, ExpenseInput{Title: "Alt", AmountCents: 9000, SpentOn: "2026-10-01", SplitMode: SplitEqual})
	if err != nil || len(old.Shares) != 3 {
		t.Fatalf("three-way split: %+v %v", old, err)
	}
	byClara, err := f.s.CreateExpense(clara, ExpenseInput{Title: "Von Clara", AmountCents: 3000, SpentOn: "2026-10-02", SplitMode: SplitEqual})
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.s.CreatePlan(f.owner, PlanInput{Title: "Verein", AmountCents: 3000, Interval: "monthly", StartOn: "2026-12-01"}, time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE users SET active = FALSE WHERE id = ?`, clara.UserID); err != nil {
		t.Fatal(err)
	}

	e, err := f.s.CreateExpense(f.owner, ExpenseInput{Title: "Neu", AmountCents: 1000, SpentOn: "2026-11-01", SplitMode: SplitEqual})
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Shares) != 2 {
		t.Fatalf("inactive member got a share: %+v", e.Shares)
	}
	if _, err := f.s.CreateExpense(f.owner, ExpenseInput{Title: "x", AmountCents: 100, SpentOn: "2026-11-01", SplitMode: SplitCustom,
		Shares: []Share{{UserID: f.owner.UserID, BasisPoints: 5000}, {UserID: clara.UserID, BasisPoints: 5000}}}); err == nil {
		t.Fatal("custom share for inactive member accepted")
	}
	if _, err := f.s.CreateExpense(f.owner, ExpenseInput{Title: "x", AmountCents: 100, SpentOn: "2026-11-01", PaidByUserID: &clara.UserID}); err == nil {
		t.Fatal("inactive payer accepted for a new expense")
	}

	// Recurring bookings split between the active members only.
	if err := f.s.RunPlans(context.Background(), time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	var planShares int
	if err := f.db.Get(&planShares, `SELECT COUNT(*) FROM expense_shares s JOIN expenses e ON e.id = s.expense_id WHERE e.plan_id = ?`, p.ID); err != nil {
		t.Fatal(err)
	}
	if planShares != 2 {
		t.Fatalf("plan booking shares: %d", planShares)
	}

	// Historical expenses keep their split and payer when edited.
	upd, err := f.s.UpdateExpense(f.owner, old.ID, ExpenseInput{Title: "Alt (korrigiert)", AmountCents: 9000, SpentOn: "2026-10-01", SplitMode: SplitEqual})
	if err != nil || len(upd.Shares) != 3 {
		t.Fatalf("historical split changed: %+v %v", upd, err)
	}
	if _, err := f.s.UpdateExpense(f.owner, byClara.ID, ExpenseInput{Title: "Von Clara", AmountCents: 3500, SpentOn: "2026-10-02", PaidByUserID: &clara.UserID, SplitMode: SplitEqual}); err != nil {
		t.Fatalf("historical payer rejected: %v", err)
	}
}

func TestExpensePageTotalsCoverWholeFilter(t *testing.T) {
	f := newFixture(t)
	for i, in := range []ExpenseInput{
		{Title: "a", AmountCents: 1000, SpentOn: "2026-11-01"},
		{Title: "b", AmountCents: 2000, SpentOn: "2026-11-02"},
		{Title: "c", AmountCents: 3000, SpentOn: "2026-11-03", Currency: "CHF"},
		{Title: "d", AmountCents: 4000, SpentOn: "2026-11-04"},
		{Title: "e", AmountCents: 5000, SpentOn: "2025-01-01"},
	} {
		if _, err := f.s.CreateExpense(f.owner, in); err != nil {
			t.Fatalf("%d: %v", i, err)
		}
	}
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	p1, err := f.s.ExpensePage(f.owner, ExpenseFilter{From: &from, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(p1.Items) != 2 || p1.Items[0].Title != "d" || p1.TotalCount != 4 || !p1.HasMore || len(p1.Items[0].Shares) != 2 {
		t.Fatalf("first page: %+v", p1)
	}
	sums := map[string]CurrencyTotal{}
	for _, c := range p1.Totals {
		sums[c.Currency] = c
	}
	if len(sums) != 2 || sums["EUR"].AmountCents != 7000 || sums["EUR"].Count != 3 || sums["CHF"].AmountCents != 3000 || p1.Totals[0].Currency != "EUR" {
		t.Fatalf("totals: %+v", p1.Totals)
	}
	p2, err := f.s.ExpensePage(f.owner, ExpenseFilter{From: &from, Limit: 2, Offset: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(p2.Items) != 2 || p2.Items[0].Title != "b" || p2.Items[1].Title != "a" || p2.HasMore || p2.TotalCount != 4 {
		t.Fatalf("second page: %+v", p2)
	}
	if _, err := f.s.ExpensePage(f.caregiver, ExpenseFilter{}); !errors.Is(err, services.ErrPermission) {
		t.Fatalf("caregiver: %v", err)
	}
	empty, err := f.s.ExpensePage(f.owner, ExpenseFilter{CategoryID: 999999})
	if err != nil || empty.TotalCount != 0 || empty.Items == nil || empty.Totals == nil || empty.HasMore {
		t.Fatalf("empty page: %+v %v", empty, err)
	}
}

func TestEditKeepsHistoricSplitAndPayer(t *testing.T) {
	f := newFixture(t)
	clara := addMember(t, f.db, f.owner.Family, "parent", "Clara")
	byClara, err := f.s.CreateExpense(clara, ExpenseInput{Title: "Von Clara", AmountCents: 3000, SpentOn: "2026-10-02", SplitMode: SplitEqual})
	if err != nil || len(byClara.Shares) != 3 {
		t.Fatalf("three-way split: %+v %v", byClara, err)
	}
	custom, err := f.s.CreateExpense(f.owner, ExpenseInput{Title: "Custom", AmountCents: 1000, SpentOn: "2026-10-03", SplitMode: SplitCustom,
		Shares: []Share{{UserID: f.owner.UserID, BasisPoints: 5000}, {UserID: clara.UserID, BasisPoints: 5000}}})
	if err != nil {
		t.Fatal(err)
	}
	// Clara becomes a caregiver, and a new parent joins.
	if _, err := f.db.Exec(`UPDATE family_members SET role = 'caregiver' WHERE user_id = ?`, clara.UserID); err != nil {
		t.Fatal(err)
	}
	addMember(t, f.db, f.owner.Family, "parent", "Dora")

	notes := "nur Notiz"
	upd, err := f.s.UpdateExpense(f.owner, byClara.ID, ExpenseInput{Title: "Von Clara", AmountCents: 3000, SpentOn: "2026-10-02",
		PaidByUserID: &clara.UserID, SplitMode: SplitEqual, Notes: &notes})
	if err != nil {
		t.Fatalf("note edit with former payer rejected: %v", err)
	}
	if len(upd.Shares) != 3 {
		t.Fatalf("equal split redistributed: %+v", upd.Shares)
	}
	for _, sh := range upd.Shares {
		if sh.UserID != f.owner.UserID && sh.UserID != clara.UserID && sh.UserID != f.parent.UserID {
			t.Fatalf("new member got a share of a past expense: %+v", upd.Shares)
		}
	}
	if _, err := f.s.UpdateExpense(f.owner, custom.ID, ExpenseInput{Title: "Custom", AmountCents: 1200, SpentOn: "2026-10-03", SplitMode: SplitCustom,
		Shares: []Share{{UserID: f.owner.UserID, BasisPoints: 5000}, {UserID: clara.UserID, BasisPoints: 5000}}}); err != nil {
		t.Fatalf("stored custom share rejected: %v", err)
	}
	if _, err := f.s.CreateExpense(f.owner, ExpenseInput{Title: "x", AmountCents: 100, SpentOn: "2026-11-01", PaidByUserID: &clara.UserID}); err == nil {
		t.Fatal("caregiver accepted as payer of a new expense")
	}
}
