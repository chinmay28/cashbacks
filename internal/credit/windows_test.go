package credit

import (
	"reflect"
	"testing"
	"time"

	"github.com/chinmay28/cashbacks/internal/date"
)

var d = date.New

func w(y1, m1, d1, y2, m2, d2 int) Window {
	end := date.New(y2, monthOf(m2), d2)
	return Window{Start: date.New(y1, monthOf(m1), d1), End: end, SafeBy: end}
}

func TestWindows(t *testing.T) {
	none := date.Date{}
	cases := []struct {
		name             string
		rule             Rule
		opened, from, to date.Date
		want             []Window
	}{
		{"monthly calendar", Rule{Cycle: Monthly, Basis: Calendar}, none, d(2027, 1, 10), d(2027, 3, 1),
			[]Window{w(2027, 1, 1, 2027, 1, 31), w(2027, 2, 1, 2027, 2, 28), w(2027, 3, 1, 2027, 3, 31)}},
		{"quarterly calendar", Rule{Cycle: Quarterly, Basis: Calendar}, none, d(2027, 3, 31), d(2027, 4, 1),
			[]Window{w(2027, 1, 1, 2027, 3, 31), w(2027, 4, 1, 2027, 6, 30)}},
		{"semiannual calendar", Rule{Cycle: Semiannual, Basis: Calendar}, none, d(2027, 7, 1), d(2027, 7, 1),
			[]Window{w(2027, 7, 1, 2027, 12, 31)}},
		{"annual calendar", Rule{Cycle: Annual, Basis: Calendar}, d(2025, 6, 15), d(2026, 12, 31), d(2027, 1, 1),
			[]Window{w(2026, 1, 1, 2026, 12, 31), w(2027, 1, 1, 2027, 12, 31)}},
		{"calendar window that ended before the card was opened is left out",
			Rule{Cycle: Monthly, Basis: Calendar}, d(2027, 2, 10), d(2027, 1, 1), d(2027, 2, 28),
			[]Window{w(2027, 2, 1, 2027, 2, 28)}},
		{"four-year calendar blocks count from the open year",
			Rule{Cycle: EveryNYears, EveryN: 4, Basis: Calendar}, d(2025, 6, 15), d(2027, 1, 1), d(2029, 6, 1),
			[]Window{w(2025, 1, 1, 2028, 12, 31), w(2029, 1, 1, 2032, 12, 31)}},
		{"four-year calendar blocks with no open date count from 2000",
			Rule{Cycle: EveryNYears, EveryN: 4, Basis: Calendar}, none, d(2027, 1, 1), d(2027, 1, 1),
			[]Window{w(2024, 1, 1, 2027, 12, 31)}},
		{"monthly anniversary", Rule{Cycle: Monthly, Basis: Anniversary}, d(2026, 11, 15), d(2027, 1, 10), d(2027, 2, 15),
			[]Window{w(2026, 12, 15, 2027, 1, 14), w(2027, 1, 15, 2027, 2, 14), w(2027, 2, 15, 2027, 3, 14)}},
		{"monthly anniversary on the 31st keeps its day after a short month",
			Rule{Cycle: Monthly, Basis: Anniversary}, d(2027, 1, 31), d(2027, 2, 1), d(2027, 4, 1),
			[]Window{w(2027, 1, 31, 2027, 2, 27), w(2027, 2, 28, 2027, 3, 30), w(2027, 3, 31, 2027, 4, 29)}},
		{"annual anniversary", Rule{Cycle: Annual, Basis: Anniversary}, d(2025, 3, 3), d(2027, 1, 10), d(2027, 3, 3),
			[]Window{w(2026, 3, 3, 2027, 3, 2), w(2027, 3, 3, 2028, 3, 2)}},
		{"anniversary before the card was opened has no window",
			Rule{Cycle: Annual, Basis: Anniversary}, d(2027, 3, 3), d(2027, 1, 1), d(2027, 2, 1), nil},
		{"anniversary with no open date has no window",
			Rule{Cycle: Monthly, Basis: Anniversary}, none, d(2027, 1, 1), d(2027, 2, 1), nil},
		{"unknown cycle", Rule{Cycle: "weekly", Basis: Calendar}, none, d(2027, 1, 1), d(2027, 2, 1), nil},
		{"unknown basis", Rule{Cycle: Monthly, Basis: "fiscal"}, none, d(2027, 1, 1), d(2027, 2, 1), nil},
		{"span ends before it starts", Rule{Cycle: Monthly, Basis: Calendar}, none, d(2027, 2, 1), d(2027, 1, 1), nil},
	}
	for _, c := range cases {
		if got := Windows(c.rule, c.opened, c.from, c.to); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %v\nwant %v", c.name, got, c.want)
		}
	}
}

