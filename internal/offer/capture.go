package offer

import (
	"time"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/date"
)

// SightingState is how a capture saw one offer.
type SightingState string

const (
	SeenAvailable SightingState = "available" // listed, not on the card
	SeenAdded     SightingState = "added"     // listed as on the card
)

// Sighting is one offer as it appeared on an issuer's page.
type Sighting struct {
	// IssuerRef is the issuer's own id for the offer when the page exposes
	// one, and empty otherwise.
	IssuerRef    string        `json:"issuer_ref,omitempty"`
	MerchantName string        `json:"merchant_name"`
	Title        string        `json:"title"`
	Terms        string        `json:"terms,omitempty"`
	Category     string        `json:"category,omitempty"`
	Reward       Reward        `json:"reward"`
	Expires      date.Date     `json:"expires"`
	State        SightingState `json:"state"`
}

// Capture is one reading of one card's offers page by the extension. Captures
// are the only way an issuer's offers enter the system.
type Capture struct {
	// ID is a UUID made by the extension. It is the idempotency key: a
	// capture sent twice is applied once.
	ID     string        `json:"id"`
	Issuer card.IssuerID `json:"issuer"`
	// CardLast4 is the last four digits the page shows for the card in view.
	CardLast4 string `json:"card_last4"`
	// CardLabel is the page's own name for the card. It becomes the nickname
	// when the card is new to the server.
	CardLabel string    `json:"card_label,omitempty"`
	TakenAt   time.Time `json:"taken_at"`
	// Complete is true when every offer of the card was read, available and
	// added alike. Only a complete capture can conclude that an offer is
	// gone.
	Complete bool `json:"complete"`
	// Adapter names the extension adapter and its version, for example
	// "amex/1", so that a bad reading can be traced to the code that made
	// it.
	Adapter string     `json:"adapter"`
	Offers  []Sighting `json:"offers"`
}

// Result is the server's answer to a Capture.
type Result struct {
	CaptureID string `json:"capture_id"`
	// Duplicate is true when the capture was applied before. The counts and
	// the plan are then those of the first time.
	Duplicate bool `json:"duplicate"`
	// New, Updated and Gone count the offers the capture created, changed
	// and found missing.
	New     int     `json:"new"`
	Updated int     `json:"updated"`
	Gone    int     `json:"gone"`
	Plan    AddPlan `json:"plan"`
}
