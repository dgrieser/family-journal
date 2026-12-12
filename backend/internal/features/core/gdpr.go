package core

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/middleware"

	"github.com/go-sql-driver/mysql"
	"github.com/gofiber/fiber/v2"
	"github.com/jmoiron/sqlx"
)

var (
	exportMu sync.Mutex
	// lastExport holds the time of each user's last successful export.
	lastExport = map[int64]time.Time{}
	// exportRunning marks users whose export is being built right now.
	exportRunning = map[int64]bool{}
)

// mysqlNoSuchTable is ER_NO_SUCH_TABLE.
const mysqlNoSuchTable = 1146

type personalQuery struct {
	name, query string
	// optional queries belong to features whose tables may be missing in an
	// installation; such a missing table is skipped. Every other error fails the export.
	optional bool
}

// queryFallbacks run instead of a personal query whose tables are partly missing.
var queryFallbacks = map[string]string{"files": fmt.Sprintf(userFilesFallback, fileMetaColumns)}

// visibleDocumentsCTE selects (as visible_documents) the documents in folders the user
// may still open: parents-only folders, and everything below them, only for owners and
// parents (the rule of the documents feature). Its only placeholder is the user ID.
const visibleDocumentsCTE = `WITH RECURSIVE visible_folders (id, family_id, role) AS (
		SELECT f.id, f.family_id, fm.role FROM document_folders f
		JOIN family_members fm ON fm.family_id = f.family_id AND fm.user_id = ?
		WHERE f.parent_id IS NULL AND (f.parents_only = FALSE OR fm.role IN ('owner', 'parent'))
		UNION ALL
		SELECT f.id, f.family_id, v.role FROM document_folders f
		JOIN visible_folders v ON v.id = f.parent_id AND v.family_id = f.family_id
		WHERE f.parents_only = FALSE OR v.role IN ('owner', 'parent')
	), visible_documents AS (
		SELECT d.id FROM documents d JOIN visible_folders v ON v.id = d.folder_id AND v.family_id = d.family_id
	) `

// userFilesQuery selects the files uploaded by the user, except files of documents the
// user may no longer open (by owner or by documents.file_id) and receipts once the user
// no longer has finance rights (owner or parent).
const userFilesQuery = visibleDocumentsCTE + `SELECT %s FROM files f WHERE f.created_by_user_id = ?
	AND (f.owner_type <> 'document' OR f.owner_id IS NULL OR f.owner_id IN (SELECT id FROM visible_documents))
	AND NOT EXISTS (SELECT 1 FROM documents d WHERE d.file_id = f.id AND d.id NOT IN (SELECT id FROM visible_documents))
	AND ` + receiptAccess + ` ORDER BY f.id`

// receiptAccess limits receipts (alias f) to users with finance rights in their family.
// Retired receipts (replaced or deleted expenses) are never exported.
const receiptAccess = `f.owner_type <> 'expired_receipt' AND (f.owner_type <> 'receipt' OR EXISTS (SELECT 1 FROM family_members fm
		WHERE fm.family_id = f.family_id AND fm.user_id = f.created_by_user_id AND fm.role IN ('owner', 'parent')))`

// userFilesFallback selects all files of the user. It is used when the documents
// feature tables are missing: then there are no document files to hide.
const fileMetaColumns = "f.id, f.owner_type, f.owner_id, f.original_name, f.file_type, f.file_size, f.created_at"

const userFilesFallback = `SELECT %s FROM files f WHERE f.created_by_user_id = ? AND ` + receiptAccess + ` ORDER BY f.id`

