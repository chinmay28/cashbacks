// Package date holds calendar dates with no time of day and no zone.
//
// Offers, credits and deals end on a day, not at an instant, and issuers
// rarely say which zone that day ends in. Keeping dates apart from time.Time
// stops a deadline from shifting when the server's zone changes.
package date

import (
	"fmt"
	"time"
)

const layout = "2006-01-02"

// Date is one calendar day. The zero Date means "no date".
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

// New returns the date y-m-d. Out-of-range values are normalised the way
// time.Date does it: New(2027, 1, 32) is 1 February 2027.
func New(y int, m time.Month, d int) Date {
	return Of(time.Date(y, m, d, 0, 0, 0, 0, time.UTC))
}

// Of returns the calendar day of t in t's own location.
func Of(t time.Time) Date {
	y, m, d := t.Date()
	return Date{Year: y, Month: m, Day: d}
}

// Parse reads a date written as YYYY-MM-DD. It rejects days that do not exist.
func Parse(s string) (Date, error) {
	t, err := time.Parse(layout, s)
	if err != nil {
		return Date{}, fmt.Errorf("date: parse %q: %w", s, err)
	}
	return Of(t), nil
}

// IsZero reports whether d is the zero Date.
func (d Date) IsZero() bool { return d == Date{} }

// String formats d as YYYY-MM-DD. The zero Date formats as the empty string.
func (d Date) String() string {
	if d.IsZero() {
		return ""
	}
	return d.time().Format(layout)
}

// AddDays returns the date n days after d. n may be negative.
func (d Date) AddDays(n int) Date { return Of(d.time().AddDate(0, 0, n)) }

// DaysSince returns the number of days from e to d. It is negative when d is
// before e.
func (d Date) DaysSince(e Date) int {
	return int(d.time().Sub(e.time()) / (24 * time.Hour))
}

// Before reports whether d is earlier than e.
func (d Date) Before(e Date) bool { return d.time().Before(e.time()) }

// After reports whether d is later than e.
func (d Date) After(e Date) bool { return d.time().After(e.time()) }

// MarshalText writes d as YYYY-MM-DD, so that a Date can sit in JSON.
func (d Date) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

// UnmarshalText reads YYYY-MM-DD. An empty value gives the zero Date.
func (d *Date) UnmarshalText(b []byte) error {
	if len(b) == 0 {
		*d = Date{}
		return nil
	}
	p, err := Parse(string(b))
	if err != nil {
		return err
	}
	*d = p
	return nil
}

// time returns midnight UTC on d. All arithmetic runs in UTC, where every day
// is 24 hours long.
func (d Date) time() time.Time {
	return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC)
}

// DaysIn returns the number of days in a month of a year.
func DaysIn(y int, m time.Month) int {
	return time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// AddMonths returns the date n months after d, on the same day of the month.
// Where the month is too short the day is the month's last: one month after
// 31 January is 28 or 29 February. n may be negative.
//
// To step through months from an anchor, add k months to the anchor each
// time. Adding one month to the previous result would lose the anchor's day
// after the first short month.
func (d Date) AddMonths(n int) Date {
	first := time.Date(d.Year, d.Month+time.Month(n), 1, 0, 0, 0, 0, time.UTC)
	y, m, _ := first.Date()
	day := d.Day
	if last := DaysIn(y, m); day > last {
		day = last
	}
	return Date{Year: y, Month: m, Day: day}
}

// Compare returns -1, 0 or 1 as d is before, equal to or after e.
func (d Date) Compare(e Date) int { return d.time().Compare(e.time()) }
