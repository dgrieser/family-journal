package finances

import (
	"database/sql/driver"
	"fmt"
	"sort"
	"time"

	"familyjournal/backend/internal/httpx"
)

// FullShare is 100 % in basis points.
const FullShare = 10000

// Split modes.
const (
	SplitEqual    = "equal"
	SplitCustom   = "custom"
	SplitFullSelf = "full_self"
)

// Share is the part of one member in basis points (1 % = 100).
type Share struct {
	UserID      int64 `db:"user_id" json:"user_id"`
	BasisPoints int   `db:"share_basis_points" json:"basis_points"`
	AmountCents int64 `db:"-" json:"amount_cents,omitempty"`
}

// EqualShares splits 100 % evenly between the members (sorted by ID); the first
// members get the remainder so that the sum is exactly 10000.
func EqualShares(members []int64) []Share {
	ids := append([]int64(nil), members...)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	if len(ids) == 0 {
		return nil
	}
	base, rest := FullShare/len(ids), FullShare%len(ids)
	out := make([]Share, len(ids))
	for i, id := range ids {
		out[i] = Share{UserID: id, BasisPoints: base}
		if i < rest {
			out[i].BasisPoints++
		}
	}
	return out
}

// ValidateShares checks a custom split: every user is a splitting member, no user
// twice, each share between 0 and 10000 and the sum exactly 10000. Zero shares are
// dropped from the result.
func ValidateShares(shares []Share, members []int64) ([]Share, error) {
	allowed := map[int64]bool{}
	for _, m := range members {
		allowed[m] = true
	}
	seen := map[int64]bool{}
	sum := 0
	out := make([]Share, 0, len(shares))
	for _, s := range shares {
		if !allowed[s.UserID] {
			return nil, httpx.Invalid("shares may only contain owners and parents of the family")
		}
		if seen[s.UserID] {
			return nil, httpx.Invalid("each member may appear only once in the split")
		}
		seen[s.UserID] = true
		if s.BasisPoints < 0 || s.BasisPoints > FullShare {
			return nil, httpx.Invalid("each share must be between 0 and 100 %")
		}
		sum += s.BasisPoints
		if s.BasisPoints > 0 {
			out = append(out, Share{UserID: s.UserID, BasisPoints: s.BasisPoints})
		}
	}
	if sum != FullShare {
		return nil, httpx.Invalid(fmt.Sprintf("shares must add up to 100 %% (got %d.%02d %%)", sum/100, sum%100))
	}
	return out, nil
}

// ResolveShares returns mode and shares of an expense. An empty mode uses the
// category default when it is valid for the current members, else an equal split.
func ResolveShares(mode string, shares []Share, payer int64, members []int64, categoryDefault []Share) (string, []Share, error) {
	switch mode {
	case "":
		if len(categoryDefault) > 0 {
			if s, err := ValidateShares(categoryDefault, members); err == nil {
				return SplitCustom, s, nil
			}
		}
		return SplitEqual, EqualShares(members), nil
	case SplitEqual:
		return SplitEqual, EqualShares(members), nil
	case SplitFullSelf:
		return SplitFullSelf, []Share{{UserID: payer, BasisPoints: FullShare}}, nil
	case SplitCustom:
		s, err := ValidateShares(shares, members)
		return SplitCustom, s, err
	}
	return "", nil, httpx.Invalid("invalid split_mode")
}

// SplitAmount distributes cents by basis points with the largest remainder method,
// so the parts always add up to the amount.
func SplitAmount(amount int64, shares []Share) []int64 {
	out := make([]int64, len(shares))
	type rem struct {
		i int
		r int64
	}
	rems := make([]rem, len(shares))
	var total int64
	for i, s := range shares {
		v := amount * int64(s.BasisPoints)
		out[i] = v / FullShare
		rems[i] = rem{i, v % FullShare}
		total += out[i]
	}
	sort.SliceStable(rems, func(a, b int) bool { return rems[a].r > rems[b].r })
	for k := 0; total < amount && k < len(rems); k++ {
		out[rems[k].i]++
		total++
	}
	return out
}

// Date is a calendar date (DATE column) that marshals as "YYYY-MM-DD".
type Date struct{ time.Time }

// ParseDate reads "YYYY-MM-DD".
func ParseDate(s string) (Date, error) {
	t, err := time.Parse("2006-01-02", s)
	return Date{t}, err
}

// String returns "YYYY-MM-DD".
func (d Date) String() string { return d.Format("2006-01-02") }

// MarshalJSON writes "YYYY-MM-DD".
func (d Date) MarshalJSON() ([]byte, error) { return []byte(`"` + d.String() + `"`), nil }

// Value stores the date as text.
func (d Date) Value() (driver.Value, error) { return d.String(), nil }

// Scan reads DATE values with or without parseTime.
func (d *Date) Scan(v any) error {
	switch x := v.(type) {
	case time.Time:
		d.Time = time.Date(x.Year(), x.Month(), x.Day(), 0, 0, 0, 0, time.UTC)
		return nil
	case []byte:
		t, err := time.Parse("2006-01-02", string(x))
		d.Time = t
		return err
	case string:
		t, err := time.Parse("2006-01-02", x)
		d.Time = t
		return err
	}
	return fmt.Errorf("cannot scan %T into Date", v)
}

// Plan intervals.
var Intervals = []string{"weekly", "monthly", "yearly"}

// addMonthsClamped adds months and clamps the day to the end of the target month
// (31 January + 1 month = 28/29 February).
func addMonthsClamped(t time.Time, months int) time.Time {
	y, m, d := t.Date()
	first := time.Date(y, m+time.Month(months), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	if d > last {
		d = last
	}
	return time.Date(first.Year(), first.Month(), d, 0, 0, 0, 0, time.UTC)
}

// occurrence returns the k-th date of a plan (k = 0 is the start).
func occurrence(start time.Time, interval string, everyN, k int) time.Time {
	switch interval {
	case "weekly":
		return start.AddDate(0, 0, 7*everyN*k)
	case "yearly":
		return addMonthsClamped(start, 12*everyN*k)
	default:
		return addMonthsClamped(start, everyN*k)
	}
}

// FirstOccurrenceFrom returns the first plan date on or after day (nil if the plan ends
// before). It never returns dates before day, so a new plan does not book the past.
func FirstOccurrenceFrom(start time.Time, end *time.Time, interval string, everyN int, day time.Time) *time.Time {
	if everyN < 1 {
		everyN = 1
	}
	for k := 0; k < 100000; k++ {
		d := occurrence(start, interval, everyN, k)
		if end != nil && d.After(*end) {
			return nil
		}
		if !d.Before(day) {
			return &d
		}
	}
	return nil
}
