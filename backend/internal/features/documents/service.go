package documents

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"familyjournal/backend/internal/files"
	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/notify"
	"familyjournal/backend/internal/services"

	"github.com/jmoiron/sqlx"
)

// OwnerType is the files.owner_type of document files.
const OwnerType = "document"

const parentsKey = "parents"

// Categories of documents.
var Categories = []string{"medical_report", "prescription", "school", "authority", "insurance", "court", "contract", "other"}

// Service implements folders and documents. Every query is limited to the family.
type Service struct {
	DB        *sqlx.DB
	Files     *files.Service
	Notify    *notify.Service
	Core      *services.Service
	UploadDir string // journal attachments live in this directory
}

// Folder is one folder of the tree.
type Folder struct {
	ID             int64   `db:"id" json:"id"`
	ParentID       *int64  `db:"parent_id" json:"parent_id"`
	Name           string  `db:"name" json:"name"`
	PersonID       *int64  `db:"person_id" json:"person_id"`
	OwnParentsOnly bool    `db:"parents_only" json:"own_parents_only"`
	SystemKey      *string `db:"system_key" json:"system_key"`
	DocumentCount  int     `db:"document_count" json:"document_count"`
	// ParentsOnly is the effective flag (own or inherited from an ancestor).
	ParentsOnly bool `db:"-" json:"parents_only"`
}

// FileInfo describes the stored file of a document.
type FileInfo struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Size int64  `json:"size"`
}

// Document is one vault entry.
type Document struct {
	ID           int64     `db:"id" json:"id"`
	FolderID     int64     `db:"folder_id" json:"folder_id"`
	Title        string    `db:"title" json:"title"`
	Category     string    `db:"category" json:"category"`
	DocumentDate *string   `db:"document_date" json:"document_date"`
	FileID       *int64    `db:"file_id" json:"file_id"`
	RawTags      string    `db:"tags" json:"-"`
	Tags         []string  `db:"-" json:"tags"`
	Notes        *string   `db:"notes" json:"notes"`
	CreatedBy    *int64    `db:"created_by_user_id" json:"created_by_user_id"`
	CreatedAt    time.Time `db:"created_at" json:"created_at"`
	UpdatedAt    time.Time `db:"updated_at" json:"updated_at"`
	FileName     *string   `db:"file_name" json:"-"`
	FileType     *string   `db:"file_type" json:"-"`
	FileSize     *int64    `db:"file_size" json:"-"`
	File         *FileInfo `db:"-" json:"file"`
}

// Input holds the editable metadata of a document.
type Input struct {
	FolderID     int64    `json:"folder_id"`
	Title        string   `json:"title"`
	Category     string   `json:"category"`
	DocumentDate *string  `json:"document_date"`
	Tags         []string `json:"tags"`
	Notes        *string  `json:"notes"`
}

// FolderInput is the body of folder create and update.
type FolderInput struct {
	Name        string `json:"name"`
	ParentID    *int64 `json:"parent_id"`
	ParentsOnly bool   `json:"parents_only"`
}

// Filter selects documents.
type Filter struct {
	FolderID *int64
	Query    string
	Category string
	Tag      string
	From     string
	To       string
}

// tree is the folder set of a family with effective flags.
type tree struct {
	byID map[int64]*Folder
	list []Folder
}

func (s *Service) loadTree(scope services.AccessScope) (*tree, error) {
	return loadTreeWith(s.DB, scope)
}

// lockTree locks every folder of the family and then reads the tree inside tx, so
// concurrent moves, deletions and inserts into these folders wait for tx.
func lockTree(tx *sqlx.Tx, scope services.AccessScope) (*tree, error) {
	var ids []int64
	if err := tx.Select(&ids, `SELECT id FROM document_folders WHERE family_id = ? ORDER BY id FOR UPDATE`, scope.FamilyID); err != nil {
		return nil, err
	}
	return loadTreeWith(tx, scope)
}

