package core

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"familyjournal/backend/internal/config"
	"familyjournal/backend/internal/email"
	"familyjournal/backend/internal/files"
	"familyjournal/backend/internal/handlers"
	"familyjournal/backend/internal/middleware"
	"familyjournal/backend/internal/platform"
	"familyjournal/backend/internal/repositories"
	"familyjournal/backend/internal/services"
	"familyjournal/backend/internal/testdb"

	"github.com/gofiber/fiber/v2"
	"github.com/jmoiron/sqlx"
)

type gdprFixture struct {
	db        *sqlx.DB
	app       *fiber.App
	current   *services.AccessScope
	owner     services.AccessScope
	parent    services.AccessScope
	familyID  int64
	personID  int64
	uploadDir string
	filesDir  string
}

func newGDPRFixture(t *testing.T) *gdprFixture {
	t.Helper()
	conn := testdb.New(t)
	repo := repositories.New(conn)
	svc := services.New(repo, repo, repo, repo, repo, repo, repo, email.New(email.Config{}))
	f := &gdprFixture{db: conn, uploadDir: t.TempDir()}
	f.filesDir = filepath.Join(f.uploadDir, "files")
	if err := os.MkdirAll(f.filesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	res := f.exec(t, `INSERT INTO families (name, created_at, updated_at) VALUES ('Familie', UTC_TIMESTAMP(), UTC_TIMESTAMP())`)
	f.familyID, _ = res.LastInsertId()
	member := func(addr, role string) services.AccessScope {
		res := f.exec(t, `INSERT INTO users (email, password_hash, role, active, created_at, updated_at) VALUES (?, 'x', 'user', TRUE, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, addr)
		uid, _ := res.LastInsertId()
		f.exec(t, `INSERT INTO family_members (family_id, user_id, role, created_at, updated_at) VALUES (?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, f.familyID, uid, role)
		u, err := repo.GetUserByID(uid)
		if err != nil {
			t.Fatal(err)
		}
		sc, err := svc.ResolveScope(u)
		if err != nil {
			t.Fatal(err)
		}
		return sc
	}
	f.owner = member("owner@example.com", "owner")
	f.parent = member("parent@example.com", "parent")
	res = f.exec(t, `INSERT INTO persons (family_id, name, is_child, created_by_user_id, created_at, updated_at) VALUES (?, 'Lena', TRUE, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, f.familyID, f.owner.UserID)
	f.personID, _ = res.LastInsertId()

	f.app = fiber.New(fiber.Config{ErrorHandler: func(c *fiber.Ctx, err error) error {
		code := fiber.StatusInternalServerError
		var fe *fiber.Error
		if errors.As(err, &fe) {
			code = fe.Code
		}
		return c.Status(code).SendString(err.Error())
	}})
	cur := f.owner
	f.current = &cur
	setScope := func(c *fiber.Ctx) error { middleware.SetScope(c, *f.current); return c.Next() }
	d := &platform.Deps{
		DB:      conn,
		Config:  config.Config{UploadDir: f.uploadDir, MaxUploadMB: 10},
		Service: svc,
		Files:   &files.Service{DB: conn, Dir: f.filesDir, MaxBytes: 10 << 20},
	}
	d.API = platform.NewRouter(f.app.Group("/api/v1"), setScope)
	d.API.Get("/auth/export", (&handler{d: d}).gdprExport)
	posts := &handlers.PostsHandler{Service: svc, UploadDir: f.uploadDir, MaxUploadMB: 10, AllowedTypes: []string{"image/png"}}
	f.app.Post("/api/v1/posts/:id/attachments", setScope, posts.UploadAttachment)

	resetExportLimits(t)
	return f
}

func resetExportLimits(t *testing.T) {
	t.Helper()
	reset := func() {
		exportMu.Lock()
		lastExport = map[int64]time.Time{}
		exportRunning = map[int64]bool{}
		exportMu.Unlock()
	}
	reset()
	t.Cleanup(reset)
}

func (f *gdprFixture) exec(t *testing.T, q string, args ...any) sql.Result {
	t.Helper()
	res, err := f.db.Exec(q, args...)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return res
}

func (f *gdprFixture) as(s services.AccessScope) { *f.current = s }

func (f *gdprFixture) post(t *testing.T, author services.AccessScope, text string) int64 {
	t.Helper()
	res := f.exec(t, `INSERT INTO posts (family_id, user_id, date, text, created_at, updated_at) VALUES (?, ?, UTC_TIMESTAMP(), ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, f.familyID, author.UserID, text)
	id, _ := res.LastInsertId()
	return id
}

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// upload adds an attachment to a post through the journal endpoint and returns its
// stored file name.
func (f *gdprFixture) upload(t *testing.T, as services.AccessScope, postID int64) string {
	t.Helper()
	f.as(as)
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	w, _ := mw.CreateFormFile("files", "photo.png")
	_, _ = w.Write(pngBytes(t))
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/api/v1/posts/"+strconv.FormatInt(postID, 10)+"/attachments", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	res, err := f.app.Test(req, 10000)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != fiber.StatusCreated {
		t.Fatalf("upload status %d: %s", res.StatusCode, raw)
	}
	var saved []struct {
		FileName   string `json:"file_name"`
		UploadedBy *int64 `json:"uploaded_by_user_id"`
	}
	if err := json.Unmarshal(raw, &saved); err != nil || len(saved) != 1 {
		t.Fatalf("upload response %s: %v", raw, err)
	}
	if saved[0].UploadedBy == nil || *saved[0].UploadedBy != as.UserID {
		t.Fatalf("uploaded_by_user_id = %v, want %d", saved[0].UploadedBy, as.UserID)
	}
	return saved[0].FileName
}

type exportArchive struct {
	data  map[string]json.RawMessage
	files map[string][]byte
}

func (a exportArchive) rows(t *testing.T, name string) []map[string]any {
	t.Helper()
	raw, ok := a.data[name]
	if !ok {
		t.Fatalf("export has no %q section", name)
	}
	var rows []map[string]any
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatalf("decode %s: %v", name, err)
	}
	return rows
}

func (f *gdprFixture) export(t *testing.T, as services.AccessScope) (int, exportArchive, string) {
	t.Helper()
	f.as(as)
	res, err := f.app.Test(httptest.NewRequest("GET", "/api/v1/auth/export", nil), 10000)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != fiber.StatusOK {
		return res.StatusCode, exportArchive{}, string(raw)
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("open archive: %v", err)
	}
	a := exportArchive{files: map[string][]byte{}}
	for _, zf := range zr.File {
		rc, err := zf.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		_ = rc.Close()
		a.files[zf.Name] = b
	}
	if err := json.Unmarshal(a.files["data.json"], &a.data); err != nil {
		t.Fatalf("decode data.json: %v", err)
	}
	return res.StatusCode, a, ""
}

func ids(rows []map[string]any) map[int64]bool {
	out := map[int64]bool{}
	for _, r := range rows {
		if v, ok := r["id"].(float64); ok {
			out[int64(v)] = true
		}
	}
	return out
}

func TestGDPRExportIncludesAuthoredFeatureRecords(t *testing.T) {
	f := newGDPRFixture(t)
	o, p := f.owner.UserID, f.parent.UserID
	insert := func(q string, args ...any) int64 {
		id, _ := f.exec(t, q, args...).LastInsertId()
		return id
	}
	now := "UTC_TIMESTAMP()"
	childRecord := insert(`INSERT INTO child_records (family_id, person_id, type, data, created_by_user_id, created_at, updated_at) VALUES (?, ?, 'allergy', '{"name":"Nuts"}', ?, `+now+`, `+now+`)`, f.familyID, f.personID, o)
	insert(`INSERT INTO child_records (family_id, person_id, type, data, created_by_user_id, created_at, updated_at) VALUES (?, ?, 'allergy', '{"name":"Other"}', ?, `+now+`, `+now+`)`, f.familyID, f.personID, p)
	timetable := insert(`INSERT INTO timetables (family_id, person_id, name, created_by_user_id, created_at, updated_at) VALUES (?, ?, 'Klasse 3', ?, `+now+`, `+now+`)`, f.familyID, f.personID, o)
	handover := insert(`INSERT INTO handovers (family_id, person_id, scheduled_at, notes, created_by_user_id, created_at, updated_at) VALUES (?, ?, `+now+`, 'Schlafanzug', ?, `+now+`, `+now+`)`, f.familyID, f.personID, o)
	handoverTo := insert(`INSERT INTO handovers (family_id, person_id, scheduled_at, to_user_id, created_by_user_id, created_at, updated_at) VALUES (?, ?, `+now+`, ?, ?, `+now+`, `+now+`)`, f.familyID, f.personID, o, p)
	plan := insert(`INSERT INTO expense_plans (family_id, title, amount_cents, currency, start_on, created_by_user_id, created_at, updated_at) VALUES (?, 'Musikschule', 4000, 'EUR', CURDATE(), ?, `+now+`, `+now+`)`, f.familyID, o)
	insert(`INSERT INTO expense_plans (family_id, title, amount_cents, currency, start_on, created_by_user_id, created_at, updated_at) VALUES (?, 'Fremd', 100, 'EUR', CURDATE(), ?, `+now+`, `+now+`)`, f.familyID, p)
	list := insert(`INSERT INTO lists (family_id, title, created_by_user_id, created_at, updated_at) VALUES (?, 'Packliste', ?, `+now+`, `+now+`)`, f.familyID, o)
	contact := insert(`INSERT INTO contacts (family_id, name, created_by_user_id, created_at, updated_at) VALUES (?, 'Praxis', ?, `+now+`, `+now+`)`, f.familyID, o)
	discussion := insert(`INSERT INTO discussions (family_id, title, created_by, created_at, updated_at) VALUES (?, 'Ferien', ?, `+now+`, `+now+`)`, f.familyID, o)
	insert(`INSERT INTO discussion_messages (discussion_id, user_id, text, created_at) VALUES (?, ?, 'Hallo', `+now+`)`, discussion, o)
	insert(`INSERT INTO incidents (family_id, user_id, occurred_at, original_text, created_at, updated_at) VALUES (?, ?, `+now+`, 'Notiz', `+now+`, `+now+`)`, f.familyID, o)
	insert(`INSERT INTO handover_settings (user_id, remind_hours) VALUES (?, 5)`, o)

	// A generic file of the user is exported with its content.
	if err := os.WriteFile(filepath.Join(f.filesDir, "stored.pdf"), []byte("%PDF-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	fileID := insert(`INSERT INTO files (family_id, owner_type, file_name, original_name, file_type, file_size, sha256, created_by_user_id, created_at) VALUES (?, 'document', 'stored.pdf', 'Befund.pdf', 'application/pdf', 12, REPEAT('0', 64), ?, `+now+`)`, f.familyID, o)

	status, a, body := f.export(t, f.owner)
	if status != fiber.StatusOK {
		t.Fatalf("export status %d: %s", status, body)
	}
	want := map[string][]int64{
		"child_records": {childRecord},
		"timetables":    {timetable},
		"handovers":     {handover, handoverTo},
		"expense_plans": {plan},
		"lists":         {list},
		"contacts":      {contact},
		"discussions":   {discussion},
	}
	for name, wantIDs := range want {
		got := ids(a.rows(t, name))
		if len(got) != len(wantIDs) {
			t.Errorf("%s: got ids %v, want %v", name, got, wantIDs)
		}
		for _, id := range wantIDs {
			if !got[id] {
				t.Errorf("%s: missing id %d (got %v)", name, id, got)
			}
		}
	}
	for _, name := range []string{"discussion_messages", "incidents", "handover_settings", "persons"} {
		if len(a.rows(t, name)) != 1 {
			t.Errorf("%s: want 1 row, got %v", name, a.rows(t, name))
		}
	}
	if string(a.files["files/"+strconv.FormatInt(fileID, 10)+"-Befund.pdf"]) != "%PDF-content" {
		t.Fatalf("generic file missing from archive: %v", keys(a.files))
	}
}

func keys(m map[string][]byte) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestGDPRExportAttributesAttachmentsToUploader(t *testing.T) {
	f := newGDPRFixture(t)
	ownerPost := f.post(t, f.owner, "Eintrag der Mutter")
	byParent := f.upload(t, f.parent, ownerPost) // parent adds a photo to the owner's post
	byOwner := f.upload(t, f.owner, ownerPost)

	// A legacy attachment from before migration 062 has no uploader: it counts for the
	// post author.
	if err := os.WriteFile(filepath.Join(f.uploadDir, "legacy.png"), pngBytes(t), 0o644); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO attachments (post_id, file_name, file_type, file_size, created_at) VALUES (?, 'legacy.png', 'image/png', 10, UTC_TIMESTAMP())`, ownerPost)

	_, ownerArchive, body := f.export(t, f.owner)
	if ownerArchive.files == nil {
		t.Fatalf("owner export failed: %s", body)
	}
	_, parentArchive, body := f.export(t, f.parent)
	if parentArchive.files == nil {
		t.Fatalf("parent export failed: %s", body)
	}
	has := func(a exportArchive, name string) bool { _, ok := a.files["attachments/"+name]; return ok }
	if !has(ownerArchive, byOwner) || !has(ownerArchive, "legacy.png") || has(ownerArchive, byParent) {
		t.Fatalf("owner archive attachments: %v", keys(ownerArchive.files))
	}
	if !has(parentArchive, byParent) || has(parentArchive, byOwner) || has(parentArchive, "legacy.png") {
		t.Fatalf("parent archive attachments: %v", keys(parentArchive.files))
	}
	if n := len(ownerArchive.rows(t, "attachments")); n != 2 {
		t.Fatalf("owner attachment rows = %d, want 2", n)
	}
	if n := len(parentArchive.rows(t, "attachments")); n != 1 {
		t.Fatalf("parent attachment rows = %d, want 1", n)
	}
}

func TestGDPRExportFailuresAndLimits(t *testing.T) {
	f := newGDPRFixture(t)
	postID := f.post(t, f.owner, "Text")

	// A missing optional feature table is skipped.
	f.exec(t, `DROP TABLE handover_settings`)
	status, a, body := f.export(t, f.owner)
	if status != fiber.StatusOK {
		t.Fatalf("export without optional table: %d %s", status, body)
	}
	if _, ok := a.data["handover_settings"]; ok {
		t.Fatal("missing optional table should be skipped")
	}
	if got := ids(a.rows(t, "posts")); !got[postID] {
		t.Fatalf("posts = %v", got)
	}
	// A successful export uses up the hourly allowance.
	if status, _, _ := f.export(t, f.owner); status != fiber.StatusTooManyRequests {
		t.Fatalf("second export status = %d, want 429", status)
	}

	// A failing required query fails the export and does not use up the allowance.
	resetExportLimits(t)
	f.exec(t, `ALTER TABLE comments RENAME TO comments_gone`)
	if status, _, _ := f.export(t, f.owner); status != fiber.StatusInternalServerError {
		t.Fatalf("export with broken required table: status %d, want 500", status)
	}
	f.exec(t, `ALTER TABLE comments_gone RENAME TO comments`)

	// An attachment that cannot be read (here: a directory) fails the export as well.
	if err := os.Mkdir(filepath.Join(f.uploadDir, "broken.png"), 0o755); err != nil {
		t.Fatal(err)
	}
	attID, _ := f.exec(t, `INSERT INTO attachments (post_id, uploaded_by_user_id, file_name, file_type, file_size, created_at) VALUES (?, ?, 'broken.png', 'image/png', 1, UTC_TIMESTAMP())`, postID, f.owner.UserID).LastInsertId()
	if status, _, _ := f.export(t, f.owner); status != fiber.StatusInternalServerError {
		t.Fatalf("export with unreadable attachment: status %d, want 500", status)
	}
	f.exec(t, `DELETE FROM attachments WHERE id = ?`, attID)

	// A file that vanished from disk is listed instead of failing every export.
	f.exec(t, `INSERT INTO attachments (post_id, uploaded_by_user_id, file_name, file_type, file_size, created_at) VALUES (?, ?, 'gone.png', 'image/png', 1, UTC_TIMESTAMP())`, postID, f.owner.UserID)
	status, a, body = f.export(t, f.owner)
	if status != fiber.StatusOK {
		t.Fatalf("retry after failures: %d %s", status, body)
	}
	var missing []string
	if err := json.Unmarshal(a.files["missing_files.json"], &missing); err != nil || len(missing) != 1 || missing[0] != "attachments/gone.png" {
		t.Fatalf("missing_files.json = %s (%v)", a.files["missing_files.json"], err)
	}
}

func TestGDPRExportRejectsConcurrentExport(t *testing.T) {
	resetExportLimits(t)
	if err := beginExport(1); err != nil {
		t.Fatal(err)
	}
	if err := beginExport(1); !errors.Is(err, errExportBusy) {
		t.Fatalf("concurrent export err = %v", err)
	}
	if err := beginExport(2); err != nil {
		t.Fatalf("other user blocked: %v", err)
	}
	finishExport(1, false)
	if err := beginExport(1); err != nil {
		t.Fatalf("retry after failed export: %v", err)
	}
	finishExport(1, true)
	if err := beginExport(1); err == nil {
		t.Fatal("export within the hour allowed")
	}
}

// Items in lists the user can no longer open are exported without their text; contact
// details of the user's contacts are included.
func TestGDPRExportListVisibilityAndContactDetails(t *testing.T) {
	f := newGDPRFixture(t)
	o, p := f.owner.UserID, f.parent.UserID
	insert := func(q string, args ...any) int64 {
		id, _ := f.exec(t, q, args...).LastInsertId()
		return id
	}
	now := "UTC_TIMESTAMP()"
	family := insert(`INSERT INTO lists (family_id, title, visibility, created_by_user_id, created_at, updated_at) VALUES (?, 'Einkauf', 'family', ?, `+now+`, `+now+`)`, f.familyID, o)
	private := insert(`INSERT INTO lists (family_id, title, visibility, created_by_user_id, created_at, updated_at) VALUES (?, 'Geheim', 'private', ?, `+now+`, `+now+`)`, f.familyID, o)
	visible := insert(`INSERT INTO list_items (list_id, text, created_by_user_id, created_at, updated_at) VALUES (?, 'Milch', ?, `+now+`, `+now+`)`, family, p)
	hidden := insert(`INSERT INTO list_items (list_id, text, created_by_user_id, created_at, updated_at) VALUES (?, 'Geschenk', ?, `+now+`, `+now+`)`, private, p)
	contact := insert(`INSERT INTO contacts (family_id, name, created_by_user_id, created_at, updated_at) VALUES (?, 'Praxis', ?, `+now+`, `+now+`)`, f.familyID, p)
	insert(`INSERT INTO contact_phones (contact_id, number, number_normalized) VALUES (?, '030 123', '030123')`, contact)

	status, a, body := f.export(t, f.parent)
	if status != fiber.StatusOK {
		t.Fatalf("export status %d: %s", status, body)
	}
	items := ids(a.rows(t, "list_items"))
	if len(items) != 1 || !items[visible] {
		t.Fatalf("list_items: got %v, want only %d", items, visible)
	}
	activity := a.rows(t, "list_item_activity")
	if len(activity) != 2 {
		t.Fatalf("list_item_activity: %v", activity)
	}
	for _, r := range activity {
		if _, ok := r["text"]; ok {
			t.Fatalf("activity exports item text: %v", r)
		}
	}
	if bytes.Contains(a.files["data.json"], []byte("Geschenk")) {
		t.Fatal("text of an item in a private list exported")
	}
	if v, _ := activity[1]["item_id"].(float64); int64(v) != hidden {
		t.Fatalf("activity of hidden item %d missing: %v", hidden, activity)
	}
	if len(a.rows(t, "contact_phones")) != 1 {
		t.Fatalf("contact_phones: %v", a.rows(t, "contact_phones"))
	}
}

// Documents (and their files) in folders that became parents-only are not exported to a
// member who is no longer an owner or parent.
func TestGDPRExportSkipsDocumentsInLockedFolders(t *testing.T) {
	f := newGDPRFixture(t)
	p := f.parent.UserID
	insert := func(q string, args ...any) int64 {
		id, _ := f.exec(t, q, args...).LastInsertId()
		return id
	}
	now := "UTC_TIMESTAMP()"
	open := insert(`INSERT INTO document_folders (family_id, name, created_by_user_id, created_at, updated_at) VALUES (?, 'Schule', ?, `+now+`, `+now+`)`, f.familyID, p)
	locked := insert(`INSERT INTO document_folders (family_id, name, parents_only, created_by_user_id, created_at, updated_at) VALUES (?, 'Gericht', TRUE, ?, `+now+`, `+now+`)`, f.familyID, p)
	sub := insert(`INSERT INTO document_folders (family_id, parent_id, name, created_by_user_id, created_at, updated_at) VALUES (?, ?, 'Akten', ?, `+now+`, `+now+`)`, f.familyID, locked, p)
	visible := insert(`INSERT INTO documents (family_id, folder_id, title, notes, created_by_user_id, created_at, updated_at) VALUES (?, ?, 'Zeugnis', 'ok', ?, `+now+`, `+now+`)`, f.familyID, open, p)
	hidden := insert(`INSERT INTO documents (family_id, folder_id, title, notes, created_by_user_id, created_at, updated_at) VALUES (?, ?, 'Beschluss', 'vertraulich', ?, `+now+`, `+now+`)`, f.familyID, sub, p)
	if err := os.WriteFile(filepath.Join(f.filesDir, "hidden.pdf"), []byte("%PDF-secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	insert(`INSERT INTO files (family_id, owner_type, owner_id, file_name, original_name, file_type, file_size, sha256, created_by_user_id, created_at) VALUES (?, 'document', ?, 'hidden.pdf', 'Beschluss.pdf', 'application/pdf', 11, REPEAT('0', 64), ?, `+now+`)`, f.familyID, hidden, p)
	f.exec(t, `UPDATE family_members SET role = 'caregiver' WHERE user_id = ?`, p)

	status, a, body := f.export(t, f.parent)
	if status != fiber.StatusOK {
		t.Fatalf("export status %d: %s", status, body)
	}
	if got := ids(a.rows(t, "documents")); len(got) != 1 || !got[visible] {
		t.Fatalf("documents: got %v, want only %d", got, visible)
	}
	if len(a.rows(t, "files")) != 0 || bytes.Contains(a.files["data.json"], []byte("vertraulich")) {
		t.Fatalf("hidden document leaked: files %v", a.rows(t, "files"))
	}
	for name, content := range a.files {
		if bytes.Equal(content, []byte("%PDF-secret")) {
			t.Fatalf("hidden document file exported as %s", name)
		}
	}
}

// Without the documents feature tables, the user's other files are still exported.
func TestGDPRExportFilesWithoutDocumentTables(t *testing.T) {
	f := newGDPRFixture(t)
	if err := os.WriteFile(filepath.Join(f.filesDir, "plain.pdf"), []byte("%PDF-plain"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO files (family_id, owner_type, file_name, original_name, file_type, file_size, sha256, created_by_user_id, created_at) VALUES (?, 'receipt', 'plain.pdf', 'Beleg.pdf', 'application/pdf', 10, REPEAT('0', 64), ?, UTC_TIMESTAMP())`, f.familyID, f.owner.UserID)
	f.exec(t, `DROP TABLE documents`)
	f.exec(t, `DROP TABLE document_folders`)
	status, a, body := f.export(t, f.owner)
	if status != fiber.StatusOK {
		t.Fatalf("export without document tables: %d %s", status, body)
	}
	if len(a.rows(t, "files")) != 1 {
		t.Fatalf("files = %v", a.rows(t, "files"))
	}
	found := false
	for _, content := range a.files {
		found = found || bytes.Equal(content, []byte("%PDF-plain"))
	}
	if !found {
		t.Fatalf("file content missing: %v", keys(a.files))
	}
}

// A member demoted to caregiver gets only emergency records and current medication of
// their own child records; the others appear as activity without content.
func TestGDPRExportChildRecordsFollowAccess(t *testing.T) {
	f := newGDPRFixture(t)
	p := f.parent.UserID
	insert := func(q string, args ...any) int64 {
		id, _ := f.exec(t, q, args...).LastInsertId()
		return id
	}
	rec := func(typ, data, from, to string) int64 {
		var vf, vt any
		if from != "" {
			vf = from
		}
		if to != "" {
			vt = to
		}
		return insert(`INSERT INTO child_records (family_id, person_id, type, data, valid_from, valid_to, created_by_user_id, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, f.familyID, f.personID, typ, data, vf, vt, p)
	}
	allergy := rec("allergy", `{"name":"Nuss"}`, "", "")
	current := rec("medication", `{"name":"Aktuell"}`, "2020-01-01", "2099-12-31")
	rec("medication", `{"name":"Abgesetzt"}`, "2020-01-01", "2021-01-01")
	rec("diagnosis", `{"name":"Diagnose"}`, "", "")
	f.exec(t, `UPDATE family_members SET role = 'caregiver' WHERE user_id = ?`, p)

	status, a, body := f.export(t, f.parent)
	if status != fiber.StatusOK {
		t.Fatalf("export status %d: %s", status, body)
	}
	if got := ids(a.rows(t, "child_records")); len(got) != 2 || !got[allergy] || !got[current] {
		t.Fatalf("child_records = %v, want %d and %d", got, allergy, current)
	}
	if len(a.rows(t, "child_record_activity")) != 4 {
		t.Fatalf("child_record_activity = %v", a.rows(t, "child_record_activity"))
	}
	if bytes.Contains(a.files["data.json"], []byte("Diagnose")) || bytes.Contains(a.files["data.json"], []byte("Abgesetzt")) {
		t.Fatal("restricted child record content exported")
	}
}

// After leaving the family, a member's export lists their handovers without content.
func TestGDPRExportHandoversOfFormerMember(t *testing.T) {
	f := newGDPRFixture(t)
	p := f.parent.UserID
	res := f.exec(t, `INSERT INTO handovers (family_id, person_id, scheduled_at, from_user_id, health, created_by_user_id, created_at, updated_at)
		VALUES (?, ?, UTC_TIMESTAMP(), ?, 'Fieber', ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, f.familyID, f.personID, p, f.owner.UserID)
	handover, _ := res.LastInsertId()

	status, a, body := f.export(t, f.parent)
	if status != fiber.StatusOK {
		t.Fatalf("export status %d: %s", status, body)
	}
	if got := ids(a.rows(t, "handovers")); !got[handover] || len(a.rows(t, "handover_activity")) != 0 {
		t.Fatalf("member: handovers %v, activity %v", got, a.rows(t, "handover_activity"))
	}

	f.exec(t, `DELETE FROM family_members WHERE user_id = ?`, p)
	resetExportLimits(t)
	status, a, body = f.export(t, f.parent)
	if status != fiber.StatusOK {
		t.Fatalf("export status %d: %s", status, body)
	}
	if len(a.rows(t, "handovers")) != 0 || bytes.Contains(a.files["data.json"], []byte("Fieber")) {
		t.Fatalf("former member got handover content: %v", a.rows(t, "handovers"))
	}
	act := a.rows(t, "handover_activity")
	if len(act) != 1 || act[0]["handing_over"] != float64(1) && act[0]["handing_over"] != true {
		t.Fatalf("activity = %v", act)
	}
}

// Without finance rights the export keeps the user's part of expenses but no titles,
// notes or receipts; without discussion access no discussion content.
func TestGDPRExportFinancesAndDiscussionsFollowAccess(t *testing.T) {
	f := newGDPRFixture(t)
	p := f.parent.UserID
	now := "UTC_TIMESTAMP()"
	exp, _ := f.exec(t, `INSERT INTO expenses (family_id, title, amount_cents, currency, spent_on, paid_by_user_id, split_mode, notes, created_by_user_id, created_at, updated_at)
		VALUES (?, 'Arztrechnung', 4200, 'EUR', CURDATE(), ?, 'equal', 'Notiz der Mutter', ?, `+now+`, `+now+`)`, f.familyID, p, f.owner.UserID).LastInsertId()
	disc, _ := f.exec(t, `INSERT INTO discussions (family_id, title, result_note, created_by, created_at, updated_at) VALUES (?, 'Schulwahl', 'Ergebnis geheim', ?, `+now+`, `+now+`)`, f.familyID, p).LastInsertId()
	if err := os.WriteFile(filepath.Join(f.filesDir, "beleg.pdf"), []byte("%PDF-beleg"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO files (family_id, owner_type, owner_id, file_name, original_name, file_type, file_size, sha256, created_by_user_id, created_at)
		VALUES (?, 'receipt', ?, 'beleg.pdf', 'Beleg.pdf', 'application/pdf', 10, REPEAT('0', 64), ?, `+now+`)`, f.familyID, exp, p)
	f.exec(t, `UPDATE family_members SET role = 'caregiver' WHERE user_id = ?`, p)

	status, a, body := f.export(t, f.parent)
	if status != fiber.StatusOK {
		t.Fatalf("export status %d: %s", status, body)
	}
	if len(a.rows(t, "expenses")) != 0 || len(a.rows(t, "discussions")) != 0 || len(a.rows(t, "files")) != 0 {
		t.Fatalf("content exported: expenses %v, discussions %v, files %v", a.rows(t, "expenses"), a.rows(t, "discussions"), a.rows(t, "files"))
	}
	for _, secret := range []string{"Arztrechnung", "Notiz der Mutter", "Ergebnis geheim", "%PDF-beleg"} {
		for name, content := range a.files {
			if bytes.Contains(content, []byte(secret)) {
				t.Fatalf("%q exported in %s", secret, name)
			}
		}
	}
	act := a.rows(t, "expense_activity")
	if len(act) != 1 || act[0]["paid_cents"] != float64(4200) {
		t.Fatalf("expense_activity = %v", act)
	}
	if got := a.rows(t, "discussion_activity"); len(got) != 1 || got[0]["id"] != float64(disc) {
		t.Fatalf("discussion_activity = %v", got)
	}
}

// A file linked only through documents.file_id (owner not set) of a locked document is
// not exported either.
func TestGDPRExportSkipsFilesLinkedToLockedDocuments(t *testing.T) {
	f := newGDPRFixture(t)
	p := f.parent.UserID
	now := "UTC_TIMESTAMP()"
	locked, _ := f.exec(t, `INSERT INTO document_folders (family_id, name, parents_only, created_by_user_id, created_at, updated_at) VALUES (?, 'Gericht', TRUE, ?, `+now+`, `+now+`)`, f.familyID, p).LastInsertId()
	file, _ := f.exec(t, `INSERT INTO files (family_id, owner_type, file_name, original_name, file_type, file_size, sha256, created_by_user_id, created_at)
		VALUES (?, 'document', 'x.pdf', 'Beschluss.pdf', 'application/pdf', 5, REPEAT('0', 64), ?, `+now+`)`, f.familyID, p).LastInsertId()
	f.exec(t, `INSERT INTO documents (family_id, folder_id, title, file_id, created_by_user_id, created_at, updated_at) VALUES (?, ?, 'Beschluss', ?, ?, `+now+`, `+now+`)`, f.familyID, locked, file, p)
	f.exec(t, `UPDATE family_members SET role = 'caregiver' WHERE user_id = ?`, p)
	status, a, body := f.export(t, f.parent)
	if status != fiber.StatusOK {
		t.Fatalf("export status %d: %s", status, body)
	}
	if len(a.rows(t, "files")) != 0 {
		t.Fatalf("files = %v", a.rows(t, "files"))
	}
}

// Records a demoted or former member created stay out of the export once they could
// no longer open them: private events of others they edited, parents-only lists and
// folders, contacts and timetables after leaving, retired receipts.
func TestGDPRExportRespectsCurrentAccess(t *testing.T) {
	f := newGDPRFixture(t)
	o, p := f.owner.UserID, f.parent.UserID
	insert := func(q string, args ...any) int64 {
		id, _ := f.exec(t, q, args...).LastInsertId()
		return id
	}
	now := "UTC_TIMESTAMP()"
	family := insert(`INSERT INTO events (family_id, title, starts_at, ends_at, created_by_user_id, created_at, updated_at) VALUES (?, 'Fest', `+now+`, `+now+`, ?, `+now+`, `+now+`)`, f.familyID, p)
	private := insert(`INSERT INTO events (family_id, title, starts_at, ends_at, visibility, created_by_user_id, updated_by_user_id, created_at, updated_at) VALUES (?, 'Geheimtermin', `+now+`, `+now+`, 'private', ?, ?, `+now+`, `+now+`)`, f.familyID, o, p)
	insert(`INSERT INTO lists (family_id, title, visibility, created_by_user_id, created_at, updated_at) VALUES (?, 'Elternliste', 'parents', ?, `+now+`, `+now+`)`, f.familyID, p)
	insert(`INSERT INTO document_folders (family_id, name, parents_only, created_by_user_id, created_at, updated_at) VALUES (?, 'Geheimordner', TRUE, ?, `+now+`, `+now+`)`, f.familyID, p)
	if err := os.WriteFile(filepath.Join(f.filesDir, "old.pdf"), []byte("%PDF-old"), 0o644); err != nil {
		t.Fatal(err)
	}
	insert(`INSERT INTO files (family_id, owner_type, file_name, original_name, file_type, file_size, sha256, created_by_user_id, created_at) VALUES (?, 'expired_receipt', 'old.pdf', 'Alt.pdf', 'application/pdf', 8, REPEAT('0', 64), ?, `+now+`)`, f.familyID, p)
	f.exec(t, `UPDATE family_members SET role = 'caregiver' WHERE user_id = ?`, p)

	status, a, body := f.export(t, f.parent)
	if status != fiber.StatusOK {
		t.Fatalf("export status %d: %s", status, body)
	}
	if got := ids(a.rows(t, "events_created")); len(got) != 1 || !got[family] {
		t.Fatalf("events_created = %v", got)
	}
	if got := a.rows(t, "event_activity"); len(got) != 1 || got[0]["id"] != float64(private) {
		t.Fatalf("event_activity = %v", got)
	}
	for _, secret := range []string{"Geheimtermin", "Elternliste", "Geheimordner", "%PDF-old"} {
		for name, content := range a.files {
			if bytes.Contains(content, []byte(secret)) {
				t.Fatalf("%q exported in %s", secret, name)
			}
		}
	}

	// After leaving: contacts and timetables only as activity.
	contact := insert(`INSERT INTO contacts (family_id, name, created_by_user_id, created_at, updated_at) VALUES (?, 'Praxis Neu', ?, `+now+`, `+now+`)`, f.familyID, p)
	insert(`INSERT INTO contact_phones (contact_id, number, number_normalized) VALUES (?, '030 999', '030999')`, contact)
	timetable := insert(`INSERT INTO timetables (family_id, person_id, name, created_by_user_id, created_at, updated_at) VALUES (?, ?, 'Klasse 4', ?, `+now+`, `+now+`)`, f.familyID, f.personID, p)
	f.exec(t, `DELETE FROM family_members WHERE user_id = ?`, p)
	resetExportLimits(t)
	status, a, body = f.export(t, f.parent)
	if status != fiber.StatusOK {
		t.Fatalf("export status %d: %s", status, body)
	}
	for _, name := range []string{"contacts", "contact_phones", "timetables"} {
		if len(a.rows(t, name)) != 0 {
			t.Fatalf("%s exported after leaving: %v", name, a.rows(t, name))
		}
	}
	if got := a.rows(t, "contact_activity"); len(got) != 1 || got[0]["id"] != float64(contact) {
		t.Fatalf("contact_activity = %v", got)
	}
	if got := a.rows(t, "timetable_activity"); len(got) != 1 || got[0]["id"] != float64(timetable) {
		t.Fatalf("timetable_activity = %v", got)
	}
}

// Former members keep only activity for their list templates and for confirmations
// they requested; answers of others and template content stay out.
func TestGDPRExportTemplatesAndConfirmationsOfFormerMember(t *testing.T) {
	f := newGDPRFixture(t)
	p := f.parent.UserID
	now := "UTC_TIMESTAMP()"
	tpl, _ := f.exec(t, `INSERT INTO list_templates (family_id, title, created_by_user_id, created_at, updated_at) VALUES (?, 'Urlaubsliste', ?, `+now+`, `+now+`)`, f.familyID, p).LastInsertId()
	ev, _ := f.exec(t, `INSERT INTO events (family_id, title, starts_at, ends_at, created_by_user_id, created_at, updated_at) VALUES (?, 'Fest', `+now+`, `+now+`, ?, `+now+`, `+now+`)`, f.familyID, f.owner.UserID).LastInsertId()
	conf, _ := f.exec(t, `INSERT INTO event_confirmations (event_id, user_id, status, comment, requested_by_user_id, created_at) VALUES (?, ?, 'declined', 'Antwort privat', ?, `+now+`)`, ev, f.owner.UserID, p).LastInsertId()

	status, a, body := f.export(t, f.parent)
	if status != fiber.StatusOK {
		t.Fatalf("export status %d: %s", status, body)
	}
	if !ids(a.rows(t, "list_templates"))[tpl] || !ids(a.rows(t, "event_confirmations"))[conf] {
		t.Fatalf("member: templates %v, confirmations %v", a.rows(t, "list_templates"), a.rows(t, "event_confirmations"))
	}

	f.exec(t, `DELETE FROM family_members WHERE user_id = ?`, p)
	resetExportLimits(t)
	status, a, body = f.export(t, f.parent)
	if status != fiber.StatusOK {
		t.Fatalf("export status %d: %s", status, body)
	}
	data := a.files["data.json"]
	if len(a.rows(t, "list_templates")) != 0 || len(a.rows(t, "event_confirmations")) != 0 ||
		bytes.Contains(data, []byte("Urlaubsliste")) || bytes.Contains(data, []byte("Antwort privat")) {
		t.Fatalf("former member got content: templates %v, confirmations %v", a.rows(t, "list_templates"), a.rows(t, "event_confirmations"))
	}
	if !ids(a.rows(t, "list_template_activity"))[tpl] || !ids(a.rows(t, "event_confirmation_request_activity"))[conf] {
		t.Fatalf("activity: templates %v, confirmations %v", a.rows(t, "list_template_activity"), a.rows(t, "event_confirmation_request_activity"))
	}
}
