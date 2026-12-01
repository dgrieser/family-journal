package finances

import "time"

// defaultCategory is created for every family on first use. Names are stored in
// German; Key lets the UI translate them.
type defaultCategory struct {
	Key, Name, Color string
}

var defaultCategories = []defaultCategory{
	{"clothing", "Kleidung", "#8b5cf6"},
	{"school", "Schule", "#3b82f6"},
	{"kindergarten", "Kita", "#06b6d4"},
	{"health", "Gesundheit", "#ef4444"},
	{"therapy", "Therapie", "#f97316"},
	{"leisure", "Freizeit", "#22c55e"},
	{"sports", "Sport", "#84cc16"},
	{"holidays", "Urlaub", "#eab308"},
	{"mobility", "Mobilität", "#64748b"},
	{"other", "Sonstiges", "#a8a29e"},
}

// DefaultCategoryKeys lists the stable keys of the default categories.
func DefaultCategoryKeys() []string {
	out := make([]string, len(defaultCategories))
	for i, c := range defaultCategories {
		out[i] = c.Key
	}
	return out
}

// Category is an expense category with an optional default split.
type Category struct {
	ID            int64   `db:"id" json:"id"`
	FamilyID      int64   `db:"family_id" json:"-"`
	Key           *string `db:"default_key" json:"key"`
	Name          string  `db:"name" json:"name"`
	Color         *string `db:"color" json:"color"`
	SortOrder     int     `db:"sort_order" json:"sort_order"`
	DefaultShares []Share `db:"-" json:"default_shares"`
}

// CategoryInput creates or updates a category. Empty DefaultShares removes the default.
type CategoryInput struct {
	Name          string  `json:"name"`
	Color         *string `json:"color"`
	DefaultShares []Share `json:"default_shares"`
}

// Expense is one cost with its split.
type Expense struct {
	ID              int64     `db:"id" json:"id"`
	FamilyID        int64     `db:"family_id" json:"-"`
	Title           string    `db:"title" json:"title"`
	AmountCents     int64     `db:"amount_cents" json:"amount_cents"`
	Currency        string    `db:"currency" json:"currency"`
	SpentOn         Date      `db:"spent_on" json:"spent_on"`
	PaidByUserID    *int64    `db:"paid_by_user_id" json:"paid_by_user_id"`
	PaidByName      *string   `db:"paid_by_name" json:"paid_by_name"`
	SplitMode       string    `db:"split_mode" json:"split_mode"`
	PersonID        *int64    `db:"person_id" json:"person_id"`
	PersonName      *string   `db:"person_name" json:"person_name"`
	CategoryID      *int64    `db:"category_id" json:"category_id"`
	CategoryName    *string   `db:"category_name" json:"category_name"`
	CategoryKey     *string   `db:"category_key" json:"category_key"`
	Notes           *string   `db:"notes" json:"notes"`
	ReceiptFileID   *int64    `db:"receipt_file_id" json:"receipt_file_id"`
	PlanID          *int64    `db:"plan_id" json:"plan_id"`
	CreatedByUserID *int64    `db:"created_by_user_id" json:"created_by_user_id"`
	CreatedAt       time.Time `db:"created_at" json:"created_at"`
	UpdatedAt       time.Time `db:"updated_at" json:"updated_at"`
	Shares          []Share   `db:"-" json:"shares"`
}

// ExpenseInput creates or updates an expense. An empty split_mode uses the default
// split of the category, else an equal split.
type ExpenseInput struct {
	Title         string  `json:"title"`
	AmountCents   int64   `json:"amount_cents"`
	Currency      string  `json:"currency"`
	SpentOn       string  `json:"spent_on"`
	PaidByUserID  *int64  `json:"paid_by_user_id"`
	SplitMode     string  `json:"split_mode"`
	Shares        []Share `json:"shares"`
	PersonID      *int64  `json:"person_id"`
	CategoryID    *int64  `json:"category_id"`
	ReceiptFileID *int64  `json:"receipt_file_id"`
	Notes         *string `json:"notes"`
}