func loadTreeWith(q sqlx.Queryer, scope services.AccessScope) (*tree, error) {
	var list []Folder
	err := sqlx.Select(q, &list, `SELECT f.id, f.parent_id,
			COALESCE(CASE WHEN f.system_key LIKE 'child:%' THEN p.name END, f.name) AS name,
			f.person_id, f.parents_only,
			-- A child folder whose child was deleted is an ordinary folder again.
			CASE WHEN f.person_id IS NULL AND f.system_key LIKE 'child:%' THEN NULL ELSE f.system_key END AS system_key,
			(SELECT COUNT(*) FROM documents d WHERE d.folder_id = f.id AND d.family_id = f.family_id) AS document_count
		FROM document_folders f LEFT JOIN persons p ON p.id = f.person_id AND p.family_id = f.family_id
		WHERE f.family_id = ? ORDER BY f.system_key IS NULL, name, f.id`, scope.FamilyID)
	if err != nil {
		return nil, err
	}
	t := &tree{byID: map[int64]*Folder{}}
	for i := range list {
		t.byID[list[i].ID] = &list[i]
	}
	for i := range list {
		list[i].ParentsOnly = t.effective(list[i].ID)
	}
	t.list = list
	return t, nil
}

// effective reports whether the folder or one of its ancestors is parents-only.
func (t *tree) effective(id int64) bool {
	seen := map[int64]bool{}
	for f := t.byID[id]; f != nil && !seen[f.ID]; {
		if f.OwnParentsOnly {
			return true
		}
		seen[f.ID] = true
		if f.ParentID == nil {
			return false
		}
		f = t.byID[*f.ParentID]
	}
	return false
}

func canSee(scope services.AccessScope, f *Folder) bool {
	return scope.Can(services.CapDocumentsRead) && (!f.ParentsOnly || scope.Can(services.CapDocumentsParents))
}

// visibleFolder returns the folder if the member may see it; hidden folders look missing.
func (t *tree) visibleFolder(scope services.AccessScope, id int64) (*Folder, error) {
	f := t.byID[id]
	if f == nil || !canSee(scope, f) {
		return nil, sql.ErrNoRows
	}
	return f, nil
}

