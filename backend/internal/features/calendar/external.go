package calendar

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/services"

	"github.com/jmoiron/sqlx"
)

const (
	maxICSBytes   = 5 << 20
	fetchTimeout  = 10 * time.Second
	maxURLLength  = 2000
	maxRedirects  = 5
	maxCalendars  = 20
	externalLimit = 120 // characters of a stored error
)

var (
	errNotFound  = sql.ErrNoRows
	errBlockedIP = errors.New("address not allowed")
	// errOwnerNotMember: the subscriber left the family or was deactivated.
	errOwnerNotMember = errors.New("calendar owner is no longer a member of this family")
	blockedPrefix     = mustPrefixes(
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15",
		"198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "64:ff9b::/96", "64:ff9b:1::/48", "2001:db8::/32",
	)
)

func mustPrefixes(list ...string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(list))
	for _, s := range list {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}

// isBlockedIP reports addresses an external calendar must not point to: loopback,
// private, link-local, multicast, unspecified and other special-purpose ranges.
func isBlockedIP(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() ||
		addr.IsInterfaceLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return true
	}
	for _, p := range blockedPrefix {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// GuardedClient returns an HTTP client for external calendars: https only, no proxy,
// 10 s timeout, and every connection (also after redirects and DNS changes) is checked
// against isBlockedIP at dial time.
func GuardedClient() *http.Client {
	dialer := &net.Dialer{
		Timeout: fetchTimeout,
		Control: func(network, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return errBlockedIP
			}
			ip := net.ParseIP(host)
			if ip == nil || isBlockedIP(ip) {
				return errBlockedIP
			}
			return nil
		},
	}
	transport := &http.Transport{
		Proxy:                  nil,
		DialContext:            dialer.DialContext,
		TLSHandshakeTimeout:    fetchTimeout,
		ResponseHeaderTimeout:  fetchTimeout,
		MaxResponseHeaderBytes: 64 << 10,
		ForceAttemptHTTP2:      true,
	}
	return &http.Client{
		Timeout:   fetchTimeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("too many redirects")
			}
			if req.URL.Scheme != "https" {
				return errors.New("redirect to a non-https URL")
			}
			return nil
		},
	}
}

// CheckExternalURL validates a calendar URL: https (webcal:// is read as https), a host
// name, and every resolved address must be public.
func CheckExternalURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > maxURLLength {
		return "", httpx.Invalid("invalid URL")
	}
	if strings.HasPrefix(strings.ToLower(raw), "webcal://") {
		raw = "https://" + raw[len("webcal://"):]
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" {
		return "", httpx.Invalid("invalid URL")
	}
	if u.Scheme != "https" {
		return "", httpx.Invalid("only https URLs are allowed")
	}
	host := u.Hostname()
	var ips []net.IP
	if ip := net.ParseIP(host); ip != nil {
		ips = []net.IP{ip}
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil || len(addrs) == 0 {
			return "", httpx.Invalid("host not found")
		}
		for _, a := range addrs {
			ips = append(ips, a.IP)
		}
	}
	for _, ip := range ips {
		if isBlockedIP(ip) {
			return "", httpx.Invalid("this address is not allowed")
		}
	}
	return u.String(), nil
}

// ExternalInput creates an external calendar.
type ExternalInput struct {
	Name       string  `json:"name"`
	URL        string  `json:"url"`
	Color      *string `json:"color"`
	Visibility string  `json:"visibility"`
}

const externalColumns = `c.id, c.family_id, c.user_id, COALESCE(NULLIF(u.display_name, ''), u.email, '') AS owner_name, c.name, c.url,
	c.color, c.visibility, c.etag, c.last_sync_at, c.last_error, c.created_at,
	(SELECT COUNT(*) FROM events e WHERE e.external_calendar_id = c.id) AS event_count`

// visibleCalendars hides private calendars of other members.
const visibleCalendars = `c.family_id = ? AND (c.visibility = 'family' OR c.user_id = ?)`

func (s *Service) getExternal(scope services.AccessScope, id int64) (*ExternalCalendar, error) {
	var c ExternalCalendar
	err := s.DB.Get(&c, `SELECT `+externalColumns+` FROM external_calendars c LEFT JOIN users u ON u.id = c.user_id
		WHERE c.id = ? AND `+visibleCalendars, id, scope.FamilyID, scope.UserID)
	if err != nil {
		return nil, err
	}
	if c.UserID != scope.UserID {
		c.URL = "" // may contain a private token
	}
	return &c, nil
}

