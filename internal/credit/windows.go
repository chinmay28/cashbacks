// Package credit tracks the recurring statement credits of the owner's
// cards: what each is worth, when its window opens and closes, and how much
// of the current window is used.
//
// A rule belongs to a card product, and every card of that product gets its
// windows. Rules are the owner's own data, entered by hand or imported.
package credit

import (
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/merchant"
	"github.com/chinmay28/cashbacks/internal/money"
)

// Cycle is how often a credit renews.
type Cycle string

const (
	Monthly     Cycle = "monthly"
	Quarterly   Cycle = "quarterly"
	Semiannual  Cycle = "semiannual"
	Annual      Cycle = "annual"
	EveryNYears Cycle = "every_n_years" // Rule.EveryN years per window
)

// Basis is what a credit's windows are counted from.
type Basis string

const (
	// Calendar windows start on 1 January, 1 April and so on.
	Calendar Basis = "calendar"
	// Anniversary windows start on the day of the month the card was opened.
	Anniversary Basis = "anniversary"
)

// Rule is one recurring credit of a card product.
type Rule struct {
	ID string `json:"id"`
	// Product is the card product the credit belongs to.
	Product string      `json:"product"`
	Name    string      `json:"name"`
	Amount  money.Cents `json:"amount_cents"`
	Cycle   Cycle       `json:"cycle"`
	// EveryN is the number of years per window for EveryNYears. It is 1 for
	// every other cycle.
	EveryN int   `json:"every_n"`
	Basis  Basis `json:"basis"`
	// Enrollment is true when the credit must be switched on at the issuer
	// before it pays.
	Enrollment bool `json:"enrollment"`
	// Qualifies says what purchase earns it, in words.
	Qualifies string `json:"qualifies"`
	// Merchant and Category, when set, let card advice count the credit for
	// a purchase at that store or in that category.
	Merchant merchant.ID `json:"merchant,omitempty"`
	Category string      `json:"category"`
	// SafeDays are taken off each window's end to get the day to act by,
	// for charges that post slowly (C4).
	SafeDays int `json:"safe_days"`
	// StatementText is words the statement shows when the credit posts,
	// such as "travel credit". A posted credit on the card that holds them
	// is recorded as a use of the rule, with no check-off by hand. Empty
	// leaves the rule to the owner.
	StatementText string `json:"statement_text"`
}

// Window is one period in which a credit can be used.
type Window struct {
	Start  date.Date `json:"start"`
	End    date.Date `json:"end"`
	SafeBy date.Date `json:"safe_by"`
}

// months returns the length of one window of the rule.
func (r Rule) months() int {
	switch r.Cycle {
	case Monthly:
		return 1
	case Quarterly:
		return 3
	case Semiannual:
		return 6
	case Annual:
		return 12
	case EveryNYears:
		if r.EveryN > 1 {
			return 12 * r.EveryN
		}
		return 12
	}
	return 0
}

// Windows returns the windows of a rule, for a card opened on a date, that
// overlap the days from through to, earliest first. It is pure. The date is
// the card's year anchor (card.Card.YearAnchor): the day it was opened, or
// failing that the day its first annual fee posted.
//
// Calendar windows are counted from 1 January. For EveryNYears the count
// starts in the year the card was opened, or in 2000 when that is unknown.
// Anniversary windows are counted from the day the card was opened, and a
// card with no such date has none. A window that ended before the card was
// opened is left out. Each window's SafeBy is its End less the rule's
// SafeDays, and never before its Start.
func Windows(r Rule, opened, from, to date.Date) []Window {
	n := r.months()
	if n == 0 || to.Before(from) {
		return nil
	}
	var anchor date.Date
	switch r.Basis {
	case Calendar:
		year := 2000
		if !opened.IsZero() {
			year = opened.Year
		}
		anchor = date.New(year, 1, 1)
	case Anniversary:
		if opened.IsZero() {
			return nil
		}
		anchor = opened
	default:
		return nil
	}

	// Start at the window that holds from, or one before it: whole months
	// between the anchor and from, rounded down to a window boundary.
	gap := (from.Year-anchor.Year)*12 + int(from.Month) - int(anchor.Month)
	k := gap / n
	if gap < 0 && gap%n != 0 {
		k--
	}
	k--
	var out []Window
	for ; ; k++ {
		start := anchor.AddMonths(k * n)
		if start.After(to) {
			break
		}
		end := anchor.AddMonths((k + 1) * n).AddDays(-1)
		if end.Before(from) || (!opened.IsZero() && end.Before(opened)) {
			continue
		}
		safe := end.AddDays(-r.SafeDays)
		if safe.Before(start) {
			safe = start
		}
		out = append(out, Window{Start: start, End: end, SafeBy: safe})
	}
	return out
}

// Next returns the first window of a rule that starts after a day: the
// window a credit renews into. It is pure. ok is false when the rule has no
// windows, as for an anniversary credit on a card with no known date.
func Next(r Rule, opened, after date.Date) (w Window, ok bool) {
	n := r.months()
	if n == 0 {
		return Window{}, false
	}
	// The window that holds the day and the one after it span at most two
	// window lengths.
	for _, w := range Windows(r, opened, after, after.AddMonths(2*n)) {
		if w.Start.After(after) {
			return w, true
		}
	}
	return Window{}, false
}
