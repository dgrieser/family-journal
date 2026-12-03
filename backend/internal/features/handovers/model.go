package handovers

import "time"

// Handover is one planned or completed handover of a child.
type Handover struct {
	ID              int64      `db:"id" json:"id"`
	FamilyID        int64      `db:"family_id" json:"-"`
	PersonID        *int64     `db:"person_id" json:"person_id"`
	PersonName      *string    `db:"person_name" json:"person_name"`
	FromUserID      *int64     `db:"from_user_id" json:"from_user_id"`
	FromName        *string    `db:"from_name" json:"from_name"`
	ToUserID        *int64     `db:"to_user_id" json:"to_user_id"`
	ToName          *string    `db:"to_name" json:"to_name"`
	ScheduledAt     time.Time  `db:"scheduled_at" json:"scheduled_at"`
	Location        *string    `db:"location" json:"location"`
	EventID         *int64     `db:"event_id" json:"event_id"`
	Status          string     `db:"status" json:"status"`
	Sleep           *string    `db:"sleep" json:"sleep"`
	Health          *string    `db:"health" json:"health"`
	Medication      *string    `db:"medication" json:"medication"`
	Homework        *string    `db:"homework" json:"homework"`
	Mood            *string    `db:"mood" json:"mood"`
	Notes           *string    `db:"notes" json:"notes"`
	DoneAt          *time.Time `db:"done_at" json:"done_at"`
	DoneByUserID    *int64     `db:"done_by_user_id" json:"done_by_user_id"`
	PostID          *int64     `db:"post_id" json:"post_id"`
	CreatedByUserID *int64     `db:"created_by_user_id" json:"created_by_user_id"`
	CreatedAt       time.Time  `db:"created_at" json:"created_at"`
	UpdatedAt       time.Time  `db:"updated_at" json:"updated_at"`
	OpenItems       int        `db:"open_items" json:"open_items"`
	TotalItems      int        `db:"total_items" json:"total_items"`
	Items           []Item     `db:"-" json:"items,omitempty"`
}

// Item is one checklist entry: something to take along or to bring back.
type Item struct {
	ID         int64  `db:"id" json:"id"`
	HandoverID int64  `db:"handover_id" json:"-"`
	Text       string `db:"text" json:"text"`
	Direction  string `db:"direction" json:"direction"`
	Checked    bool   `db:"checked" json:"checked"`
	SortOrder  int    `db:"sort_order" json:"sort_order"`
}

// ItemInput is one checklist entry in a request. ID 0 adds a new entry.
type ItemInput struct {
	ID        int64  `json:"id"`
	Text      string `json:"text"`
	Direction string `json:"direction"`
	Checked   bool   `json:"checked"`
}

// Input creates or updates a handover. ScheduledAt is RFC 3339 or local
// "YYYY-MM-DDTHH:MM" in the family timezone.
type Input struct {
	PersonID      *int64      `json:"person_id"`
	FromUserID    *int64      `json:"from_user_id"`
	ToUserID      *int64      `json:"to_user_id"`
	ScheduledAt   string      `json:"scheduled_at"`
	Location      *string     `json:"location"`
	Sleep         *string     `json:"sleep"`
	Health        *string     `json:"health"`
	Medication    *string     `json:"medication"`
	Homework      *string     `json:"homework"`
	Mood          *string     `json:"mood"`
	Notes         *string     `json:"notes"`
	AddToCalendar bool        `json:"add_to_calendar"`
	TemplateID    *int64      `json:"template_id"`
	Items         []ItemInput `json:"items"`
}

// Settings are the per-user handover preferences.
type Settings struct {
	RemindHours int `db:"remind_hours" json:"remind_hours"`
}