// ListExternal returns the external calendars visible to the member.
func (s *Service) ListExternal(scope services.AccessScope) ([]ExternalCalendar, error) {
	if err := scope.Require(services.CapCalendarRead); err != nil {
		return nil, err
	}
	out := []ExternalCalendar{}
	if err := s.DB.Select(&out, `SELECT `+externalColumns+` FROM external_calendars c LEFT JOIN users u ON u.id = c.user_id
		WHERE `+visibleCalendars+` ORDER BY c.name, c.id`, scope.FamilyID, scope.UserID); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].UserID != scope.UserID {
			out[i].URL = ""
		}
	}
	return out, nil
}

// CreateExternal subscribes to an external calendar and runs the first sync. A failing
// first sync is stored in last_error; the calendar is kept.
func (s *Service) CreateExternal(ctx context.Context, scope services.AccessScope, in ExternalInput) (*ExternalCalendar, error) {
	if err := scope.Require(services.CapCalendarWrite); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > 120 {
		return nil, httpx.Invalid("name is required (max. 120 characters)")
	}
	check := s.CheckURL
	if check == nil {
		check = CheckExternalURL
	}
	u, err := check(in.URL)
	if err != nil {
		return nil, err
	}
	color := trimPtr(in.Color, 20)
	if color != nil && !colorPattern.MatchString(*color) {
		return nil, httpx.Invalid("color must be #rrggbb")
	}
	vis := "family"
	if in.Visibility == "private" {
		vis = "private"
	} else if in.Visibility != "" && in.Visibility != "family" {
		return nil, httpx.Invalid("invalid visibility")
	}
	var n int
	// Only calendars that still sync count toward the limit (owner active and a member).
	if err := s.DB.Get(&n, `SELECT COUNT(*) FROM external_calendars c
		JOIN family_members fm ON fm.family_id = c.family_id AND fm.user_id = c.user_id
		JOIN users u ON u.id = c.user_id AND u.active = TRUE
		WHERE c.family_id = ?`, scope.FamilyID); err != nil {
		return nil, err
	}
	if n >= maxCalendars {
		return nil, httpx.Invalid("too many external calendars")
	}
	res, err := s.DB.Exec(`INSERT INTO external_calendars (family_id, user_id, name, url, color, visibility, created_at) VALUES (?, ?, ?, ?, ?, ?, UTC_TIMESTAMP())`,
		scope.FamilyID, scope.UserID, name, u, color, vis)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	if err := s.syncExternal(ctx, id); err != nil {
		log.Printf("calendar: external calendar %d: %v", id, err)
	}
	return s.getExternal(scope, id)
}

// SyncExternalNow refreshes one calendar on request.
func (s *Service) SyncExternalNow(ctx context.Context, scope services.AccessScope, id int64) (*ExternalCalendar, error) {
	if err := scope.Require(services.CapCalendarWrite); err != nil {
		return nil, err
	}
	if _, err := s.getExternal(scope, id); err != nil {
		return nil, err
	}
	if err := s.syncExternal(ctx, id); err != nil {
		log.Printf("calendar: external calendar %d: %v", id, err)
	}
	return s.getExternal(scope, id)
}

// DeleteExternal removes a calendar and its events. The owner or owner/parent may delete.
func (s *Service) DeleteExternal(scope services.AccessScope, id int64) error {
	if err := scope.Require(services.CapCalendarWrite); err != nil {
		return err
	}
	c, err := s.getExternal(scope, id)
	if err != nil {
		return err
	}
	if c.UserID != scope.UserID && !scope.CanEditOthers() {
		return services.ErrPermission
	}
	_, err = s.DB.Exec(`DELETE FROM external_calendars WHERE id = ? AND family_id = ?`, id, scope.FamilyID)
	return err
}

// SyncAllExternal refreshes every external calendar (scheduler job).
func (s *Service) SyncAllExternal(ctx context.Context, _ time.Time) error {
	var ids []int64
	// Only calendars whose owner is still an active member of the family: a departed
	// member's personal calendar must not keep feeding the old family.
	if err := s.DB.SelectContext(ctx, &ids, `SELECT c.id FROM external_calendars c
		JOIN family_members fm ON fm.family_id = c.family_id AND fm.user_id = c.user_id
		JOIN users u ON u.id = c.user_id AND u.active = TRUE
		ORDER BY c.last_sync_at, c.id`); err != nil {
		return err
	}
	failed := 0
	for _, id := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := s.syncExternal(ctx, id); err != nil {
			failed++
			log.Printf("calendar: external calendar %d: %v", id, err)
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d external calendars failed", failed, len(ids))
	}
	return nil
}

func externalRef(calID int64, uid string) string {
	sum := sha256.Sum256([]byte(uid))
	return fmt.Sprintf("external:%d:%s", calID, hex.EncodeToString(sum[:20]))
}