// ensureSystemFolders creates the root folder of every child and the family-wide
// parents-only folder when they are missing (lazily on first listing).
func (s *Service) ensureSystemFolders(scope services.AccessScope) error {
	var existing []string
	if err := s.DB.Select(&existing, `SELECT system_key FROM document_folders WHERE family_id = ? AND system_key IS NOT NULL`, scope.FamilyID); err != nil {
		return err
	}
	have := map[string]bool{}
	for _, k := range existing {
		have[k] = true
	}
	var kids []models.Person
	if err := s.DB.Select(&kids, `SELECT id, name FROM persons WHERE family_id = ? AND is_child = TRUE`, scope.FamilyID); err != nil {
		return err
	}
	insert := func(key, name string, personID *int64, parentsOnly bool) error {
		_, err := s.DB.Exec(`INSERT IGNORE INTO document_folders (family_id, parent_id, name, person_id, parents_only, system_key, created_at, updated_at)
			VALUES (?, NULL, ?, ?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, scope.FamilyID, name, personID, parentsOnly, key)
		return err
	}
	for _, k := range kids {
		key := "child:" + strconv.FormatInt(k.ID, 10)
		if !have[key] {
			id := k.ID
			if err := insert(key, k.Name, &id, false); err != nil {
				return err
			}
		}
	}
	if !have[parentsKey] {
		name := "Nur Eltern"
		if scope.Locale == "en" {
			name = "Parents only"
		}
		if err := insert(parentsKey, name, nil, true); err != nil {
			return err
		}
	}
	return nil
}

// ListFolders returns the visible folders (parents-only folders are hidden from
// members without documents.parents).
func (s *Service) ListFolders(scope services.AccessScope) ([]Folder, error) {
	if err := scope.Require(services.CapDocumentsRead); err != nil {
		return nil, err
	}
	if err := s.ensureSystemFolders(scope); err != nil {
		return nil, err
	}
	t, err := s.loadTree(scope)
	if err != nil {
		return nil, err
	}
	out := []Folder{}
	for i := range t.list {
		if canSee(scope, &t.list[i]) {
			out = append(out, t.list[i])
		}
	}
	return out, nil
}

func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", httpx.Invalid("name is required")
	}
	if len([]rune(name)) > 160 {
		return "", httpx.Invalid("name is too long")
	}
	return name, nil
}

// CreateFolder adds a folder below parentID (nil = top level).
func (s *Service) CreateFolder(scope services.AccessScope, in FolderInput) (*Folder, error) {
	if err := scope.Require(services.CapDocumentsWrite); err != nil {
		return nil, err
	}
	name, err := cleanName(in.Name)
	if err != nil {
		return nil, err
	}
	t, err := s.loadTree(scope)
	if err != nil {
		return nil, err
	}
	inherited := false
	if in.ParentID != nil {
		p, err := t.visibleFolder(scope, *in.ParentID)
		if err != nil {
			return nil, err
		}
		inherited = p.ParentsOnly
	}
	if (in.ParentsOnly || inherited) && !scope.Can(services.CapDocumentsParents) {
		return nil, services.ErrPermission
	}
	res, err := s.DB.Exec(`INSERT INTO document_folders (family_id, parent_id, name, parents_only, created_by_user_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, scope.FamilyID, in.ParentID, name, in.ParentsOnly, scope.UserID)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return s.folder(scope, id)
}

func (s *Service) folder(scope services.AccessScope, id int64) (*Folder, error) {
	t, err := s.loadTree(scope)
	if err != nil {
		return nil, err
	}
	return t.visibleFolder(scope, id)
}

// UpdateFolder renames or moves a folder. Folders created by the app cannot be changed.
func (s *Service) UpdateFolder(scope services.AccessScope, id int64, in FolderInput) (*Folder, error) {
	if err := scope.Require(services.CapDocumentsWrite); err != nil {
		return nil, err
	}
	name, err := cleanName(in.Name)
	if err != nil {
		return nil, err
	}
	tx, err := s.DB.Beginx()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	t, err := lockTree(tx, scope)
	if err != nil {
		return nil, err
	}
	f, err := t.visibleFolder(scope, id)
	if err != nil {
		return nil, err
	}
	if f.SystemKey != nil {
		return nil, httpx.Invalid("this folder cannot be changed")
	}
	inherited := false
	if in.ParentID != nil {
		p, err := t.visibleFolder(scope, *in.ParentID)
		if err != nil {
			return nil, err
		}
		// The new parent must not be the folder itself or one of its descendants.
		for cur := p; cur != nil; {
			if cur.ID == id {
				return nil, httpx.Invalid("a folder cannot be moved into itself")
			}
			if cur.ParentID == nil {
				break
			}
			cur = t.byID[*cur.ParentID]
		}
		inherited = p.ParentsOnly
	}
	if (in.ParentsOnly || inherited || f.ParentsOnly) && !scope.Can(services.CapDocumentsParents) {
		return nil, services.ErrPermission
	}
	if _, err := tx.Exec(`UPDATE document_folders SET name = ?, parent_id = ?, parents_only = ?, updated_at = UTC_TIMESTAMP() WHERE id = ? AND family_id = ?`,
		name, in.ParentID, in.ParentsOnly, id, scope.FamilyID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.folder(scope, id)
}

// DeleteFolder removes an empty folder that the app did not create.
func (s *Service) DeleteFolder(scope services.AccessScope, id int64) error {
	if err := scope.Require(services.CapDocumentsWrite); err != nil {
		return err
	}
	tx, err := s.DB.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Documents and subfolders added concurrently wait for the folder lock (foreign
	// key check) and are counted below, instead of being deleted by the cascade.
	t, err := lockTree(tx, scope)
	if err != nil {
		return err
	}
	f, err := t.visibleFolder(scope, id)
	if err != nil {
		return err
	}
	if f.SystemKey != nil {
		return httpx.Invalid("this folder cannot be deleted")
	}
	if f.DocumentCount > 0 {
		return httpx.Invalid("folder is not empty")
	}
	for _, other := range t.list {
		if other.ParentID != nil && *other.ParentID == id {
			return httpx.Invalid("folder is not empty")
		}
	}
	if _, err := tx.Exec(`DELETE FROM document_folders WHERE id = ? AND family_id = ?`, id, scope.FamilyID); err != nil {
		return err
	}
	return tx.Commit()
}

const docCols = `d.id, d.folder_id, d.title, d.category, DATE_FORMAT(d.document_date, '%Y-%m-%d') AS document_date, d.file_id, d.tags, d.notes,
	d.created_by_user_id, d.created_at, d.updated_at, fl.original_name AS file_name, fl.file_type, fl.file_size`

const docFrom = ` FROM documents d LEFT JOIN files fl ON fl.id = d.file_id AND fl.family_id = d.family_id`

func (d *Document) hydrate() {
	d.Tags = splitTags(d.RawTags)
	if d.FileName != nil && d.FileType != nil && d.FileSize != nil {
		d.File = &FileInfo{Name: *d.FileName, Type: *d.FileType, Size: *d.FileSize}
	}
}

// List returns documents in visible folders matching the filter (at most 500).
func (s *Service) List(scope services.AccessScope, f Filter) ([]Document, error) {
	if err := scope.Require(services.CapDocumentsRead); err != nil {
		return nil, err
	}
	t, err := s.loadTree(scope)
	if err != nil {
		return nil, err
	}
	var folderIDs []int64
	if f.FolderID != nil {
		if _, err := t.visibleFolder(scope, *f.FolderID); err != nil {
			return nil, err
		}
		folderIDs = []int64{*f.FolderID}
	} else {
		for i := range t.list {
			if canSee(scope, &t.list[i]) {
				folderIDs = append(folderIDs, t.list[i].ID)
			}
		}
	}
	out := []Document{}
	if len(folderIDs) == 0 {
		return out, nil
	}
	where := []string{"d.family_id = ?", "d.folder_id IN (?)"}
	args := []any{scope.FamilyID, folderIDs}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + escapeLike(q) + "%"
		where = append(where, "(d.title LIKE ? OR d.tags LIKE ? OR d.notes LIKE ? OR fl.original_name LIKE ?)")
		args = append(args, like, like, like, like)
	}
	if f.Category != "" {
		where = append(where, "d.category = ?")
		args = append(args, f.Category)
	}
	if tag := normalizeTag(f.Tag); tag != "" {
		where = append(where, "d.tags LIKE ?")
		args = append(args, "%,"+escapeLike(tag)+",%")
	}
	if f.From != "" {
		where = append(where, "d.document_date >= ?")
		args = append(args, f.From)
	}
	if f.To != "" {
		where = append(where, "d.document_date <= ?")
		args = append(args, f.To)
	}
	q, args, err := sqlx.In(`SELECT `+docCols+docFrom+` WHERE `+strings.Join(where, " AND ")+
		` ORDER BY d.document_date IS NULL, d.document_date DESC, d.created_at DESC, d.id DESC LIMIT 500`, args...)
	if err != nil {
		return nil, err
	}
	if err := s.DB.Select(&out, s.DB.Rebind(q), args...); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].hydrate()
	}
	return out, nil
}

// Get returns a document in a visible folder.
func (s *Service) Get(scope services.AccessScope, id int64) (*Document, error) {
	if err := scope.Require(services.CapDocumentsRead); err != nil {
		return nil, err
	}
	var d Document
	if err := s.DB.Get(&d, `SELECT `+docCols+docFrom+` WHERE d.id = ? AND d.family_id = ?`, id, scope.FamilyID); err != nil {
		return nil, err
	}
	t, err := s.loadTree(scope)
	if err != nil {
		return nil, err
	}
	if _, err := t.visibleFolder(scope, d.FolderID); err != nil {
		return nil, err
	}
	d.hydrate()
	return &d, nil
}

func validCategory(c string) bool {
	for _, x := range Categories {
		if x == c {
			return true
		}
	}
	return false
}

// validate checks the input and that the target folder is visible and writable.
func (s *Service) validate(scope services.AccessScope, in *Input) (*Folder, error) {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		return nil, httpx.Invalid("title is required")
	}
	if len([]rune(in.Title)) > 255 {
		return nil, httpx.Invalid("title is too long")
	}
	if in.Category == "" {
		in.Category = "other"
	}
	if !validCategory(in.Category) {
		return nil, httpx.Invalid("invalid category")
	}
	if in.DocumentDate != nil {
		v := strings.TrimSpace(*in.DocumentDate)
		if v == "" {
			in.DocumentDate = nil
		} else if _, err := time.Parse("2006-01-02", v); err != nil {
			return nil, httpx.Invalid("document_date must be a date (YYYY-MM-DD)")
		} else {
			in.DocumentDate = &v
		}
	}
	if in.Notes != nil && strings.TrimSpace(*in.Notes) == "" {
		in.Notes = nil
	}
	if in.FolderID <= 0 {
		return nil, httpx.Invalid("folder_id is required")
	}
	t, err := s.loadTree(scope)
	if err != nil {
		return nil, err
	}
	f, err := t.visibleFolder(scope, in.FolderID)
	if err != nil {
		return nil, err
	}
	return f, nil
}

