package finances

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"slices"
	"strings"
	"time"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/services"
)

const planColumns = `pl.id, pl.family_id, pl.title, pl.amount_cents, pl.currency, pl.category_id, c.name AS category_name,
	c.default_key AS category_key, pl.person_id, p.name AS person_name, pl.paid_by_user_id,
	COALESCE(NULLIF(u.display_name, ''), u.email) AS paid_by_name, pl.split_mode, pl.plan_interval, pl.every_n,
	pl.start_on, pl.end_on, pl.next_run, pl.notes, pl.created_by_user_id, pl.created_at, pl.updated_at,
	(SELECT COUNT(*) FROM expenses e WHERE e.plan_id = pl.id) AS expense_count`

const planFrom = ` FROM expense_plans pl
	LEFT JOIN expense_categories c ON c.id = pl.category_id
	LEFT JOIN persons p ON p.id = pl.person_id
	LEFT JOIN users u ON u.id = pl.paid_by_user_id`

// Plans lists the recurring expenses.
func (s *Service) Plans(scope services.AccessScope) ([]Plan, error) {
	if err := scope.Require(services.CapFinances); err != nil {
		return nil, err
	}
	out := []Plan{}
	if err := s.db.Select(&out, `SELECT `+planColumns+planFrom+` WHERE pl.family_id = ? ORDER BY pl.next_run IS NULL, pl.next_run, pl.title`, scope.FamilyID); err != nil {
		return nil, err
	}
	for i := range out {
		if err := s.loadPlanShares(&out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Service) loadPlanShares(p *Plan) error {
	p.Shares = []Share{}
	return s.db.Select(&p.Shares, `SELECT user_id, share_basis_points FROM expense_plan_shares WHERE plan_id = ? ORDER BY user_id`, p.ID)
}

func (s *Service) plan(familyID, id int64) (*Plan, error) {
	var p Plan
	if err := s.db.Get(&p, `SELECT `+planColumns+planFrom+` WHERE pl.id = ? AND pl.family_id = ?`, id, familyID); err != nil {
		return nil, err
	}
	return &p, s.loadPlanShares(&p)
}

type planValues struct {
	title    string
	currency string
	payer    int64
	mode     string
	shares   []Share // stored only for custom splits
	start    time.Time
	end      *time.Time
	notes    *string
}

func (s *Service) validatePlan(scope services.AccessScope, in *PlanInput) (planValues, error) {
	var v planValues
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
	if in.Interval == "" {
		in.Interval = "monthly"
	}
	if !slices.Contains(Intervals, in.Interval) {
		return v, httpx.Invalid("invalid interval")
	}
	if in.EveryN == 0 {
		in.EveryN = 1
	}
	if in.EveryN < 1 || in.EveryN > 52 {
		return v, httpx.Invalid("every_n must be between 1 and 52")
	}
	start, err := ParseDate(strings.TrimSpace(in.StartOn))
	if err != nil {
		return v, httpx.Invalid("start_on must be a date (YYYY-MM-DD)")
	}
	v.start = start.Time
	if in.EndOn != nil && strings.TrimSpace(*in.EndOn) != "" {
		end, err := ParseDate(strings.TrimSpace(*in.EndOn))
		if err != nil || end.Before(v.start) {
			return v, httpx.Invalid("end_on must be a date after start_on")
		}
		v.end = &end.Time
	}
	if v.notes, err = trimmedText(in.Notes, 5000, "notes"); err != nil {
		return v, err
	}
	members, err := s.splitMembers(scope.FamilyID)
	if err != nil {
		return v, err
	}
	v.payer = scope.UserID
	if in.PaidByUserID != nil {
		v.payer = *in.PaidByUserID
	}
	if !slices.Contains(members, v.payer) {
		return v, httpx.Invalid("the payer must be an owner or parent of the family")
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
	mode, shares, err := ResolveShares(in.SplitMode, in.Shares, v.payer, members, catDefault)
	if err != nil {
		return v, err
	}
	v.mode = mode
	if mode == SplitCustom {
		v.shares = shares
	}
	return v, nil
}

// familyToday returns today's date in the family timezone (as a UTC midnight date).
func familyToday(f *models.Family, now time.Time) time.Time {
	local := now.In(f.Location())
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
}

func dateOrNil(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.Format("2006-01-02")
}

// CreatePlan stores a recurring expense. The first booking is on the first plan date
// from today on; dates in the past are not booked.
func (s *Service) CreatePlan(scope services.AccessScope, in PlanInput, now time.Time) (*Plan, error) {
	if err := scope.Require(services.CapFinances); err != nil {
		return nil, err
	}
	v, err := s.validatePlan(scope, &in)
	if err != nil {
		return nil, err
	}
	next := FirstOccurrenceFrom(v.start, v.end, in.Interval, in.EveryN, familyToday(scope.Family, now))
	tx, err := s.db.Beginx()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(`INSERT INTO expense_plans (family_id, title, amount_cents, currency, category_id, person_id, paid_by_user_id, split_mode,
			plan_interval, every_n, start_on, end_on, next_run, notes, created_by_user_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`,
		scope.FamilyID, v.title, in.AmountCents, v.currency, in.CategoryID, in.PersonID, v.payer, v.mode,
		in.Interval, in.EveryN, v.start.Format("2006-01-02"), dateOrNil(v.end), dateOrNil(next), v.notes, scope.UserID)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	for _, sh := range v.shares {
		if _, err := tx.Exec(`INSERT INTO expense_plan_shares (plan_id, user_id, share_basis_points) VALUES (?, ?, ?)`, id, sh.UserID, sh.BasisPoints); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.plan(scope.FamilyID, id)
}

// UpdatePlan changes a plan. The next booking is the first plan date from today on
// that was not booked yet.
func (s *Service) UpdatePlan(scope services.AccessScope, id int64, in PlanInput, now time.Time) (*Plan, error) {
	if err := scope.Require(services.CapFinances); err != nil {
		return nil, err
	}
	if _, err := s.plan(scope.FamilyID, id); err != nil {
		return nil, err
	}
	v, err := s.validatePlan(scope, &in)
	if err != nil {
		return nil, err
	}
	from := familyToday(scope.Family, now)
	var last *Date
	if err := s.db.Get(&last, `SELECT MAX(spent_on) FROM expenses WHERE plan_id = ? AND family_id = ?`, id, scope.FamilyID); err != nil {
		return nil, err
	}
	if last != nil && !last.Before(from) {
		from = last.AddDate(0, 0, 1)
	}
	next := FirstOccurrenceFrom(v.start, v.end, in.Interval, in.EveryN, from)
	tx, err := s.db.Beginx()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`UPDATE expense_plans SET title = ?, amount_cents = ?, currency = ?, category_id = ?, person_id = ?, paid_by_user_id = ?,
			split_mode = ?, plan_interval = ?, every_n = ?, start_on = ?, end_on = ?, next_run = ?, notes = ?, updated_at = UTC_TIMESTAMP()
		WHERE id = ? AND family_id = ?`, v.title, in.AmountCents, v.currency, in.CategoryID, in.PersonID, v.payer, v.mode,
		in.Interval, in.EveryN, v.start.Format("2006-01-02"), dateOrNil(v.end), dateOrNil(next), v.notes, id, scope.FamilyID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM expense_plan_shares WHERE plan_id = ?`, id); err != nil {
		return nil, err
	}
	for _, sh := range v.shares {
		if _, err := tx.Exec(`INSERT INTO expense_plan_shares (plan_id, user_id, share_basis_points) VALUES (?, ?, ?)`, id, sh.UserID, sh.BasisPoints); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.plan(scope.FamilyID, id)
}

// DeletePlan removes a plan. deleteExpenses also removes the expenses it generated;
// otherwise they stay as ordinary expenses.
func (s *Service) DeletePlan(scope services.AccessScope, id int64, deleteExpenses bool) error {
	if err := scope.Require(services.CapFinances); err != nil {
		return err
	}
	if _, err := s.plan(scope.FamilyID, id); err != nil {
		return err
	}
	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var receipts []int64
	if deleteExpenses {
		if err := tx.Select(&receipts, `SELECT receipt_file_id FROM expenses WHERE plan_id = ? AND family_id = ? AND receipt_file_id IS NOT NULL FOR UPDATE`, id, scope.FamilyID); err != nil {
			return err
		}
		// Retired in the same transaction: if the process stops before the files are
		// deleted, CleanupReceipts removes them and the export never includes them.
		for _, fid := range receipts {
			if err := retireReceipt(tx, scope.FamilyID, fid); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`DELETE FROM expenses WHERE plan_id = ? AND family_id = ?`, id, scope.FamilyID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM expense_plans WHERE id = ? AND family_id = ?`, id, scope.FamilyID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	// Receipts of deleted expenses are removed after the commit (file and row).
	for _, fid := range receipts {
		if err := s.d.Files.Delete(fid, scope.FamilyID); err != nil {
			log.Printf("plan %d: delete receipt %d: %v", id, fid, err)
		}
	}
	return nil
}

type duePlan struct {
	ID       int64  `db:"id"`
	FamilyID int64  `db:"family_id"`
	Timezone string `db:"timezone"`
}

// RunPlans books the due expenses of all plans. It is idempotent: a unique key on
// (plan_id, spent_on) prevents double bookings, and next_run moves forward in the same
// transaction.
func (s *Service) RunPlans(ctx context.Context, now time.Time) error {
	var plans []duePlan
	// Families east of UTC may already be one day ahead, so look one day forward.
	if err := s.db.SelectContext(ctx, &plans, `SELECT pl.id, pl.family_id, f.timezone FROM expense_plans pl JOIN families f ON f.id = pl.family_id
		WHERE pl.next_run IS NOT NULL AND pl.next_run <= ?`, now.UTC().AddDate(0, 0, 1).Format("2006-01-02")); err != nil {
		return err
	}
	var errs []error
	for _, p := range plans {
		fam := &models.Family{Timezone: p.Timezone}
		if err := s.runPlan(ctx, p.ID, familyToday(fam, now)); err != nil {
			log.Printf("expense plan %d: %v", p.ID, err)
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *Service) runPlan(ctx context.Context, id int64, today time.Time) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var p Plan
	if err := tx.Get(&p, `SELECT id, family_id, title, amount_cents, currency, category_id, person_id, paid_by_user_id, split_mode,
			plan_interval, every_n, start_on, end_on, next_run, notes, created_by_user_id, created_at, updated_at
		FROM expense_plans WHERE id = ? FOR UPDATE`, id); err != nil {
		return err
	}
	if p.NextRun == nil || p.NextRun.After(today) {
		return nil
	}
	var members []int64
	if err := tx.Select(&members, activeSplitMembersQuery, p.FamilyID); err != nil {
		return err
	}
	// Without owners or parents nobody can bear a share: book nothing until there are.
	if len(members) == 0 {
		return nil
	}
	var custom []Share
	if err := tx.Select(&custom, `SELECT user_id, share_basis_points FROM expense_plan_shares WHERE plan_id = ? ORDER BY user_id`, id); err != nil {
		return err
	}
	// The payer must still be an active owner or parent; otherwise book without payer and split equally.
	var payer int64
	paidBy := p.PaidByUserID
	if paidBy != nil {
		for _, m := range members {
			if m == *paidBy {
				payer = m
			}
		}
		if payer == 0 {
			paidBy = nil
		}
	}
	mode, shares, err := ResolveShares(p.SplitMode, custom, payer, members, nil)
	if err != nil || (mode == SplitFullSelf && payer == 0) {
		// The stored split no longer fits the members (someone left): split equally.
		mode, shares = SplitEqual, EqualShares(members)
	}
	var end *time.Time
	if p.EndOn != nil {
		end = &p.EndOn.Time
	}
	// Bookings count as the plan creator's only while the creator still takes part in
	// the family's finances; afterwards they are the family's (no creator).
	var creator *int64
	if p.CreatedByUserID != nil && slices.Contains(members, *p.CreatedByUserID) {
		creator = p.CreatedByUserID
	}
	next := &p.NextRun.Time
	for next != nil && !next.After(today) {
		res, err := tx.Exec(`INSERT IGNORE INTO expenses (family_id, person_id, category_id, title, amount_cents, currency, spent_on, paid_by_user_id,
				split_mode, notes, plan_id, created_by_user_id, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`,
			p.FamilyID, p.PersonID, p.CategoryID, p.Title, p.AmountCents, p.Currency, next.Format("2006-01-02"), paidBy,
			mode, p.Notes, p.ID, creator)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			expenseID, err := res.LastInsertId()
			if err != nil {
				return err
			}
			if err := insertShares(tx, expenseID, shares); err != nil {
				return err
			}
		}
		next = FirstOccurrenceFrom(p.StartOn.Time, end, p.Interval, p.EveryN, next.AddDate(0, 0, 1))
	}
	if _, err := tx.Exec(`UPDATE expense_plans SET next_run = ? WHERE id = ?`, dateOrNil(next), id); err != nil {
		return err
	}
	return tx.Commit()
}

// CleanupReceipts deletes receipt uploads that were never attached to an expense.
func (s *Service) CleanupReceipts(ctx context.Context, now time.Time) error {
	var rows []struct {
		ID       int64 `db:"id"`
		FamilyID int64 `db:"family_id"`
	}
	// Reserve expired uploads before deletion, so a concurrent claimReceipt (which only
	// accepts 'receipt' rows) cannot attach a file that is about to be deleted.
	if _, err := s.db.ExecContext(ctx, `UPDATE files SET owner_type = 'expired_receipt'
		WHERE owner_type = 'receipt' AND owner_id IS NULL AND created_at < ?`, now.UTC().Add(-24*time.Hour)); err != nil {
		return err
	}
	if err := s.db.SelectContext(ctx, &rows, `SELECT id, family_id FROM files WHERE owner_type = 'expired_receipt' AND owner_id IS NULL`); err != nil {
		return err
	}
	var errs []error
	for _, r := range rows {
		errs = append(errs, s.d.Files.Delete(r.ID, r.FamilyID))
	}
	return errors.Join(errs...)
}
