package calendar

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/services"

	"github.com/jmoiron/sqlx"
)

const (
	holidayTimeout  = 10 * time.Second
	holidayMaxBytes = 4 << 20
)

// HolidayClient reads the OpenHolidays API (https://openholidaysapi.org).
type HolidayClient struct {
	BaseURL string
	HTTP    *http.Client
}

// NewHolidayClient returns a client with a 10 second timeout, or nil if baseURL is empty.
func NewHolidayClient(baseURL string) *HolidayClient {
	if strings.TrimSpace(baseURL) == "" {
		return nil
	}
	return &HolidayClient{BaseURL: strings.TrimRight(baseURL, "/"), HTTP: &http.Client{Timeout: holidayTimeout}}
}

// apiHoliday is one entry of the PublicHolidays / SchoolHolidays responses:
//
//	{"id":"…","startDate":"2026-12-23","endDate":"2027-01-09","type":"School",
//	 "name":[{"language":"DE","text":"Weihnachtsferien"}],"nationwide":false,
//	 "subdivisions":[{"code":"DE-BW","shortName":"BW"}]}
type apiHoliday struct {
	ID        string `json:"id"`
	StartDate string `json:"startDate"`
	EndDate   string `json:"endDate"`
	Type      string `json:"type"`
	Name      []struct {
		Language string `json:"language"`
		Text     string `json:"text"`
	} `json:"name"`
	Nationwide bool `json:"nationwide"`
}

func (h apiHoliday) name(lang string) string {
	for _, n := range h.Name {
		if strings.EqualFold(n.Language, lang) {
			return n.Text
		}
	}
	if len(h.Name) > 0 {
		return h.Name[0].Text
	}
	return ""
}

// Fetch calls endpoint ("PublicHolidays" or "SchoolHolidays") for one region and range.
func (c *HolidayClient) Fetch(ctx context.Context, endpoint, country, subdivision, lang string, from, to time.Time) ([]apiHoliday, error) {
	base, err := url.Parse(c.BaseURL)
	if err != nil || base.Scheme != "https" || base.Host == "" {
		return nil, errors.New("holidays API URL must use https")
	}
	q := url.Values{}
	q.Set("countryIsoCode", country)
	q.Set("languageIsoCode", lang)
	q.Set("validFrom", from.Format("2006-01-02"))
	q.Set("validTo", to.Format("2006-01-02"))
	if subdivision != "" {
		q.Set("subdivisionCode", subdivision)
	}
	u := base.JoinPath(endpoint)
	u.RawQuery = q.Encode()
	ctx, cancel := context.WithTimeout(ctx, holidayTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("holidays API: status %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, holidayMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > holidayMaxBytes {
		return nil, errors.New("holidays API: response too large")
	}
	return parseHolidays(data)
}

func parseHolidays(data []byte) ([]apiHoliday, error) {
	var out []apiHoliday
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("holidays API: %w", err)
	}
	for _, h := range out {
		if _, err := time.Parse("2006-01-02", h.StartDate); err != nil {
			return nil, fmt.Errorf("holidays API: invalid startDate %q", h.StartDate)
		}
		if _, err := time.Parse("2006-01-02", h.EndDate); err != nil {
			return nil, fmt.Errorf("holidays API: invalid endDate %q", h.EndDate)
		}
	}
	return out, nil
}

type holidayRow struct {
	Type       string
	ExternalID string
	NameDE     string
	NameEN     string
	Start, End string
}

// fetchRegion loads public and school holidays of one year in German and English.
// Without a subdivision only nationwide public holidays are kept.
func (c *HolidayClient) fetchRegion(ctx context.Context, country, subdivision string, year int) ([]holidayRow, error) {
	from := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(year, 12, 31, 0, 0, 0, 0, time.UTC)
	kinds := []struct{ endpoint, typ string }{{"PublicHolidays", "public"}}
	if subdivision != "" {
		kinds = append(kinds, struct{ endpoint, typ string }{"SchoolHolidays", "school"})
	}
	var out []holidayRow
	for _, k := range kinds {
		byID := map[string]*holidayRow{}
		var order []string
		for _, lang := range []string{"DE", "EN"} {
			list, err := c.Fetch(ctx, k.endpoint, country, subdivision, lang, from, to)
			if err != nil {
				return nil, err
			}
			for _, h := range list {
				if subdivision == "" && !h.Nationwide {
					continue
				}
				id := h.ID
				if id == "" {
					id = h.StartDate + ":" + h.name("DE")
				}
				row, ok := byID[id]
				if !ok {
					row = &holidayRow{Type: k.typ, ExternalID: id, Start: h.StartDate, End: h.EndDate}
					byID[id] = row
					order = append(order, id)
				}
				if lang == "DE" {
					row.NameDE = h.name("DE")
				} else {
					row.NameEN = h.name("EN")
				}
			}
		}
		for _, id := range order {
			r := byID[id]
			if r.NameDE == "" {
				r.NameDE = r.NameEN
			}
			if r.NameEN == "" {
				r.NameEN = r.NameDE
			}
			out = append(out, *r)
		}
	}
	return out, nil
}

