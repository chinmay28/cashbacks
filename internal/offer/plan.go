package offer

import (
	"context"
	"time"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/date"
)

// AddPlan tells the extension what to do on the offers page it has open.
//
// The extension adds the offers in Add in order, one at a time, reports each
// outcome, and stops at the first failure or at any page it does not
// recognise. It adds nothing that is not in Add.
type AddPlan struct {
	Add  []PlannedAdd `json:"add"`
	Held []HeldOffer  `json:"held"`
	// Sweep lists the issuer's other cards whose offers pages must be read
	// before this issuer's offers can be added. It is always empty for an
	// issuer that allows an offer on every card.
	Sweep []SweepCard `json:"sweep"`
}

// PlannedAdd is one offer the extension may add now.
type PlannedAdd struct {
	// Attempt identifies this add in the add log. The extension reports the
	// outcome against it.
	Attempt   string `json:"attempt"`
	Offer     ID     `json:"offer"`
	IssuerRef string `json:"issuer_ref,omitempty"`
	Title     string `json:"title"`
	// MerchantName and Expires let the extension find the offer on a page
	// that exposes no id.
	MerchantName string    `json:"merchant_name"`
	Expires      date.Date `json:"expires"`
}

// HeldOffer is an offer that is not added until the owner picks a card.
type HeldOffer struct {
	Offer  ID     `json:"offer"`
	Title  string `json:"title"`
	Reason Hold   `json:"reason"`
	// Cards lists every card that shows the offer.
	Cards []card.ID `json:"cards"`
	// Recommended is the card the advice engine prefers. It is empty when
	// the engine has no basis to choose, which is always so before phase 3.
	Recommended card.ID `json:"recommended,omitempty"`
}

// SweepCard is a card whose offers page still has to be read.
type SweepCard struct {
	Card     card.ID `json:"card"`
	Nickname string  `json:"nickname"`
	Last4    string  `json:"last4"`
}

// AddOutcome is how one planned add ended.
type AddOutcome string

const (
	OutcomeAdded   AddOutcome = "added"   // the page confirmed the offer is on the card
	OutcomeFailed  AddOutcome = "failed"  // the add control was pressed and the page did not confirm
	OutcomeSkipped AddOutcome = "skipped" // not tried, because an earlier add failed or the page changed
)

// AddReport is the extension's account of one planned add.
type AddReport struct {
	Attempt string     `json:"attempt"`
	Outcome AddOutcome `json:"outcome"`
	Error   string     `json:"error,omitempty"`
	At      time.Time  `json:"at"`
}

// Planner decides which of a card's offers the extension may add now.
//
// It plans an add only when all of these hold:
//   - the issuer's AutoAdd switch is on;
//   - the offer is available, is not held, and has not passed its expiry
//     date;
//   - for an issuer whose OfferScope is exclusive, every other open card of
//     the same issuer and owner has a complete capture newer than the sweep
//     window, and none of them shows the same offer.
//
// An offer that several cards show at an exclusive issuer is held with
// HoldOneCard until the owner picks a card. A pick releases the offer on the
// picked card, and it is then planned like any other offer the next time
// that card's offers page is open. With the AutoAdd switch off nothing is
// planned: the owner adds the offer by hand and the next capture records it.
//
// An offer whose last add failed within a day is left out, so that one broken
// add control is not pressed on every visit.
type Planner interface {
	// Plan reads and changes nothing. The Attempt ids of its adds are empty:
	// an add gets its id when Ingest writes it to the add log.
	Plan(ctx context.Context, c card.ID, now time.Time) (AddPlan, error)
}
