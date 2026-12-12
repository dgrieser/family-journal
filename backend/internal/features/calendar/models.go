package calendar

import (
	"sync"
	"time"

	"familyjournal/backend/internal/files"
)

// Event sources (events.source).
const (
	SourceManual   = "manual"
	SourceExternal = "external"
)

// Update and delete scopes for series.
const (
	ScopeThis      = "this"
	ScopeFollowing = "following"
	ScopeAll       = "all"
)

// Event is one row of the events table. A series has an RRULE that is expanded in the
// family timezone, starting at StartsAt.
type Event struct {
	ID                 int64     `db:"id"`
	FamilyID           int64     `db:"family_id"`
	Title              string    `db:"title"`
	Description        *string   `db:"description"`
	Location           *string   `db:"location"`
	ContactID          *int64    `db:"contact_id"`
	StartsAt           time.Time `db:"starts_at"`
	EndsAt             time.Time `db:"ends_at"`
	AllDay             bool      `db:"all_day"`
	RRule              *string   `db:"rrule"`
	RRuleTZ            *string   `db:"rrule_tz"`
	Category           *string   `db:"category"`
	Color              *string   `db:"color"`
	Visibility         string    `db:"visibility"`
	Source             string    `db:"source"`
	SourceRef          *string   `db:"source_ref"`
	ExternalCalendarID *int64    `db:"external_calendar_id"`
	CreatedBy          *int64    `db:"created_by_user_id"`
	UpdatedBy          *int64    `db:"updated_by_user_id"`
	CreatedAt          time.Time `db:"created_at"`
	UpdatedAt          time.Time `db:"updated_at"`
}

const eventColumns = `e.id, e.family_id, e.title, e.description, e.location, e.contact_id, e.starts_at, e.ends_at, e.all_day,
	e.rrule, e.rrule_tz, e.category, e.color, e.visibility, e.source, e.source_ref, e.external_calendar_id,
	e.created_by_user_id, e.updated_by_user_id, e.created_at, e.updated_at`

// zone returns the timezone in which the series repeats: its own zone (imported series
// keep the zone of their source) or else the family timezone. All-day events always use
// the family timezone.
func (e *Event) zone(family *time.Location) *time.Location {
	if e.AllDay || e.RRuleTZ == nil || *e.RRuleTZ == "" {
		return family
	}
	if loc := loadZone(*e.RRuleTZ); loc != nil {
		return loc
	}
	return family
}

var zoneCache sync.Map // name -> *time.Location

// loadZone loads and caches an IANA timezone (nil if unknown).
func loadZone(name string) *time.Location {
	if v, ok := zoneCache.Load(name); ok {
		return v.(*time.Location)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil
	}
	zoneCache.Store(name, loc)
	return loc
}

// IsSeries reports whether the event repeats.
func (e *Event) IsSeries() bool { return e.RRule != nil && *e.RRule != "" }

// Exception changes or cancels one occurrence of a series. OriginalStart is the start
// the occurrence would have without the exception.
type Exception struct {
	ID            int64      `db:"id"`
	EventID       int64      `db:"event_id"`
	OriginalStart time.Time  `db:"original_start"`
	Cancelled     bool       `db:"cancelled"`
	Title         *string    `db:"title"`
	Description   *string    `db:"description"`
	Location      *string    `db:"location"`
	StartsAt      *time.Time `db:"starts_at"`
	EndsAt        *time.Time `db:"ends_at"`
}

// Participant is a person (child or other) or a family member taking part in an event.
type Participant struct {
	EventID  int64  `db:"event_id" json:"-"`
	PersonID *int64 `db:"person_id" json:"person_id"`
	UserID   *int64 `db:"user_id" json:"user_id"`
	Name     string `db:"name" json:"name"`
}

// Confirmation is a request to a member to confirm an event.
type Confirmation struct {
	EventID     int64      `db:"event_id" json:"-"`
	UserID      int64      `db:"user_id" json:"user_id"`
	Name        string     `db:"name" json:"name"`
	Status      string     `db:"status" json:"status"`
	Comment     *string    `db:"comment" json:"comment"`
	RequestedBy *int64     `db:"requested_by_user_id" json:"requested_by"`
	CreatedAt   time.Time  `db:"created_at" json:"requested_at"`
	DecidedAt   *time.Time `db:"decided_at" json:"decided_at"`
}

