// Package clock is where the server gets the time. Nothing in the domain
// packages calls time.Now: they ask a Clock, so that a test can pin the
// instant and the owner's zone.
package clock

import (
	"sync"
	"time"

	"github.com/chinmay28/cashbacks/internal/date"
)

// Clock tells the time in the owner's zone.
type Clock interface {
	// Now returns the current instant, in the owner's zone.
	Now() time.Time
}

// Today returns the owner's calendar day.
func Today(c Clock) date.Date { return date.Of(c.Now()) }

// System is the wall clock read in one zone.
type System struct{ Zone *time.Location }

func (s System) Now() time.Time {
	if s.Zone == nil {
		return time.Now()
	}
	return time.Now().In(s.Zone)
}

// Fixed is a clock a test sets by hand.
type Fixed struct {
	mu sync.Mutex
	t  time.Time
}

// At returns a Fixed clock that reads t.
func At(t time.Time) *Fixed { return &Fixed{t: t} }

func (f *Fixed) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.t
}

// Set moves the clock to t.
func (f *Fixed) Set(t time.Time) {
	f.mu.Lock()
	f.t = t
	f.mu.Unlock()
}

// Advance moves the clock forward by d.
func (f *Fixed) Advance(d time.Duration) {
	f.mu.Lock()
	f.t = f.t.Add(d)
	f.mu.Unlock()
}
