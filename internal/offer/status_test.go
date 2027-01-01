package offer

import (
	"errors"
	"testing"
)

func TestTransition(t *testing.T) {
	// invalid marks a pair that must be refused.
	const invalid Status = ""

	events := []Event{
		EventSeenAvailable,
		EventSeenAdded,
		EventMissing,
		EventAddSucceeded,
		EventMarkedUsed,
		EventUnmarkedUsed,
		EventExpired,
	}
	// Each row gives the status reached for every event, in the order above.
	want := map[Status][]Status{
		StatusAvailable: {StatusAvailable, StatusAdded, StatusGone, StatusAdded, StatusUsed, invalid, StatusExpired},
		StatusAdded:     {StatusAvailable, StatusAdded, StatusGone, StatusAdded, StatusUsed, invalid, StatusExpired},
		StatusUsed:      {StatusUsed, StatusUsed, StatusUsed, StatusUsed, StatusUsed, StatusAdded, StatusUsed},
		StatusExpired:   {StatusAvailable, StatusAdded, StatusExpired, invalid, StatusUsed, invalid, StatusExpired},
		StatusGone:      {StatusAvailable, StatusAdded, StatusGone, StatusAdded, StatusUsed, invalid, StatusExpired},
	}

	for from, row := range want {
		if len(row) != len(events) {
			t.Fatalf("row for %q has %d entries, want %d", from, len(row), len(events))
		}
		for i, ev := range events {
			got, err := Transition(from, ev)
			if row[i] == invalid {
				if !errors.Is(err, ErrInvalidTransition) {
					t.Errorf("Transition(%q, %q) error = %v, want ErrInvalidTransition", from, ev, err)
				}
				if got != from {
					t.Errorf("Transition(%q, %q) = %q on error, want the status unchanged", from, ev, got)
				}
				continue
			}
			if err != nil {
				t.Errorf("Transition(%q, %q) error = %v", from, ev, err)
				continue
			}
			if got != row[i] {
				t.Errorf("Transition(%q, %q) = %q, want %q", from, ev, got, row[i])
			}
		}
	}
}

func TestTransitionRefusesWhatItDoesNotKnow(t *testing.T) {
	if _, err := Transition("nonsense", EventExpired); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("unknown status: error = %v, want ErrInvalidTransition", err)
	}
	if _, err := Transition(StatusAdded, "nonsense"); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("unknown event: error = %v, want ErrInvalidTransition", err)
	}
}