// Occurrence is one (expanded) appearance of an event in the API.
type Occurrence struct {
	ID              int64          `json:"id"`
	OccurrenceStart time.Time      `json:"occurrence_start"`
	Start           time.Time      `json:"start"`
	End             time.Time      `json:"end"`
	AllDay          bool           `json:"all_day"`
	Title           string         `json:"title"`
	Description     *string        `json:"description"`
	Location        *string        `json:"location"`
	Category        *string        `json:"category"`
	Color           *string        `json:"color"`
	Visibility      string         `json:"visibility"`
	Source          string         `json:"source"`
	ContactID       *int64         `json:"contact_id"`
	RRule           *string        `json:"rrule"`
	Series          bool           `json:"series"`
	Modified        bool           `json:"modified"`
	ReadOnly        bool           `json:"read_only"`
	CanEdit         bool           `json:"can_edit"`
	Participants    []Participant  `json:"participants"`
	Confirmations   []Confirmation `json:"confirmations"`
	Reminders       []int          `json:"reminders"`
	AttachmentCount int            `json:"attachment_count"`
	CreatedBy       *int64         `json:"created_by"`
	UpdatedBy       *int64         `json:"updated_by"`
	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`
}

// EventDetail is the series master (or single event) with its attachments.
type EventDetail struct {
	Occurrence
	Attachments []files.File `json:"attachments"`
}

// PendingConfirmation is a confirmation request waiting for the current user.
type PendingConfirmation struct {
	EventID       int64     `json:"event_id"`
	Title         string    `json:"title"`
	Start         time.Time `json:"start"`
	End           time.Time `json:"end"`
	AllDay        bool      `json:"all_day"`
	Series        bool      `json:"series"`
	RequestedBy   *int64    `json:"requested_by"`
	RequestedName string    `json:"requested_by_name"`
	RequestedAt   time.Time `json:"requested_at"`
}

// EventInput is the request body of create and update. Times are RFC 3339 (absolute)
// or naive local times "YYYY-MM-DDTHH:MM[:SS]" in the family timezone; all-day events
// use "YYYY-MM-DD" with an exclusive end date.
type EventInput struct {
	Title           string  `json:"title"`
	Description     *string `json:"description"`
	Location        *string `json:"location"`
	Start           string  `json:"start"`
	End             string  `json:"end"`
	AllDay          bool    `json:"all_day"`
	RRule           string  `json:"rrule"`
	Category        *string `json:"category"`
	Color           *string `json:"color"`
	Visibility      string  `json:"visibility"`
	PersonIDs       []int64 `json:"person_ids"`
	UserIDs         []int64 `json:"user_ids"`
	Reminders       []int   `json:"reminders"`
	Scope           string  `json:"scope"`
	OccurrenceStart string  `json:"occurrence_start"`
}

// Holiday is one public or school holiday; DateTo is inclusive.
type Holiday struct {
	DateFrom string `json:"date_from"`
	DateTo   string `json:"date_to"`
	Name     string `json:"name"`
	Type     string `json:"type"`
}

// FeedFilter limits what a subscription feed contains.
type FeedFilter struct {
	PersonIDs      []int64  `json:"person_ids"`
	Categories     []string `json:"categories"`
	IncludePrivate bool     `json:"include_private"`
}

// Feed is a subscription feed of a user (the token is shown only once).
type Feed struct {
	ID         int64      `db:"id" json:"id"`
	FamilyID   int64      `db:"family_id" json:"-"`
	UserID     int64      `db:"user_id" json:"user_id"`
	Name       string     `db:"name" json:"name"`
	TokenHash  string     `db:"token_hash" json:"-"`
	FilterJSON string     `db:"filter" json:"-"`
	Filter     FeedFilter `db:"-" json:"filter"`
	LastUsedAt *time.Time `db:"last_used_at" json:"last_used_at"`
	CreatedAt  time.Time  `db:"created_at" json:"created_at"`
}

// ExternalCalendar is a subscribed iCal URL whose events are imported read-only.
type ExternalCalendar struct {
	ID         int64      `db:"id" json:"id"`
	FamilyID   int64      `db:"family_id" json:"-"`
	UserID     int64      `db:"user_id" json:"user_id"`
	OwnerName  string     `db:"owner_name" json:"owner_name"`
	Name       string     `db:"name" json:"name"`
	URL        string     `db:"url" json:"url,omitempty"`
	Color      *string    `db:"color" json:"color"`
	Visibility string     `db:"visibility" json:"visibility"`
	ETag       *string    `db:"etag" json:"-"`
	LastSyncAt *time.Time `db:"last_sync_at" json:"last_sync_at"`
	LastError  *string    `db:"last_error" json:"last_error"`
	EventCount int        `db:"event_count" json:"event_count"`
	CreatedAt  time.Time  `db:"created_at" json:"created_at"`
}
