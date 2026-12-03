package discussions

import "time"

// Topics of a discussion.
var Topics = []string{"school", "health", "holidays", "money", "other"}

// Statuses of a discussion.
const (
	StatusOpen   = "open"
	StatusClosed = "closed"
)

// Message kinds: normal messages and the status events of a thread.
const (
	KindMessage  = "message"
	KindClosed   = "closed"
	KindReopened = "reopened"
)

// Discussion is one thread with its list data.
type Discussion struct {
	ID            int64         `db:"id" json:"id"`
	FamilyID      int64         `db:"family_id" json:"-"`
	Title         string        `db:"title" json:"title"`
	Topic         string        `db:"topic" json:"topic"`
	Status        string        `db:"status" json:"status"`
	ResultNote    *string       `db:"result_note" json:"result_note"`
	PersonID      *int64        `db:"person_id" json:"person_id"`
	PersonName    *string       `db:"person_name" json:"person_name"`
	RelatedType   *string       `db:"related_type" json:"related_type"`
	RelatedID     *int64        `db:"related_id" json:"related_id"`
	CreatedBy     *int64        `db:"created_by" json:"created_by"`
	ClosedBy      *int64        `db:"closed_by" json:"closed_by"`
	ClosedAt      *time.Time    `db:"closed_at" json:"closed_at"`
	LastMessageAt *time.Time    `db:"last_message_at" json:"last_message_at"`
	CreatedAt     time.Time     `db:"created_at" json:"created_at"`
	UpdatedAt     time.Time     `db:"updated_at" json:"updated_at"`
	MessageCount  int           `db:"message_count" json:"message_count"`
	Unread        int           `db:"unread" json:"unread"`
	Participants  []Participant `db:"-" json:"participants"`
}

// Participant is a member who takes part in a discussion.
type Participant struct {
	DiscussionID int64   `db:"discussion_id" json:"-"`
	UserID       int64   `db:"user_id" json:"user_id"`
	Email        string  `db:"email" json:"email"`
	DisplayName  *string `db:"display_name" json:"display_name"`
}

// Name returns the display name or the email address.
func (p Participant) Name() string {
	if p.DisplayName != nil && *p.DisplayName != "" {
		return *p.DisplayName
	}
	return p.Email
}

// Message is one entry of a thread.
type Message struct {
	ID           int64     `db:"id" json:"id"`
	DiscussionID int64     `db:"discussion_id" json:"discussion_id"`
	UserID       *int64    `db:"user_id" json:"user_id"`
	Kind         string    `db:"kind" json:"kind"`
	Text         string    `db:"text" json:"text"`
	CreatedAt    time.Time `db:"created_at" json:"created_at"`
	AuthorEmail  *string   `db:"author_email" json:"-"`
	AuthorName   *string   `db:"author_display_name" json:"-"`
	Author       string    `db:"-" json:"author"`
}

func (m *Message) hydrate() {
	switch {
	case m.AuthorName != nil && *m.AuthorName != "":
		m.Author = *m.AuthorName
	case m.AuthorEmail != nil:
		m.Author = *m.AuthorEmail
	}
}

// Detail is a discussion with all messages.
type Detail struct {
	Discussion
	Messages []Message `json:"messages"`
	// CanManage reports whether the member may close, reopen and change participants.
	CanManage bool `json:"can_manage"`
	// CanPost reports whether the member may write messages.
	CanPost bool `json:"can_post"`
}

// SummaryItem is one open discussion on the dashboard.
type SummaryItem struct {
	ID            int64      `db:"id" json:"id"`
	Title         string     `db:"title" json:"title"`
	Topic         string     `db:"topic" json:"topic"`
	LastMessageAt *time.Time `db:"last_message_at" json:"last_message_at"`
	Unread        int        `db:"unread" json:"unread"`
}

// Summary lists open discussions with unread counts for the dashboard.
type Summary struct {
	Open        int           `json:"open"`
	UnreadTotal int           `json:"unread_total"`
	Items       []SummaryItem `json:"items"`
}

// CreateInput is the body of POST /discussions.
type CreateInput struct {
	Title          string  `json:"title"`
	Topic          string  `json:"topic"`
	PersonID       *int64  `json:"person_id"`
	RelatedType    *string `json:"related_type"`
	RelatedID      *int64  `json:"related_id"`
	ParticipantIDs []int64 `json:"participant_ids"`
	// Message is an optional first message.
	Message string `json:"message"`
}