// refreshHolidays fetches one year of a region and replaces the cached rows.
func (s *Service) refreshHolidays(ctx context.Context, country, subdivision string, year int) error {
	if s.Holidays == nil {
		return nil
	}
	rows, err := s.Holidays.fetchRegion(ctx, country, subdivision, year)
	if err != nil {
		return err
	}
	return s.inTx(func(tx *sqlx.Tx) error {
		if _, err := tx.Exec(`DELETE FROM holidays WHERE country = ? AND subdivision = ? AND start_date BETWEEN ? AND ?`,
			country, subdivision, fmt.Sprintf("%d-01-01", year), fmt.Sprintf("%d-12-31", year)); err != nil {
			return err
		}
		for _, r := range rows {
			if _, err := tx.Exec(`INSERT INTO holidays (country, subdivision, type, external_id, name_de, name_en, start_date, end_date, fetched_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP())
				ON DUPLICATE KEY UPDATE name_de = VALUES(name_de), name_en = VALUES(name_en), start_date = VALUES(start_date),
					end_date = VALUES(end_date), fetched_at = VALUES(fetched_at)`,
				country, subdivision, r.Type, truncate(r.ExternalID, 64), truncate(r.NameDE, 255), truncate(r.NameEN, 255), r.Start, r.End); err != nil {
				return err
			}
		}
		_, err := tx.Exec(`INSERT INTO holiday_fetches (country, subdivision, year, fetched_at) VALUES (?, ?, ?, UTC_TIMESTAMP())
			ON DUPLICATE KEY UPDATE fetched_at = VALUES(fetched_at)`, country, subdivision, year)
		return err
	})
}

func truncate(v string, n int) string {
	r := []rune(v)
	if len(r) > n {
		return string(r[:n])
	}
	return v
}

func familyRegion(scope services.AccessScope) (country, subdivision string) {
	if scope.Family == nil {
		return "DE", ""
	}
	country = strings.ToUpper(scope.Family.Country)
	if scope.Family.Subdivision != nil {
		subdivision = strings.ToUpper(strings.TrimSpace(*scope.Family.Subdivision))
	}
	return country, subdivision
}

// ListHolidays returns the holidays of the family region between the dates (inclusive).
// Years that were never fetched are loaded from the API first; if that fails, the
// cached data is returned.
func (s *Service) ListHolidays(ctx context.Context, scope services.AccessScope, from, to time.Time) ([]Holiday, error) {
	if err := scope.Require(services.CapCalendarRead); err != nil {
		return nil, err
	}
	if to.Before(from) {
		return nil, httpx.Invalid("to must not be before from")
	}
	if to.Sub(from) > 3*maxWindow {
		return nil, httpx.Invalid("time range too large")
	}
	country, subdivision := familyRegion(scope)
	if s.Holidays != nil && country != "" {
		nowYear := s.now().Year()
		for y := from.Year(); y <= to.Year(); y++ {
			if y < nowYear-5 || y > nowYear+3 {
				continue
			}
			var n int
			if err := s.DB.Get(&n, `SELECT COUNT(*) FROM holiday_fetches WHERE country = ? AND subdivision = ? AND year = ?`, country, subdivision, y); err != nil {
				return nil, err
			}
			if n == 0 {
				if err := s.refreshHolidays(ctx, country, subdivision, y); err != nil {
					log.Printf("calendar: holidays %s %s %d not available: %v", country, subdivision, y, err)
				}
			}
		}
	}
	var rows []struct {
		Type   string    `db:"type"`
		NameDE string    `db:"name_de"`
		NameEN string    `db:"name_en"`
		Start  time.Time `db:"start_date"`
		End    time.Time `db:"end_date"`
	}
	if err := s.DB.Select(&rows, `SELECT type, name_de, name_en, start_date, end_date FROM holidays
		WHERE country = ? AND subdivision = ? AND start_date <= ? AND end_date >= ? ORDER BY start_date, type, name_de`,
		country, subdivision, to.Format("2006-01-02"), from.Format("2006-01-02")); err != nil {
		return nil, err
	}
	out := make([]Holiday, 0, len(rows))
	for _, r := range rows {
		name := r.NameDE
		if scope.Locale == "en" {
			name = r.NameEN
		}
		out = append(out, Holiday{DateFrom: r.Start.Format("2006-01-02"), DateTo: r.End.Format("2006-01-02"), Name: name, Type: r.Type})
	}
	return out, nil
}

// RefreshAllHolidays refreshes the current and the next year for every family region.
func (s *Service) RefreshAllHolidays(ctx context.Context, now time.Time) error {
	if s.Holidays == nil {
		return nil
	}
	var regions []struct {
		Country     string `db:"country"`
		Subdivision string `db:"subdivision"`
	}
	if err := s.DB.SelectContext(ctx, &regions, `SELECT DISTINCT UPPER(country) AS country, UPPER(COALESCE(subdivision, '')) AS subdivision FROM families`); err != nil {
		return err
	}
	var errs []error
	for _, r := range regions {
		for _, y := range []int{now.Year(), now.Year() + 1} {
			if err := s.refreshHolidays(ctx, r.Country, r.Subdivision, y); err != nil {
				errs = append(errs, fmt.Errorf("%s %s %d: %w", r.Country, r.Subdivision, y, err))
			}
		}
	}
	return errors.Join(errs...)
}
