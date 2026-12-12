package campaigns

import (
	"context"
	"fmt"
	"time"

	"familyjournal/backend/internal/notify"
	"familyjournal/backend/internal/services"
)

// followupLookback limits notifications to follow-ups that became due recently, so a
// server that was down for long does not send a flood of old reminders.
const followupLookback = 3 * 24 * time.Hour

// RunFollowups notifies every member with campaigns.write about entries whose
// next_action_at is reached (scheduler job, every five minutes). The dedupe key
// contains the entry and the due time, so each due date is announced once.
func (s *Service) RunFollowups(ctx context.Context, now time.Time) error {
	var due []struct {
		EntryID    int64     `db:"entry_id"`
		FamilyID   int64     `db:"family_id"`
		CampaignID int64     `db:"campaign_id"`
		NextAction time.Time `db:"next_action_at"`
		Status     string    `db:"status"`
		Contact    string    `db:"contact_name"`
		Title      string    `db:"title"`
	}
	err := s.DB.SelectContext(ctx, &due, `SELECT e.id AS entry_id, e.family_id, e.campaign_id, e.next_action_at, e.status, c.name AS contact_name, k.title
		FROM campaign_entries e
		JOIN campaigns k ON k.id = e.campaign_id AND k.family_id = e.family_id
		JOIN contacts c ON c.id = e.contact_id
		WHERE k.status = 'active' AND e.status IN ('open','no_answer','callback','awaiting_reply','waitlist')
		AND e.next_action_at <= ? AND e.next_action_at > ?
		ORDER BY e.family_id, e.next_action_at`, now.UTC(), now.UTC().Add(-followupLookback))
	if err != nil {
		return err
	}
	type recipient struct {
		UserID int64  `db:"user_id"`
		Role   string `db:"role"`
		Locale string `db:"locale"`
	}
	recipients := map[int64][]recipient{}
	for _, d := range due {
		list, ok := recipients[d.FamilyID]
		if !ok {
			var members []recipient
			if err := s.DB.SelectContext(ctx, &members, `SELECT fm.user_id, fm.role, u.locale FROM family_members fm JOIN users u ON u.id = fm.user_id
				WHERE fm.family_id = ? AND u.active = TRUE`, d.FamilyID); err != nil {
				return err
			}
			for _, m := range members {
				if (services.AccessScope{MemberRole: m.Role}).Can(services.CapCampaignsWrite) {
					list = append(list, m)
				}
			}
			recipients[d.FamilyID] = list
		}
		for _, r := range list {
			locale := locKey(r.Locale)
			title := map[string]string{"de": "Wiedervorlage: ", "en": "Follow-up due: "}[locale] + d.Contact
			body := d.Title + " · " + val(locale, "status."+d.Status)
			if err := s.Notify.Send(notify.Message{
				FamilyID:  d.FamilyID,
				UserIDs:   []int64{r.UserID},
				Kind:      "campaign.followup",
				Title:     title,
				Body:      body,
				Link:      fmt.Sprintf("/campaigns/%d", d.CampaignID),
				DedupeKey: fmt.Sprintf("campaign.followup:%d:%d", d.EntryID, d.NextAction.Unix()),
			}); err != nil {
				return err
			}
		}
	}
	return nil
}
