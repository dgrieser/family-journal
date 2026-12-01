package campaigns

import (
	"bytes"
	"encoding/json"
	"time"
)

// Contact kinds.
var contactKinds = []string{"practice", "doctor", "clinic", "therapist", "authority", "school", "other"}

// Campaign status values.
const (
	CampaignActive    = "active"
	CampaignPaused    = "paused"
	CampaignDone      = "done"
	CampaignCancelled = "cancelled"
)

var campaignStatuses = []string{CampaignActive, CampaignPaused, CampaignDone, CampaignCancelled}

// Entry status values (plan section 7.2).
const (
	StatusOpen          = "open"
	StatusNoAnswer      = "no_answer"
	StatusCallback      = "callback"
	StatusAwaitingReply = "awaiting_reply"
	StatusWaitlist      = "waitlist"
	StatusAppointment   = "appointment"
	StatusDeclined      = "declined"
	StatusNotSuitable   = "not_suitable"
)

var entryStatuses = []string{StatusOpen, StatusNoAnswer, StatusCallback, StatusAwaitingReply, StatusWaitlist, StatusAppointment, StatusDeclined, StatusNotSuitable}

// Attempt channels, directions and outcomes (plan section 7.3).
var (
	channels   = []string{"phone", "email", "letter", "fax", "web_form", "in_person", "other"}
	directions = []string{"outbound", "inbound"}
	outcomes   = []string{"reached", "no_answer", "busy", "voicemail_left", "line_closed", "wrong_number", "sent", "reply_received", "bounced"}
)

// Appointment kinds.
var appointmentKinds = []string{"first_consultation", "diagnostics", "follow_up", "other"}

