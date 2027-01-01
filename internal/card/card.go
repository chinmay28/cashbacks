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
	ID   IssuerID
	Name string
	// OfferScope is the issuer's rule for an offer on several cards.
	OfferScope OfferScope
	// AutoAdd lets the extension add offers at this issuer. It starts false
	// and the owner switches it on after checking the issuer's terms.
	AutoAdd bool
	// StaleAfterDays is how old a card's last complete capture may get
	// before the owner is reminded to open its offers page.
	StaleAfterDays int
}

// ID identifies a card.
type ID string

// Card is one card account.
type Card struct {
	ID       ID
	Issuer   IssuerID
	Product  string
	Nickname string
	// Last4 is the last four digits as the issuer's page shows them. It is
	// the only part of the card number that is ever stored.
	Last4 string
	// Owner says whose card it is, so that a second person's cards can share
	// one installation.
	Owner string
	// OpenedOn is zero when unknown. Anniversary-based credits need it.
	OpenedOn  date.Date
	AnnualFee money.Cents
	// ClosedOn is zero while the card is open.
	ClosedOn date.Date
}
