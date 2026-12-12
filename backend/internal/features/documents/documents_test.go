package documents

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"familyjournal/backend/internal/config"
	"familyjournal/backend/internal/email"
	"familyjournal/backend/internal/files"
	"familyjournal/backend/internal/middleware"
	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/notify"
	"familyjournal/backend/internal/platform"
	"familyjournal/backend/internal/repositories"
	"familyjournal/backend/internal/services"
	"familyjournal/backend/internal/testdb"

	"github.com/gofiber/fiber/v2"
)

func testImage(t *testing.T, w, h int, asPNG bool) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		img.Set(x, h/2, color.NRGBA{R: 200, A: 255})
	}
	var buf bytes.Buffer
	var err error
	if asPNG {
		err = png.Encode(&buf, img)
	} else {
		err = jpeg.Encode(&buf, img, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestBuildScanPDF(t *testing.T) {
	pdf, err := BuildScanPDF([][]byte{testImage(t, 300, 420, false), testImage(t, 420, 300, true)}, "Befund")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF")) || bytes.Count(pdf, []byte("/Type /Page\n")) != 2 {
		t.Fatalf("unexpected pdf (%d bytes, %d pages)", len(pdf), bytes.Count(pdf, []byte("/Type /Page\n")))
	}
	if _, err := BuildScanPDF(nil, "x"); err == nil {
		t.Fatal("expected error for no pages")
	}
	if _, err := BuildScanPDF([][]byte{[]byte("GIF89a....")}, "x"); err == nil {
		t.Fatal("expected error for non-image page")
	}
	x, y, w, h := fit(100, 200, 200, 200)
	if x != 50 || y != 0 || w != 100 || h != 200 {
		t.Fatalf("fit = %v %v %v %v", x, y, w, h)
	}
}

func TestTags(t *testing.T) {
	if got := joinTags([]string{" #Arzt", "arzt", "Zahn,Spange", ""}); got != ",Arzt,Zahn Spange," {
		t.Fatal(got)
	}
	if got := splitTags(",a,b,"); len(got) != 2 || got[1] != "b" {
		t.Fatal(got)
	}
}

type fixture struct {
	s         *Service
	core      *services.Service
	repo      *repositories.Repository
	owner     services.AccessScope
	other     services.AccessScope
	parent2   int64
	childID   int64
	uploadDir string
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	conn := testdb.NewFor(t, "041_documents.sql", "062_attachment_uploader.sql")
	repo := repositories.New(conn)
	core := services.New(repo, repo, repo, repo, repo, repo, repo, email.New(email.Config{}))
	user := func(addr string) *models.User {
		u, err := core.Register(addr, "secret1", "")
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.UpdateUserActive(u.ID, true); err != nil {
			t.Fatal(err)
		}
		return u
	}
	scope := func(u *models.User) services.AccessScope {
		sc, err := core.ResolveScope(u)
		if err != nil {
			t.Fatal(err)
		}
		return sc
	}
	dir := t.TempDir()
	f := fixture{
		s: &Service{
			DB:        conn,
			Files:     &files.Service{DB: conn, Dir: filepath.Join(dir, "files"), MaxBytes: 10 << 20, AllowedTypes: []string{"image/jpeg", "image/png", "application/pdf"}},
			Notify:    &notify.Service{DB: conn},
			Core:      core,
			UploadDir: dir,
		},
		core: core, repo: repo, uploadDir: dir,
	}
	f.owner = scope(user("owner@example.com"))
	f.other = scope(user("other@example.com"))
	// A second parent in the owner's family receives notifications.
	p2 := user("parent2@example.com")
	if err := repo.AddMember(f.owner.FamilyID, p2.ID, models.MemberParent, nil); err != nil {
		t.Fatal(err)
	}
	f.parent2 = p2.ID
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

func folderBy(list []Folder, pred func(Folder) bool) *Folder {
	for i := range list {
		if pred(list[i]) {
			return &list[i]
		}
	}
	return nil
}

func TestFoldersDocumentsAndPermissions(t *testing.T) {
	f := newFixture(t)
	folders, err := f.s.ListFolders(f.owner)
	if err != nil {
		t.Fatal(err)
	}
	childRoot := folderBy(folders, func(x Folder) bool { return x.PersonID != nil && *x.PersonID == f.childID })
	parents := folderBy(folders, func(x Folder) bool { return x.SystemKey != nil && *x.SystemKey == parentsKey })
	if childRoot == nil || parents == nil || !parents.ParentsOnly || childRoot.Name != "Lena" {
		t.Fatalf("system folders missing: %+v", folders)
	}
	// Listing again does not duplicate them.
	again, _ := f.s.ListFolders(f.owner)
	if len(again) != len(folders) {
		t.Fatalf("folders duplicated: %d vs %d", len(again), len(folders))
	}
	sub, err := f.s.CreateFolder(f.owner, FolderInput{Name: "Gericht", ParentID: &parents.ID})
	if err != nil || !sub.ParentsOnly || sub.OwnParentsOnly {
		t.Fatalf("sub folder should inherit parents_only: %+v %v", sub, err)
	}
	if _, err := f.s.UpdateFolder(f.owner, parents.ID, FolderInput{Name: "x"}); err == nil {
		t.Fatal("system folder must not change")
	}
	if _, err := f.s.UpdateFolder(f.owner, sub.ID, FolderInput{Name: "Gericht", ParentID: &sub.ID}); err == nil {
		t.Fatal("folder moved into itself")
	}

	pdf, err := BuildScanPDF([][]byte{testImage(t, 200, 280, false)}, "x")
	if err != nil {
		t.Fatal(err)
	}
	saveBytes := func(data []byte, name string) SaveFunc {
		return func(meta files.Meta) (*files.File, error) { return f.s.Files.SaveBytes(data, name, meta) }
	}
	date := "2026-03-01"
	school, err := f.s.Create(f.owner, Input{FolderID: childRoot.ID, Title: "Zeugnis", Category: "school", DocumentDate: &date, Tags: []string{"Schule", "Halbjahr"}}, saveBytes(pdf, "zeugnis.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	if school.File == nil || school.File.Type != "application/pdf" || len(school.Tags) != 2 {
		t.Fatalf("unexpected document %+v", school)
	}
	court, err := f.s.Create(f.owner, Input{FolderID: sub.ID, Title: "Beschluss", Category: "court"}, saveBytes(pdf, "beschluss.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := f.s.DB.Get(&n, `SELECT COUNT(*) FROM notifications WHERE user_id = ? AND kind = 'document.new'`, f.parent2); err != nil || n != 2 {
		t.Fatalf("parent notifications = %d, %v", n, err)
	}
	if _, err := f.s.Create(f.owner, Input{FolderID: childRoot.ID, Title: "Bad"}, saveBytes([]byte("plain text"), "x.txt")); err == nil {
		t.Fatal("text file accepted")
	}

	// Search by title, tag, category and date.
	for _, flt := range []Filter{{Query: "zeug"}, {Tag: "schule"}, {Category: "school"}, {From: "2026-02-01", To: "2026-03-31"}} {
		docs, err := f.s.List(f.owner, flt)
		if err != nil || len(docs) != 1 || docs[0].ID != school.ID {
			t.Fatalf("filter %+v: %v %v", flt, docs, err)
		}
	}

	// Caregivers read normal folders but never see parents-only folders or documents.
	caregiver := withRole(f.owner, models.MemberCaregiver)
	cf, err := f.s.ListFolders(caregiver)
	if err != nil {
		t.Fatal(err)
	}
	if folderBy(cf, func(x Folder) bool { return x.ParentsOnly }) != nil {
		t.Fatal("caregiver sees a parents-only folder")
	}
	docs, err := f.s.List(caregiver, Filter{})
	if err != nil || len(docs) != 1 {
		t.Fatalf("caregiver docs = %v %v", docs, err)
	}
	if _, err := f.s.Get(caregiver, court.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("caregiver court doc err = %v", err)
	}
	if _, err := f.s.Update(caregiver, school.ID, Input{FolderID: childRoot.ID, Title: "x"}); !errors.Is(err, services.ErrPermission) {
		t.Fatalf("caregiver update err = %v", err)
	}
	// Other families see nothing.
	if _, err := f.s.Get(f.other, school.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("other family err = %v", err)
	}

	// Move, then delete.
	moved, err := f.s.Update(f.owner, school.ID, Input{FolderID: sub.ID, Title: "Zeugnis 2026", Category: "school"})
	if err != nil || moved.FolderID != sub.ID || len(moved.Tags) != 0 {
		t.Fatalf("move: %+v %v", moved, err)
	}
	if err := f.s.DeleteFolder(f.owner, sub.ID); err == nil {
		t.Fatal("non-empty folder deleted")
	}
	path, _, err := f.s.FilePath(f.owner, school.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.Delete(f.owner, school.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("file not removed: %v", err)
	}
}

func TestFromAttachment(t *testing.T) {
	f := newFixture(t)
	folders, _ := f.s.ListFolders(f.owner)
	root := folderBy(folders, func(x Folder) bool { return x.PersonID != nil })
	post := &models.Post{Date: time.Now(), Text: "Befund"}
	if err := f.core.CreateOrUpdatePost(f.owner, post); err != nil {
		t.Fatal(err)
	}
	data := testImage(t, 50, 50, true)
	if err := os.WriteFile(filepath.Join(f.uploadDir, "att_1.png"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	att := &models.Attachment{PostID: post.ID, FileName: "att_1.png", FileType: "image/png", FileSize: int64(len(data))}
	if err := f.repo.CreateAttachment(att); err != nil {
		t.Fatal(err)
	}
	doc, err := f.s.FromAttachment(f.owner, att.ID, Input{FolderID: root.ID})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Title != "att_1.png" || doc.File == nil || doc.File.Type != "image/png" {
		t.Fatalf("unexpected document %+v", doc)
	}
	if _, err := f.s.FromAttachment(f.other, att.ID, Input{FolderID: root.ID, Title: "x"}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("other family attachment err = %v", err)
	}
}

func TestScanAndFileEndpoints(t *testing.T) {
	f := newFixture(t)
	app := fiber.New(fiber.Config{ErrorHandler: func(c *fiber.Ctx, err error) error {
		code := fiber.StatusInternalServerError
		var fe *fiber.Error
		if errors.As(err, &fe) {
			code = fe.Code
		}
		return c.Status(code).SendString(err.Error())
	}})
	current := f.owner
	setScope := func(c *fiber.Ctx) error { middleware.SetScope(c, current); return c.Next() }
	d := &platform.Deps{DB: f.s.DB, Config: config.Config{UploadDir: f.uploadDir, MaxUploadMB: 10}, Service: f.core, Files: f.s.Files, Notify: f.s.Notify}
	d.API = platform.NewRouter(app.Group("/api/v1"), setScope)
	Register(d)

	folders, _ := f.s.ListFolders(f.owner)
	root := folderBy(folders, func(x Folder) bool { return x.PersonID != nil })
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("folder_id", strconv.FormatInt(root.ID, 10))
	_ = mw.WriteField("title", "Arztbrief")
	_ = mw.WriteField("category", "medical_report")
	for i, img := range [][]byte{testImage(t, 100, 140, false), testImage(t, 140, 100, true)} {
		w, _ := mw.CreateFormFile("files[]", "page"+strconv.Itoa(i)+".jpg")
		_, _ = w.Write(img)
	}
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/api/v1/documents/scan", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	res, err := app.Test(req, 10000)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != fiber.StatusCreated {
		t.Fatalf("scan status %d: %s", res.StatusCode, raw)
	}
	var doc Document
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.File == nil || doc.File.Type != "application/pdf" || doc.File.Name != "Arztbrief.pdf" {
		t.Fatalf("unexpected scan document %s", raw)
	}

	res, err = app.Test(httptest.NewRequest("GET", "/api/v1/documents/"+strconv.FormatInt(doc.ID, 10)+"/file", nil))
	if err != nil {
		t.Fatal(err)
	}
	content, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || !bytes.HasPrefix(content, []byte("%PDF")) {
		t.Fatalf("file status %d", res.StatusCode)
	}
	if cd := res.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "inline;") {
		t.Fatalf("content disposition %q", cd)
	}
	if res.Header.Get("X-Content-Type-Options") != "nosniff" || res.Header.Get("Content-Type") != "application/pdf" {
		t.Fatalf("headers %v", res.Header)
	}
	res, _ = app.Test(httptest.NewRequest("GET", "/api/v1/documents/"+strconv.FormatInt(doc.ID, 10)+"/file?download=1", nil))
	if cd := res.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment;") {
		t.Fatalf("download disposition %q", cd)
	}

	current = withRole(f.owner, models.MemberViewer)
	res, _ = app.Test(httptest.NewRequest("DELETE", "/api/v1/documents/"+strconv.FormatInt(doc.ID, 10), nil))
	if res.StatusCode != fiber.StatusForbidden {
		t.Fatalf("viewer delete status %d", res.StatusCode)
	}
}

// After the child is deleted, its folder is an ordinary folder that can be removed.
func TestChildFolderOfDeletedChildCanBeDeleted(t *testing.T) {
	f := newFixture(t)
	folders, err := f.s.ListFolders(f.owner)
	if err != nil {
		t.Fatal(err)
	}
	childRoot := folderBy(folders, func(x Folder) bool { return x.PersonID != nil && *x.PersonID == f.childID })
	if childRoot == nil {
		t.Fatal("child folder missing")
	}
	if err := f.s.DeleteFolder(f.owner, childRoot.ID); err == nil {
		t.Fatal("child folder deleted while the child exists")
	}
	if _, err := f.s.DB.Exec(`DELETE FROM persons WHERE id = ?`, f.childID); err != nil {
		t.Fatal(err)
	}
	if err := f.s.DeleteFolder(f.owner, childRoot.ID); err != nil {
		t.Fatalf("orphaned child folder: %v", err)
	}
}