// Plan is a recurring expense (standing order).
type Plan struct {
	ID              int64     `db:"id" json:"id"`
	FamilyID        int64     `db:"family_id" json:"-"`
	Title           string    `db:"title" json:"title"`
	AmountCents     int64     `db:"amount_cents" json:"amount_cents"`
	Currency        string    `db:"currency" json:"currency"`
	CategoryID      *int64    `db:"category_id" json:"category_id"`
	CategoryName    *string   `db:"category_name" json:"category_name"`
	CategoryKey     *string   `db:"category_key" json:"category_key"`
	PersonID        *int64    `db:"person_id" json:"person_id"`
	PersonName      *string   `db:"person_name" json:"person_name"`
	PaidByUserID    *int64    `db:"paid_by_user_id" json:"paid_by_user_id"`
	PaidByName      *string   `db:"paid_by_name" json:"paid_by_name"`
	SplitMode       string    `db:"split_mode" json:"split_mode"`
	Interval        string    `db:"plan_interval" json:"interval"`
	EveryN          int       `db:"every_n" json:"every_n"`
	StartOn         Date      `db:"start_on" json:"start_on"`
	EndOn           *Date     `db:"end_on" json:"end_on"`
	NextRun         *Date     `db:"next_run" json:"next_run"`
	Notes           *string   `db:"notes" json:"notes"`
	CreatedByUserID *int64    `db:"created_by_user_id" json:"created_by_user_id"`
	CreatedAt       time.Time `db:"created_at" json:"created_at"`
	UpdatedAt       time.Time `db:"updated_at" json:"updated_at"`
	ExpenseCount    int       `db:"expense_count" json:"expense_count"`
	Shares          []Share   `db:"-" json:"shares"`
}

// PlanInput creates or updates a plan.
type PlanInput struct {
	Title        string  `json:"title"`
	AmountCents  int64   `json:"amount_cents"`
	Currency     string  `json:"currency"`
	CategoryID   *int64  `json:"category_id"`
	PersonID     *int64  `json:"person_id"`
	PaidByUserID *int64  `json:"paid_by_user_id"`
	SplitMode    string  `json:"split_mode"`
	Shares       []Share `json:"shares"`
	Interval     string  `json:"interval"`
	EveryN       int     `json:"every_n"`
	StartOn      string  `json:"start_on"`
	EndOn        *string `json:"end_on"`
	Notes        *string `json:"notes"`
}

// ExpenseFilter narrows the expense list.
type ExpenseFilter struct {
	From, To   *time.Time
	CategoryID int64
	PersonID   int64
	PaidBy     int64
	Limit      int
	Offset     int
}

// CurrencyTotal is the sum and number of the matching expenses in one currency.
type CurrencyTotal struct {
	Currency    string `db:"currency" json:"currency"`
	AmountCents int64  `db:"amount_cents" json:"amount_cents"`
	Count       int    `db:"count" json:"count"`
}

// ExpenseList is one page of expenses with the count and sums of all matching expenses.
type ExpenseList struct {
	Items      []Expense       `json:"items"`
	TotalCount int             `json:"total_count"`
	Totals     []CurrencyTotal `json:"totals"`
	Offset     int             `json:"offset"`
	Limit      int             `json:"limit"`
	HasMore    bool            `json:"has_more"`
}

// ReceiptSuggestion is what the AI reads from a receipt.
type ReceiptSuggestion struct {
	Merchant      string `json:"merchant"`
	Date          string `json:"date"`
	TotalCents    int64  `json:"total_cents"`
	Currency      string `json:"currency"`
	CategoryGuess string `json:"category_guess"`
	CategoryID    *int64 `json:"category_id"`
}

// ReceiptResult is the response of a receipt upload.
type ReceiptResult struct {
	FileID     int64              `json:"file_id"`
	Suggestion *ReceiptSuggestion `json:"suggestion"`
	AIError    *string            `json:"ai_error"`
}
