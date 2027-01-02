package queue

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/money"
)

var today = date.New(2027, time.January, 10)

// item returns a valued item whose SafeBy and Deadline are the given number
// of days after today.
func item(ref string, atRisk money.Cents, safeByIn, deadlineIn int) Item {
	return Item{
		Ref:      ref,
		Kind:     KindOffer,
		AtRisk:   atRisk,
		Valued:   true,
		SafeBy:   today.AddDays(safeByIn),
		Deadline: today.AddDays(deadlineIn),
	}
}

func refs(ranked []Ranked) []string {
	out := make([]string, len(ranked))
	for i, r := range ranked {
		out[i] = r.Ref
	}
	return out
}

func daysLeftOf(ranked []Ranked) []int {
	out := make([]int, len(ranked))
	for i, r := range ranked {
		out[i] = r.DaysLeft
	}
	return out
}

func TestRankOrdersBySoonestFirst(t *testing.T) {
	got := Rank([]Item{
		item("fifty-in-ten-days", 5000, 9, 12),
		item("one-today", 100, 0, 3),
		item("thirty-in-five-days", 3000, 4, 7),
	}, today)

	if want := []string{"one-today", "thirty-in-five-days", "fifty-in-ten-days"}; !reflect.DeepEqual(refs(got), want) {
		t.Errorf("order = %v, want %v", refs(got), want)
	}
	if want := []int{1, 5, 10}; !reflect.DeepEqual(daysLeftOf(got), want) {
		t.Errorf("days left = %v, want %v", daysLeftOf(got), want)
	}
}

func TestRankDropsItemsPastTheirDeadline(t *testing.T) {
	got := Rank([]Item{
		item("lapsed-yesterday", 9900, -5, -1),
		item("last-day-today", 1000, -2, 0),
	}, today)

	if want := []string{"last-day-today"}; !reflect.DeepEqual(refs(got), want) {
		t.Fatalf("kept = %v, want %v", refs(got), want)
	}
	if got[0].DaysLeft != 1 {
		t.Errorf("an item past SafeBy but not past Deadline has %d days left, want 1", got[0].DaysLeft)
	}
}

func TestRankPutsAnEarlierItemFirstWhateverItIsWorth(t *testing.T) {
	unvalued := Item{Ref: "points-offer-due-today", Kind: KindOffer, SafeBy: today, Deadline: today.AddDays(1)}
	got := Rank([]Item{
		item("large-far-off", 90000, 300, 303),
		unvalued,
	}, today)

	if want := []string{"points-offer-due-today", "large-far-off"}; !reflect.DeepEqual(refs(got), want) {
		t.Errorf("order = %v, want %v", refs(got), want)
	}
}

func TestRankBreaksTies(t *testing.T) {
	// All due the same day: known value first, then more dollars, then Ref.
	unvalued := Item{Ref: "0-unvalued", Kind: KindOffer, SafeBy: today.AddDays(2), Deadline: today.AddDays(5)}
	got := Rank([]Item{
		item("b", 1000, 2, 5),
		unvalued,
		item("c", 4000, 2, 5),
		item("a", 1000, 2, 5),
	}, today)

	if want := []string{"c", "a", "b", "0-unvalued"}; !reflect.DeepEqual(refs(got), want) {
		t.Errorf("order = %v, want %v", refs(got), want)
	}
}

func TestRankPutsItemsWithNoDateLast(t *testing.T) {
	got := Rank([]Item{
		{Ref: "no-end-date", Kind: KindOffer, AtRisk: 90000, Valued: true},
		{Ref: "capture_stale:card-1", Kind: KindCaptureStale},
		item("small-next-month", 100, 30, 33),
	}, today)

	if want := []string{"small-next-month", "no-end-date", "capture_stale:card-1"}; !reflect.DeepEqual(refs(got), want) {
		t.Errorf("order = %v, want %v", refs(got), want)
	}
}

func TestRankKeepsItemsThatDoNotLapse(t *testing.T) {
	stale := Item{Ref: "capture_stale:card-1", Kind: KindCaptureStale}
	got := Rank([]Item{stale}, today)

	if len(got) != 1 {
		t.Fatalf("kept %d items, want 1", len(got))
	}
	if got[0].DaysLeft != 1 {
		t.Errorf("an item with no dates has %d days left, want 1", got[0].DaysLeft)
	}
}

func TestRankUsesTheDeadlineWhenSafeByIsMissing(t *testing.T) {
	it := Item{Ref: "no-safe-by", Kind: KindOffer, AtRisk: 1000, Valued: true, Deadline: today.AddDays(4)}
	got := Rank([]Item{it}, today)

	if len(got) != 1 || got[0].DaysLeft != 5 {
		t.Errorf("Rank() = %+v, want one item with 5 days left", got)
	}
}

func TestRankLeavesItsInputAlone(t *testing.T) {
	in := []Item{item("z-small", 100, 5, 5), item("y-large", 9900, 0, 0)}
	Rank(in, today)

	if in[0].Ref != "z-small" || in[1].Ref != "y-large" {
		t.Errorf("input was reordered: %v, %v", in[0].Ref, in[1].Ref)
	}
}

type fixed []Item

func (f fixed) Items(context.Context, date.Date) ([]Item, error) { return f, nil }

type broken struct{}

func (broken) Items(context.Context, date.Date) ([]Item, error) { return nil, errors.New("boom") }

func TestSources(t *testing.T) {
	a, b := fixed{item("a", 100, 1, 1)}, fixed{item("b", 100, 1, 1), item("c", 100, 1, 1)}
	got, err := Sources{a, b}.Items(context.Background(), today)
	if err != nil || len(got) != 3 || got[0].Ref != "a" || got[2].Ref != "c" {
		t.Errorf("Items = %v, %v", got, err)
	}
	if _, err := (Sources{a, broken{}}).Items(context.Background(), today); err == nil {
		t.Error("a failing source was ignored")
	}
}

func TestHorizon(t *testing.T) {
	never := Item{Ref: "never"}
	ranked := Rank([]Item{item("soon", 100, 2, 4), item("late", 100, 20, 22), never}, today)
	if got := refs(Horizon(ranked, 7)); !reflect.DeepEqual(got, []string{"soon"}) {
		t.Errorf("Horizon(7) = %v", got)
	}
	if got := Horizon(ranked, 0); len(got) != 3 {
		t.Errorf("Horizon(0) keeps %d, want all 3", len(got))
	}
}
