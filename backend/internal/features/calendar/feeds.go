package calendar

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/services"

	"github.com/jmoiron/sqlx"
)

// Feed windows: single events of the last year and the next two years; series that
// have occurrences in that window are exported with their rule.
const (
	feedPast   = 365 * 24 * time.Hour
	feedFuture = 2 * 365 * 24 * time.Hour
)

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func newToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (s *Service) feedURL(token string) string {
	return strings.TrimRight(s.BaseURL, "/") + "/api/v1/public/ical/" + token + ".ics"
}

// exportEvents loads the visible events that have occurrences in [from, to) and renders them.
func (s *Service) exportEvents(scope services.AccessScope, from, to time.Time, f ListFilter, includePrivate bool, name string) (string, error) {
	events, err := s.selectEvents(scope, from, to, f, includePrivate)
	if err != nil {
		return "", err
	}
	loc := scope.Location()
	var seriesIDs []int64
	for _, ev := range events {
		if ev.IsSeries() {
			seriesIDs = append(seriesIDs, ev.ID)
		}
	}
	excs, err := s.exceptionsFor(seriesIDs)
	if err != nil {
		return "", err
	}
	// Keep events with an occurrence in the window, including occurrences that an
	// exception moved into it.
	kept := events[:0]
	for _, ev := range events {
		occs, err := expandEvent(&ev, excs[ev.ID], from, to, loc)
		if err != nil {
			return "", err
		}
		if len(occs) > 0 {
			kept = append(kept, ev)
		}
	}
	return buildICS(name, kept, excs, loc, s.now()), nil
}

// Export renders the visible events of a range as an iCalendar file.
func (s *Service) Export(scope services.AccessScope, from, to time.Time, f ListFilter) (string, error) {
	if err := scope.Require(services.CapCalendarRead); err != nil {
		return "", err
	}
	if !to.After(from) {
		return "", httpx.Invalid("to must be after from")
	}
	if to.Sub(from) > 5*maxWindow {
		return "", httpx.Invalid("time range too large")
	}
	name := "Family Journal"
	if scope.Family != nil {
		name = scope.Family.Name
	}
	return s.exportEvents(scope, from, to, f, true, name)
}

// FeedInput creates a subscription feed.
type FeedInput struct {
	Name string `json:"name"`
	FeedFilter
}

func (s *Service) normalizeFilter(scope services.AccessScope, f FeedFilter) (FeedFilter, error) {
	out := FeedFilter{PersonIDs: uniqueIDs(f.PersonIDs), Categories: []string{}, IncludePrivate: f.IncludePrivate}
	if err := s.checkPersons(scope.FamilyID, out.PersonIDs); err != nil {
		return out, err
	}
	seen := map[string]bool{}
	for _, c := range f.Categories {
		c = strings.TrimSpace(c)
		if c == "" || seen[c] {
			continue
		}
		if utf8.RuneCountInString(c) > 60 {
			return out, httpx.Invalid("category is too long")
		}
		seen[c] = true
		out.Categories = append(out.Categories, c)
	}
	return out, nil
}

// CreateFeed stores a feed and returns it with its URL (shown only once).
func (s *Service) CreateFeed(scope services.AccessScope, in FeedInput) (*Feed, string, error) {
	if err := scope.Require(services.CapCalendarRead); err != nil {
		return nil, "", err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = "Kalender"
	}
	if utf8.RuneCountInString(name) > 120 {
		return nil, "", httpx.Invalid("name is too long")
	}
	filter, err := s.normalizeFilter(scope, in.FeedFilter)
	if err != nil {
		return nil, "", err
	}
	raw, err := json.Marshal(filter)
	if err != nil {
		return nil, "", err
	}
	token, err := newToken()
	if err != nil {
		return nil, "", err
	}
	res, err := s.DB.Exec(`INSERT INTO calendar_feeds (family_id, user_id, name, token_hash, filter, created_at) VALUES (?, ?, ?, ?, ?, UTC_TIMESTAMP())`,
		scope.FamilyID, scope.UserID, name, hashToken(token), string(raw))
	if err != nil {
		return nil, "", err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, "", err
	}
	feed, err := s.getFeed(scope, id)
	if err != nil {
		return nil, "", err
	}
	return feed, s.feedURL(token), nil
}

// RotateFeed replaces the token of a feed; the old URL stops working.
func (s *Service) RotateFeed(scope services.AccessScope, id int64) (*Feed, string, error) {
	feed, err := s.getFeed(scope, id)
	if err != nil {
		return nil, "", err
	}
	token, err := newToken()
	if err != nil {
		return nil, "", err
	}
	if _, err := s.DB.Exec(`UPDATE calendar_feeds SET token_hash = ?, last_used_at = NULL WHERE id = ? AND user_id = ? AND family_id = ?`,
		hashToken(token), feed.ID, scope.UserID, scope.FamilyID); err != nil {
		return nil, "", err
	}
	feed.LastUsedAt = nil
	return feed, s.feedURL(token), nil
}

const feedColumns = `id, family_id, user_id, name, token_hash, filter, last_used_at, created_at`

