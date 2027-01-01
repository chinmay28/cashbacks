package queue

import (
	"sort"

	"github.com/chinmay28/cashbacks/internal/date"
)

// Ranked is an Item with the figure it was ranked by.
type Ranked struct {
	Item
	// DaysLeft counts the days left to act, today included. It is never
	// less than one: an item due today has one day left, and so has an item
	// that is past its SafeBy date but has not reached its Deadline.
	DaysLeft int
}

// Rank returns the items that can still be acted on, ordered by dollars at
// risk per day left, highest first. It drops items whose Deadline is before
// today and leaves its input untouched.
//
// Items with no known value come after every valued item. Ties, and the items
// with no known value, are ordered by fewer days left, then more dollars at
// risk, then Ref, so that the order is the same on every run.
//
// An item with a zero SafeBy is ranked on its Deadline. An item with a zero
// Deadline does not lapse: it is never dropped, and with no SafeBy either it
// always has one day left.
func Rank(items []Item, today date.Date) []Ranked {
	out := make([]Ranked, 0, len(items))
	for _, it := range items {
		if !it.Deadline.IsZero() && it.Deadline.Before(today) {
			continue
		}
		out = append(out, Ranked{Item: it, DaysLeft: daysLeft(it, today)})
	}
	sort.Slice(out, func(i, j int) bool { return before(out[i], out[j]) })
	return out
}

func daysLeft(it Item, today date.Date) int {
	by := it.SafeBy
	if by.IsZero() {
		by = it.Deadline
	}
	if by.IsZero() {
		return 1
	}
	if n := by.DaysSince(today) + 1; n > 1 {
		return n
	}
	return 1
}

// before reports whether a ranks ahead of b. Dollars per day are compared by
// cross-multiplying, which keeps the comparison in whole numbers.
func before(a, b Ranked) bool {
	if a.Valued != b.Valued {
		return a.Valued
	}
	if a.Valued {
		x := int64(a.AtRisk) * int64(b.DaysLeft)
		y := int64(b.AtRisk) * int64(a.DaysLeft)
		if x != y {
			return x > y
		}
	}
	if a.DaysLeft != b.DaysLeft {
		return a.DaysLeft < b.DaysLeft
	}
	if a.AtRisk != b.AtRisk {
		return a.AtRisk > b.AtRisk
	}
	return a.Ref < b.Ref
}