// personalQueries lists data that belongs to or was written by the user. Columns that
// hold secrets (password and token hashes, URLs of private calendars) are left out.
var personalQueries = []personalQuery{
	{"user", `SELECT id, email, role, active, display_name, locale, created_at, updated_at FROM users WHERE id = ?`, false},
	{"family_membership", `SELECT fm.family_id, f.name AS family_name, fm.role, fm.relationship, fm.created_at FROM family_members fm JOIN families f ON f.id = fm.family_id WHERE fm.user_id = ?`, false},
	{"family_invites", `SELECT id, family_id, email, role, relationship, invited_by_user_id, accepted_by_user_id, expires_at, accepted_at, created_at FROM family_invites WHERE invited_by_user_id = ? OR accepted_by_user_id = ? ORDER BY id`, false},
	// Persons, hashtags and posts can be edited by other members later: their content
	// only while the user is a member, the dates of their activity otherwise.
	{"persons", `SELECT p.id, p.name, p.description, p.is_child, p.created_at, p.updated_at FROM persons p
		JOIN family_members fm ON fm.family_id = p.family_id AND fm.user_id = p.created_by_user_id
		WHERE p.created_by_user_id = ? ORDER BY p.id`, false},
	{"person_activity", `SELECT p.id, p.created_at FROM persons p WHERE p.created_by_user_id = ?
		AND NOT EXISTS (SELECT 1 FROM family_members fm WHERE fm.family_id = p.family_id AND fm.user_id = ?) ORDER BY p.id`, false},
	{"hashtags", `SELECT h.id, h.name, h.created_at FROM hashtags h
		JOIN family_members fm ON fm.family_id = h.family_id AND fm.user_id = h.created_by_user_id
		WHERE h.created_by_user_id = ? ORDER BY h.id`, false},
	{"hashtag_activity", `SELECT h.id, h.created_at FROM hashtags h WHERE h.created_by_user_id = ?
		AND NOT EXISTS (SELECT 1 FROM family_members fm WHERE fm.family_id = h.family_id AND fm.user_id = ?) ORDER BY h.id`, false},
	{"posts", `SELECT p.id, p.date, p.text, p.created_at, p.updated_at FROM posts p
		JOIN family_members fm ON fm.family_id = p.family_id AND fm.user_id = p.user_id
		WHERE p.user_id = ? ORDER BY p.date`, false},
	{"post_activity", `SELECT p.id, p.created_at FROM posts p WHERE p.user_id = ?
		AND NOT EXISTS (SELECT 1 FROM family_members fm WHERE fm.family_id = p.family_id AND fm.user_id = ?) ORDER BY p.id`, false},
	// Attachments count for the member who uploaded them. Legacy rows without an
	// uploader (from before migration 062) are attributed to the post author.
	{"attachments", `SELECT a.id, a.post_id, a.file_name, a.file_type, a.file_size, a.created_at FROM attachments a JOIN posts p ON p.id = a.post_id WHERE COALESCE(a.uploaded_by_user_id, p.user_id) = ? ORDER BY a.id`, false},
	// The description is the user's own text; the current person name only as a member.
	{"merged_person_descriptions", `SELECT m.person_id, CASE WHEN fm.user_id IS NOT NULL THEN p.name END AS person_name, m.description
		FROM merged_person_descriptions m JOIN persons p ON p.id = m.person_id
		LEFT JOIN family_members fm ON fm.family_id = p.family_id AND fm.user_id = m.created_by_user_id
		WHERE m.created_by_user_id = ?`, false},
	{"comments", `SELECT id, post_id, text, created_at, updated_at FROM comments WHERE user_id = ? ORDER BY created_at`, false},
	{"notifications", `SELECT kind, title, body, link, read_at, created_at FROM notifications WHERE user_id = ? AND hidden = FALSE ORDER BY created_at`, false},
	{"notification_prefs", `SELECT kind, in_app, email FROM notification_prefs WHERE user_id = ?`, false},
	{"share_links", `SELECT id, family_id, target_type, target_id, permission, expires_at, revoked_at, created_at FROM share_links WHERE created_by_user_id = ? ORDER BY id`, false},
	{"llm_usage", `SELECT id, family_id, purpose, model, input_tokens, output_tokens, success, created_at FROM llm_usage WHERE user_id = ? ORDER BY id`, false},
	{"files", fmt.Sprintf(userFilesQuery, fileMetaColumns), false},
	// Events the user created or edited, while still visible to them (family events,
	// own private ones, as a member); otherwise only the dates of their activity.
	{"events_created", `SELECT e.* FROM events e
		JOIN family_members fm ON fm.family_id = e.family_id AND fm.user_id = ?
		WHERE fm.user_id IN (e.created_by_user_id, e.updated_by_user_id)
		AND (e.visibility = 'family' OR e.created_by_user_id = fm.user_id) ORDER BY e.starts_at`, false},
	{"event_activity", `SELECT e.id,
		CASE WHEN e.created_by_user_id = ? THEN e.created_at END AS created_at,
		CASE WHEN e.updated_by_user_id = ? THEN e.updated_at END AS updated_at
		FROM events e WHERE ? IN (e.created_by_user_id, e.updated_by_user_id)
		AND NOT EXISTS (SELECT 1 FROM family_members fm WHERE fm.family_id = e.family_id AND fm.user_id = ?
			AND (e.visibility = 'family' OR e.created_by_user_id = fm.user_id)) ORDER BY e.id`, false},
	{"event_participations", `SELECT * FROM event_participants WHERE user_id = ? ORDER BY id`, false},
	// Own answers always; answers of others to the user's requests only while the user
	// can still see the event, otherwise only that the request was made.
	{"event_confirmations", `SELECT c.* FROM event_confirmations c JOIN events e ON e.id = c.event_id
		WHERE c.user_id = ? OR (c.requested_by_user_id = ? AND EXISTS (
			SELECT 1 FROM family_members fm WHERE fm.family_id = e.family_id AND fm.user_id = c.requested_by_user_id
			AND (e.visibility = 'family' OR e.created_by_user_id = fm.user_id))) ORDER BY c.id`, false},
	{"event_confirmation_request_activity", `SELECT c.id, c.event_id, c.user_id, c.created_at
		FROM event_confirmations c JOIN events e ON e.id = c.event_id
		WHERE c.requested_by_user_id = ? AND c.user_id <> ? AND NOT EXISTS (
			SELECT 1 FROM family_members fm WHERE fm.family_id = e.family_id AND fm.user_id = c.requested_by_user_id
			AND (e.visibility = 'family' OR e.created_by_user_id = fm.user_id)) ORDER BY c.id`, false},
	{"event_reminders", `SELECT * FROM event_reminders WHERE user_id = ? ORDER BY id`, false},
	{"calendar_feeds", `SELECT id, family_id, name, filter, last_used_at, created_at FROM calendar_feeds WHERE user_id = ? ORDER BY id`, true},
	{"external_calendars", `SELECT id, family_id, name, color, visibility, last_sync_at, last_error, created_at FROM external_calendars WHERE user_id = ? ORDER BY id`, true},
	// Contacts (with details others may have changed since) only as a family member.
	{"contacts", `SELECT c.* FROM contacts c JOIN family_members fm ON fm.family_id = c.family_id AND fm.user_id = ?
		WHERE fm.user_id IN (c.created_by_user_id, c.updated_by_user_id) ORDER BY c.id`, true},
	{"contact_activity", `SELECT c.id,
		CASE WHEN c.created_by_user_id = ? THEN c.created_at END AS created_at,
		CASE WHEN c.updated_by_user_id = ? THEN c.updated_at END AS updated_at
		FROM contacts c WHERE ? IN (c.created_by_user_id, c.updated_by_user_id)
		AND NOT EXISTS (SELECT 1 FROM family_members fm WHERE fm.family_id = c.family_id AND fm.user_id = ?)
		ORDER BY c.id`, true},
	{"contact_phones", `SELECT d.* FROM contact_phones d JOIN contacts c ON c.id = d.contact_id
		JOIN family_members fm ON fm.family_id = c.family_id AND fm.user_id = ?
		WHERE fm.user_id IN (c.created_by_user_id, c.updated_by_user_id) ORDER BY d.id`, true},
	{"contact_emails", `SELECT d.* FROM contact_emails d JOIN contacts c ON c.id = d.contact_id
		JOIN family_members fm ON fm.family_id = c.family_id AND fm.user_id = ?
		WHERE fm.user_id IN (c.created_by_user_id, c.updated_by_user_id) ORDER BY d.id`, true},
	{"contact_hours", `SELECT d.* FROM contact_hours d JOIN contacts c ON c.id = d.contact_id
		JOIN family_members fm ON fm.family_id = c.family_id AND fm.user_id = ?
		WHERE fm.user_id IN (c.created_by_user_id, c.updated_by_user_id) ORDER BY d.id`, true},
	// Campaigns and attempts can be edited by others later: content only as a member.
	{"campaigns", `SELECT c.* FROM campaigns c JOIN family_members fm ON fm.family_id = c.family_id AND fm.user_id = c.created_by_user_id
		WHERE c.created_by_user_id = ? ORDER BY c.id`, true},
	{"campaign_activity", `SELECT c.id, c.created_at FROM campaigns c WHERE c.created_by_user_id = ?
		AND NOT EXISTS (SELECT 1 FROM family_members fm WHERE fm.family_id = c.family_id AND fm.user_id = ?) ORDER BY c.id`, true},
	{"contact_attempts", `SELECT a.* FROM contact_attempts a JOIN family_members fm ON fm.family_id = a.family_id AND fm.user_id = a.created_by_user_id
		WHERE a.created_by_user_id = ? ORDER BY a.occurred_at`, true},
	{"contact_attempt_activity", `SELECT a.id, a.created_at FROM contact_attempts a WHERE a.created_by_user_id = ?
		AND NOT EXISTS (SELECT 1 FROM family_members fm WHERE fm.family_id = a.family_id AND fm.user_id = ?) ORDER BY a.id`, true},
	{"campaign_appointments", `SELECT * FROM campaign_appointments WHERE created_by_user_id = ? ORDER BY id`, true},
	// Child data follows the access rules of the children feature: owners and parents
	// read everything, caregivers only emergency data and current medication ({family_today}
	// is today's date in the family timezone, as the children feature uses it). Records
	// the user can no longer read appear in child_record_activity without content.
	{"child_profiles_updated", `SELECT cp.* FROM child_profiles cp
		JOIN family_members fm ON fm.family_id = cp.family_id AND fm.user_id = cp.updated_by_user_id
		WHERE cp.updated_by_user_id = ? AND fm.role IN ('owner', 'parent') ORDER BY cp.person_id`, true},
	{"child_records", `SELECT r.* FROM child_records r
		JOIN family_members fm ON fm.family_id = r.family_id AND fm.user_id = r.created_by_user_id
		WHERE r.created_by_user_id = ? AND (fm.role IN ('owner', 'parent') OR (fm.role = 'caregiver' AND
			(r.type IN ('emergency_contact', 'allergy', 'doctor') OR (r.type = 'medication'
			AND (r.valid_from IS NULL OR r.valid_from <= {family_today})
			AND (r.valid_to IS NULL OR r.valid_to >= {family_today})))))
		ORDER BY r.id`, true},
	{"child_record_activity", `SELECT id, created_at FROM child_records WHERE created_by_user_id = ? ORDER BY id`, true},
	{"document_folders", visibleDocumentsCTE + `SELECT f.* FROM document_folders f JOIN visible_folders v ON v.id = f.id
		WHERE f.created_by_user_id = ? ORDER BY f.id`, true},
	{"documents", visibleDocumentsCTE + `SELECT d.* FROM documents d WHERE d.created_by_user_id = ? AND d.id IN (SELECT id FROM visible_documents) ORDER BY d.id`, true},
	// Timetables (and their lessons) only as a family member; later changes by others
	// are not the former member's data.
	{"timetables", `SELECT t.* FROM timetables t JOIN family_members fm ON fm.family_id = t.family_id
		AND fm.user_id = t.created_by_user_id WHERE t.created_by_user_id = ? ORDER BY t.id`, true},
	{"timetable_lessons", `SELECT l.* FROM timetable_lessons l JOIN timetables t ON t.id = l.timetable_id
		JOIN family_members fm ON fm.family_id = t.family_id AND fm.user_id = t.created_by_user_id
		WHERE t.created_by_user_id = ? ORDER BY l.timetable_id, l.weekday, l.starts, l.week, l.id`, true},
	{"timetable_activity", `SELECT t.id, t.created_at FROM timetables t WHERE t.created_by_user_id = ?
		AND NOT EXISTS (SELECT 1 FROM family_members fm WHERE fm.family_id = t.family_id AND fm.user_id = t.created_by_user_id)
		ORDER BY t.id`, true},
	// Lists by the same visibility rule as their items.
	{"lists", `SELECT l.* FROM lists l JOIN family_members fm ON fm.family_id = l.family_id AND fm.user_id = l.created_by_user_id
		WHERE l.created_by_user_id = ? AND (l.visibility IN ('family', 'private')
			OR (l.visibility = 'parents' AND fm.role IN ('owner', 'parent'))) ORDER BY l.id`, true},
	// Item texts only from lists the user may still open (the list visibility of the
	// lists feature); for the others only the user's own activity, without the text.
	{"list_items", `SELECT i.* FROM list_items i
		JOIN lists l ON l.id = i.list_id
		JOIN family_members fm ON fm.family_id = l.family_id AND fm.user_id = ?
		WHERE ? IN (i.created_by_user_id, i.assignee_user_id, i.done_by_user_id)
		AND (l.visibility = 'family' OR (l.visibility = 'parents' AND fm.role IN ('owner', 'parent'))
			OR (l.visibility = 'private' AND l.created_by_user_id = fm.user_id))
		ORDER BY i.id`, true},
	{"list_item_activity", `SELECT id AS item_id,
		CASE WHEN created_by_user_id = ? THEN created_at END AS created_at,
		CASE WHEN done_by_user_id = ? THEN done_at END AS done_at,
		CASE WHEN assignee_user_id = ? THEN TRUE ELSE FALSE END AS assigned_to_user
		FROM list_items WHERE ? IN (created_by_user_id, assignee_user_id, done_by_user_id)
		ORDER BY id`, true},
	// Templates (others may have edited them since) only while the user is a family member.
	{"list_templates", `SELECT t.* FROM list_templates t
		JOIN family_members fm ON fm.family_id = t.family_id AND fm.user_id = t.created_by_user_id
		WHERE t.created_by_user_id = ? ORDER BY t.id`, true},
	{"list_template_items", `SELECT i.* FROM list_template_items i JOIN list_templates t ON t.id = i.template_id
		JOIN family_members fm ON fm.family_id = t.family_id AND fm.user_id = t.created_by_user_id
		WHERE t.created_by_user_id = ? ORDER BY i.template_id, i.sort_order, i.id`, true},
	{"list_template_activity", `SELECT t.id, t.created_at FROM list_templates t WHERE t.created_by_user_id = ?
		AND NOT EXISTS (SELECT 1 FROM family_members fm WHERE fm.family_id = t.family_id AND fm.user_id = t.created_by_user_id)
		ORDER BY t.id`, true},
	// Handover details (health, medication) only while the user is a family member;
	// former members get their own part in each handover without content.
	{"handovers", `SELECT h.* FROM handovers h
		JOIN family_members fm ON fm.family_id = h.family_id AND fm.user_id = ?
		WHERE fm.user_id IN (h.created_by_user_id, h.from_user_id, h.to_user_id, h.done_by_user_id)
		ORDER BY h.scheduled_at`, true},
	{"handover_activity", `SELECT h.id,
		CASE WHEN h.created_by_user_id = ? THEN h.created_at END AS created_at,
		CASE WHEN h.from_user_id = ? THEN TRUE ELSE FALSE END AS handing_over,
		CASE WHEN h.to_user_id = ? THEN TRUE ELSE FALSE END AS receiving,
		CASE WHEN h.done_by_user_id = ? THEN h.done_at END AS done_at
		FROM handovers h WHERE ? IN (h.created_by_user_id, h.from_user_id, h.to_user_id, h.done_by_user_id)
		AND NOT EXISTS (SELECT 1 FROM family_members fm WHERE fm.family_id = h.family_id AND fm.user_id = ?)
		ORDER BY h.id`, true},
	{"handover_settings", `SELECT * FROM handover_settings WHERE user_id = ?`, true},
	{"expense_category_shares", `SELECT * FROM expense_category_shares WHERE user_id = ? ORDER BY id`, true},
	// Expenses and plans (titles, notes) only with finance rights (owner or parent);
	// otherwise the user's own part without content.
	{"expense_plans", `SELECT p.* FROM expense_plans p
		JOIN family_members fm ON fm.family_id = p.family_id AND fm.user_id = ?
		WHERE fm.role IN ('owner', 'parent') AND fm.user_id IN (p.created_by_user_id, p.paid_by_user_id) ORDER BY p.id`, true},
	{"expense_plan_activity", `SELECT id, CASE WHEN created_by_user_id = ? THEN created_at END AS created_at,
		CASE WHEN paid_by_user_id = ? THEN TRUE ELSE FALSE END AS designated_payer
		FROM expense_plans WHERE ? IN (created_by_user_id, paid_by_user_id) ORDER BY id`, true},
	{"expense_plan_shares", `SELECT * FROM expense_plan_shares WHERE user_id = ? ORDER BY id`, true},
	{"expenses", `SELECT e.* FROM expenses e
		JOIN family_members fm ON fm.family_id = e.family_id AND fm.user_id = ?
		WHERE fm.role IN ('owner', 'parent') AND fm.user_id IN (e.created_by_user_id, e.paid_by_user_id) ORDER BY e.spent_on`, true},
	{"expense_activity", `SELECT id, CASE WHEN created_by_user_id = ? THEN created_at END AS created_at,
		CASE WHEN paid_by_user_id = ? THEN spent_on END AS paid_on,
		CASE WHEN paid_by_user_id = ? THEN amount_cents END AS paid_cents,
		CASE WHEN paid_by_user_id = ? THEN currency END AS paid_currency
		FROM expenses WHERE ? IN (created_by_user_id, paid_by_user_id) ORDER BY id`, true},
	{"expense_shares", `SELECT * FROM expense_shares WHERE user_id = ? ORDER BY id`, true},
	// Discussions (with result notes of others) only while the user may still open them:
	// owners and parents all, caregivers as participants.
	{"discussions", `SELECT d.* FROM discussions d
		JOIN family_members fm ON fm.family_id = d.family_id AND fm.user_id = ?
		WHERE fm.user_id IN (d.created_by, d.closed_by)
		AND (fm.role IN ('owner', 'parent') OR (fm.role = 'caregiver' AND EXISTS (
			SELECT 1 FROM discussion_participants dp WHERE dp.discussion_id = d.id AND dp.user_id = fm.user_id)))
		ORDER BY d.id`, true},
	{"discussion_activity", `SELECT id, CASE WHEN created_by = ? THEN created_at END AS created_at,
		CASE WHEN closed_by = ? THEN closed_at END AS closed_at
		FROM discussions WHERE ? IN (created_by, closed_by) ORDER BY id`, true},
	{"discussion_participations", `SELECT * FROM discussion_participants WHERE user_id = ? ORDER BY discussion_id`, true},
	{"discussion_messages", `SELECT * FROM discussion_messages WHERE user_id = ? ORDER BY created_at`, true},
	{"discussion_reads", `SELECT * FROM discussion_reads WHERE user_id = ? ORDER BY discussion_id`, true},
	{"incidents", `SELECT * FROM incidents WHERE user_id = ? ORDER BY occurred_at`, true},
}