// syncExternal downloads a calendar and upserts its events (source external). Errors
// are stored in last_error.
func (s *Service) syncExternal(ctx context.Context, id int64) error {
	var cal struct {
		ID         int64   `db:"id"`
		FamilyID   int64   `db:"family_id"`
		UserID     int64   `db:"user_id"`
		URL        string  `db:"url"`
		Color      *string `db:"color"`
		Visibility string  `db:"visibility"`
		ETag       *string `db:"etag"`
		Timezone   string  `db:"timezone"`
	}
	if err := s.DB.GetContext(ctx, &cal, `SELECT c.id, c.family_id, c.user_id, c.url, c.color, c.visibility, c.etag, f.timezone
		FROM external_calendars c JOIN families f ON f.id = c.family_id WHERE c.id = ?`, id); err != nil {
		return err
	}
	// The owner must still be an active member of the family before every fetch;
	// otherwise the subscription would keep importing a departed member's calendar.
	var member bool
	if err := s.DB.GetContext(ctx, &member, `SELECT EXISTS(SELECT 1 FROM family_members fm
		JOIN users u ON u.id = fm.user_id AND u.active = TRUE
		WHERE fm.family_id = ? AND fm.user_id = ?)`, cal.FamilyID, cal.UserID); err != nil {
		return err
	}
	if !member {
		_, _ = s.DB.ExecContext(ctx, `UPDATE external_calendars SET last_error = ?, last_sync_at = UTC_TIMESTAMP() WHERE id = ?`,
			errOwnerNotMember.Error(), id)
		return errOwnerNotMember
	}
	// A feed without ETag gets a local revision ("local:<token>"), so the version
	// check in storeExternal also stops an older download from overwriting a
	// newer one. A local revision is never sent as If-None-Match.
	requestTag := cal.ETag
	if requestTag != nil && strings.HasPrefix(*requestTag, localRevisionPrefix) {
		requestTag = nil
	}
	data, etag, notModified, err := s.download(ctx, cal.URL, requestTag)
	if err == nil && !notModified && etag == nil {
		var token string
		if token, err = newToken(); err == nil {
			revision := localRevisionPrefix + token
			etag = &revision
		}
	}
	if err == nil && !notModified {
		loc, lerr := time.LoadLocation(cal.Timezone)
		if lerr != nil {
			loc = time.UTC
		}
		err = s.storeExternal(cal.ID, cal.FamilyID, cal.UserID, cal.Color, cal.Visibility, data, loc, cal.ETag, etag)
	}
	if err != nil {
		// url.Error contains the calendar URL (often with a secret token); keep only the cause.
		cause := err
		var ue *url.Error
		if errors.As(err, &ue) {
			cause = ue.Err
		}
		msg := truncate(cause.Error(), externalLimit)
		_, _ = s.DB.Exec(`UPDATE external_calendars SET last_error = ?, last_sync_at = UTC_TIMESTAMP() WHERE id = ?`, msg, id)
		return cause // without the URL, so logs never contain calendar tokens
	}
	if !notModified {
		return nil // storeExternal stored the new ETag with the events.
	}
	// Only if no other refresh stored a newer version in the meantime.
	_, err = s.DB.ExecContext(ctx, `UPDATE external_calendars SET last_error = NULL, last_sync_at = UTC_TIMESTAMP()
		WHERE id = ? AND BINARY etag <=> BINARY ?`, id, cal.ETag)
	return err
}

// localRevisionPrefix marks a stored revision created locally for a feed without
// ETag. Server ETags are quoted, so they never start with it.
const localRevisionPrefix = "local:"

func (s *Service) download(ctx context.Context, rawURL string, etag *string) ([]byte, *string, bool, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" {
		return nil, nil, false, errors.New("only https URLs are allowed")
	}
	client := s.Fetch
	if client == nil {
		client = GuardedClient()
	}
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, nil, false, err
	}
	req.Header.Set("Accept", "text/calendar, */*;q=0.5")
	req.Header.Set("User-Agent", "FamilyJournal-Calendar/1.0")
	if etag != nil && *etag != "" {
		req.Header.Set("If-None-Match", *etag)
	}
	res, err := client.Do(req)
	if err != nil {
		if errors.Is(err, errBlockedIP) {
			return nil, nil, false, errBlockedIP
		}
		return nil, nil, false, fmt.Errorf("download failed: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotModified {
		return nil, nil, true, nil
	}
	if res.StatusCode != http.StatusOK {
		return nil, nil, false, fmt.Errorf("download failed: status %d", res.StatusCode)
	}
	if res.ContentLength > maxICSBytes {
		return nil, nil, false, errors.New("calendar is larger than 5 MB")
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxICSBytes+1))
	if err != nil {
		return nil, nil, false, fmt.Errorf("download failed: %w", err)
	}
	if len(data) > maxICSBytes {
		return nil, nil, false, errors.New("calendar is larger than 5 MB")
	}
	var newTag *string
	if t := strings.TrimSpace(res.Header.Get("ETag")); t != "" && len(t) <= 255 {
		newTag = &t
	}
	return data, newTag, false, nil
}

