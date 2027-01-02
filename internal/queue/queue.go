// Package queue is the one list the owner reads: every piece of dated value,
// ranked by what is lost for each day of waiting.
//
// Each kind of value (an offer, a credit window, a bonus deadline) reaches the
// queue through a Source. The ranker, the alerts, the dashboard and the widget
// know only Item, so a new kind of value is a new Source and nothing else.
package queue

import (
	"context"
	"fmt"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/merchant"
	"github.com/chinmay28/cashbacks/internal/money"
)

// Kind says what an Item is about.
type Kind string

const (
	// Phase 1.
	KindOffer        Kind = "offer"         // an offer to use before it expires
	KindOfferPick    Kind = "offer_pick"    // a held offer waiting for the owner to pick a card
	KindCaptureStale Kind = "capture_stale" // a card whose offers page has not been read lately

	// Phase 2.
	KindCredit      Kind = "credit"      // a recurring credit window with value unused
	KindBonusGoal   Kind = "bonus_goal"  // a sign-up bonus spend deadline
	KindRotation    Kind = "rotation"    // a rotating category to activate or use
	KindCertificate Kind = "certificate" // a free-night certificate or similar award
	KindFeeRenewal  Kind = "fee_renewal" // an annual fee date, for the keep-or-downgrade view

	// Phase 3.
	KindDeal Kind = "deal" // a stacking deal with an end date

	// Phase 4.
	KindUnposted Kind = "unposted" // an expected credit that has not posted in time
)

// Item is one thing to act on before a date.
type Item struct {
	// Ref identifies the item from one run to the next, as "<kind>:<id>".
	// Alerts are deduplicated on it.
	Ref  string
	Kind Kind
	// Title says what the value is.
	Title string
	// Action says the one thing to do, in a few words.
	Action string
	// Note is one more line of what is known, such as when a credit was
	// last used. It may be empty.
	Note string
	// Card and Merchant are empty when the item has none.
	Card     card.ID
	Merchant merchant.ID
	// AtRisk is the dollars lost if nothing is done. It means something
	// only when Valued is true.
	AtRisk money.Cents
	Valued bool
	// Deadline is the last day the value can still be captured. A zero
	// Deadline means the item does not lapse.
	Deadline date.Date
	// SafeBy is the day to act by: Deadline less a margin for charges that
	// post slowly. It is never after Deadline. A zero SafeBy means Deadline.
	SafeBy date.Date
}

// Source is anything that puts dated value in the queue.
type Source interface {
	// Items returns what is open as of today. It returns every open item
	// and leaves ranking, floors and alert rules to the caller.
	Items(ctx context.Context, today date.Date) ([]Item, error)
}

// Sources is several sources read as one.
type Sources []Source

// Items returns the items of every source, in source order. It stops at the
// first source that fails and says which one it was.
func (ss Sources) Items(ctx context.Context, today date.Date) ([]Item, error) {
	var all []Item
	for i, s := range ss {
		items, err := s.Items(ctx, today)
		if err != nil {
			return nil, fmt.Errorf("queue: source %d (%T): %w", i, s, err)
		}
		all = append(all, items...)
	}
	return all, nil
}

// Horizon keeps the ranked items whose safe-by date falls within days of
// today. An item that does not lapse is kept only when days is zero or less,
// which means no limit.
func Horizon(ranked []Ranked, days int) []Ranked {
	if days <= 0 {
		return ranked
	}
	out := make([]Ranked, 0, len(ranked))
	for _, r := range ranked {
		if !r.Deadline.IsZero() && r.DaysLeft <= days {
			out = append(out, r)
		}
	}
	return out
}
