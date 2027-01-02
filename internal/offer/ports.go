package offer

import (
	"context"
	"time"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/merchant"
)

// Ingestor takes what the extension sends.
type Ingestor interface {
	// Ingest applies a capture exactly once and returns what changed and
	// what to add. A capture whose ID was applied before changes nothing
	// and gets the first Result back with Duplicate set. A capture for a
	// card the server does not know registers the card, with CardLabel as
	// its nickname.
	Ingest(ctx context.Context, c Capture) (Result, error)
	// Report records how planned adds ended and moves each added offer to
	// StatusAdded. Reporting the same attempt twice changes nothing.
	Report(ctx context.Context, reports []AddReport) error
}

// Filter narrows a list of offers. A zero field does not filter.
type Filter struct {
	Statuses []Status
	Card     card.ID
	Merchant merchant.ID
	Category string
	// ExpiresBy keeps offers that expire on or before this date.
	ExpiresBy date.Date
	// Wanted keeps offers that are starred or whose merchant is on the
	// watchlist.
	Wanted bool
	// Held keeps offers that wait for a card pick.
	Held bool
	// Text matches the merchant name and the title.
	Text string
	// Archived says what to do with offers the owner put away. The zero
	// value leaves them out.
	Archived ArchiveFilter
}

// ArchiveFilter chooses between offers in view and offers put away.
type ArchiveFilter string

const (
	ArchivedHidden ArchiveFilter = ""     // only offers in view
	ArchivedOnly   ArchiveFilter = "only" // only offers put away
	ArchivedAny    ArchiveFilter = "any"  // both
)

// Manual is an offer the owner types in, for an issuer with no adapter.
type Manual struct {
	Card         card.ID
	MerchantName string
	Title        string
	Terms        string
	Reward       Reward
	Expires      date.Date
	// Added says whether the offer is already on the card.
	Added bool
}

// Service is what the owner can do to offers from the dashboard.
type Service interface {
	List(ctx context.Context, f Filter) ([]Offer, error)
	AddManual(ctx context.Context, m Manual) (Offer, error)
	// MarkUsed records that the spend for an offer happened.
	MarkUsed(ctx context.Context, id ID, at time.Time) error
	// UnmarkUsed takes a used mark back.
	UnmarkUsed(ctx context.Context, id ID) error
	// Star marks one offer as wanted, or clears the mark, whatever its
	// merchant.
	Star(ctx context.Context, id ID, on bool) error
	// Archive puts an offer away, or brings it back, together with the
	// same offer on the owner's other cards.
	Archive(ctx context.Context, id ID, on bool) error
	// Pick chooses the card for a held offer. id names the offer on the
	// card the owner picked. That offer is released for adding. Its copies
	// on the issuer's other cards stay held until a capture shows them
	// gone.
	Pick(ctx context.Context, id ID) error
}
