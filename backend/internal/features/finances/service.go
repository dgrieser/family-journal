package finances

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strings"
	"time"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/notify"
	"familyjournal/backend/internal/platform"
	"familyjournal/backend/internal/services"

	"github.com/jmoiron/sqlx"
)

// Service holds the finance logic. Every method requires services.CapFinances.
type Service struct {
	d  *platform.Deps
	db *sqlx.DB
}

// NewService builds the service on the shared dependencies.
func NewService(d *platform.Deps) *Service { return &Service{d: d, db: d.DB} }

var currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)

// activeSplitMembersQuery selects the owners and parents with an active account, the
// same members the family member list shows. Only they take part in new bookings.
const activeSplitMembersQuery = `SELECT fm.user_id FROM family_members fm JOIN users u ON u.id = fm.user_id
	WHERE fm.family_id = ? AND fm.role IN ('owner','parent') AND u.active = TRUE ORDER BY fm.user_id`

// splitMembers returns the user IDs of the active owners and parents: they share the
// costs. keep adds owners and parents that are inactive (deactivated accounts), so an
// edited expense can keep the payer and shares it already has.
func (s *Service) splitMembers(familyID int64, keep ...int64) ([]int64, error) {
	var ids []int64
	if len(keep) == 0 {
		err := s.db.Select(&ids, activeSplitMembersQuery, familyID)
		return ids, err
	}
	q, args, err := sqlx.In(`SELECT fm.user_id FROM family_members fm JOIN users u ON u.id = fm.user_id
		WHERE fm.family_id = ? AND fm.role IN ('owner','parent') AND (u.active = TRUE OR fm.user_id IN (?)) ORDER BY fm.user_id`, familyID, keep)
	if err != nil {
		return nil, err
	}
	err = s.db.Select(&ids, s.db.Rebind(q), args...)
	return ids, err
}

func (s *Service) checkPerson(familyID int64, id *int64) error {
	if id == nil {
		return nil
	}
	var n int
	if err := s.db.Get(&n, `SELECT COUNT(*) FROM persons WHERE id = ? AND family_id = ?`, *id, familyID); err != nil {
		return err
	}
	if n == 0 {
		return httpx.Invalid("unknown child")
	}
	return nil
}

func trimmedText(v *string, max int, name string) (*string, error) {
	if v == nil {
		return nil, nil
	}
	t := strings.TrimSpace(*v)
	if t == "" {
		return nil, nil
	}
	if len([]rune(t)) > max {
		return nil, httpx.Invalid(fmt.Sprintf("%s is too long (max. %d characters)", name, max))
	}
	return &t, nil
}

// ---- categories ----

// ensureDefaults creates the default categories when the family has none yet.
func (s *Service) ensureDefaults(familyID int64) error {
	var n int
	if err := s.db.Get(&n, `SELECT COUNT(*) FROM expense_categories WHERE family_id = ?`, familyID); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	// One statement, so an interrupted request cannot leave a partial default set.
	values := make([]string, 0, len(defaultCategories))
	args := make([]any, 0, 5*len(defaultCategories))
	for i, c := range defaultCategories {
		values = append(values, "(?, ?, ?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())")
		args = append(args, familyID, c.Key, c.Name, c.Color, i+1)
	}
	_, err := s.db.Exec(`INSERT INTO expense_categories (family_id, default_key, name, color, sort_order, created_at, updated_at)
		VALUES `+strings.Join(values, ", ")+` ON DUPLICATE KEY UPDATE id = expense_categories.id`, args...)
	return err
}