func TestWindowsSafeBy(t *testing.T) {
	r := Rule{Cycle: Monthly, Basis: Calendar, SafeDays: 5}
	got := Windows(r, date.Date{}, d(2027, 1, 10), d(2027, 1, 10))
	if len(got) != 1 || got[0].SafeBy != d(2027, 1, 26) {
		t.Errorf("windows = %v, want safe-by 26 January", got)
	}
	// A margin longer than the window stops at the window's first day.
	r.SafeDays = 90
	if got := Windows(r, date.Date{}, d(2027, 1, 10), d(2027, 1, 10)); got[0].SafeBy != d(2027, 1, 1) {
		t.Errorf("safe-by = %v, want the window's start", got[0].SafeBy)
	}
}

// Consecutive windows must tile the calendar: no gap and no overlap.
func TestWindowsTile(t *testing.T) {
	for _, r := range []Rule{
		{Cycle: Monthly, Basis: Anniversary}, {Cycle: Quarterly, Basis: Anniversary},
		{Cycle: Semiannual, Basis: Calendar}, {Cycle: EveryNYears, EveryN: 2, Basis: Anniversary},
	} {
		for _, opened := range []date.Date{d(2024, 2, 29), d(2025, 8, 31), d(2026, 12, 30)} {
			ws := Windows(r, opened, opened, opened.AddDays(3000))
			if len(ws) < 2 {
				t.Fatalf("%v from %v: %d windows", r.Cycle, opened, len(ws))
			}
			for i := 1; i < len(ws); i++ {
				if ws[i].Start != ws[i-1].End.AddDays(1) {
					t.Errorf("%v/%v from %v: window %v does not follow %v", r.Cycle, r.Basis, opened, ws[i], ws[i-1])
				}
			}
		}
	}
}

func monthOf(m int) time.Month { return time.Month(m) }

func TestNext(t *testing.T) {
	none := date.Date{}
	cases := []struct {
		name          string
		rule          Rule
		opened, after date.Date
		want          Window
		ok            bool
	}{
		{"monthly calendar", Rule{Cycle: Monthly, Basis: Calendar}, none, d(2027, 1, 10), w(2027, 2, 1, 2027, 2, 28), true},
		{"on a window's last day", Rule{Cycle: Monthly, Basis: Calendar}, none, d(2027, 1, 31), w(2027, 2, 1, 2027, 2, 28), true},
		{"on a window's first day", Rule{Cycle: Quarterly, Basis: Calendar}, none, d(2027, 4, 1), w(2027, 7, 1, 2027, 9, 30), true},
		{"annual anniversary", Rule{Cycle: Annual, Basis: Anniversary}, d(2025, 3, 3), d(2027, 1, 10), w(2027, 3, 3, 2028, 3, 2), true},
		{"the day before the anniversary", Rule{Cycle: Annual, Basis: Anniversary}, d(2025, 3, 3), d(2027, 3, 2), w(2027, 3, 3, 2028, 3, 2), true},
		{"the anniversary itself", Rule{Cycle: Annual, Basis: Anniversary}, d(2025, 3, 3), d(2027, 3, 3), w(2028, 3, 3, 2029, 3, 2), true},
		{"before the card was opened", Rule{Cycle: Annual, Basis: Anniversary}, d(2027, 3, 3), d(2027, 1, 10), w(2027, 3, 3, 2028, 3, 2), true},
		{"four-year blocks", Rule{Cycle: EveryNYears, EveryN: 4, Basis: Calendar}, d(2025, 6, 15), d(2027, 1, 10), w(2029, 1, 1, 2032, 12, 31), true},
		{"anniversary with no date", Rule{Cycle: Annual, Basis: Anniversary}, none, d(2027, 1, 10), Window{}, false},
		{"unknown cycle", Rule{Cycle: "weekly", Basis: Calendar}, none, d(2027, 1, 10), Window{}, false},
	}
	for _, c := range cases {
		got, ok := Next(c.rule, c.opened, c.after)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: Next = %+v, %v; want %+v, %v", c.name, got, ok, c.want, c.ok)
		}
	}
	// SafeDays carry through.
	got, _ := Next(Rule{Cycle: Monthly, Basis: Calendar, SafeDays: 3}, none, d(2027, 1, 10))
	if got.SafeBy != d(2027, 2, 25) {
		t.Errorf("SafeBy = %v", got.SafeBy)
	}
}
