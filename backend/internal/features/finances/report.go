package finances

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"familyjournal/backend/internal/export"
	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/services"

	"github.com/jmoiron/sqlx"
)

// ReportGroup is one bar of a report.
type ReportGroup struct {
	Key         string  `json:"key"`
	Label       string  `json:"label"`
	DefaultKey  *string `json:"default_key"`
	AmountCents int64   `json:"amount_cents"`
	Count       int     `json:"count"`
}

// BalanceRow shows what a member paid and what their share is (read-only, no settlement).
type BalanceRow struct {
	UserID       int64  `json:"user_id"`
	Name         string `json:"name"`
	PaidCents    int64  `json:"paid_cents"`
	ShareCents   int64  `json:"share_cents"`
	BalanceCents int64  `json:"balance_cents"`
}

// Report sums expenses of a period. Only expenses in the family currency count;
// OtherCurrencyCount tells how many were left out.
type Report struct {
	Currency           string        `json:"currency"`
	From               string        `json:"from"`
	To                 string        `json:"to"`
	Group              string        `json:"group"`
	Mode               string        `json:"mode"`
	TotalCents         int64         `json:"total_cents"`
	Count              int           `json:"count"`
	Groups             []ReportGroup `json:"groups"`
	Balance            []BalanceRow  `json:"balance"`
	OtherCurrencyCount int           `json:"other_currency_count"`
}

// ReportGroups are the allowed group keys.
var ReportGroups = []string{"month", "category", "child", "payer"}

type periodData struct {
	currency      string
	expenses      []Expense // family currency only, oldest first
	otherCurrency int
	names         map[int64]string
}

func (s *Service) loadPeriod(scope services.AccessScope, from, to time.Time) (*periodData, error) {
	if err := scope.Require(services.CapFinances); err != nil {
		return nil, err
	}
	if to.Before(from) {
		return nil, httpx.Invalid("to must not be before from")
	}
	if to.Sub(from) > 366*10*24*time.Hour {
		return nil, httpx.Invalid("period too long (max. 10 years)")
	}
	all, err := s.listExpenses(scope.FamilyID, ExpenseFilter{From: &from, To: &to})
	if err != nil {
		return nil, err
	}
	p := &periodData{currency: "EUR", names: map[int64]string{}}
	if scope.Family != nil && scope.Family.Currency != "" {
		p.currency = scope.Family.Currency
	}
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].Currency != p.currency {
			p.otherCurrency++
			continue
		}
		p.expenses = append(p.expenses, all[i])
	}
	ids := map[int64]bool{}
	members, err := s.splitMembers(scope.FamilyID)
	if err != nil {
		return nil, err
	}
	for _, m := range members {
		ids[m] = true
	}
	// Names for all exported expenses, including other currencies (the CSV lists them too).
	for _, e := range all {
		if e.PaidByUserID != nil {
			ids[*e.PaidByUserID] = true
		}
		for _, sh := range e.Shares {
			if sh.UserID > 0 {
				ids[sh.UserID] = true
			}
		}
	}
	if len(ids) > 0 {
		list := make([]int64, 0, len(ids))
		for id := range ids {
			list = append(list, id)
		}
		q, args, err := sqlx.In(`SELECT id, COALESCE(NULLIF(display_name, ''), email) AS name FROM users WHERE id IN (?)`, list)
		if err != nil {
			return nil, err
		}
		var rows []struct {
			ID   int64  `db:"id"`
			Name string `db:"name"`
		}
		if err := s.db.Select(&rows, s.db.Rebind(q), args...); err != nil {
			return nil, err
		}
		for _, r := range rows {
			p.names[r.ID] = r.Name
		}
	}
	return p, nil
}

// balance computes paid vs. share per member.
func (p *periodData) balance() []BalanceRow {
	rows := map[int64]*BalanceRow{}
	get := func(id int64) *BalanceRow {
		if r, ok := rows[id]; ok {
			return r
		}
		r := &BalanceRow{UserID: id, Name: p.names[id]}
		rows[id] = r
		return r
	}
	for id := range p.names {
		get(id)
	}
	for _, e := range p.expenses {
		if e.PaidByUserID != nil {
			get(*e.PaidByUserID).PaidCents += e.AmountCents
		}
		for _, sh := range e.Shares {
			if sh.UserID > 0 {
				get(sh.UserID).ShareCents += sh.AmountCents
			}
		}
	}
	out := make([]BalanceRow, 0, len(rows))
	for _, r := range rows {
		r.BalanceCents = r.PaidCents - r.ShareCents
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].UserID < out[j].UserID
	})
	return out
}

func ownShare(e Expense, userID int64) int64 {
	for _, sh := range e.Shares {
		if sh.UserID == userID {
			return sh.AmountCents
		}
	}
	return 0
}