// SaveFunc stores the file of a new document with the given metadata.
type SaveFunc func(meta files.Meta) (*files.File, error)

// Create stores the file through save and adds the document. Parents (except the
// uploader) get a document.new notification.
func (s *Service) Create(scope services.AccessScope, in Input, save SaveFunc) (*Document, error) {
	if err := scope.Require(services.CapDocumentsWrite); err != nil {
		return nil, err
	}
	folder, err := s.validate(scope, &in)
	if err != nil {
		return nil, err
	}
	f, err := save(files.Meta{FamilyID: scope.FamilyID, OwnerType: OwnerType, UserID: scope.UserID})
	if err != nil {
		if files.IsClientError(err) {
			return nil, httpx.Invalid(files.Describe(err))
		}
		return nil, err
	}
	// Document row and file link commit together: a failure leaves neither, so a
	// retried upload cannot create a second document. The file is removed then.
	tx, err := s.DB.Beginx()
	if err != nil {
		_ = s.Files.Delete(f.ID, scope.FamilyID)
		return nil, err
	}
	defer func() {
		if tx.Rollback() == nil {
			_ = s.Files.Delete(f.ID, scope.FamilyID)
		}
	}()
	res, err := tx.Exec(`INSERT INTO documents (family_id, folder_id, title, category, document_date, file_id, tags, notes, created_by_user_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`,
		scope.FamilyID, in.FolderID, in.Title, in.Category, in.DocumentDate, f.ID, joinTags(in.Tags), in.Notes, scope.UserID)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	res, err = tx.Exec(`UPDATE files SET owner_id = ? WHERE id = ? AND family_id = ? AND owner_type = ? AND owner_id IS NULL`, id, f.ID, scope.FamilyID, OwnerType)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return nil, err
	} else if n != 1 {
		return nil, fmt.Errorf("document file %d could not be linked", f.ID)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.notifyNew(scope, id, folder, in.Title)
	return s.Get(scope, id)
}

