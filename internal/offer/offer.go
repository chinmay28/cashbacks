// Package offer models card-linked offers: what an issuer's page showed, what
// state each offer is in, and which offers may be added without asking.
//
// Offers enter in one of two ways: a Capture read from an issuer's page by the
// browser extension, or manual entry by the owner. Everything the server knows
// about an issuer's offers comes from captures. The server never contacts an
// issuer.
package offer

import (
	"time"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/merchant"
)

// ID identifies one offer on one card.
type ID string

// Source says how an offer entered the system.
type Source string

const (
	SourceCapture Source = "capture" // read from an issuer's page by the extension
	SourceManual  Source = "manual"  // typed in by the owner
)

// Hold says why an available offer is kept out of automatic adding.
type Hold string

const (
	// HoldNone means nothing stands in the way of adding the offer.
	HoldNone Hold = "none"
	// HoldOneCard means several cards show the offer at an issuer that
	// allows it on only one of them, so the owner picks the card.
	HoldOneCard Hold = "one_card"
)

// Offer is one offer on one card.
type Offer struct {
	ID   ID
	Card card.ID
	// IssuerRef is the issuer's own id for the offer, when its page exposes
	// one.
	IssuerRef string
	// GroupKey is equal for the same offer on different cards of one issuer.
	GroupKey string
	Merchant merchant.ID
	// MerchantName is the merchant as the issuer spelled it.
	MerchantName string
	Title        string
	Terms        string
	// Category is the issuer's own grouping for the offer, such as dining
	// or travel, when its page gives one.
	Category string
	Reward   Reward
	// Expires is the last day the offer can be used.
	Expires date.Date
	Status  Status
	Hold    Hold
	// Starred is true when the owner marked this one offer as wanted. An
	// offer is also wanted when its merchant is on the watchlist.
	Starred bool
	Source  Source
	// FirstSeen and LastSeen are when the offer was first and most recently
	// listed by a capture, or entered and edited by hand.
	FirstSeen time.Time
	LastSeen  time.Time
	// AddedAt and UsedAt are zero until the offer reaches those states.
	AddedAt time.Time
	UsedAt  time.Time
}