func decodeFeed(f *Feed) {
	_ = json.Unmarshal([]byte(f.FilterJSON), &f.Filter)
	if f.Filter.PersonIDs == nil {
		f.Filter.PersonIDs = []int64{}
	}
	if f.Filter.Categories == nil {
		f.Filter.Categories = []string{}
	}
}

func (s *Service) getFeed(scope services.AccessScope, id int64) (*Feed, error) {
	var f Feed
	if err := s.DB.Get(&f, `SELECT `+feedColumns+` FROM calendar_feeds WHERE id = ? AND user_id = ? AND family_id = ?`, id, scope.UserID, scope.FamilyID); err != nil {
		return nil, err
	}
	decodeFeed(&f)
	return &f, nil
}

// ListFeeds returns the feeds of the current user.
func (s *Service) ListFeeds(scope services.AccessScope) ([]Feed, error) {
	if err := scope.Require(services.CapCalendarRead); err != nil {
		return nil, err
	}
	out := []Feed{}
	if err := s.DB.Select(&out, `SELECT `+feedColumns+` FROM calendar_feeds WHERE user_id = ? AND family_id = ? ORDER BY created_at, id`, scope.UserID, scope.FamilyID); err != nil {
		return nil, err
	}
	for i := range out {
		decodeFeed(&out[i])
	}
	return out, nil
}

// DeleteFeed removes a feed of the current user.
func (s *Service) DeleteFeed(scope services.AccessScope, id int64) error {
	if _, err := s.getFeed(scope, id); err != nil {
		return err
	}
	_, err := s.DB.Exec(`DELETE FROM calendar_feeds WHERE id = ? AND user_id = ? AND family_id = ?`, id, scope.UserID, scope.FamilyID)
	return err
}

// FeedICS renders a feed by its token. The owner must still be an active member with
// calendar access; private events appear only if the filter includes them, and only the
// owner's own (other members' private events are never visible to them).
func (s *Service) FeedICS(token string) (string, error) {
	token = strings.TrimSuffix(strings.TrimSpace(token), ".ics")
	if len(token) < 20 || len(token) > 100 {
		return "", errNotFound
	}
	var f Feed
	if err := s.DB.Get(&f, `SELECT `+feedColumns+` FROM calendar_feeds WHERE token_hash = ?`, hashToken(token)); err != nil {
		return "", errNotFound
	}
	decodeFeed(&f)
	scope, err := s.memberScope(f.UserID)
	if err != nil || scope.FamilyID != f.FamilyID || !scope.Can(services.CapCalendarRead) {
		return "", errNotFound
	}
	_, _ = s.DB.Exec(`UPDATE calendar_feeds SET last_used_at = UTC_TIMESTAMP() WHERE id = ?`, f.ID)
	now := s.now()
	return s.exportEvents(scope, now.Add(-feedPast), now.Add(feedFuture),
		ListFilter{PersonIDs: f.Filter.PersonIDs, Categories: f.Filter.Categories}, f.Filter.IncludePrivate, f.Name)
}

// insertImported stores imported events with their exceptions.
func insertImported(tx *sqlx.Tx, familyID int64, ev importedEvent, source string, sourceRef *string, externalID *int64, owner int64) (int64, error) {
	d := ev.Data
	res, err := tx.Exec(`INSERT INTO events (family_id, title, description, location, starts_at, ends_at, all_day, rrule, rrule_tz, category, color,
			visibility, source, source_ref, external_calendar_id, created_by_user_id, updated_by_user_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())`,
		familyID, d.Title, d.Description, d.Location, d.Start.UTC(), d.End.UTC(), d.AllDay, d.RRule, seriesZone(&d), d.Category, d.Color,
		d.Visibility, source, sourceRef, externalID, owner, owner)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	return id, insertExceptions(tx, id, ev.Exceptions)
}

func insertExceptions(tx *sqlx.Tx, eventID int64, excs []Exception) error {
	for _, e := range excs {
		if err := upsertException(tx, eventID, e.OriginalStart, e.Cancelled, e.Title, e.Description, e.Location, e.StartsAt, e.EndsAt); err != nil {
			return err
		}
	}
	return nil
}

// ImportResult reports an .ics upload.
type ImportResult struct {
	Imported int `json:"imported"`
	Skipped  int `json:"skipped"`
}

// Import creates manual events from an uploaded .ics file.
func (s *Service) Import(scope services.AccessScope, data []byte) (*ImportResult, error) {
	if err := scope.Require(services.CapCalendarWrite); err != nil {
		return nil, err
	}
	if len(data) > maxICSBytes {
		return nil, httpx.Invalid("file too large")
	}
	events, skipped, err := parseICS(data, scope.Location())
	if err != nil {
		return nil, httpx.Invalid("invalid calendar file")
	}
	err = s.inTx(func(tx *sqlx.Tx) error {
		for _, ev := range events {
			if _, err := insertImported(tx, scope.FamilyID, ev, SourceManual, nil, nil, scope.UserID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &ImportResult{Imported: len(events), Skipped: skipped}, nil
}