// Update changes metadata and moves the document to another folder.
func (s *Service) Update(scope services.AccessScope, id int64, in Input) (*Document, error) {
	if err := scope.Require(services.CapDocumentsWrite); err != nil {
		return nil, err
	}
	if _, err := s.Get(scope, id); err != nil {
		return nil, err
	}
	if _, err := s.validate(scope, &in); err != nil {
		return nil, err
	}
	if _, err := s.DB.Exec(`UPDATE documents SET folder_id = ?, title = ?, category = ?, document_date = ?, tags = ?, notes = ?, updated_at = UTC_TIMESTAMP()
		WHERE id = ? AND family_id = ?`, in.FolderID, in.Title, in.Category, in.DocumentDate, joinTags(in.Tags), in.Notes, id, scope.FamilyID); err != nil {
		return nil, err
	}
	return s.Get(scope, id)
}

// Delete removes the document and its file.
func (s *Service) Delete(scope services.AccessScope, id int64) error {
	if err := scope.Require(services.CapDocumentsWrite); err != nil {
		return err
	}
	d, err := s.Get(scope, id)
	if err != nil {
		return err
	}
	// The file goes first (documents.file_id is set to NULL by the foreign key): if that
	// fails, the document stays and the delete can be retried.
	if d.FileID != nil {
		if err := s.Files.Delete(*d.FileID, scope.FamilyID); err != nil {
			return err
		}
	}
	_, err = s.DB.Exec(`DELETE FROM documents WHERE id = ? AND family_id = ?`, id, scope.FamilyID)
	return err
}

