package campaigns

import (
	"time"

	"familyjournal/backend/internal/services"
)

// QueueItem is one entry of the call queue.
type QueueItem struct {
	EntryID          int64           `json:"entry_id"`
	CampaignID       int64           `json:"campaign_id"`
	CampaignTitle    string          `json:"campaign_title"`
	Group            string          `json:"group"`
	Due              bool            `json:"due"`
	Status           string          `json:"status"`
	Priority         int             `json:"priority"`
	NextActionAt     *time.Time      `json:"next_action_at"`
	ReachableNow     *bool           `json:"reachable_now"`
	WindowCloses     *time.Time      `json:"window_closes"`
	NextWindow       *time.Time      `json:"next_window"`
	HoursToday       []string        `json:"hours_today"`
	Attempts         int             `json:"attempts"`
	LastAttempt      *AttemptSummary `json:"last_attempt"`
	Note             string          `json:"note"`
	WaitlistPosition *int            `json:"waitlist_position"`
	WaitlistEstimate string          `json:"waitlist_estimate"`
	Contact          *Contact        `json:"contact"`
}

// buildQueue orders entries and returns the queue items.
func buildQueue(entries []Entry, titles map[int64]string, now time.Time, loc *time.Location) []QueueItem {
	inputs := make([]QueueInput, 0, len(entries))
	byID := map[int64]*Entry{}
	for i := range entries {
		e := &entries[i]
		byID[e.ID] = e
		in := QueueInput{EntryID: e.ID, Status: e.Status, Priority: e.Priority, SortOrder: e.SortOrder, NextActionAt: e.NextActionAt, Attempts: e.Attempts}
		if e.LastAttempt != nil {
			t := e.LastAttempt.OccurredAt
			in.LastAttemptAt = &t
		}
		if e.Contact != nil {
			in.Hours = e.Contact.Hours
		}
		inputs = append(inputs, in)
	}
	placements := OrderQueue(inputs, now, loc)
	out := make([]QueueItem, 0, len(placements))
	for _, p := range placements {
		e := byID[p.EntryID]
		out = append(out, QueueItem{
			EntryID: e.ID, CampaignID: e.CampaignID, CampaignTitle: titles[e.CampaignID], Group: p.Group, Due: p.Due,
			Status: e.Status, Priority: e.Priority, NextActionAt: e.NextActionAt, ReachableNow: p.ReachableNow,
			WindowCloses: p.WindowCloses, NextWindow: p.NextWindow, HoursToday: p.HoursToday, Attempts: e.Attempts,
			LastAttempt: e.LastAttempt, Note: e.Note, WaitlistPosition: e.WaitlistPosition, WaitlistEstimate: e.WaitlistEstimate,
			Contact: e.Contact,
		})
	}
	return out
}

// Queue returns the call queue of one campaign (all groups).
func (s *Service) Queue(scope services.AccessScope, campaignID int64) ([]QueueItem, error) {
	if err := scope.Require(services.CapCampaignsRead); err != nil {
		return nil, err
	}
	c, err := s.campaign(scope.FamilyID, campaignID)
	if err != nil {
		return nil, err
	}
	entries, err := s.entries(scope.FamilyID, campaignID)
	if err != nil {
		return nil, err
	}
	return buildQueue(entries, map[int64]string{c.ID: c.Title}, s.now(), scope.Location()), nil
}

// CrossQueue returns the due and reachable-now entries of all active campaigns of the
// family (for the dashboard), due first.
func (s *Service) CrossQueue(scope services.AccessScope) ([]QueueItem, error) {
	if err := scope.Require(services.CapCampaignsRead); err != nil {
		return nil, err
	}
	var camps []Campaign
	if err := s.DB.Select(&camps, `SELECT `+campaignCols+campaignFrom+` WHERE k.family_id = ? AND k.status = 'active'`, scope.FamilyID); err != nil {
		return nil, err
	}
	out := []QueueItem{}
	if len(camps) == 0 {
		return out, nil
	}
	titles := map[int64]string{}
	for _, c := range camps {
		titles[c.ID] = c.Title
	}
	var entries []Entry
	if err := s.DB.Select(&entries, `SELECT `+entryCols+` FROM campaign_entries e JOIN campaigns k ON k.id = e.campaign_id
		WHERE e.family_id = ? AND k.status = 'active' AND e.status IN ('open','no_answer','callback','awaiting_reply','waitlist')`, scope.FamilyID); err != nil {
		return nil, err
	}
	if err := s.enrichEntries(scope.FamilyID, entries); err != nil {
		return nil, err
	}
	for _, it := range buildQueue(entries, titles, s.now(), scope.Location()) {
		if it.Group == GroupDue || it.Group == GroupReachable {
			out = append(out, it)
		}
	}
	return out, nil
}