func categoryLabel(e Expense, locale string) string {
	if e.CategoryName == nil {
		return label(locale, "none")
	}
	if locale == "en" && e.CategoryKey != nil {
		if n, ok := categoryNamesEN[*e.CategoryKey]; ok {
			return n
		}
	}
	return *e.CategoryName
}

// groupKey returns key, label and default category key of an expense in a grouping.
func (p *periodData) groupKey(e Expense, group, locale string) (string, string, *string) {
	switch group {
	case "category":
		if e.CategoryID == nil {
			return "none", label(locale, "none"), nil
		}
		return "c" + strconv.FormatInt(*e.CategoryID, 10), categoryLabel(e, locale), e.CategoryKey
	case "child":
		if e.PersonID == nil || e.PersonName == nil {
			return "none", label(locale, "none"), nil
		}
		return "p" + strconv.FormatInt(*e.PersonID, 10), *e.PersonName, nil
	case "payer":
		if e.PaidByUserID == nil {
			return "none", label(locale, "none"), nil
		}
		return "u" + strconv.FormatInt(*e.PaidByUserID, 10), p.names[*e.PaidByUserID], nil
	}
	m := e.SpentOn.Format("2006-01")
	return m, m, nil
}

func (p *periodData) groups(group, mode string, userID int64, locale string, from, to time.Time) ([]ReportGroup, int64, int) {
	byKey := map[string]*ReportGroup{}
	var order []string
	add := func(key, lbl string, dk *string) *ReportGroup {
		if g, ok := byKey[key]; ok {
			return g
		}
		g := &ReportGroup{Key: key, Label: lbl, DefaultKey: dk}
		byKey[key] = g
		order = append(order, key)
		return g
	}
	if group == "month" {
		for m := time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, time.UTC); !m.After(to); m = m.AddDate(0, 1, 0) {
			add(m.Format("2006-01"), m.Format("2006-01"), nil)
		}
	}
	var total int64
	count := 0
	for _, e := range p.expenses {
		amount := e.AmountCents
		if mode == "own" {
			amount = ownShare(e, userID)
			if amount == 0 {
				continue
			}
		}
		key, lbl, dk := p.groupKey(e, group, locale)
		g := add(key, lbl, dk)
		g.AmountCents += amount
		g.Count++
		total += amount
		count++
	}
	out := make([]ReportGroup, 0, len(order))
	for _, k := range order {
		out = append(out, *byKey[k])
	}
	if group != "month" {
		sort.SliceStable(out, func(i, j int) bool { return out[i].AmountCents > out[j].AmountCents })
	}
	return out, total, count
}

// BuildReport sums the expenses of a period by month, category, child or payer, as
// total amounts or as the member's own share, and adds the balance per member.
func (s *Service) BuildReport(scope services.AccessScope, from, to time.Time, group, mode string) (*Report, error) {
	if group == "" {
		group = "month"
	}
	if !slices.Contains(ReportGroups, group) {
		return nil, httpx.Invalid("invalid group")
	}
	if mode == "" {
		mode = "total"
	}
	if mode != "total" && mode != "own" {
		return nil, httpx.Invalid("invalid mode")
	}
	p, err := s.loadPeriod(scope, from, to)
	if err != nil {
		return nil, err
	}
	groups, total, count := p.groups(group, mode, scope.UserID, scope.Locale, from, to)
	return &Report{
		Currency: p.currency, From: from.Format("2006-01-02"), To: to.Format("2006-01-02"), Group: group, Mode: mode,
		TotalCents: total, Count: count, Groups: groups, Balance: p.balance(), OtherCurrencyCount: p.otherCurrency,
	}, nil
}

func (p *periodData) splitText(e Expense, locale string) string {
	if e.SplitMode == SplitFullSelf && e.PaidByUserID != nil {
		return fmt.Sprintf(label(locale, "full_self"), p.names[*e.PaidByUserID])
	}
	parts := make([]string, 0, len(e.Shares))
	for _, sh := range e.Shares {
		name := p.names[sh.UserID]
		if name == "" {
			name = "?"
		}
		pct := strconv.FormatFloat(float64(sh.BasisPoints)/100, 'f', -1, 64)
		if locale != "en" {
			pct = strings.ReplaceAll(pct, ".", ",")
		}
		parts = append(parts, name+" "+pct+" %")
	}
	return strings.Join(parts, " / ")
}

func payerName(p *periodData, e Expense) string {
	if e.PaidByUserID == nil {
		return ""
	}
	return p.names[*e.PaidByUserID]
}

func childName(e Expense) string {
	if e.PersonName == nil {
		return ""
	}
	return *e.PersonName
}

