package card

import (
	"testing"

	"github.com/chinmay28/cashbacks/internal/date"
)

func TestMembershipYear(t *testing.T) {
	d := date.New
	cases := []struct {
		opened, on, start, end date.Date
	}{
		{d(2025, 3, 3), d(2027, 1, 10), d(2026, 3, 3), d(2027, 3, 2)},
		{d(2025, 3, 3), d(2027, 3, 3), d(2027, 3, 3), d(2028, 3, 2)},
		{d(2025, 3, 3), d(2027, 3, 2), d(2026, 3, 3), d(2027, 3, 2)},
		{d(2025, 3, 3), d(2025, 3, 3), d(2025, 3, 3), d(2026, 3, 2)},
		{d(2024, 2, 29), d(2027, 2, 28), d(2027, 2, 28), d(2028, 2, 28)},
		{d(2024, 2, 29), d(2028, 2, 29), d(2028, 2, 29), d(2029, 2, 27)},
		{date.Date{}, d(2027, 6, 1), d(2027, 1, 1), d(2027, 12, 31)},
	}
	for _, c := range cases {
		s, e := MembershipYear(c.opened, c.on)
		if s != c.start || e != c.end {
			t.Errorf("MembershipYear(%v, %v) = %v to %v, want %v to %v", c.opened, c.on, s, e, c.start, c.end)
		}
	}
}