// errExportBusy is returned while an export of the same user is being built.
var errExportBusy = fiber.NewError(fiber.StatusTooManyRequests, "an export is already running")

// beginExport reserves the export slot of a user. Only a successful export counts
// toward the hourly allowance (see finishExport).
func beginExport(userID int64) error {
	exportMu.Lock()
	defer exportMu.Unlock()
	if exportRunning[userID] {
		return errExportBusy
	}
	if t, ok := lastExport[userID]; ok && time.Since(t) < time.Hour {
		return fiber.NewError(fiber.StatusTooManyRequests, "one export per hour")
	}
	exportRunning[userID] = true
	return nil
}

func finishExport(userID int64, success bool) {
	exportMu.Lock()
	defer exportMu.Unlock()
	delete(exportRunning, userID)
	if success {
		lastExport[userID] = time.Now()
	}
}

// tempArchive is the export archive on disk. Where the system allows it, the file is
// unlinked right away and lives only as long as its descriptor, so nothing remains on
// disk even if the process dies. Otherwise Close removes it, so the response stream
// cleans up once it has been sent.
type tempArchive struct {
	*os.File
	unlinked bool
}

func newTempArchive() (*tempArchive, error) {
	f, err := os.CreateTemp("", "fj-export-*.zip")
	if err != nil {
		return nil, err
	}
	return &tempArchive{File: f, unlinked: os.Remove(f.Name()) == nil}, nil
}

