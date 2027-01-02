// Package card describes issuers and the owner's cards.
//
// A card is never more than a nickname, an issuer, a product name and the last
// four digits. Full card numbers, passwords and cookies are outside the model.
package card

import (
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/money"
)

// IssuerID names an issuer in lower case with no spaces, for example "amex".
type IssuerID string

// OfferScope says what an issuer does with one offer that shows on several of
// a person's cards.
type OfferScope string

const (
	// ScopeUnknown is the default. It is treated like ScopeOneCard, so that
	// nothing is added to the wrong card before the owner has said which
	// rule the issuer follows.
	ScopeUnknown OfferScope = "unknown"
	// ScopePerCard means the offer can be added to every card that shows it.
	ScopePerCard OfferScope = "per_card"
	// ScopeOneCard means adding the offer to one card takes it away from the
	// others.
	ScopeOneCard OfferScope = "one_card"
)

// Exclusive reports whether an offer that several cards show has to wait for
// the owner to pick a card.
func (s OfferScope) Exclusive() bool { return s != ScopePerCard }

// Issuer holds the switches the owner sets for one issuer.
type Issuer struct {
	ID   IssuerID `json:"id"`
	Name string   `json:"name"`
	// OfferScope is the issuer's rule for an offer on several cards.
	OfferScope OfferScope `json:"offer_scope"`
	// AutoAdd lets the extension add offers at this issuer. It starts false
	// and the owner switches it on after checking the issuer's terms.
	AutoAdd bool `json:"auto_add"`
	// StaleAfterDays is how old a card's last complete capture may get
	// before the owner is reminded to open its offers page.
	StaleAfterDays int `json:"stale_after_days"`
	// Captures is true for an issuer the extension can read. Offers at any
	// other issuer are typed in by hand, and its cards never go stale.
	Captures bool `json:"captures"`
}

// ID identifies a card.
type ID string

// Card is one card account.
// Who chose a card's product.
const (
	ProductMatched = "match"
	ProductOwner   = "owner"
)

type Card struct {
	ID     ID       `json:"id"`
	Issuer IssuerID `json:"issuer"`
	// Product names the card product, for example "Example Gold Card". A
	// card gets the credits and earn rates recorded for its product.
	Product string `json:"product"`
	// ProductBy says who chose the product: "" nobody yet, ProductMatched
	// the server, from the card's name, or ProductOwner the owner. A
	// product the owner chose is never changed for them.
	ProductBy string `json:"product_by"`
	Nickname  string `json:"nickname"`
	// Last4 is the last four digits as the issuer's page shows them. It is
	// the only part of the card number that is ever stored.
	Last4 string `json:"last4"`
	// Owner says whose card it is, so that a second person's cards can share
	// one installation.
	Owner string `json:"owner"`
	// OpenedOn is zero when unknown.
	OpenedOn date.Date `json:"opened_on,omitzero"`
	// FeeFirstOn is the earliest day an annual fee posted on the card, as
	// far back as the imported statements go. It is read from statements
	// and never typed; zero means no statement has shown a fee.
	FeeFirstOn date.Date   `json:"fee_first_on,omitzero"`
	AnnualFee  money.Cents `json:"annual_fee_cents"`
	// ClosedOn is zero while the card is open.
	ClosedOn date.Date `json:"closed_on,omitzero"`
	// DowngradeNote is what the owner could downgrade the card to, in
	// words. The fee review shows it.
	DowngradeNote string `json:"downgrade_note"`
}

// Open reports whether the card is open on a day.
func (c Card) Open(on date.Date) bool { return c.ClosedOn.IsZero() || c.ClosedOn.After(on) }

// YearAnchor returns the day the card's membership years are counted from:
// the day it was opened when the owner entered one, and otherwise the day
// its first annual fee posted, which is at most a statement later. It is
// zero when neither is known. Anniversary-based credits and the fee date
// follow it.
func (c Card) YearAnchor() date.Date {
	if !c.OpenedOn.IsZero() {
		return c.OpenedOn
	}
	return c.FeeFirstOn
}

// MembershipYear returns the first and last day of the membership year that
// holds a day: the year between two anniversaries of an anchor, which is the
// year an annual fee pays for. Pass Card.YearAnchor. A zero anchor gives the
// calendar year.
func MembershipYear(opened, on date.Date) (start, end date.Date) {
	if opened.IsZero() {
		return date.New(on.Year, 1, 1), date.New(on.Year, 12, 31)
	}
	k := on.Year - opened.Year
	start = opened.AddMonths(12 * k)
	if start.After(on) {
		k--
		start = opened.AddMonths(12 * k)
	}
	return start, opened.AddMonths(12 * (k + 1)).AddDays(-1)
}
