// Package files stores uploaded files on disk and keeps their metadata in the files table.
//
// Callers check permissions on the owning object first; this package only scopes
// every query by family. Typical use:
//
//	f, err := deps.Files.SaveUpload(fileHeader, files.Meta{FamilyID: scope.FamilyID, OwnerType: "document", OwnerID: &docID, UserID: scope.UserID})
//	path, f, err := deps.Files.Path(fileID, scope.FamilyID) // then c.SendFile(path)
package files

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jmoiron/sqlx"
)

var (
	ErrTooLarge    = errors.New("file too large")
	ErrInvalidType = errors.New("invalid file type")
	ErrEmpty       = errors.New("empty file")
)

// File is one stored file.
type File struct {
	ID              int64     `db:"id" json:"id"`
	FamilyID        int64     `db:"family_id" json:"family_id"`
	OwnerType       string    `db:"owner_type" json:"owner_type"`
	OwnerID         *int64    `db:"owner_id" json:"owner_id"`
	FileName        string    `db:"file_name" json:"-"`
	OriginalName    string    `db:"original_name" json:"name"`
	FileType        string    `db:"file_type" json:"type"`
	FileSize        int64     `db:"file_size" json:"size"`
	SHA256          string    `db:"sha256" json:"sha256"`
	CreatedByUserID *int64    `db:"created_by_user_id" json:"created_by_user_id"`
	CreatedAt       time.Time `db:"created_at" json:"created_at"`
}

// Meta describes the owner of a new file.
type Meta struct {
	FamilyID  int64
	OwnerType string
	OwnerID   *int64
	UserID    int64
	// AllowedTypes narrows the service default when not empty: a type must be
	// in both lists, so a feature cannot accept a type the operator disabled.
	AllowedTypes []string
}

// Service stores files below Dir.
type Service struct {
	DB           *sqlx.DB
	Dir          string
	MaxBytes     int64
	AllowedTypes []string
}

const columns = `id, family_id, owner_type, owner_id, file_name, original_name, file_type, file_size, sha256, created_by_user_id, created_at`

// SaveUpload stores a multipart upload.
func (s *Service) SaveUpload(fh *multipart.FileHeader, meta Meta) (*File, error) {
	if fh.Size > s.MaxBytes {
		return nil, ErrTooLarge
	}
	r, err := fh.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, s.MaxBytes+1))
	if err != nil {
		return nil, err
	}
	return s.SaveBytes(data, fh.Filename, meta)
}

