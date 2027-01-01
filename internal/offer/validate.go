package offer

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/merchant"
)

// Errors the offer package returns. Each is wrapped with what went wrong.
var (
	// ErrInvalidCapture means a capture was refused whole, with nothing
	// applied.
	ErrInvalidCapture = errors.New("offer: invalid capture")
	// ErrInvalid means a manual offer or a request was malformed.
	ErrInvalid = errors.New("offer: invalid")
	// ErrNotFound means no offer, card or add attempt has the id given.
	ErrNotFound = errors.New("offer: not found")
	// ErrConflict means the same offer is already on the card.
	ErrConflict = errors.New("offer: already exists")
	// ErrNotHeld means a pick named an offer that is not waiting for one.
	ErrNotHeld = errors.New("offer: not held")
)

// Validate reports why a reward's numbers make no sense, or nil.
func (r Reward) Validate() error {
	switch r.Kind {
	case PercentBack, FixedBack, PointsPerDollar, FixedPoints:
	default:
		return fmt.Errorf("reward kind %q is not known", r.Kind)
	}
	if r.Rate < 0 || r.Amount < 0 || r.Points < 0 || r.MinSpend < 0 || r.MaxReward < 0 || r.MaxPoints < 0 {
		return errors.New("reward holds a negative number")
	}
	return nil
}

// Validate reports why the server refuses the capture, or nil. now is the
// current instant: a capture stamped more than a day ahead of it is refused.
// Whether the issuer exists is checked against the database at ingest.
func (c Capture) Validate(now time.Time) error {
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: %s", ErrInvalidCapture, fmt.Sprintf(format, a...))
	}
	switch {
	case strings.TrimSpace(c.ID) == "":
		return bad("id is empty")
	case c.Issuer == "":
		return bad("issuer is empty")
	case strings.TrimSpace(c.Adapter) == "":
		return bad("adapter is empty")
	case !card.ValidLast4(c.CardLast4):
		return bad("card_last4 must be exactly four digits")
	case c.TakenAt.IsZero():
		return bad("taken_at is missing")
	case c.TakenAt.After(now.Add(24 * time.Hour)):
		return bad("taken_at is more than a day in the future")
	}
	for i, s := range c.Offers {
		switch {
		case merchant.Normalize(s.MerchantName) == "":
			return bad("offer %d has no merchant name", i)
		case s.Expires.IsZero():
			return bad("offer %d has no expiry date", i)
		case s.State != SeenAvailable && s.State != SeenAdded:
			return bad("offer %d has state %q", i, s.State)
		}
		if err := s.Reward.Validate(); err != nil {
			return bad("offer %d: %v", i, err)
		}
	}
	return nil
}