// storeExternal replaces the events of a calendar with the parsed file content and
// stores the new ETag. Events keep their IDs when their UID stays the same. With the
// calendar row locked it stores only if the ETag is still the one the download started
// from (a concurrent refresh may have stored a newer version) and the owner is still
// an active member (they may have left during the download). The file is parsed in
// the family's current timezone.
func (s *Service) storeExternal(calID, familyID, owner int64, color *string, visibility string, data []byte, loc *time.Location, previousTag, newTag *string) error {
	events, _, err := parseICS(data, loc)
	if err != nil {
		return err
	}
	return s.inTx(func(tx *sqlx.Tx) error {
		// The family row lock (taken first, as UpdateFamily does) keeps a timezone
		// change from running in between; if the timezone changed during the
		// download, parse again so all-day and floating times use the new zone.
		var timezone string
		if err := tx.Get(&timezone, `SELECT timezone FROM families WHERE id = ? FOR SHARE`, familyID); err != nil {
			return err
		}
		if timezone != loc.String() {
			currentLoc, err := time.LoadLocation(timezone)
			if err != nil {
				currentLoc = time.UTC
			}
			if events, _, err = parseICS(data, currentLoc); err != nil {
				return err
			}
		}
		var current bool
		if err := tx.Get(&current, `SELECT BINARY etag <=> BINARY ? FROM external_calendars WHERE id = ? FOR UPDATE`, previousTag, calID); err != nil {
			return err
		}
		if !current {
			return nil // Another refresh already replaced this version.
		}
		var member int
		if err := tx.Get(&member, `SELECT 1 FROM family_members fm
			JOIN users u ON u.id = fm.user_id AND u.active = TRUE
			WHERE fm.family_id = ? AND fm.user_id = ? FOR SHARE`, familyID, owner); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return errOwnerNotMember
			}
			return err
		}
		if _, err := tx.Exec(`UPDATE external_calendars SET etag = ?, last_error = NULL, last_sync_at = UTC_TIMESTAMP() WHERE id = ?`, newTag, calID); err != nil {
			return err
		}
		var existing []struct {
			ID  int64  `db:"id"`
			Ref string `db:"source_ref"`
		}
		if err := tx.Select(&existing, `SELECT id, source_ref FROM events WHERE external_calendar_id = ? AND family_id = ?`, calID, familyID); err != nil {
			return err
		}
		byRef := map[string]int64{}
		for _, e := range existing {
			byRef[e.Ref] = e.ID
		}
		keep := map[int64]bool{}
		for i, ev := range events {
			uid := ev.UID
			if uid == "" {
				uid = fmt.Sprintf("no-uid-%d-%s", i, ev.Data.Start.Format(icsUTC))
			}
			ref := externalRef(calID, uid)
			ev.Data.Color = color
			// A private calendar makes all its events private; CLASS:PRIVATE events stay private.
			if visibility == "private" {
				ev.Data.Visibility = "private"
			}
			ev.Data.Category = nil
			if id, ok := byRef[ref]; ok && !keep[id] {
				d := ev.Data
				if _, err := tx.Exec(`UPDATE events SET title = ?, description = ?, location = ?, starts_at = ?, ends_at = ?, all_day = ?, rrule = ?,
						rrule_tz = ?, color = ?, visibility = ?, updated_at = UTC_TIMESTAMP() WHERE id = ?`,
					d.Title, d.Description, d.Location, d.Start.UTC(), d.End.UTC(), d.AllDay, d.RRule, seriesZone(&d), d.Color, d.Visibility, id); err != nil {
					return err
				}
				if _, err := tx.Exec(`DELETE FROM event_exceptions WHERE event_id = ?`, id); err != nil {
					return err
				}
				if err := insertExceptions(tx, id, ev.Exceptions); err != nil {
					return err
				}
				keep[id] = true
				continue
			}
			id, err := insertImported(tx, familyID, ev, SourceExternal, &ref, &calID, owner)
			if err != nil {
				return err
			}
			keep[id] = true
		}
		for _, e := range existing {
			if !keep[e.ID] {
				if _, err := tx.Exec(`DELETE FROM events WHERE id = ?`, e.ID); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
