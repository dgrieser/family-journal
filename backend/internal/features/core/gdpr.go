package core

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/middleware"

	"github.com/gofiber/fiber/v2"
)

var (
	exportMu   sync.Mutex
	lastExport = map[int64]time.Time{}
)

// personalQueries lists data that belongs to or was written by the user. Tables of
// features that are missing in a database are skipped.
var personalQueries = []struct{ name, query string }{
	{"user", `SELECT id, email, role, active, display_name, locale, created_at, updated_at FROM users WHERE id = ?`},
	{"family_membership", `SELECT fm.family_id, f.name AS family_name, fm.role, fm.relationship, fm.created_at FROM family_members fm JOIN families f ON f.id = fm.family_id WHERE fm.user_id = ?`},
	{"posts", `SELECT id, date, text, created_at, updated_at FROM posts WHERE user_id = ? ORDER BY date`},
	{"merged_person_descriptions", `SELECT m.person_id, p.name AS person_name, m.description FROM merged_person_descriptions m JOIN persons p ON p.id = m.person_id WHERE m.created_by_user_id = ?`},
	{"comments", `SELECT id, post_id, text, created_at, updated_at FROM comments WHERE user_id = ? ORDER BY created_at`},
	{"notifications", `SELECT kind, title, body, link, read_at, created_at FROM notifications WHERE user_id = ? AND hidden = FALSE ORDER BY created_at`},
	{"notification_prefs", `SELECT kind, in_app, email FROM notification_prefs WHERE user_id = ?`},
	{"incidents", `SELECT * FROM incidents WHERE user_id = ? ORDER BY occurred_at`},
	{"contact_attempts", `SELECT * FROM contact_attempts WHERE created_by_user_id = ? ORDER BY occurred_at`},
	{"expenses", `SELECT * FROM expenses WHERE created_by_user_id = ? OR paid_by_user_id = ? ORDER BY spent_on`},
	{"discussion_messages", `SELECT * FROM discussion_messages WHERE user_id = ? ORDER BY created_at`},
	{"events_created", `SELECT * FROM events WHERE created_by_user_id = ? ORDER BY starts_at`},
	{"files", `SELECT id, owner_type, owner_id, original_name, file_type, file_size, created_at FROM files WHERE created_by_user_id = ?`},
	{"lists", `SELECT * FROM lists WHERE created_by_user_id = ? ORDER BY id`},
	{"list_items", `SELECT * FROM list_items WHERE created_by_user_id = ? ORDER BY id`},
	{"list_templates", `SELECT * FROM list_templates WHERE created_by_user_id = ? ORDER BY id`},
	{"contacts", `SELECT * FROM contacts WHERE created_by_user_id = ? ORDER BY id`},
	{"campaigns", `SELECT * FROM campaigns WHERE created_by_user_id = ? ORDER BY id`},
	{"campaign_appointments", `SELECT * FROM campaign_appointments WHERE created_by_user_id = ? ORDER BY id`},
	{"document_folders", `SELECT * FROM document_folders WHERE created_by_user_id = ? ORDER BY id`},
	{"documents", `SELECT * FROM documents WHERE created_by_user_id = ? ORDER BY id`},
}

func (h *handler) gdprExport(c *fiber.Ctx) error {
	scope := middleware.Scope(c)
	exportMu.Lock()
	if t, ok := lastExport[scope.UserID]; ok && time.Since(t) < time.Hour {
		exportMu.Unlock()
		return fiber.NewError(fiber.StatusTooManyRequests, "one export per hour")
	}
	lastExport[scope.UserID] = time.Now()
	exportMu.Unlock()

	data := map[string]any{"exported_at": time.Now().UTC()}
	for _, q := range personalQueries {
		args := []any{scope.UserID}
		if n := countPlaceholders(q.query); n > 1 {
			for i := 1; i < n; i++ {
				args = append(args, scope.UserID)
			}
		}
		rows, err := h.d.DB.Queryx(q.query, args...)
		if err != nil {
			continue // table does not exist in this installation
		}
		var list []map[string]any
		for rows.Next() {
			row := map[string]any{}
			if err := rows.MapScan(row); err != nil {
				continue
			}
			for k, v := range row {
				if b, ok := v.([]byte); ok {
					row[k] = string(b)
				}
			}
			list = append(list, row)
		}
		rows.Close()
		data[q.name] = list
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("data.json")
	if err != nil {
		return httpx.Error(err, "failed to build export")
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(data); err != nil {
		return httpx.Error(err, "failed to build export")
	}
	// Uploaded files of the user (generic files and attachments of own posts).
	var fileRows []struct {
		ID   int64  `db:"id"`
		Name string `db:"file_name"`
		Orig string `db:"original_name"`
	}
	_ = h.d.DB.Select(&fileRows, `SELECT id, file_name, original_name FROM files WHERE created_by_user_id = ?`, scope.UserID)
	for _, f := range fileRows {
		addFile(zw, filepath.Join(h.d.Files.Dir, filepath.Base(f.Name)), "files/"+itoa(f.ID)+"-"+filepath.Base(f.Orig))
	}
	var attachments []string
	_ = h.d.DB.Select(&attachments, `SELECT a.file_name FROM attachments a JOIN posts p ON p.id = a.post_id WHERE p.user_id = ?`, scope.UserID)
	for _, name := range attachments {
		addFile(zw, filepath.Join(h.d.Config.UploadDir, filepath.Base(name)), "attachments/"+filepath.Base(name))
	}
	if err := zw.Close(); err != nil {
		return httpx.Error(err, "failed to build export")
	}
	httpx.Attachment(c, "family-journal-export-"+time.Now().Format("2006-01-02")+".zip", "application/zip")
	return c.Send(buf.Bytes())
}

func addFile(zw *zip.Writer, path, name string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	if w, err := zw.Create(name); err == nil {
		_, _ = w.Write(b)
	}
}

func countPlaceholders(q string) int {
	n := 0
	for _, r := range q {
		if r == '?' {
			n++
		}
	}
	return n
}

func itoa(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
