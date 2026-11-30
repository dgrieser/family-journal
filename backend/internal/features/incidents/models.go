package incidents

import (
	"time"

	"familyjournal/backend/internal/files"
)

// Categories of an incident.
var Categories = []string{"handover", "communication", "agreement", "health", "school", "behavior", "safety", "other"}

// OwnerType is the files.owner_type of incident attachments.
const OwnerType = "incident"

// PersonRef is a person named in an incident.
type PersonRef struct {
	ID      int64  `db:"id" json:"id"`
	Name    string `db:"name" json:"name"`
	IsChild bool   `db:"is_child" json:"is_child"`
}

// Incident is one entry of the private log of its author.
type Incident struct {
	ID              int64        `db:"id" json:"id"`
	FamilyID        int64        `db:"family_id" json:"-"`
	UserID          int64        `db:"user_id" json:"-"`
	OccurredAt      time.Time    `db:"occurred_at" json:"occurred_at"`
	Location        *string      `db:"location" json:"location"`
	PersonsRaw      []byte       `db:"persons" json:"-"`
	PersonIDs       []int64      `db:"-" json:"person_ids"`
	Persons         []PersonRef  `db:"-" json:"persons"`
	Category        string       `db:"category" json:"category"`
	OriginalText    string       `db:"original_text" json:"original_text"`
	FactualText     *string      `db:"factual_text" json:"factual_text"`
	CreatedAt       time.Time    `db:"created_at" json:"created_at"`
	UpdatedAt       time.Time    `db:"updated_at" json:"updated_at"`
	AttachmentCount int          `db:"attachment_count" json:"attachment_count"`
	Attachments     []files.File `db:"-" json:"attachments,omitempty"`
}

// Input is the body of POST and PUT /incidents.
type Input struct {
	// OccurredAt is RFC 3339, or a local "YYYY-MM-DDTHH:MM" in the family timezone.
	OccurredAt   string  `json:"occurred_at"`
	Location     string  `json:"location"`
	PersonIDs    []int64 `json:"person_ids"`
	Category     string  `json:"category"`
	OriginalText string  `json:"original_text"`
	// FactualText replaces the factual version on update (nil keeps it, "" clears it).
	FactualText *string `json:"factual_text"`
}

// Filter limits the list and the export.
type Filter struct {
	From     *time.Time // inclusive, UTC
	To       *time.Time // exclusive, UTC
	PersonID int64
	Category string
	IDs      []int64
}

// FactualResult is the reply of the factualizer.
type FactualResult struct {
	Protocol          string   `json:"protocol"`
	Facts             []string `json:"facts"`
	OmittedJudgements []string `json:"omitted_judgements"`
}