func (t *tempArchive) Close() error {
	err := t.File.Close()
	if !t.unlinked {
		if rmErr := os.Remove(t.Name()); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) && err == nil {
			err = rmErr
		}
	}
	return err
}

func (h *handler) gdprExport(c *fiber.Ctx) error {
	scope := middleware.Scope(c)
	userID := scope.UserID
	if err := beginExport(userID); err != nil {
		return err
	}
	success := false
	defer func() { finishExport(userID, success) }()

	archive, err := newTempArchive()
	if err != nil {
		return httpx.Error(err, "failed to build export")
	}
	handedOff := false
	defer func() {
		if !handedOff {
			_ = archive.Close()
		}
	}()

	today := time.Now().In(scope.Location()).Format("2006-01-02")
	if err := h.writePersonalExport(archive.File, userID, today); err != nil {
		return httpx.Error(err, "failed to build export")
	}
	size, err := archive.Seek(0, io.SeekCurrent)
	if err != nil {
		return httpx.Error(err, "failed to build export")
	}
	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		return httpx.Error(err, "failed to build export")
	}
	httpx.Attachment(c, "family-journal-export-"+time.Now().Format("2006-01-02")+".zip", "application/zip")
	// The response body closes (and so removes) the archive after it has been sent.
	handedOff = true
	success = true
	return c.SendStream(archive, int(size))
}