// FilePath returns the stored file of a visible document.
func (s *Service) FilePath(scope services.AccessScope, id int64) (string, *files.File, error) {
	d, err := s.Get(scope, id)
	if err != nil {
		return "", nil, err
	}
	if d.FileID == nil {
		return "", nil, sql.ErrNoRows
	}
	return s.Files.Path(*d.FileID, scope.FamilyID)
}

// FromAttachment copies a journal attachment into the vault as a new document.
func (s *Service) FromAttachment(scope services.AccessScope, attachmentID int64, in Input) (*Document, error) {
	if err := scope.Require(services.CapJournalRead); err != nil {
		return nil, err
	}
	att, err := s.Core.GetAttachmentByIDForUser(scope, attachmentID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Title) == "" {
		in.Title = att.FileName
	}
	return s.Create(scope, in, func(meta files.Meta) (*files.File, error) {
		data, err := os.ReadFile(filepath.Join(s.UploadDir, filepath.Base(att.FileName)))
		if err != nil {
			return nil, fmt.Errorf("read attachment %d: %w", att.ID, err)
		}
		return s.Files.SaveBytes(data, att.FileName, meta)
	})
}

// Scan merges page images into one A4 PDF and stores it as a document.
func (s *Service) Scan(scope services.AccessScope, in Input, pages [][]byte) (*Document, error) {
	if err := scope.Require(services.CapDocumentsWrite); err != nil {
		return nil, err
	}
	if _, err := s.validate(scope, &in); err != nil {
		return nil, err
	}
	pdf, err := BuildScanPDF(pages, in.Title)
	if err != nil {
		return nil, err
	}
	return s.Create(scope, in, func(meta files.Meta) (*files.File, error) {
		meta.AllowedTypes = []string{"application/pdf"}
		return s.Files.SaveBytes(pdf, safeFileName(in.Title)+".pdf", meta)
	})
}

func safeFileName(title string) string {
	out := strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == '"' || r < 0x20 {
			return '_'
		}
		return r
	}, strings.TrimSpace(title))
	if out == "" {
		return "scan"
	}
	return out
}

// notifyNew tells the parents (except the uploader) about a new document.
func (s *Service) notifyNew(scope services.AccessScope, docID int64, folder *Folder, title string) {
	if s.Notify == nil {
		return
	}
	var recipients []struct {
		ID     int64  `db:"id"`
		Locale string `db:"locale"`
	}
	if err := s.DB.Select(&recipients, `SELECT u.id, u.locale FROM family_members m JOIN users u ON u.id = m.user_id
		WHERE m.family_id = ? AND m.role IN ('owner','parent') AND u.active = TRUE AND u.id <> ?`, scope.FamilyID, scope.UserID); err != nil {
		return
	}
	byLocale := map[string][]int64{}
	for _, r := range recipients {
		byLocale[r.Locale] = append(byLocale[r.Locale], r.ID)
	}
	for locale, ids := range byLocale {
		head := "Neues Dokument"
		body := title + " (Ordner: " + folder.Name + ")"
		if locale == "en" {
			head = "New document"
			body = title + " (folder: " + folder.Name + ")"
		}
		_ = s.Notify.Send(notify.Message{
			FamilyID: scope.FamilyID, UserIDs: ids, Kind: "document.new", Title: head + ": " + title, Body: body,
			Link: "/documents/" + strconv.FormatInt(folder.ID, 10), DedupeKey: "document.new:" + strconv.FormatInt(docID, 10),
		})
	}
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func normalizeTag(t string) string {
	t = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(t), "#"))
	t = strings.ReplaceAll(t, ",", " ")
	if len([]rune(t)) > 40 {
		t = string([]rune(t)[:40])
	}
	return strings.TrimSpace(t)
}

// joinTags stores tags as ",a,b," so that one tag can be matched with LIKE '%,a,%'.
func joinTags(tags []string) string {
	seen := map[string]bool{}
	var out []string
	for _, t := range tags {
		t = normalizeTag(t)
		if t == "" || seen[strings.ToLower(t)] || len(out) >= 20 {
			continue
		}
		seen[strings.ToLower(t)] = true
		out = append(out, t)
	}
	if len(out) == 0 {
		return ""
	}
	return "," + strings.Join(out, ",") + ","
}

func splitTags(raw string) []string {
	out := []string{}
	for _, t := range strings.Split(raw, ",") {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}
