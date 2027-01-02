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

// Rank returns the items that can still be acted on, the one to act on
// soonest first. It drops items whose Deadline is before today and leaves
// its input untouched.
//
// The order is by days left, fewest first. Items with the same days left
// go by known value before unknown, then more dollars at risk, then Ref, so
// that the order is the same on every run.
//
// An item with a zero SafeBy is ranked on its Deadline. An item with
// neither date does not lapse: it is never dropped, it is reported with one
// day left, and it comes after every item that has a date.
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

// dated reports whether the item has a day to act by.
func dated(it Item) bool { return !it.SafeBy.IsZero() || !it.Deadline.IsZero() }

// before reports whether a ranks ahead of b.
func before(a, b Ranked) bool {
	if da, db := dated(a.Item), dated(b.Item); da != db {
		return da
	}
	if a.DaysLeft != b.DaysLeft {
		return a.DaysLeft < b.DaysLeft
	}
	if a.Valued != b.Valued {
		return a.Valued
	}
	if a.AtRisk != b.AtRisk {
		return a.AtRisk > b.AtRisk
	}
	return a.Ref < b.Ref
}
