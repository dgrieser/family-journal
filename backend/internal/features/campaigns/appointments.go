package campaigns

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/services"

	"github.com/jmoiron/sqlx"
)

var appointmentKindLabels = map[string]map[string]string{
	"de": {"first_consultation": "Erstgespräch", "diagnostics": "Diagnostik", "follow_up": "Folgetermin", "other": "Termin"},
	"en": {"first_consultation": "First consultation", "diagnostics": "Diagnostics", "follow_up": "Follow-up", "other": "Appointment"},
}

func appointmentKindLabel(locale, kind string) string {
	if m, ok := appointmentKindLabels[locale]; ok {
		return m[kind]
	}
	return appointmentKindLabels["de"][kind]
}

// appointments loads appointments of the family. Live event fields are only joined when
// the caller may see the event (private calendar events show the stored values).
func (s *Service) appointments(scope services.AccessScope, where string, args ...any) ([]Appointment, error) {
	out := []Appointment{}
	q := `SELECT ca.id, ca.entry_id, ca.event_id, ca.attempt_id, ca.kind, ca.starts_at, ca.ends_at, COALESCE(ca.location,'') AS location,
		COALESCE(ca.notes,'') AS notes, ca.created_at, ev.title AS event_title, ev.starts_at AS event_starts_at, ev.ends_at AS event_ends_at,
		ev.location AS event_location, e.contact_id, c.name AS contact_name, e.campaign_id
		FROM campaign_appointments ca
		JOIN campaign_entries e ON e.id = ca.entry_id
		JOIN contacts c ON c.id = e.contact_id
		LEFT JOIN events ev ON ev.id = ca.event_id AND ev.family_id = ca.family_id
			AND (ev.visibility = 'family' OR ev.created_by_user_id = ?)
		WHERE ca.family_id = ? AND ` + where + ` ORDER BY COALESCE(ev.starts_at, ca.starts_at), ca.id`
	if err := s.DB.Select(&out, q, append([]any{scope.UserID, scope.FamilyID}, args...)...); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].resolve()
	}
	return out, nil
}

