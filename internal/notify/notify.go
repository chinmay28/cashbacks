// Package notify decides what is worth interrupting the owner for and hands
// it to a push transport.
package notify

import (
	"context"
	"time"

	"github.com/chinmay28/cashbacks/internal/money"
)

// Priority separates the weekly digest from an alert about one item.
type Priority string

const (
	PriorityDigest Priority = "digest"
	PriorityAlert  Priority = "alert"
)

// Message is one push notification.
type Message struct {
	Title    string
	Body     string
	Priority Priority
	// Link opens the dashboard at what the message is about.
	Link string
}

// Notifier delivers a Message to the owner's phone. An implementation wraps
// one push transport and holds no policy.
type Notifier interface {
	Send(ctx context.Context, m Message) error
}

// Policy is the owner's alert settings.
type Policy struct {
	// Floor silences valued items worth less than this amount.
	Floor money.Cents
	// LeadDays lists how many days before an item's SafeBy date it alerts,
	// for example 7 and 2. Each lead alerts once per item.
	LeadDays []int
	// DigestDay and DigestHour say when the weekly digest goes out, in the
	// owner's zone.
	DigestDay  time.Weekday
	DigestHour int
}

// Sent remembers which alerts went out, so that none repeats.
type Sent interface {
	// Seen reports whether the alert for the item ref at this lead was sent.
	Seen(ctx context.Context, ref string, leadDays int) (bool, error)
	// Mark records that it was.
	Mark(ctx context.Context, ref string, leadDays int, at time.Time) error
}
