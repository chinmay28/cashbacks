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

// NoExpiry stands for "the issuer's page shows no end date". Some issuers
// list an offer with its merchant and reward and nothing else. Such an offer
// is live until a capture no longer shows it, which is when it goes gone.
//
// It is a real date, the last one a four-digit year can hold, so that every
// comparison and every query on the expiry treats the offer as not yet
// lapsed without a special case. Only what shows a date to the owner, or
// sets a deadline, asks HasEnd first.
var NoExpiry = date.New(9999, time.December, 31)

// HasEnd reports whether the issuer gave the offer an end date.
func (o Offer) HasEnd() bool { return o.Expires != NoExpiry }

// Offer is one offer on one card.
type Offer struct {
	ID   ID      `json:"id"`
	Card card.ID `json:"card"`
	// IssuerRef is the issuer's own id for the offer, when its page exposes
	// one.
	IssuerRef string `json:"issuer_ref,omitempty"`
	// GroupKey is equal for the same offer on different cards of one issuer.
	GroupKey string      `json:"group_key"`
	Merchant merchant.ID `json:"merchant"`
	// MerchantName is the merchant as the issuer spelled it.
	MerchantName string `json:"merchant_name"`
	Title        string `json:"title"`
	Terms        string `json:"terms"`
	// Category is the issuer's own grouping for the offer, such as dining
	// or travel, when its page gives one.
	Category string `json:"category"`
	Reward   Reward `json:"reward"`
	// Expires is the last day the offer can be used, or NoExpiry when the
	// issuer's page shows none.
	Expires date.Date `json:"expires"`
	Status  Status    `json:"status"`
	Hold    Hold      `json:"hold"`
	// Starred is true when the owner marked this one offer as wanted. An
	// offer is also wanted when its merchant is on the watchlist.
	Starred bool `json:"starred"`
	// Archived is true when the owner put the offer away. It is then left
	// out of the offers list, the queue and the alerts, and nothing else
	// about it changes: it is still read, and still counts in card advice.
	Archived bool `json:"archived"`
	// Picked is true on the copy of a held offer that the owner chose.
	Picked bool   `json:"picked"`
	Source Source `json:"source"`
	// FirstSeen and LastSeen are when the offer was first and most recently
	// listed by a capture, or entered and edited by hand.
	FirstSeen time.Time `json:"first_seen_at"`
	LastSeen  time.Time `json:"last_seen_at"`
	// AddedAt and UsedAt are zero until the offer reaches those states.
	AddedAt time.Time `json:"added_at,omitzero"`
	UsedAt  time.Time `json:"used_at,omitzero"`
}

// Live reports whether the offer can still be used: it is available or
// added.
func (o Offer) Live() bool { return o.Status == StatusAvailable || o.Status == StatusAdded }
