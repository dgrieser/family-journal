package lists

import "time"

// Kinds and visibilities of a list.
var (
	Kinds        = []string{"packing", "shopping", "wishlist", "todo"}
	Visibilities = []string{"family", "parents", "private"}
)

// List is one list with item counts.
type List struct {
	ID              int64     `db:"id" json:"id"`
	FamilyID        int64     `db:"family_id" json:"-"`
	Title           string    `db:"title" json:"title"`
	Kind            string    `db:"kind" json:"kind"`
	Visibility      string    `db:"visibility" json:"visibility"`
	Pinned          bool      `db:"pinned" json:"pinned"`
	PersonID        *int64    `db:"person_id" json:"person_id"`
	PersonName      *string   `db:"person_name" json:"person_name"`
	CreatedByUserID *int64    `db:"created_by_user_id" json:"created_by_user_id"`
	CreatedAt       time.Time `db:"created_at" json:"created_at"`
	UpdatedAt       time.Time `db:"updated_at" json:"updated_at"`
	OpenCount       int       `db:"open_count" json:"open_count"`
	TotalCount      int       `db:"total_count" json:"total_count"`
}

// Item is one entry of a list.
type Item struct {
	ID              int64      `db:"id" json:"id"`
	ListID          int64      `db:"list_id" json:"list_id"`
	Text            string     `db:"text" json:"text"`
	Quantity        *string    `db:"quantity" json:"quantity"`
	Done            bool       `db:"done" json:"done"`
	DoneByUserID    *int64     `db:"done_by_user_id" json:"done_by_user_id"`
	DoneAt          *time.Time `db:"done_at" json:"done_at"`
	AssigneeUserID  *int64     `db:"assignee_user_id" json:"assignee_user_id"`
	DueAt           *time.Time `db:"due_at" json:"due_at"`
	RemindAt        *time.Time `db:"remind_at" json:"remind_at"`
	SortOrder       int        `db:"sort_order" json:"sort_order"`
	CreatedByUserID *int64     `db:"created_by_user_id" json:"created_by_user_id"`
	CreatedAt       time.Time  `db:"created_at" json:"created_at"`
	UpdatedAt       time.Time  `db:"updated_at" json:"updated_at"`
}

// Template is a reusable list (for example a packing list for weekends).
type Template struct {
	ID        int64          `db:"id" json:"id"`
	FamilyID  int64          `db:"family_id" json:"-"`
	Title     string         `db:"title" json:"title"`
	Kind      string         `db:"kind" json:"kind"`
	ItemCount int            `db:"item_count" json:"item_count"`
	CreatedAt time.Time      `db:"created_at" json:"created_at"`
	UpdatedAt time.Time      `db:"updated_at" json:"updated_at"`
	Items     []TemplateItem `db:"-" json:"items,omitempty"`
}

// TemplateItem is one entry of a template.
type TemplateItem struct {
	ID       int64   `db:"id" json:"id"`
	Text     string  `db:"text" json:"text"`
	Quantity *string `db:"quantity" json:"quantity"`
}

// ListInput creates or updates a list.
type ListInput struct {
	Title      string `json:"title"`
	Kind       string `json:"kind"`
	Visibility string `json:"visibility"`
	Pinned     bool   `json:"pinned"`
	PersonID   *int64 `json:"person_id"`
	// TemplateID copies the items of a template into a new list (create only).
	TemplateID *int64 `json:"template_id"`
}

// ItemInput creates or updates an item. Times are RFC 3339 or local
// "YYYY-MM-DDTHH:MM" in the family timezone; empty clears them.
type ItemInput struct {
	Text           string  `json:"text"`
	Quantity       *string `json:"quantity"`
	AssigneeUserID *int64  `json:"assignee_user_id"`
	DueAt          *string `json:"due_at"`
	RemindAt       *string `json:"remind_at"`
}

// TemplateInput creates or updates a template.
type TemplateInput struct {
	Title string              `json:"title"`
	Kind  string              `json:"kind"`
	Items []TemplateItemInput `json:"items"`
}

// TemplateItemInput is one entry of a template in a request.
type TemplateItemInput struct {
	Text     string  `json:"text"`
	Quantity *string `json:"quantity"`
}

// Summary feeds the dashboard tile.
type Summary struct {
	Pinned  []PinnedList `json:"pinned"`
	MyTodos []MyTodo     `json:"my_todos"`
}

// PinnedList is a pinned list with its number of open items.
type PinnedList struct {
	ID        int64  `db:"id" json:"id"`
	Title     string `db:"title" json:"title"`
	Kind      string `db:"kind" json:"kind"`
	OpenCount int    `db:"open_count" json:"open_count"`
}

// MyTodo is an open item assigned to the current user.
type MyTodo struct {
	ItemID    int64      `db:"item_id" json:"item_id"`
	ListID    int64      `db:"list_id" json:"list_id"`
	ListTitle string     `db:"list_title" json:"list_title"`
	Text      string     `db:"text" json:"text"`
	DueAt     *time.Time `db:"due_at" json:"due_at"`
}

// PublicView is what a share link shows: no user data.
type PublicView struct {
	Title string       `json:"title"`
	Kind  string       `json:"kind"`
	Items []PublicItem `json:"items"`
}

// PublicItem is one item in the public view.
type PublicItem struct {
	ID       int64   `db:"id" json:"id"`
	Text     string  `db:"text" json:"text"`
	Quantity *string `db:"quantity" json:"quantity"`
	Done     bool    `db:"done" json:"done"`
}