// CreateAppointment records an appointment for an entry: it creates a calendar event
// (source campaign, contact and campaign child linked), links it, sets the entry to
// appointment and optionally finishes the campaign.
func (s *Service) CreateAppointment(scope services.AccessScope, entryID int64, in AppointmentInput) (*Appointment, error) {
	if err := scope.Require(services.CapCampaignsWrite); err != nil {
		return nil, err
	}
	if err := scope.Require(services.CapCalendarWrite); err != nil {
		return nil, err
	}
	loc := scope.Location()
	start, err := time.ParseInLocation("2006-01-02 15:04", strings.TrimSpace(in.Date)+" "+strings.TrimSpace(in.Time), loc)
	if err != nil {
		return nil, httpx.Invalid("invalid date or time")
	}
	if in.DurationMinutes == 0 {
		in.DurationMinutes = 60
	}
	if in.DurationMinutes < 5 || in.DurationMinutes > 24*60 {
		return nil, httpx.Invalid("invalid duration")
	}
	if in.Kind == "" {
		in.Kind = "first_consultation"
	}
	if !oneOf(in.Kind, appointmentKinds) {
		return nil, httpx.Invalid("invalid kind")
	}
	e, c, err := s.entryContext(scope.FamilyID, entryID)
	if err != nil {
		return nil, err
	}
	if in.AttemptID != nil {
		var n int
		if err := s.DB.Get(&n, `SELECT COUNT(*) FROM contact_attempts WHERE id = ? AND entry_id = ? AND family_id = ?`, *in.AttemptID, entryID, scope.FamilyID); err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, httpx.Invalid("unknown attempt")
		}
	}
	location := clip(in.Location, 500)
	if location == "" {
		location = clip(e.Contact.Address(), 500)
	}
	notes := strings.TrimSpace(in.Notes)
	startUTC := start.UTC()
	endUTC := start.Add(time.Duration(in.DurationMinutes) * time.Minute).UTC()
	title := clip(appointmentKindLabel(scope.Locale, in.Kind)+": "+e.Contact.Name, 255)
	campaignLabel := map[string]string{"de": "Terminsuche", "en": "Appointment search"}[scope.Locale]
	if campaignLabel == "" {
		campaignLabel = "Terminsuche"
	}
	description := strings.TrimSpace(notes + "\n\n" + campaignLabel + ": " + c.Title)
	if phone := e.Contact.PrimaryPhone(); phone != "" {
		description += "\n" + phone
	}
	now := s.now()
	var apptID int64
	err = s.inTx(func(tx *sqlx.Tx) error {
		if in.AttemptID != nil {
			// A retry after a lost response sends the same attempt again: return the
			// appointment booked for it instead of creating a second one. The attempt
			// row lock serializes concurrent retries.
			var attemptID int64
			if err := tx.Get(&attemptID, `SELECT id FROM contact_attempts WHERE id = ? AND entry_id = ? AND family_id = ? FOR UPDATE`, *in.AttemptID, entryID, scope.FamilyID); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return httpx.Invalid("unknown attempt")
				}
				return err
			}
			err := tx.Get(&apptID, `SELECT id FROM campaign_appointments WHERE attempt_id = ? AND entry_id = ? AND family_id = ? ORDER BY id LIMIT 1`, attemptID, entryID, scope.FamilyID)
			if err == nil {
				return nil
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			// The client logs the attempt without a status and leaves it to the
			// booking, so a failed booking does not show the entry as booked. Same
			// rule as canChangeAttempt: others' attempts only by owners and parents.
			if _, err := tx.Exec(`UPDATE contact_attempts SET new_status = 'appointment' WHERE id = ? AND (? OR created_by_user_id = ?)`,
				attemptID, scope.CanEditOthers(), scope.UserID); err != nil {
				return err
			}
		}
		res, err := tx.Exec(`INSERT INTO events (family_id, title, description, location, contact_id, starts_at, ends_at, all_day, source, source_ref, created_by_user_id, updated_by_user_id, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, FALSE, 'campaign', ?, ?, ?, ?, ?)`,
			scope.FamilyID, title, description, nullStr(location), e.ContactID, startUTC, endUTC, fmt.Sprintf("campaign_entry:%d", entryID), scope.UserID, scope.UserID, now, now)
		if err != nil {
			return err
		}
		eventID, err := res.LastInsertId()
		if err != nil {
			return err
		}
		if c.PersonID != nil {
			if _, err := tx.Exec(`INSERT INTO event_participants (event_id, person_id) VALUES (?, ?)`, eventID, *c.PersonID); err != nil {
				return err
			}
		}
		res, err = tx.Exec(`INSERT INTO campaign_appointments (family_id, entry_id, event_id, attempt_id, kind, starts_at, ends_at, location, notes, created_by_user_id, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			scope.FamilyID, entryID, eventID, in.AttemptID, in.Kind, startUTC, endUTC, nullStr(location), nullStr(notes), scope.UserID, now)
		if err != nil {
			return err
		}
		if apptID, err = res.LastInsertId(); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE campaign_entries SET status = 'appointment', next_action_at = NULL, updated_at = ? WHERE id = ? AND family_id = ?`, now, entryID, scope.FamilyID); err != nil {
			return err
		}
		if in.FinishCampaign {
			upd := CampaignInput{Title: c.Title, Goal: c.Goal, PersonID: c.PersonID, Status: CampaignDone, FollowupDaysEmail: c.FollowupDaysEmail, ResultNote: strings.TrimSpace(in.ResultNote)}
			if upd.ResultNote == "" {
				upd.ResultNote = c.ResultNote
			}
			return s.setCampaign(tx, scope, c, upd)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	list, err := s.appointments(scope, `ca.id = ?`, apptID)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, sql.ErrNoRows
	}
	return &list[0], nil
}

// DeleteAppointment removes the link and the calendar event created for it. The entry
// status stays as it is.
func (s *Service) DeleteAppointment(scope services.AccessScope, id int64) error {
	if err := scope.Require(services.CapCampaignsWrite); err != nil {
		return err
	}
	list, err := s.appointments(scope, `ca.id = ?`, id)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return sql.ErrNoRows
	}
	a := list[0]
	if a.EventID != nil {
		if err := scope.Require(services.CapCalendarWrite); err != nil {
			return err
		}
		// Same rule as editing in the calendar: private events only by their creator,
		// others' events only by owners and parents.
		var ev struct {
			Visibility string `db:"visibility"`
			CreatedBy  *int64 `db:"created_by_user_id"`
		}
		err := s.DB.Get(&ev, `SELECT visibility, created_by_user_id FROM events WHERE id = ? AND family_id = ?`, *a.EventID, scope.FamilyID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil {
			own := ev.CreatedBy != nil && *ev.CreatedBy == scope.UserID
			if (ev.Visibility == "private" && !own) || (!own && !scope.CanEditOthers()) {
				return services.ErrPermission
			}
		}
	}
	return s.inTx(func(tx *sqlx.Tx) error {
		if _, err := tx.Exec(`DELETE FROM campaign_appointments WHERE id = ? AND family_id = ?`, id, scope.FamilyID); err != nil {
			return err
		}
		if a.EventID != nil {
			_, err := tx.Exec(`DELETE FROM events WHERE id = ? AND family_id = ? AND source = 'campaign'`, *a.EventID, scope.FamilyID)
			return err
		}
		return nil
	})
}