// SaveBytes stores data as a new file. The content type is detected from the data.
func (s *Service) SaveBytes(data []byte, originalName string, meta Meta) (*File, error) {
	if len(data) == 0 {
		return nil, ErrEmpty
	}
	if int64(len(data)) > s.MaxBytes {
		return nil, ErrTooLarge
	}
	contentType := DetectType(data)
	if (len(s.AllowedTypes) > 0 && !contains(s.AllowedTypes, contentType)) || (len(meta.AllowedTypes) > 0 && !contains(meta.AllowedTypes, contentType)) {
		return nil, ErrInvalidType
	}
	name, err := randomName(contentType)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(s.Dir, name)
	if err := os.WriteFile(path, data, 0o640); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	original := sanitizeName(originalName)
	var userID *int64
	if meta.UserID > 0 {
		u := meta.UserID
		userID = &u
	}
	res, err := s.DB.Exec(`INSERT INTO files (family_id, owner_type, owner_id, file_name, original_name, file_type, file_size, sha256, created_by_user_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP())`,
		meta.FamilyID, meta.OwnerType, meta.OwnerID, name, original, contentType, len(data), hex.EncodeToString(sum[:]), userID)
	if err != nil {
		_ = os.Remove(path)
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return s.Get(id, meta.FamilyID)
}

// Get loads file metadata within a family.
func (s *Service) Get(id, familyID int64) (*File, error) {
	var f File
	if err := s.DB.Get(&f, `SELECT `+columns+` FROM files WHERE id = ? AND family_id = ?`, id, familyID); err != nil {
		return nil, err
	}
	return &f, nil
}

// ListByOwner lists the files of one owner object.
func (s *Service) ListByOwner(familyID int64, ownerType string, ownerID int64) ([]File, error) {
	out := []File{}
	err := s.DB.Select(&out, `SELECT `+columns+` FROM files WHERE family_id = ? AND owner_type = ? AND owner_id = ? ORDER BY created_at, id`, familyID, ownerType, ownerID)
	return out, err
}

// SetOwner links an existing file (for example uploaded before its owner existed).
func (s *Service) SetOwner(id, familyID int64, ownerType string, ownerID int64) error {
	_, err := s.DB.Exec(`UPDATE files SET owner_type = ?, owner_id = ? WHERE id = ? AND family_id = ?`, ownerType, ownerID, id, familyID)
	return err
}

// Path returns the absolute path of a stored file after checking the family.
func (s *Service) Path(id, familyID int64) (string, *File, error) {
	f, err := s.Get(id, familyID)
	if err != nil {
		return "", nil, err
	}
	return filepath.Join(s.Dir, filepath.Base(f.FileName)), f, nil
}

// Read returns the content of a stored file.
func (s *Service) Read(id, familyID int64) ([]byte, *File, error) {
	path, f, err := s.Path(id, familyID)
	if err != nil {
		return nil, nil, err
	}
	data, err := os.ReadFile(path)
	return data, f, err
}

// Delete removes the file row and the file on disk.
func (s *Service) Delete(id, familyID int64) error {
	f, err := s.Get(id, familyID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	// Remove the file on disk first: if that fails, the row (and with it the file name)
	// stays, so a later delete or cleanup can try again.
	if err := os.Remove(filepath.Join(s.Dir, filepath.Base(f.FileName))); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := s.DB.Exec(`DELETE FROM files WHERE id = ? AND family_id = ?`, id, familyID); err != nil {
		return err
	}
	return nil
}

// DeleteByOwner removes all files of an owner object.
func (s *Service) DeleteByOwner(familyID int64, ownerType string, ownerID int64) error {
	files, err := s.ListByOwner(familyID, ownerType, ownerID)
	if err != nil {
		return err
	}
	var errs []error
	for _, f := range files {
		errs = append(errs, s.Delete(f.ID, familyID))
	}
	return errors.Join(errs...)
}

// DetectType sniffs the content type and strips parameters such as charset.
func DetectType(data []byte) string {
	ct := http.DetectContentType(data)
	if i := strings.Index(ct, ";"); i >= 0 {
		ct = ct[:i]
	}
	// http.DetectContentType does not know webp/heic well; webp is detected as image/webp in Go >= 1.21.
	if ct == "application/octet-stream" && bytes.HasPrefix(data, []byte("%PDF")) {
		return "application/pdf"
	}
	return strings.TrimSpace(ct)
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if strings.EqualFold(strings.TrimSpace(x), v) {
			return true
		}
	}
	return false
}

func randomName(contentType string) (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	ext := ""
	if exts, err := mime.ExtensionsByType(contentType); err == nil && len(exts) > 0 {
		ext = exts[0]
	}
	return "f_" + hex.EncodeToString(b) + ext, nil
}

func sanitizeName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	if name == "." || name == "/" || name == "" {
		name = "file"
	}
	// At most 200 bytes, cut on a character boundary (strict MySQL rejects broken UTF-8).
	if len(name) > 200 {
		cut := 200
		for cut > 0 && !utf8.RuneStart(name[cut]) {
			cut--
		}
		name = name[:cut]
	}
	return name
}

// Error text helpers for handlers.
func IsClientError(err error) bool {
	return errors.Is(err, ErrTooLarge) || errors.Is(err, ErrInvalidType) || errors.Is(err, ErrEmpty)
}

// Describe returns a short text for client errors.
func Describe(err error) string {
	return fmt.Sprint(err)
}