// writePersonalExport writes the ZIP archive of a user's personal data to w. File
// contents are streamed, so memory use does not grow with the size of the uploads.
// familyToday is today's date (YYYY-MM-DD) in the family timezone; it replaces the
// {family_today} marker of the queries as a quoted literal.
func (h *handler) writePersonalExport(w io.Writer, userID int64, familyToday string) error {
	if _, err := time.Parse("2006-01-02", familyToday); err != nil {
		return fmt.Errorf("export: invalid date %q", familyToday)
	}
	data := map[string]any{"exported_at": time.Now().UTC()}
	for _, q := range personalQueries {
		query := strings.ReplaceAll(q.query, "{family_today}", "'"+familyToday+"'")
		list, err := queryRows(h.d.DB, query, userID)
		if fallback, ok := queryFallbacks[q.name]; ok && isMissingTable(err) {
			list, err = queryRows(h.d.DB, fallback, userID)
		}
		if err != nil {
			if q.optional && isMissingTable(err) {
				continue
			}
			return fmt.Errorf("export %s: %w", q.name, err)
		}
		data[q.name] = list
	}

	zw := zip.NewWriter(w)
	dw, err := zw.Create("data.json")
	if err != nil {
		return err
	}
	enc := json.NewEncoder(dw)
	enc.SetIndent("", "  ")
	if err := enc.Encode(data); err != nil {
		return err
	}

	var missing []string
	add := func(path, name string) error {
		err := addFile(zw, path, name)
		if errors.Is(err, os.ErrNotExist) {
			// A file whose database row outlived it cannot be exported; the archive
			// says so instead of failing every future export of the user.
			missing = append(missing, name)
			return nil
		}
		return err
	}

	// Uploaded files of the user (generic files and journal attachments).
	var fileRows []struct {
		ID   int64  `db:"id"`
		Name string `db:"file_name"`
		Orig string `db:"original_name"`
	}
	err = h.d.DB.Select(&fileRows, fmt.Sprintf(userFilesQuery, "f.id, f.file_name, f.original_name"), userID, userID)
	if isMissingTable(err) {
		fileRows = nil
		err = h.d.DB.Select(&fileRows, fmt.Sprintf(userFilesFallback, "f.id, f.file_name, f.original_name"), userID)
	}
	if err != nil {
		return fmt.Errorf("export files: %w", err)
	}
	for _, f := range fileRows {
		if err := add(filepath.Join(h.d.Files.Dir, filepath.Base(f.Name)), "files/"+itoa(f.ID)+"-"+filepath.Base(f.Orig)); err != nil {
			return err
		}
	}
	var attachments []string
	if err := h.d.DB.Select(&attachments, `SELECT a.file_name FROM attachments a JOIN posts p ON p.id = a.post_id
		WHERE COALESCE(a.uploaded_by_user_id, p.user_id) = ? ORDER BY a.id`, userID); err != nil {
		return fmt.Errorf("export attachments: %w", err)
	}
	for _, name := range attachments {
		if err := add(filepath.Join(h.d.Config.UploadDir, filepath.Base(name)), "attachments/"+filepath.Base(name)); err != nil {
			return err
		}
	}
	if len(missing) > 0 {
		mw, err := zw.Create("missing_files.json")
		if err != nil {
			return err
		}
		if err := json.NewEncoder(mw).Encode(missing); err != nil {
			return err
		}
	}
	return zw.Close()
}

// queryRows runs a personal query with the user ID for every placeholder.
func queryRows(db *sqlx.DB, query string, userID int64) ([]map[string]any, error) {
	args := make([]any, countPlaceholders(query))
	for i := range args {
		args[i] = userID
	}
	rows, err := db.Queryx(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		row := map[string]any{}
		if err := rows.MapScan(row); err != nil {
			return nil, err
		}
		for k, v := range row {
			if b, ok := v.([]byte); ok {
				row[k] = string(b)
			}
		}
		list = append(list, row)
	}
	return list, rows.Err()
}

func isMissingTable(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == mysqlNoSuchTable
}

// addFile copies the file at path into the archive under name.
func addFile(zw *zip.Writer, path, name string) error {
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	if _, err := io.Copy(w, src); err != nil {
		return fmt.Errorf("copy %s: %w", name, err)
	}
	return nil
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
