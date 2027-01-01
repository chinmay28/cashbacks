// Package settings holds what the owner tunes from the dashboard: the alert
// floor, lead days, digest time and margins. Each field is one row of the
// settings table, stored as a JSON value under the field's JSON name.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/sqlite"
)

// Settings is every owner setting. Defaults returns the starting values.
type Settings struct {
	// FloorCents silences alerts for valued items worth less (S4).
	FloorCents money.Cents `json:"floor_cents"`
	// LeadDays lists how many days before an item's safe-by date it alerts.
	LeadDays []int `json:"lead_days"`
	// DigestDay and DigestHour say when the weekly digest goes out.
	DigestDay  time.Weekday `json:"digest_day"`
	DigestHour int          `json:"digest_hour"`
	// OfferMarginDays is taken off an offer's expiry to get its safe-by date.
	OfferMarginDays int `json:"offer_margin_days"`
	// QueueAllAdded puts every added offer in the queue, not only wanted
	// ones.
	QueueAllAdded bool `json:"queue_all_added"`
	// SweepWindowHours is how recent the captures of an issuer's other cards
	// must be before the one-card rule lets anything be added.
	SweepWindowHours int `json:"sweep_window_hours"`
	// UnpostedAfterDays is how long an expected credit may take to post
	// before it is flagged (P3).
	UnpostedAfterDays int `json:"unposted_after_days"`
	// FeeNoticeDays is how far ahead of an annual fee date its review enters
	// the queue (P5).
	FeeNoticeDays int `json:"fee_notice_days"`
	// FeeTexts are the words a statement uses for a card's annual fee. A
	// charge whose description holds one of them, as whole words, is read as
	// the annual fee. An empty list reads no fees.
	FeeTexts []string `json:"fee_texts"`
	// Owner is whose cards a capture registers.
	Owner string `json:"owner"`
	// PortalLinkTemplate is the page that compares portal rates for a store.
	// {slug} is replaced by the merchant's name in lower case with hyphens.
	PortalLinkTemplate string `json:"portal_link_template"`
}

// Defaults returns the settings of a new installation.
func Defaults() Settings {
	return Settings{
		FloorCents:         money.Dollars(10),
		LeadDays:           []int{7, 2},
		DigestDay:          time.Sunday,
		DigestHour:         9,
		OfferMarginDays:    2,
		SweepWindowHours:   24,
		UnpostedAfterDays:  30,
		FeeNoticeDays:      60,
		FeeTexts:           []string{"annual membership fee", "annual fee", "member fee"},
		Owner:              "me",
		PortalLinkTemplate: "https://www.cashbackmonitor.com/cashback-store/{slug}/",
	}
}

// ErrInvalid is wrapped by the error Validate returns.
var ErrInvalid = errors.New("settings: invalid")

// Validate reports the first value that makes no sense.
func (s Settings) Validate() error {
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
	}
	switch {
	case s.FloorCents < 0:
		return bad("floor_cents is negative")
	case len(s.LeadDays) == 0:
		return bad("lead_days is empty")
	case s.DigestDay < time.Sunday || s.DigestDay > time.Saturday:
		return bad("digest_day must be 0 (Sunday) to 6")
	case s.DigestHour < 0 || s.DigestHour > 23:
		return bad("digest_hour must be 0 to 23")
	case s.OfferMarginDays < 0:
		return bad("offer_margin_days is negative")
	case s.SweepWindowHours < 1:
		return bad("sweep_window_hours must be at least 1")
	case s.UnpostedAfterDays < 1:
		return bad("unposted_after_days must be at least 1")
	case s.FeeNoticeDays < 1:
		return bad("fee_notice_days must be at least 1")
	case s.Owner == "":
		return bad("owner is empty")
	}
	for _, t := range s.FeeTexts {
		if strings.TrimSpace(t) == "" {
			return bad("fee_texts holds an empty entry")
		}
	}
	for _, d := range s.LeadDays {
		if d < 1 {
			return bad("lead_days holds %d; each lead must be at least 1", d)
		}
	}
	return nil
}

// Load returns the stored settings. A field that was never saved has its
// default.
func Load(st sqlite.Storage) (Settings, error) {
	s := Defaults()
	rows, err := st.Query(`SELECT key, value FROM settings`)
	if err != nil {
		return s, err
	}
	stored := map[string]json.RawMessage{}
	for _, r := range rows {
		stored[r.Str("key")] = json.RawMessage(r.Str("value"))
	}
	if len(stored) == 0 {
		return s, nil
	}
	doc, err := json.Marshal(stored)
	if err != nil {
		return s, err
	}
	// Unmarshal over the defaults: only stored keys are replaced.
	if err := json.Unmarshal(doc, &s); err != nil {
		return Defaults(), fmt.Errorf("settings: stored value: %w", err)
	}
	return s, nil
}

// Save validates s and stores every field.
func Save(st sqlite.Storage, s Settings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	doc, err := json.Marshal(s)
	if err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(doc, &fields); err != nil {
		return err
	}
	return st.Transaction(func(tx sqlite.Storage) error {
		for k, v := range fields {
			err := tx.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
				ON CONFLICT (key) DO UPDATE SET value = excluded.value`, k, string(v))
			if err != nil {
				return err
			}
		}
		return nil
	})
}