// Categories lists the categories of the family (creating the defaults on first use).
func (s *Service) Categories(scope services.AccessScope) ([]Category, error) {
	if err := scope.Require(services.CapFinances); err != nil {
		return nil, err
	}
	if err := s.ensureDefaults(scope.FamilyID); err != nil {
		return nil, err
	}
	out := []Category{}
	if err := s.db.Select(&out, `SELECT id, family_id, default_key, name, color, sort_order FROM expense_categories
		WHERE family_id = ? ORDER BY sort_order, name, id`, scope.FamilyID); err != nil {
		return nil, err
	}
	var shares []struct {
		CategoryID int64 `db:"category_id"`
		Share
	}
	if err := s.db.Select(&shares, `SELECT s.category_id, s.user_id, s.share_basis_points FROM expense_category_shares s
		JOIN expense_categories c ON c.id = s.category_id WHERE c.family_id = ? ORDER BY s.user_id`, scope.FamilyID); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].DefaultShares = []Share{}
		for _, sh := range shares {
			if sh.CategoryID == out[i].ID {
				out[i].DefaultShares = append(out[i].DefaultShares, sh.Share)
			}
		}
	}
	return out, nil
}

func (s *Service) category(familyID, id int64) (*Category, error) {
	var c Category
	if err := s.db.Get(&c, `SELECT id, family_id, default_key, name, color, sort_order FROM expense_categories WHERE id = ? AND family_id = ?`, id, familyID); err != nil {
		return nil, err
	}
	c.DefaultShares = []Share{}
	if err := s.db.Select(&c.DefaultShares, `SELECT user_id, share_basis_points FROM expense_category_shares WHERE category_id = ? ORDER BY user_id`, id); err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *Service) validateCategory(scope services.AccessScope, in *CategoryInput) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len([]rune(in.Name)) > 120 {
		return httpx.Invalid("name is required (max. 120 characters)")
	}
	if in.Color != nil && len(*in.Color) > 20 {
		return httpx.Invalid("invalid color")
	}
	if len(in.DefaultShares) > 0 {
		members, err := s.splitMembers(scope.FamilyID)
		if err != nil {
			return err
		}
		shares, err := ValidateShares(in.DefaultShares, members)
		if err != nil {
			return err
		}
		in.DefaultShares = shares
	}
	return nil
}

func saveCategoryShares(tx *sqlx.Tx, id int64, shares []Share) error {
	if _, err := tx.Exec(`DELETE FROM expense_category_shares WHERE category_id = ?`, id); err != nil {
		return err
	}
	for _, sh := range shares {
		if _, err := tx.Exec(`INSERT INTO expense_category_shares (category_id, user_id, share_basis_points) VALUES (?, ?, ?)`, id, sh.UserID, sh.BasisPoints); err != nil {
			return err
		}
	}
	return nil
}

// CreateCategory adds a category.
func (s *Service) CreateCategory(scope services.AccessScope, in CategoryInput) (*Category, error) {
	if err := scope.Require(services.CapFinances); err != nil {
		return nil, err
	}
	if err := s.ensureDefaults(scope.FamilyID); err != nil {
		return nil, err
	}
	if err := s.validateCategory(scope, &in); err != nil {
		return nil, err
	}
	tx, err := s.db.Beginx()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(`INSERT INTO expense_categories (family_id, name, color, sort_order, created_at, updated_at)
		SELECT ?, ?, ?, COALESCE(MAX(sort_order), 0) + 1, UTC_TIMESTAMP(), UTC_TIMESTAMP() FROM expense_categories WHERE family_id = ?`,
		scope.FamilyID, in.Name, in.Color, scope.FamilyID)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	if err := saveCategoryShares(tx, id, in.DefaultShares); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.category(scope.FamilyID, id)
}

// UpdateCategory renames a category or changes its color and default split.
func (s *Service) UpdateCategory(scope services.AccessScope, id int64, in CategoryInput) (*Category, error) {
	if err := scope.Require(services.CapFinances); err != nil {
		return nil, err
	}
	if _, err := s.category(scope.FamilyID, id); err != nil {
		return nil, err
	}
	if err := s.validateCategory(scope, &in); err != nil {
		return nil, err
	}
	tx, err := s.db.Beginx()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	// A renamed default category is no longer translated by key (also a change
	// of case only, which the case-insensitive collation would not see).
	if _, err := tx.Exec(`UPDATE expense_categories SET default_key = IF(BINARY name = BINARY ?, default_key, NULL), name = ?, color = ?, updated_at = UTC_TIMESTAMP()
		WHERE id = ? AND family_id = ?`, in.Name, in.Name, in.Color, id, scope.FamilyID); err != nil {
		return nil, err
	}
	if err := saveCategoryShares(tx, id, in.DefaultShares); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.category(scope.FamilyID, id)
}

