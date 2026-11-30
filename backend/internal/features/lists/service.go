package lists

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/notify"
	"familyjournal/backend/internal/services"

	"github.com/jmoiron/sqlx"
)

// Service holds the list logic. Every method checks the capability and the list
// visibility of the scope.
type Service struct {
	DB     *sqlx.DB
	Notify *notify.Service
}

const listColumns = `l.id, l.family_id, l.title, l.kind, l.visibility, l.pinned, l.person_id, p.name AS person_name,
	l.created_by_user_id, l.created_at, l.updated_at,
	(SELECT COUNT(*) FROM list_items i WHERE i.list_id = l.id AND i.done = FALSE) AS open_count,
	(SELECT COUNT(*) FROM list_items i WHERE i.list_id = l.id) AS total_count`

const itemColumns = `id, list_id, text, quantity, done, done_by_user_id, done_at, assignee_user_id, due_at, remind_at,
	sort_order, created_by_user_id, created_at, updated_at`

// visibleFilter limits lists (alias l) to those the member may see: family lists for
// everyone, parent lists for owners and parents, private lists for their creator.
func visibleFilter(scope services.AccessScope) (string, []any) {
	return `(l.visibility = 'family' OR (l.visibility = 'parents' AND ?) OR (l.visibility = 'private' AND l.created_by_user_id = ?))`,
		[]any{scope.CanEditOthers(), scope.UserID}
}

// ListLists returns the visible lists, pinned first. kind filters when not empty.
func (s *Service) ListLists(scope services.AccessScope, kind string) ([]List, error) {
	if err := scope.Require(services.CapListsRead); err != nil {
		return nil, err
	}
	vis, args := visibleFilter(scope)
	q := `SELECT ` + listColumns + ` FROM lists l LEFT JOIN persons p ON p.id = l.person_id
		WHERE l.family_id = ? AND ` + vis
	args = append([]any{scope.FamilyID}, args...)
	if kind != "" {
		q += ` AND l.kind = ?`
		args = append(args, kind)
	}
	q += ` ORDER BY l.pinned DESC, l.updated_at DESC, l.id DESC`
	out := []List{}
	return out, s.DB.Select(&out, q, args...)
}

// loadList returns a visible list or sql.ErrNoRows.
func (s *Service) loadList(scope services.AccessScope, id int64) (*List, error) {
	if err := scope.Require(services.CapListsRead); err != nil {
		return nil, err
	}
	vis, args := visibleFilter(scope)
	var l List
	err := s.DB.Get(&l, `SELECT `+listColumns+` FROM lists l LEFT JOIN persons p ON p.id = l.person_id
		WHERE l.id = ? AND l.family_id = ? AND `+vis, append([]any{id, scope.FamilyID}, args...)...)
	if err != nil {
		return nil, err
	}
	return &l, nil
}

// writableList returns a visible list after checking the write capability.
func (s *Service) writableList(scope services.AccessScope, id int64) (*List, error) {
	if err := scope.Require(services.CapListsWrite); err != nil {
		return nil, err
	}
	return s.loadList(scope, id)
}

// GetList returns a list and its items in display order.
func (s *Service) GetList(scope services.AccessScope, id int64) (*List, []Item, error) {
	l, err := s.loadList(scope, id)
	if err != nil {
		return nil, nil, err
	}
	items := []Item{}
	if err := s.DB.Select(&items, `SELECT `+itemColumns+` FROM list_items WHERE list_id = ? ORDER BY sort_order, id`, id); err != nil {
		return nil, nil, err
	}
	return l, items, nil
}