// ExportPDF renders the period with sums by category and child, the balance and the
// list of expenses.
func (s *Service) ExportPDF(scope services.AccessScope, from, to time.Time) ([]byte, string, error) {
	p, err := s.loadPeriod(scope, from, to)
	if err != nil {
		return nil, "", err
	}
	locale := scope.Locale
	if locale != "en" {
		locale = "de"
	}
	subtitle := ""
	if scope.Family != nil {
		subtitle = scope.Family.Name
	}
	doc := export.NewPDF(export.Options{Title: label(locale, "title"), Subtitle: subtitle, Landscape: true, Locale: locale, Location: scope.Location()})
	var total int64
	for _, e := range p.expenses {
		total += e.AmountCents
	}
	doc.Meta([][2]string{
		{label(locale, "period"), export.Period(from, to, locale)},
		{label(locale, "total"), formatMoney(total, p.currency, locale)},
		{label(locale, "count"), strconv.Itoa(len(p.expenses))},
	})
	if p.otherCurrency > 0 {
		doc.Small(fmt.Sprintf(label(locale, "other_currency"), p.otherCurrency))
	}
	sumCols := []export.Column{{Header: label(locale, "category"), Width: 0}, {Header: label(locale, "count"), Width: 30, Align: "R"}, {Header: label(locale, "amount"), Width: 45, Align: "R"}}
	for _, g := range []struct{ key, heading, col string }{{"category", "by_category", "category"}, {"child", "by_child", "child"}} {
		groups, _, _ := p.groups(g.key, "total", scope.UserID, locale, from, to)
		rows := make([][]string, 0, len(groups))
		for _, gr := range groups {
			rows = append(rows, []string{gr.Label, strconv.Itoa(gr.Count), formatMoney(gr.AmountCents, p.currency, locale)})
		}
		doc.Heading(label(locale, g.heading))
		sumCols[0].Header = label(locale, g.col)
		doc.Table(sumCols, rows)
	}
	doc.Heading(label(locale, "balance"))
	var brows [][]string
	for _, b := range p.balance() {
		brows = append(brows, []string{b.Name, formatMoney(b.PaidCents, p.currency, locale), formatMoney(b.ShareCents, p.currency, locale), formatMoney(b.BalanceCents, p.currency, locale)})
	}
	doc.Table([]export.Column{{Header: label(locale, "person")}, {Header: label(locale, "paid"), Width: 45, Align: "R"}, {Header: label(locale, "share"), Width: 45, Align: "R"}, {Header: label(locale, "saldo"), Width: 45, Align: "R"}}, brows)
	doc.Small(label(locale, "balance_hint"))
	doc.Heading(label(locale, "expenses"))
	var rows [][]string
	for _, e := range p.expenses {
		rows = append(rows, []string{export.FormatDate(e.SpentOn.Time, locale), e.Title, categoryLabel(e, locale), childName(e), payerName(p, e), p.splitText(e, locale), formatMoney(e.AmountCents, e.Currency, locale)})
	}
	doc.Table([]export.Column{
		{Header: label(locale, "date"), Width: 24}, {Header: label(locale, "expense_title")}, {Header: label(locale, "category"), Width: 32},
		{Header: label(locale, "child"), Width: 28}, {Header: label(locale, "paid_by"), Width: 34}, {Header: label(locale, "split"), Width: 50},
		{Header: label(locale, "amount"), Width: 28, Align: "R"},
	}, rows)
	data, err := doc.Bytes()
	if err != nil {
		return nil, "", err
	}
	return data, fileName(locale, from, to, "pdf"), nil
}

// ExportCSV lists the expenses of the period (all currencies).
func (s *Service) ExportCSV(scope services.AccessScope, from, to time.Time) ([]byte, string, error) {
	p, err := s.loadPeriod(scope, from, to)
	if err != nil {
		return nil, "", err
	}
	all, err := s.listExpenses(scope.FamilyID, ExpenseFilter{From: &from, To: &to})
	if err != nil {
		return nil, "", err
	}
	locale := scope.Locale
	if locale != "en" {
		locale = "de"
	}
	header := []string{label(locale, "date"), label(locale, "expense_title"), label(locale, "category"), label(locale, "child"),
		label(locale, "paid_by"), label(locale, "amount"), label(locale, "currency"), label(locale, "split"), label(locale, "notes")}
	rows := make([][]string, 0, len(all))
	for i := len(all) - 1; i >= 0; i-- {
		e := all[i]
		amount := strconv.FormatFloat(float64(e.AmountCents)/100, 'f', 2, 64)
		if locale != "en" {
			amount = strings.ReplaceAll(amount, ".", ",")
		}
		notes := ""
		if e.Notes != nil {
			notes = *e.Notes
		}
		rows = append(rows, []string{e.SpentOn.String(), e.Title, categoryLabel(e, locale), childName(e), payerName(p, e), amount, e.Currency, p.splitText(e, locale), notes})
	}
	data, err := export.CSV(header, rows, export.Separator(locale))
	if err != nil {
		return nil, "", err
	}
	return data, fileName(locale, from, to, "csv"), nil
}

func fileName(locale string, from, to time.Time, ext string) string {
	return label(locale, "file_name") + "-" + from.Format("2006-01-02") + "-" + to.Format("2006-01-02") + "." + ext
}