// DeleteCategory removes a category; its expenses keep existing without category.
func (s *Service) DeleteCategory(scope services.AccessScope, id int64) error {
	if err := scope.Require(services.CapFinances); err != nil {
		return err
	}
	res, err := s.db.Exec(`DELETE FROM expense_categories WHERE id = ? AND family_id = ?`, id, scope.FamilyID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// ---- expenses ----

const expenseColumns = `e.id, e.family_id, e.title, e.amount_cents, e.currency, e.spent_on, e.paid_by_user_id,
	COALESCE(NULLIF(u.display_name, ''), u.email) AS paid_by_name, e.split_mode, e.person_id, p.name AS person_name,
	e.category_id, c.name AS category_name, c.default_key AS category_key, e.notes, e.receipt_file_id, e.plan_id,
	e.created_by_user_id, e.created_at, e.updated_at`

const expenseFrom = ` FROM expenses e
	LEFT JOIN users u ON u.id = e.paid_by_user_id
	LEFT JOIN persons p ON p.id = e.person_id
	LEFT JOIN expense_categories c ON c.id = e.category_id`

// expenseWhere builds the WHERE clause of an expense filter.
func expenseWhere(familyID int64, f ExpenseFilter) (string, []any) {
	q := ` WHERE e.family_id = ?`
	args := []any{familyID}
	if f.From != nil {
		q += ` AND e.spent_on >= ?`
		args = append(args, f.From.Format("2006-01-02"))
	}
	if f.To != nil {
		q += ` AND e.spent_on <= ?`
		args = append(args, f.To.Format("2006-01-02"))
	}
	if f.CategoryID > 0 {
		q += ` AND e.category_id = ?`
		args = append(args, f.CategoryID)
	}
	if f.PersonID > 0 {
		q += ` AND e.person_id = ?`
		args = append(args, f.PersonID)
	}
	if f.PaidBy > 0 {
		q += ` AND e.paid_by_user_id = ?`
		args = append(args, f.PaidBy)
	}
	return q, args
}

// listExpenses loads expenses with shares (no permission check).
func (s *Service) listExpenses(familyID int64, f ExpenseFilter) ([]Expense, error) {
	where, args := expenseWhere(familyID, f)
	q := `SELECT ` + expenseColumns + expenseFrom + where
	q += ` ORDER BY e.spent_on DESC, e.id DESC`
	if f.Limit > 0 {
		q += ` LIMIT ?`
		args = append(args, f.Limit)
		if f.Offset > 0 {
			q += ` OFFSET ?`
			args = append(args, f.Offset)
		}
	}
	out := []Expense{}
	if err := s.db.Select(&out, q, args...); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, nil
	}
	ids := make([]int64, len(out))
	for i, e := range out {
		ids[i] = e.ID
	}
	query, qargs, err := sqlx.In(`SELECT expense_id, user_id, share_basis_points FROM expense_shares WHERE expense_id IN (?) ORDER BY id`, ids)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ExpenseID int64  `db:"expense_id"`
		UserID    *int64 `db:"user_id"`
		BP        int    `db:"share_basis_points"`
	}
	if err := s.db.Select(&rows, s.db.Rebind(query), qargs...); err != nil {
		return nil, err
	}
	byExpense := map[int64][]Share{}
	for _, r := range rows {
		var uid int64
		if r.UserID != nil {
			uid = *r.UserID
		}
		byExpense[r.ExpenseID] = append(byExpense[r.ExpenseID], Share{UserID: uid, BasisPoints: r.BP})
	}
	for i := range out {
		out[i].Shares = withAmounts(out[i].AmountCents, byExpense[out[i].ID])
	}
	return out, nil
}