func (s *Service) validateList(scope services.AccessScope, in *ListInput) error {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" || len([]rune(in.Title)) > 255 {
		return httpx.Invalid("title is required (max. 255 characters)")
	}
	if in.Kind == "" {
		in.Kind = "todo"
	}
	if !slices.Contains(Kinds, in.Kind) {
		return httpx.Invalid("invalid kind")
	}
	if in.Visibility == "" {
		in.Visibility = "family"
	}
	if !slices.Contains(Visibilities, in.Visibility) {
		return httpx.Invalid("invalid visibility")
	}
	if in.Visibility == "parents" && !scope.CanEditOthers() {
		return httpx.Invalid("only owners and parents can create parent lists")
	}
	if in.PersonID != nil {
		var n int
		if err := s.DB.Get(&n, `SELECT COUNT(*) FROM persons WHERE id = ? AND family_id = ?`, *in.PersonID, scope.FamilyID); err != nil {
			return err
		}
		if n == 0 {
			return httpx.Invalid("unknown person")
		}
	}
	return nil
}

// CreateList creates a list, optionally with the items of a template.
func (s *Service) CreateList(scope services.AccessScope, in ListInput) (*List, error) {
	if err := scope.Require(services.CapListsWrite); err != nil {
		return nil, err
	}
	if err := s.validateList(scope, &in); err != nil {
		return nil, err
	}
	var templateItems []TemplateItem
	if in.TemplateID != nil {
		t, err := s.GetTemplate(scope, *in.TemplateID)
		if err != nil {
			return nil, err
		}
		templateItems = t.Items
	}
	tx, err := s.DB.Beginx()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(`INSERT INTO lists (family_id, title, kind, visibility, pinned, person_id, created_by_user_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`,
		scope.FamilyID, in.Title, in.Kind, in.Visibility, in.Pinned, in.PersonID, scope.UserID)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	for i, it := range templateItems {
		if _, err := tx.Exec(`INSERT INTO list_items (list_id, text, quantity, sort_order, created_by_user_id, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, id, it.Text, it.Quantity, i+1, scope.UserID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.loadList(scope, id)
}

// canManage reports whether the member may change the settings of or delete a list.
func canManage(scope services.AccessScope, l *List) bool {
	return scope.CanEditOthers() || (l.CreatedByUserID != nil && *l.CreatedByUserID == scope.UserID)
}

// UpdateList changes title, kind, visibility, pin and child (creator, owner or parent).
func (s *Service) UpdateList(scope services.AccessScope, id int64, in ListInput) (*List, error) {
	l, err := s.writableList(scope, id)
	if err != nil {
		return nil, err
	}
	if !canManage(scope, l) {
		return nil, services.ErrPermission
	}
	if err := s.validateList(scope, &in); err != nil {
		return nil, err
	}
	if in.Visibility == "private" && (l.CreatedByUserID == nil || *l.CreatedByUserID != scope.UserID) {
		return nil, httpx.Invalid("only the creator can make a list private")
	}
	if _, err := s.DB.Exec(`UPDATE lists SET title = ?, kind = ?, visibility = ?, pinned = ?, person_id = ?, updated_at = UTC_TIMESTAMP()
		WHERE id = ? AND family_id = ?`, in.Title, in.Kind, in.Visibility, in.Pinned, in.PersonID, id, scope.FamilyID); err != nil {
		return nil, err
	}
	return s.loadList(scope, id)
}

// SetPinned pins or unpins a list (every member with write access).
func (s *Service) SetPinned(scope services.AccessScope, id int64, pinned bool) (*List, error) {
	if _, err := s.writableList(scope, id); err != nil {
		return nil, err
	}
	if _, err := s.DB.Exec(`UPDATE lists SET pinned = ? WHERE id = ? AND family_id = ?`, pinned, id, scope.FamilyID); err != nil {
		return nil, err
	}
	return s.loadList(scope, id)
}

// DeleteList removes a list with its items (creator, owner or parent).
func (s *Service) DeleteList(scope services.AccessScope, id int64) error {
	l, err := s.writableList(scope, id)
	if err != nil {
		return err
	}
	if !canManage(scope, l) {
		return services.ErrPermission
	}
	if _, err := s.DB.Exec(`DELETE FROM share_links WHERE family_id = ? AND target_type = 'list' AND target_id = ?`, scope.FamilyID, id); err != nil {
		return err
	}
	_, err = s.DB.Exec(`DELETE FROM lists WHERE id = ? AND family_id = ?`, id, scope.FamilyID)
	return err
}

type itemValues struct {
	text     string
	quantity *string
	assignee *int64
	dueAt    *time.Time
	remindAt *time.Time
}

func (s *Service) validateItem(scope services.AccessScope, l *List, in ItemInput) (itemValues, error) {
	var v itemValues
	v.text = strings.TrimSpace(in.Text)
	if v.text == "" || len([]rune(v.text)) > 1000 {
		return v, httpx.Invalid("text is required (max. 1000 characters)")
	}
	if in.Quantity != nil {
		q := strings.TrimSpace(*in.Quantity)
		if len([]rune(q)) > 40 {
			return v, httpx.Invalid("quantity is too long (max. 40 characters)")
		}
		if q != "" {
			v.quantity = &q
		}
	}
	var err error
	if v.dueAt, err = parseTime(in.DueAt, scope.Location()); err != nil {
		return v, httpx.Invalid("invalid due_at")
	}
	if v.remindAt, err = parseTime(in.RemindAt, scope.Location()); err != nil {
		return v, httpx.Invalid("invalid remind_at")
	}
	if in.AssigneeUserID != nil && *in.AssigneeUserID > 0 {
		var role string
		err := s.DB.Get(&role, `SELECT role FROM family_members WHERE family_id = ? AND user_id = ?`, scope.FamilyID, *in.AssigneeUserID)
		if errors.Is(err, sql.ErrNoRows) {
			return v, httpx.Invalid("assignee is not a family member")
		}
		if err != nil {
			return v, err
		}
		switch l.Visibility {
		case "parents":
			if role != "owner" && role != "parent" {
				return v, httpx.Invalid("assignee cannot see this list")
			}
		case "private":
			if l.CreatedByUserID == nil || *l.CreatedByUserID != *in.AssigneeUserID {
				return v, httpx.Invalid("assignee cannot see this list")
			}
		}
		id := *in.AssigneeUserID
		v.assignee = &id
	}
	return v, nil
}

// AddItem appends an item to a list.
func (s *Service) AddItem(scope services.AccessScope, listID int64, in ItemInput) (*Item, error) {
	l, err := s.writableList(scope, listID)
	if err != nil {
		return nil, err
	}
	v, err := s.validateItem(scope, l, in)
	if err != nil {
		return nil, err
	}
	res, err := s.DB.Exec(`INSERT INTO list_items (list_id, text, quantity, assignee_user_id, due_at, remind_at, sort_order, created_by_user_id, created_at, updated_at)
		SELECT ?, ?, ?, ?, ?, ?, COALESCE(MAX(sort_order), 0) + 1, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP() FROM list_items WHERE list_id = ?`,
		listID, v.text, v.quantity, v.assignee, v.dueAt, v.remindAt, scope.UserID, listID)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	s.touch(listID)
	item, err := s.getItem(listID, id)
	if err != nil {
		return nil, err
	}
	s.notifyAssigned(scope, l, item, nil)
	return item, nil
}

// UpdateItem replaces the editable fields of an item.
func (s *Service) UpdateItem(scope services.AccessScope, listID, itemID int64, in ItemInput) (*Item, error) {
	l, err := s.writableList(scope, listID)
	if err != nil {
		return nil, err
	}
	before, err := s.getItem(listID, itemID)
	if err != nil {
		return nil, err
	}
	v, err := s.validateItem(scope, l, in)
	if err != nil {
		return nil, err
	}
	if _, err := s.DB.Exec(`UPDATE list_items SET text = ?, quantity = ?, assignee_user_id = ?, due_at = ?, remind_at = ?, updated_at = UTC_TIMESTAMP()
		WHERE id = ? AND list_id = ?`, v.text, v.quantity, v.assignee, v.dueAt, v.remindAt, itemID, listID); err != nil {
		return nil, err
	}
	s.touch(listID)
	item, err := s.getItem(listID, itemID)
	if err != nil {
		return nil, err
	}
	s.notifyAssigned(scope, l, item, before.AssigneeUserID)
	return item, nil
}

// SetDone ticks or unticks an item.
func (s *Service) SetDone(scope services.AccessScope, listID, itemID int64, done bool) (*Item, error) {
	if _, err := s.writableList(scope, listID); err != nil {
		return nil, err
	}
	if _, err := s.getItem(listID, itemID); err != nil {
		return nil, err
	}
	var doneBy any
	if done {
		doneBy = scope.UserID
	}
	if _, err := s.DB.Exec(`UPDATE list_items SET done = ?, done_by_user_id = ?, done_at = IF(?, UTC_TIMESTAMP(), NULL), updated_at = UTC_TIMESTAMP()
		WHERE id = ? AND list_id = ?`, done, doneBy, done, itemID, listID); err != nil {
		return nil, err
	}
	s.touch(listID)
	return s.getItem(listID, itemID)
}

// DeleteItem removes an item.
func (s *Service) DeleteItem(scope services.AccessScope, listID, itemID int64) error {
	if _, err := s.writableList(scope, listID); err != nil {
		return err
	}
	res, err := s.DB.Exec(`DELETE FROM list_items WHERE id = ? AND list_id = ?`, itemID, listID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	s.touch(listID)
	return nil
}

// Reorder sets the order of the items. itemIDs must contain each item of the list once.
func (s *Service) Reorder(scope services.AccessScope, listID int64, itemIDs []int64) error {
	if _, err := s.writableList(scope, listID); err != nil {
		return err
	}
	var existing []int64
	if err := s.DB.Select(&existing, `SELECT id FROM list_items WHERE list_id = ?`, listID); err != nil {
		return err
	}
	if len(existing) != len(itemIDs) {
		return httpx.Invalid("item_ids must contain every item of the list")
	}
	known := map[int64]bool{}
	for _, id := range existing {
		known[id] = true
	}
	seen := map[int64]bool{}
	for _, id := range itemIDs {
		if !known[id] || seen[id] {
			return httpx.Invalid("item_ids must contain every item of the list")
		}
		seen[id] = true
	}
	tx, err := s.DB.Beginx()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for i, id := range itemIDs {
		if _, err := tx.Exec(`UPDATE list_items SET sort_order = ? WHERE id = ? AND list_id = ?`, i+1, id, listID); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.touch(listID)
	return nil
}

// UncheckAll marks every item as open again (reuse of a packing list).
func (s *Service) UncheckAll(scope services.AccessScope, listID int64) error {
	if _, err := s.writableList(scope, listID); err != nil {
		return err
	}
	if _, err := s.DB.Exec(`UPDATE list_items SET done = FALSE, done_by_user_id = NULL, done_at = NULL, updated_at = UTC_TIMESTAMP()
		WHERE list_id = ? AND done = TRUE`, listID); err != nil {
		return err
	}
	s.touch(listID)
	return nil
}

func (s *Service) getItem(listID, itemID int64) (*Item, error) {
	var it Item
	if err := s.DB.Get(&it, `SELECT `+itemColumns+` FROM list_items WHERE id = ? AND list_id = ?`, itemID, listID); err != nil {
		return nil, err
	}
	return &it, nil
}

func (s *Service) touch(listID int64) {
	_, _ = s.DB.Exec(`UPDATE lists SET updated_at = UTC_TIMESTAMP() WHERE id = ?`, listID)
}

// notifyAssigned tells a new assignee about the item (not when assigning oneself).
func (s *Service) notifyAssigned(scope services.AccessScope, l *List, item *Item, previous *int64) {
	if s.Notify == nil || item.AssigneeUserID == nil || *item.AssigneeUserID == scope.UserID || item.Done {
		return
	}
	if previous != nil && *previous == *item.AssigneeUserID {
		return
	}
	uid := *item.AssigneeUserID
	locale := userLocale(s.DB, uid)
	_ = s.Notify.Send(notify.Message{
		FamilyID:  scope.FamilyID,
		UserIDs:   []int64{uid},
		Kind:      "todo.assigned",
		Title:     fmt.Sprintf(msg(locale, "assigned_title"), l.Title),
		Body:      item.Text,
		Link:      fmt.Sprintf("/lists/%d", l.ID),
		DedupeKey: fmt.Sprintf("todo.assigned:%d:%d:%d", item.ID, uid, item.UpdatedAt.Unix()),
	})
}

// Summary returns pinned lists and the open items assigned to the member.
func (s *Service) Summary(scope services.AccessScope) (*Summary, error) {
	if err := scope.Require(services.CapListsRead); err != nil {
		return nil, err
	}
	vis, args := visibleFilter(scope)
	out := &Summary{Pinned: []PinnedList{}, MyTodos: []MyTodo{}}
	if err := s.DB.Select(&out.Pinned, `SELECT l.id, l.title, l.kind,
			(SELECT COUNT(*) FROM list_items i WHERE i.list_id = l.id AND i.done = FALSE) AS open_count
		FROM lists l WHERE l.family_id = ? AND l.pinned = TRUE AND `+vis+` ORDER BY l.updated_at DESC, l.id DESC LIMIT 20`,
		append([]any{scope.FamilyID}, args...)...); err != nil {
		return nil, err
	}
	if err := s.DB.Select(&out.MyTodos, `SELECT i.id AS item_id, l.id AS list_id, l.title AS list_title, i.text, i.due_at
		FROM list_items i JOIN lists l ON l.id = i.list_id
		WHERE l.family_id = ? AND i.assignee_user_id = ? AND i.done = FALSE AND `+vis+`
		ORDER BY i.due_at IS NULL, i.due_at, i.id LIMIT 30`,
		append([]any{scope.FamilyID, scope.UserID}, args...)...); err != nil {
		return nil, err
	}
	return out, nil
}

// ListTemplates returns the templates of the family.
func (s *Service) ListTemplates(scope services.AccessScope) ([]Template, error) {
	if err := scope.Require(services.CapListsRead); err != nil {
		return nil, err
	}
	out := []Template{}
	err := s.DB.Select(&out, `SELECT t.id, t.family_id, t.title, t.kind, t.created_at, t.updated_at,
			(SELECT COUNT(*) FROM list_template_items i WHERE i.template_id = t.id) AS item_count
		FROM list_templates t WHERE t.family_id = ? ORDER BY t.title, t.id`, scope.FamilyID)
	return out, err
}

// GetTemplate returns a template with its items.
func (s *Service) GetTemplate(scope services.AccessScope, id int64) (*Template, error) {
	if err := scope.Require(services.CapListsRead); err != nil {
		return nil, err
	}
	return LoadTemplate(s.DB, scope.FamilyID, id)
}

// LoadTemplate loads a template of a family with its items. The handovers feature
// uses it to fill a checklist.
func LoadTemplate(db *sqlx.DB, familyID, id int64) (*Template, error) {
	var t Template
	if err := db.Get(&t, `SELECT t.id, t.family_id, t.title, t.kind, t.created_at, t.updated_at,
			(SELECT COUNT(*) FROM list_template_items i WHERE i.template_id = t.id) AS item_count
		FROM list_templates t WHERE t.id = ? AND t.family_id = ?`, id, familyID); err != nil {
		return nil, err
	}
	t.Items = []TemplateItem{}
	if err := db.Select(&t.Items, `SELECT id, text, quantity FROM list_template_items WHERE template_id = ? ORDER BY sort_order, id`, id); err != nil {
		return nil, err
	}
	return &t, nil
}

func validateTemplate(in *TemplateInput) error {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" || len([]rune(in.Title)) > 255 {
		return httpx.Invalid("title is required (max. 255 characters)")
	}
	if in.Kind == "" {
		in.Kind = "packing"
	}
	if !slices.Contains(Kinds, in.Kind) {
		return httpx.Invalid("invalid kind")
	}
	if len(in.Items) > 500 {
		return httpx.Invalid("too many items (max. 500)")
	}
	for i := range in.Items {
		in.Items[i].Text = strings.TrimSpace(in.Items[i].Text)
		if in.Items[i].Text == "" || len([]rune(in.Items[i].Text)) > 1000 {
			return httpx.Invalid("item text is required (max. 1000 characters)")
		}
		if q := in.Items[i].Quantity; q != nil {
			v := strings.TrimSpace(*q)
			if len([]rune(v)) > 40 {
				return httpx.Invalid("quantity is too long (max. 40 characters)")
			}
			if v == "" {
				in.Items[i].Quantity = nil
			} else {
				in.Items[i].Quantity = &v
			}
		}
	}
	return nil
}

// CreateTemplate stores a new template.
func (s *Service) CreateTemplate(scope services.AccessScope, in TemplateInput) (*Template, error) {
	if err := scope.Require(services.CapListsWrite); err != nil {
		return nil, err
	}
	if err := validateTemplate(&in); err != nil {
		return nil, err
	}
	tx, err := s.DB.Beginx()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(`INSERT INTO list_templates (family_id, title, kind, created_by_user_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`, scope.FamilyID, in.Title, in.Kind, scope.UserID)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	if err := insertTemplateItems(tx, id, in); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return LoadTemplate(s.DB, scope.FamilyID, id)
}

func insertTemplateItems(tx *sqlx.Tx, templateID int64, in TemplateInput) error {
	for i, it := range in.Items {
		if _, err := tx.Exec(`INSERT INTO list_template_items (template_id, text, quantity, sort_order) VALUES (?, ?, ?, ?)`,
			templateID, it.Text, it.Quantity, i+1); err != nil {
			return err
		}
	}
	return nil
}

// UpdateTemplate replaces title, kind and items of a template.
func (s *Service) UpdateTemplate(scope services.AccessScope, id int64, in TemplateInput) (*Template, error) {
	if err := scope.Require(services.CapListsWrite); err != nil {
		return nil, err
	}
	if _, err := LoadTemplate(s.DB, scope.FamilyID, id); err != nil {
		return nil, err
	}
	if err := validateTemplate(&in); err != nil {
		return nil, err
	}
	tx, err := s.DB.Beginx()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`UPDATE list_templates SET title = ?, kind = ?, updated_at = UTC_TIMESTAMP() WHERE id = ? AND family_id = ?`,
		in.Title, in.Kind, id, scope.FamilyID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM list_template_items WHERE template_id = ?`, id); err != nil {
		return nil, err
	}
	if err := insertTemplateItems(tx, id, in); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return LoadTemplate(s.DB, scope.FamilyID, id)
}

// SaveAsTemplate stores the items of a list as a new template.
func (s *Service) SaveAsTemplate(scope services.AccessScope, listID int64, title string) (*Template, error) {
	l, items, err := s.GetList(scope, listID)
	if err != nil {
		return nil, err
	}
	in := TemplateInput{Title: title, Kind: l.Kind}
	if strings.TrimSpace(in.Title) == "" {
		in.Title = l.Title
	}
	for _, it := range items {
		in.Items = append(in.Items, TemplateItemInput{Text: it.Text, Quantity: it.Quantity})
	}
	return s.CreateTemplate(scope, in)
}

// DeleteTemplate removes a template.
func (s *Service) DeleteTemplate(scope services.AccessScope, id int64) error {
	if err := scope.Require(services.CapListsWrite); err != nil {
		return err
	}
	res, err := s.DB.Exec(`DELETE FROM list_templates WHERE id = ? AND family_id = ?`, id, scope.FamilyID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}