func oneOf(v string, list []string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// Phone is one phone number of a contact.
type Phone struct {
	ID        int64  `db:"id" json:"id"`
	ContactID int64  `db:"contact_id" json:"-"`
	Label     string `db:"label" json:"label"`
	Number    string `db:"number" json:"number"`
	IsPrimary bool   `db:"is_primary" json:"is_primary"`
}

// Email is one email address of a contact.
type Email struct {
	ID        int64  `db:"id" json:"id"`
	ContactID int64  `db:"contact_id" json:"-"`
	Label     string `db:"label" json:"label"`
	Email     string `db:"email" json:"email"`
}

// Hours is one time range on one weekday (1 = Monday ... 7 = Sunday), wall clock in
// the family timezone. Several rows per weekday express lunch breaks.
type Hours struct {
	ContactID int64  `db:"contact_id" json:"-"`
	Kind      string `db:"kind" json:"kind"` // phone | opening
	Weekday   int    `db:"weekday" json:"weekday"`
	Opens     string `db:"opens" json:"opens"`   // HH:MM
	Closes    string `db:"closes" json:"closes"` // HH:MM
	Note      string `db:"note" json:"note"`
}

// ContactCampaign is a campaign that uses a contact.
type ContactCampaign struct {
	ContactID   int64  `db:"contact_id" json:"-"`
	ID          int64  `db:"id" json:"id"`
	Title       string `db:"title" json:"title"`
	Status      string `db:"status" json:"status"`
	EntryID     int64  `db:"entry_id" json:"entry_id"`
	EntryStatus string `db:"entry_status" json:"entry_status"`
}

// Contact is an entry of the family contact book.
type Contact struct {
	ID           int64             `db:"id" json:"id"`
	FamilyID     int64             `db:"family_id" json:"-"`
	Kind         string            `db:"kind" json:"kind"`
	Name         string            `db:"name" json:"name"`
	Organization string            `db:"organization" json:"organization"`
	Specialty    string            `db:"specialty" json:"specialty"`
	Website      string            `db:"website" json:"website"`
	Street       string            `db:"street" json:"street"`
	PostalCode   string            `db:"postal_code" json:"postal_code"`
	City         string            `db:"city" json:"city"`
	Country      string            `db:"country" json:"country"`
	Notes        string            `db:"notes" json:"notes"`
	CreatedAt    time.Time         `db:"created_at" json:"created_at"`
	UpdatedAt    time.Time         `db:"updated_at" json:"updated_at"`
	Phones       []Phone           `db:"-" json:"phones"`
	Emails       []Email           `db:"-" json:"emails"`
	Hours        []Hours           `db:"-" json:"hours"`
	Campaigns    []ContactCampaign `db:"-" json:"campaigns"`
}

// PrimaryPhone returns the primary number, else the first one.
func (c Contact) PrimaryPhone() string {
	for _, p := range c.Phones {
		if p.IsPrimary {
			return p.Number
		}
	}
	if len(c.Phones) > 0 {
		return c.Phones[0].Number
	}
	return ""
}

// Address returns street, postal code and city on one line.
func (c Contact) Address() string {
	out := c.Street
	city := c.PostalCode
	if c.City != "" {
		if city != "" {
			city += " "
		}
		city += c.City
	}
	if city != "" {
		if out != "" {
			out += ", "
		}
		out += city
	}
	return out
}

// ContactInput is the request body for creating or updating a contact.
type ContactInput struct {
	Kind         string  `json:"kind"`
	Name         string  `json:"name"`
	Organization string  `json:"organization"`
	Specialty    string  `json:"specialty"`
	Website      string  `json:"website"`
	Street       string  `json:"street"`
	PostalCode   string  `json:"postal_code"`
	City         string  `json:"city"`
	Country      string  `json:"country"`
	Notes        string  `json:"notes"`
	Phones       []Phone `json:"phones"`
	Emails       []Email `json:"emails"`
	Hours        []Hours `json:"hours"`
}

// Campaign is one appointment search.
type Campaign struct {
	ID                int64      `db:"id" json:"id"`
	FamilyID          int64      `db:"family_id" json:"-"`
	Title             string     `db:"title" json:"title"`
	Goal              string     `db:"goal" json:"goal"`
	PersonID          *int64     `db:"person_id" json:"person_id"`
	PersonName        *string    `db:"person_name" json:"person_name"`
	Status            string     `db:"status" json:"status"`
	FollowupDaysEmail int        `db:"followup_days_email" json:"followup_days_email"`
	StartedAt         time.Time  `db:"started_at" json:"started_at"`
	ClosedAt          *time.Time `db:"closed_at" json:"closed_at"`
	ResultNote        string     `db:"result_note" json:"result_note"`
	CreatedByUserID   *int64     `db:"created_by_user_id" json:"created_by_user_id"`
	CreatedAt         time.Time  `db:"created_at" json:"created_at"`
	UpdatedAt         time.Time  `db:"updated_at" json:"updated_at"`
}

// CampaignSummary is a campaign with the numbers for the overview.
type CampaignSummary struct {
	Campaign
	Counts           map[string]int `json:"counts"`
	EntriesTotal     int            `json:"entries_total"`
	Attempts         int            `json:"attempts"`
	AppointmentCount int            `json:"appointment_count"`
	NextDueAt        *time.Time     `json:"next_due_at"`
	DueNow           int            `json:"due_now"`
}

// CampaignInput is the request body for creating or updating a campaign.
type CampaignInput struct {
	Title             string `json:"title"`
	Goal              string `json:"goal"`
	PersonID          *int64 `json:"person_id"`
	Status            string `json:"status"`
	FollowupDaysEmail int    `json:"followup_days_email"`
	ResultNote        string `json:"result_note"`
}

// AttemptSummary is the short form of the last attempt of an entry.
type AttemptSummary struct {
	OccurredAt time.Time `json:"occurred_at"`
	Channel    string    `json:"channel"`
	Outcome    string    `json:"outcome"`
	SpokenWith string    `json:"spoken_with"`
	Notes      string    `json:"notes"`
}

// Entry is a contact inside a campaign.
type Entry struct {
	ID               int64           `db:"id" json:"id"`
	FamilyID         int64           `db:"family_id" json:"-"`
	CampaignID       int64           `db:"campaign_id" json:"campaign_id"`
	ContactID        int64           `db:"contact_id" json:"contact_id"`
	Status           string          `db:"status" json:"status"`
	Priority         int             `db:"priority" json:"priority"`
	NextActionAt     *time.Time      `db:"next_action_at" json:"next_action_at"`
	WaitlistPosition *int            `db:"waitlist_position" json:"waitlist_position"`
	WaitlistEstimate string          `db:"waitlist_estimate" json:"waitlist_estimate"`
	Note             string          `db:"note" json:"note"`
	SortOrder        int             `db:"sort_order" json:"sort_order"`
	CreatedAt        time.Time       `db:"created_at" json:"created_at"`
	UpdatedAt        time.Time       `db:"updated_at" json:"updated_at"`
	Attempts         int             `db:"-" json:"attempts"`
	LastAttempt      *AttemptSummary `db:"-" json:"last_attempt"`
	Contact          *Contact        `db:"-" json:"contact"`
}

// Attempt is one row of the contact protocol.
type Attempt struct {
	ID              int64      `db:"id" json:"id"`
	FamilyID        int64      `db:"family_id" json:"-"`
	EntryID         int64      `db:"entry_id" json:"entry_id"`
	OccurredAt      time.Time  `db:"occurred_at" json:"occurred_at"`
	Channel         string     `db:"channel" json:"channel"`
	Direction       string     `db:"direction" json:"direction"`
	UsedValue       string     `db:"used_value" json:"used_value"`
	Outcome         string     `db:"outcome" json:"outcome"`
	SpokenWith      string     `db:"spoken_with" json:"spoken_with"`
	DurationMinutes *int       `db:"duration_minutes" json:"duration_minutes"`
	Notes           string     `db:"notes" json:"notes"`
	NewStatus       *string    `db:"new_status" json:"new_status"`
	NextActionAt    *time.Time `db:"next_action_at" json:"next_action_at"`
	CreatedByUserID *int64     `db:"created_by_user_id" json:"created_by_user_id"`
	AuthorName      *string    `db:"author_name" json:"author_name"`
	CreatedAt       time.Time  `db:"created_at" json:"created_at"`
	UpdatedAt       time.Time  `db:"updated_at" json:"updated_at"`
	Edited          bool       `db:"-" json:"edited"`
	// Contact fields for the campaign protocol.
	ContactID        int64  `db:"contact_id" json:"contact_id"`
	ContactName      string `db:"contact_name" json:"contact_name"`
	ContactSpecialty string `db:"contact_specialty" json:"contact_specialty"`
	ContactCity      string `db:"contact_city" json:"contact_city"`
}

// markEdited sets Edited when the row changed after creation (one second tolerance).
func (a *Attempt) markEdited() {
	a.Edited = a.UpdatedAt.Sub(a.CreatedAt) > time.Second
}

// AttemptInput is the request body for logging or editing an attempt.
type AttemptInput struct {
	OccurredAt      *time.Time `json:"occurred_at"`
	Channel         string     `json:"channel"`
	Direction       string     `json:"direction"`
	UsedValue       string     `json:"used_value"`
	Outcome         string     `json:"outcome"`
	SpokenWith      string     `json:"spoken_with"`
	DurationMinutes *int       `json:"duration_minutes"`
	Notes           string     `json:"notes"`
	// NewStatus overrides the default status; empty uses the default.
	NewStatus string `json:"new_status"`
	// NextActionAt: absent = server default, null = no next action, value = override.
	NextActionAt OptTime `json:"next_action_at"`
}

// OptTime is an optional JSON time that tells "absent" from "null".
type OptTime struct {
	Set   bool
	Value *time.Time
}

// UnmarshalJSON records that the key was present.
func (o *OptTime) UnmarshalJSON(b []byte) error {
	o.Set = true
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		o.Value = nil
		return nil
	}
	var t time.Time
	if err := json.Unmarshal(b, &t); err != nil {
		return err
	}
	o.Value = &t
	return nil
}