func withAmounts(amount int64, shares []Share) []Share {
	parts := SplitAmount(amount, shares)
	out := make([]Share, len(shares))
	for i, sh := range shares {
		out[i] = Share{UserID: sh.UserID, BasisPoints: sh.BasisPoints, AmountCents: parts[i]}
	}
	return out
}

// Expenses lists expenses newest first.
func (s *Service) Expenses(scope services.AccessScope, f ExpenseFilter) ([]Expense, error) {
	if err := scope.Require(services.CapFinances); err != nil {
		return nil, err
	}
	if f.Limit <= 0 || f.Limit > 2000 {
		f.Limit = 500
	}
	f.Offset = 0
	return s.listExpenses(scope.FamilyID, f)
}

// Page sizes of ExpensePage.
const (
	defaultExpensePageSize = 100
	maxExpensePageSize     = 500
)

// ExpensePage returns one page of expenses (newest first) together with the number of
// all matching expenses and their sums per currency, computed over the whole filter.
func (s *Service) ExpensePage(scope services.AccessScope, f ExpenseFilter) (*ExpenseList, error) {
	if err := scope.Require(services.CapFinances); err != nil {
		return nil, err
	}
	if f.Limit <= 0 {
		f.Limit = defaultExpensePageSize
	}
	if f.Limit > maxExpensePageSize {
		f.Limit = maxExpensePageSize
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	items, err := s.listExpenses(scope.FamilyID, f)
	if err != nil {
		return nil, err
	}
	where, args := expenseWhere(scope.FamilyID, f)
	out := &ExpenseList{Items: items, Totals: []CurrencyTotal{}, Offset: f.Offset, Limit: f.Limit}
	if err := s.db.Select(&out.Totals, `SELECT e.currency, SUM(e.amount_cents) AS amount_cents, COUNT(*) AS count FROM expenses e`+where+`
		GROUP BY e.currency ORDER BY COUNT(*) DESC, e.currency`, args...); err != nil {
		return nil, err
	}
	for _, t := range out.Totals {
		out.TotalCount += t.Count
	}
	out.HasMore = f.Offset+len(items) < out.TotalCount
	return out, nil
}

func (s *Service) expense(familyID, id int64) (*Expense, error) {
	var e Expense
	if err := s.db.Get(&e, `SELECT `+expenseColumns+expenseFrom+` WHERE e.id = ? AND e.family_id = ?`, id, familyID); err != nil {
		return nil, err
	}
	var shares []Share
	if err := s.db.Select(&shares, `SELECT COALESCE(user_id, 0) AS user_id, share_basis_points FROM expense_shares WHERE expense_id = ? ORDER BY id`, id); err != nil {
		return nil, err
	}
	e.Shares = withAmounts(e.AmountCents, shares)
	return &e, nil
}

// Expense returns one expense.
func (s *Service) Expense(scope services.AccessScope, id int64) (*Expense, error) {
	if err := scope.Require(services.CapFinances); err != nil {
		return nil, err
	}
	return s.expense(scope.FamilyID, id)
}

type expenseValues struct {
	title    string
	currency string
	spentOn  time.Time
	payer    int64
	mode     string
	shares   []Share
	notes    *string
}

// validateExpense checks an expense input. old is the stored expense on an update: its
// payer and share members stay allowed even when their account was deactivated since.
func (s *Service) validateExpense(scope services.AccessScope, in ExpenseInput, old *Expense) (expenseValues, error) {
	var v expenseValues
	v.title = strings.TrimSpace(in.Title)
	if v.title == "" || len([]rune(v.title)) > 255 {
		return v, httpx.Invalid("title is required (max. 255 characters)")
	}
	if in.AmountCents <= 0 || in.AmountCents > 100_000_000_00 {
		return v, httpx.Invalid("amount must be positive")
	}
	v.currency = strings.ToUpper(strings.TrimSpace(in.Currency))
	if v.currency == "" && scope.Family != nil {
		v.currency = scope.Family.Currency
	}
	if v.currency == "" {
		v.currency = "EUR"
	}
	if !currencyRe.MatchString(v.currency) {
		return v, httpx.Invalid("invalid currency")
	}
	d, err := ParseDate(strings.TrimSpace(in.SpentOn))
	if err != nil {
		return v, httpx.Invalid("spent_on must be a date (YYYY-MM-DD)")
	}
	// A plan expense is booked once per due date (plan_id, spent_on): moving it
	// to another due date would block the booking of that date.
	if old != nil && old.PlanID != nil && d.String() != old.SpentOn.String() {
		return v, httpx.Invalid("spent_on cannot change while the expense is linked to a plan")
	}
	v.spentOn = d.Time
	if v.notes, err = trimmedText(in.Notes, 5000, "notes"); err != nil {
		return v, err
	}
	var keep []int64
	if old != nil {
		if old.PaidByUserID != nil {
			keep = append(keep, *old.PaidByUserID)
		}
		for _, sh := range old.Shares {
			if sh.UserID > 0 {
				keep = append(keep, sh.UserID)
			}
		}
	}
	members, err := s.splitMembers(scope.FamilyID, keep...)
	if err != nil {
		return v, err
	}
	v.payer = scope.UserID
	if in.PaidByUserID != nil {
		v.payer = *in.PaidByUserID
	}
	// The stored payer stays allowed even after a role change or leaving the family.
	previousPayer := old != nil && old.PaidByUserID != nil && v.payer == *old.PaidByUserID
	if !previousPayer && !slices.Contains(members, v.payer) {
		return v, httpx.Invalid("the payer must be an owner or parent of the family")
	}
	// A custom split may keep its stored members; an equal split is only computed
	// from the current members (UpdateExpense keeps stored equal shares).
	if old != nil && in.SplitMode == SplitCustom {
		for _, sh := range old.Shares {
			if sh.UserID > 0 && !slices.Contains(members, sh.UserID) {
				members = append(members, sh.UserID)
			}
		}
	}
	if err := s.checkPerson(scope.FamilyID, in.PersonID); err != nil {
		return v, err
	}
	var catDefault []Share
	if in.CategoryID != nil {
		c, err := s.category(scope.FamilyID, *in.CategoryID)
		if errors.Is(err, sql.ErrNoRows) {
			return v, httpx.Invalid("unknown category")
		}
		if err != nil {
			return v, err
		}
		catDefault = c.DefaultShares
	}
	v.mode, v.shares, err = ResolveShares(in.SplitMode, in.Shares, v.payer, members, catDefault)
	if err != nil {
		return v, err
	}
	if len(v.shares) == 0 {
		return v, httpx.Invalid("no members to split with")
	}
	return v, nil
}

// checkReceipt verifies that a receipt file belongs to the family and is either
// unattached or attached to this expense.
func (s *Service) checkReceipt(familyID int64, fileID *int64, expenseID int64) error {
	if fileID == nil {
		return nil
	}
	f, err := s.d.Files.Get(*fileID, familyID)
	if errors.Is(err, sql.ErrNoRows) {
		return httpx.Invalid("unknown receipt")
	}
	if err != nil {
		return err
	}
	if f.OwnerType != "receipt" || (f.OwnerID != nil && *f.OwnerID != expenseID) {
		return httpx.Invalid("unknown receipt")
	}
	return nil
}

func insertShares(tx *sqlx.Tx, expenseID int64, shares []Share) error {
	if _, err := tx.Exec(`DELETE FROM expense_shares WHERE expense_id = ?`, expenseID); err != nil {
		return err
	}
	for _, sh := range shares {
		if _, err := tx.Exec(`INSERT INTO expense_shares (expense_id, user_id, share_basis_points) VALUES (?, ?, ?)`, expenseID, sh.UserID, sh.BasisPoints); err != nil {
			return err
		}
	}
	return nil
}

// CreateExpense stores an expense and notifies the other parents.
func (s *Service) CreateExpense(scope services.AccessScope, in ExpenseInput) (*Expense, error) {
	if err := scope.Require(services.CapFinances); err != nil {
		return nil, err
	}
	v, err := s.validateExpense(scope, in, nil)
	if err != nil {
		return nil, err
	}
	if err := s.checkReceipt(scope.FamilyID, in.ReceiptFileID, 0); err != nil {
		return nil, err
	}
	tx, err := s.db.Beginx()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(`INSERT INTO expenses (family_id, person_id, category_id, title, amount_cents, currency, spent_on, paid_by_user_id,
			split_mode, notes, receipt_file_id, created_by_user_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`,
		scope.FamilyID, in.PersonID, in.CategoryID, v.title, in.AmountCents, v.currency, v.spentOn.Format("2006-01-02"), v.payer,
		v.mode, v.notes, in.ReceiptFileID, scope.UserID)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	if err := insertShares(tx, id, v.shares); err != nil {
		return nil, err
	}
	if in.ReceiptFileID != nil {
		if err := claimReceipt(tx, scope.FamilyID, *in.ReceiptFileID, id); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	e, err := s.expense(scope.FamilyID, id)
	if err != nil {
		return nil, err
	}
	s.notifyNew(scope, e)
	return e, nil
}

// UpdateExpense replaces an expense. A replaced receipt file is deleted.
func (s *Service) UpdateExpense(scope services.AccessScope, id int64, in ExpenseInput) (*Expense, error) {
	if err := scope.Require(services.CapFinances); err != nil {
		return nil, err
	}
	old, err := s.expense(scope.FamilyID, id)
	if err != nil {
		return nil, err
	}
	v, err := s.validateExpense(scope, in, old)
	if err != nil {
		return nil, err
	}
	if err := s.checkReceipt(scope.FamilyID, in.ReceiptFileID, id); err != nil {
		return nil, err
	}
	tx, err := s.db.Beginx()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var storedMode string
	// The receipt is read again under lock: a concurrent edit may have replaced it.
	if err := tx.QueryRowx(`SELECT split_mode, receipt_file_id FROM expenses WHERE id = ? AND family_id = ? FOR UPDATE`, id, scope.FamilyID).Scan(&storedMode, &old.ReceiptFileID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`UPDATE expenses SET person_id = ?, category_id = ?, title = ?, amount_cents = ?, currency = ?, spent_on = ?,
			paid_by_user_id = ?, split_mode = ?, notes = ?, receipt_file_id = ?, updated_at = UTC_TIMESTAMP()
		WHERE id = ? AND family_id = ?`, in.PersonID, in.CategoryID, v.title, in.AmountCents, v.currency, v.spentOn.Format("2006-01-02"),
		v.payer, v.mode, v.notes, in.ReceiptFileID, id, scope.FamilyID); err != nil {
		return nil, err
	}
	// An equal split stays with the members it was booked for: members who joined or
	// left since do not change past expenses.
	if storedMode != SplitEqual || v.mode != SplitEqual {
		if err := insertShares(tx, id, v.shares); err != nil {
			return nil, err
		}
	}
	if in.ReceiptFileID != nil {
		if err := claimReceipt(tx, scope.FamilyID, *in.ReceiptFileID, id); err != nil {
			return nil, err
		}
	}
	replaced := old.ReceiptFileID != nil && (in.ReceiptFileID == nil || *in.ReceiptFileID != *old.ReceiptFileID)
	if replaced {
		if err := retireReceipt(tx, scope.FamilyID, *old.ReceiptFileID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if replaced {
		if err := s.d.Files.Delete(*old.ReceiptFileID, scope.FamilyID); err != nil {
			log.Printf("expense %d: delete old receipt: %v", id, err)
		}
	}
	return s.expense(scope.FamilyID, id)
}

// retireReceipt marks a receipt that no longer belongs to an expense as expired in the
// same transaction, so CleanupReceipts deletes it if the immediate delete fails.
func retireReceipt(tx *sqlx.Tx, familyID, fileID int64) error {
	_, err := tx.Exec(`UPDATE files SET owner_type = 'expired_receipt', owner_id = NULL WHERE id = ? AND family_id = ? AND owner_type = 'receipt'`, fileID, familyID)
	return err
}

// DeleteExpense removes an expense and its receipt.
func (s *Service) DeleteExpense(scope services.AccessScope, id int64) error {
	if err := scope.Require(services.CapFinances); err != nil {
		return err
	}
	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var receiptID *int64
	if err := tx.QueryRowx(`SELECT receipt_file_id FROM expenses WHERE id = ? AND family_id = ? FOR UPDATE`, id, scope.FamilyID).Scan(&receiptID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM expenses WHERE id = ? AND family_id = ?`, id, scope.FamilyID); err != nil {
		return err
	}
	if receiptID != nil {
		if err := retireReceipt(tx, scope.FamilyID, *receiptID); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if receiptID != nil {
		if err := s.d.Files.Delete(*receiptID, scope.FamilyID); err != nil {
			log.Printf("expense %d: delete receipt: %v", id, err)
		}
	}
	return nil
}

// ReceiptPath returns the stored receipt of an expense for download.
func (s *Service) ReceiptPath(scope services.AccessScope, id int64) (string, string, string, error) {
	e, err := s.Expense(scope, id)
	if err != nil {
		return "", "", "", err
	}
	if e.ReceiptFileID == nil {
		return "", "", "", sql.ErrNoRows
	}
	path, f, err := s.d.Files.Path(*e.ReceiptFileID, scope.FamilyID)
	if err != nil {
		return "", "", "", err
	}
	return path, f.OriginalName, f.FileType, nil
}

func (s *Service) notifyNew(scope services.AccessScope, e *Expense) {
	if s.d.Notify == nil {
		return
	}
	members, err := s.splitMembers(scope.FamilyID)
	if err != nil {
		log.Printf("expense %d: recipients: %v", e.ID, err)
		return
	}
	for _, uid := range members {
		if uid == scope.UserID {
			continue
		}
		locale := userLocale(s.db, uid)
		body := e.Title + " · " + formatMoney(e.AmountCents, e.Currency, locale)
		if e.PaidByName != nil {
			body += " · " + fmt.Sprintf(label(locale, "paid_by_x"), *e.PaidByName)
		}
		_ = s.d.Notify.Send(notify.Message{
			FamilyID: scope.FamilyID, UserIDs: []int64{uid}, Kind: "expense.new",
			Title: label(locale, "notify_new"), Body: body, Link: "/finances",
			DedupeKey: fmt.Sprintf("expense.new:%d", e.ID),
		})
	}
}

// claimReceipt links a receipt to an expense inside the transaction. The row lock makes
// sure two expenses can never claim the same receipt.
func claimReceipt(tx *sqlx.Tx, familyID, fileID, expenseID int64) error {
	var owner sql.NullInt64
	if err := tx.Get(&owner, `SELECT owner_id FROM files WHERE id = ? AND family_id = ? AND owner_type = 'receipt' FOR UPDATE`, fileID, familyID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return httpx.Invalid("invalid receipt")
		}
		return err
	}
	if owner.Valid && owner.Int64 != expenseID {
		return httpx.Invalid("receipt already belongs to another expense")
	}
	_, err := tx.Exec(`UPDATE files SET owner_id = ? WHERE id = ? AND family_id = ?`, expenseID, fileID, familyID)
	return err
}
