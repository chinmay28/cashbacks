package offer

import (
	"errors"
	"fmt"
)

// Status is where an offer stands.
type Status string

const (
	StatusAvailable Status = "available" // on the issuer's page, not on the card
	StatusAdded     Status = "added"     // on the card; the spend is not known to have happened
	StatusUsed      Status = "used"      // the owner, or a matched transaction, says the spend happened
	StatusExpired   Status = "expired"   // its expiry date has passed
	StatusGone      Status = "gone"      // off the issuer's page before its expiry date
)

// Event is something that can change an offer's Status.
type Event string

const (
	EventSeenAvailable Event = "seen_available" // a capture lists the offer as not added
	EventSeenAdded     Event = "seen_added"     // a capture lists the offer as added
	EventMissing       Event = "missing"        // a complete capture does not list the offer
	EventAddSucceeded  Event = "add_succeeded"  // the extension added the offer
	EventMarkedUsed    Event = "marked_used"    // the owner, or a matched transaction, says it was used
	EventUnmarkedUsed  Event = "unmarked_used"  // the owner takes a used mark back
	EventExpired       Event = "expired"        // today is past the expiry date
)

// ErrInvalidTransition is returned by Transition for an event that has no
// meaning in the offer's status.
var ErrInvalidTransition = errors.New("offer: invalid transition")

var transitions = map[Status]map[Event]Status{
	StatusAvailable: {
		EventSeenAvailable: StatusAvailable,
		EventSeenAdded:     StatusAdded,
		EventMissing:       StatusGone,
		EventAddSucceeded:  StatusAdded,
		EventMarkedUsed:    StatusUsed,
		EventExpired:       StatusExpired,
	},
	StatusAdded: {
		EventSeenAvailable: StatusAvailable,
		EventSeenAdded:     StatusAdded,
		EventMissing:       StatusGone,
		EventAddSucceeded:  StatusAdded,
		EventMarkedUsed:    StatusUsed,
		EventExpired:       StatusExpired,
	},
	StatusUsed: {
		EventSeenAvailable: StatusUsed,
		EventSeenAdded:     StatusUsed,
		EventMissing:       StatusUsed,
		EventAddSucceeded:  StatusUsed,
		EventMarkedUsed:    StatusUsed,
		EventUnmarkedUsed:  StatusAdded,
		EventExpired:       StatusUsed,
	},
	StatusExpired: {
		EventSeenAvailable: StatusAvailable,
		EventSeenAdded:     StatusAdded,
		EventMissing:       StatusExpired,
		EventMarkedUsed:    StatusUsed,
		EventExpired:       StatusExpired,
	},
	StatusGone: {
		EventSeenAvailable: StatusAvailable,
		EventSeenAdded:     StatusAdded,
		EventMissing:       StatusGone,
		EventAddSucceeded:  StatusAdded,
		EventMarkedUsed:    StatusUsed,
		EventExpired:       StatusExpired,
	},
}

// Transition returns the status an offer moves to when ev happens while it is
// in status from.
//
// The rules in words:
//   - What a capture sees replaces what was known, except that a used offer
//     stays used: the owner's word outranks the page.
//   - Only a complete capture raises EventMissing. It turns an offer that is
//     still live to gone.
//   - A used mark can be taken back, which returns the offer to added.
//   - An offer that lapsed or vanished can still be marked used, for a spend
//     that happened in time.
//   - An offer seen again after it lapsed or vanished is live again. This
//     covers an issuer extending an expiry date.
//
// A failed add raises no event: the offer stays as it was and the failure is
// written to the add log.
//
// Transition is pure. For a pair it has no rule for it returns from unchanged
// and an error that wraps ErrInvalidTransition.
func Transition(from Status, ev Event) (Status, error) {
	to, ok := transitions[from][ev]
	if !ok {
		return from, fmt.Errorf("%w: %q in status %q", ErrInvalidTransition, ev, from)
	}
	return to, nil
}