// Appointment is an appointment found through a campaign entry. Times come from the
// linked calendar event when it still exists.
type Appointment struct {
	ID           int64      `db:"id" json:"id"`
	EntryID      int64      `db:"entry_id" json:"entry_id"`
	EventID      *int64     `db:"event_id" json:"event_id"`
	AttemptID    *int64     `db:"attempt_id" json:"attempt_id"`
	Kind         string     `db:"kind" json:"kind"`
	StartsAt     time.Time  `db:"starts_at" json:"starts_at"`
	EndsAt       time.Time  `db:"ends_at" json:"ends_at"`
	Location     string     `db:"location" json:"location"`
	Notes        string     `db:"notes" json:"notes"`
	CreatedAt    time.Time  `db:"created_at" json:"created_at"`
	EventDeleted bool       `db:"-" json:"event_deleted"`
	EventTitle   *string    `db:"event_title" json:"event_title"`
	EventStarts  *time.Time `db:"event_starts_at" json:"-"`
	EventEnds    *time.Time `db:"event_ends_at" json:"-"`
	EventLoc     *string    `db:"event_location" json:"-"`
	ContactID    int64      `db:"contact_id" json:"contact_id"`
	ContactName  string     `db:"contact_name" json:"contact_name"`
	CampaignID   int64      `db:"campaign_id" json:"campaign_id"`
}

// resolve takes times and location from the live event or marks it deleted.
func (a *Appointment) resolve() {
	if a.EventID == nil {
		a.EventDeleted = true
		return
	}
	if a.EventStarts != nil {
		a.StartsAt = *a.EventStarts
	}
	if a.EventEnds != nil {
		a.EndsAt = *a.EventEnds
	}
	if a.EventLoc != nil {
		a.Location = *a.EventLoc
	} else if a.EventStarts != nil {
		// The event exists but its location was cleared.
		a.Location = ""
	}
}

// AppointmentInput is the request body for a new appointment. Date and time are
// wall clock in the family timezone.
type AppointmentInput struct {
	Date            string `json:"date"` // YYYY-MM-DD
	Time            string `json:"time"` // HH:MM
	DurationMinutes int    `json:"duration_minutes"`
	Location        string `json:"location"`
	Kind            string `json:"kind"`
	Notes           string `json:"notes"`
	AttemptID       *int64 `json:"attempt_id"`
	// FinishCampaign sets the campaign to done with ResultNote.
	FinishCampaign bool   `json:"finish_campaign"`
	ResultNote     string `json:"result_note"`
}

// CampaignDetail is a campaign with its entries and appointments.
type CampaignDetail struct {
	CampaignSummary
	Entries      []Entry       `json:"entries"`
	Appointments []Appointment `json:"appointments"`
}

// OptInt is an optional JSON integer that tells "absent" from "null".
type OptInt struct {
	Set   bool
	Value *int
}

// UnmarshalJSON records that the key was present.
func (o *OptInt) UnmarshalJSON(b []byte) error {
	o.Set = true
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		o.Value = nil
		return nil
	}
	var v int
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	o.Value = &v
	return nil
}
