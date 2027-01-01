// Package dated holds the dated value that is neither an offer nor a
// recurring credit: a sign-up bonus spend deadline, a rotating category, a
// free-night certificate, and the annual fee date of each card (C7, P5).
package dated

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/clock"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/ids"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/queue"
	"github.com/chinmay28/cashbacks/internal/settings"
	"github.com/chinmay28/cashbacks/internal/sqlite"
)

// Kind says what an Item is.
type Kind string

const (
	BonusGoal   Kind = "bonus_goal"  // spend Target by Deadline to earn a sign-up bonus
	Rotation    Kind = "rotation"    // a rotating category to activate and use
	Certificate Kind = "certificate" // a free-night certificate or similar award
)

// Errors a Store returns.
var (
	ErrNotFound = errors.New("dated: not found")
	ErrInvalid  = errors.New("dated: invalid")
)

// Item is one piece of dated value the owner entered.
type Item struct {
	ID    string  `json:"id"`
	Kind  Kind    `json:"kind"`
	Card  card.ID `json:"card,omitempty"`
	Title string  `json:"title"`
	Note  string  `json:"note"`
	// Value is what is lost if the item lapses. Zero means the owner gave no
	// figure, and the item ranks after every valued one.
	Value money.Cents `json:"value_cents"`
	// Target and Progress are the spend needed and the spend so far, for a
	// bonus goal.
	Target   money.Cents `json:"target_cents"`
	Progress money.Cents `json:"progress_cents"`
	// Starts is zero for an item that is open already.
	Starts   date.Date `json:"starts,omitzero"`
	Deadline date.Date `json:"deadline"`
	SafeDays int       `json:"safe_days"`
	// DoneAt is set when the owner checks the item off.
	DoneAt time.Time `json:"done_at,omitzero"`
}

// Store keeps dated items in the database.
type Store struct {
	db    sqlite.Storage
	clock clock.Clock
}

// NewStore returns a Store over db.
func NewStore(db sqlite.Storage, c clock.Clock) *Store { return &Store{db: db, clock: c} }

func fromRow(r sqlite.Row) Item {
	return Item{
		ID: r.Str("id"), Kind: Kind(r.Str("kind")), Card: card.ID(r.Str("card_id")), Title: r.Str("title"),
		Note: r.Str("note"), Value: money.Cents(r.Int("value_cents")), Target: money.Cents(r.Int("target_cents")),
		Progress: money.Cents(r.Int("progress_cents")), Starts: r.Date("starts_on"), Deadline: r.Date("deadline_on"),
		SafeDays: int(r.Int("safe_days")), DoneAt: r.Time("done_at"),
	}
}

// List returns every item, soonest deadline first.
func (s *Store) List() ([]Item, error) { return list(s.db) }

func list(st sqlite.Storage) ([]Item, error) {
	rows, err := st.Query(`SELECT * FROM dated_items ORDER BY deadline_on, id`)
	out := make([]Item, len(rows))
	for i, r := range rows {
		out[i] = fromRow(r)
	}
	return out, err
}

// Save stores an item. Without an ID it adds one; with an ID it replaces
// that item, keeping whether it is done.
func (s *Store) Save(it Item) (Item, error) {
	it.Title = strings.TrimSpace(it.Title)
	switch {
	case it.Kind != BonusGoal && it.Kind != Rotation && it.Kind != Certificate:
		return it, fmt.Errorf("%w: kind %q is not known", ErrInvalid, it.Kind)
	case it.Title == "" || it.Deadline.IsZero():
		return it, fmt.Errorf("%w: an item needs a title and a deadline", ErrInvalid)
	case it.Value < 0 || it.Target < 0 || it.Progress < 0 || it.SafeDays < 0:
		return it, fmt.Errorf("%w: a number is negative", ErrInvalid)
	case !it.Starts.IsZero() && it.Starts.After(it.Deadline):
		return it, fmt.Errorf("%w: the item starts after its deadline", ErrInvalid)
	}
	var cardID any
	if it.Card != "" {
		if _, err := card.NewStore(s.db, s.clock.Now).Card(it.Card); err != nil {
			return it, fmt.Errorf("%w: card %q", ErrNotFound, it.Card)
		}
		cardID = string(it.Card)
	}
	if it.ID == "" {
		it.ID = ids.New()
		return it, s.db.Exec(`INSERT INTO dated_items
			(id, kind, card_id, title, note, value_cents, target_cents, progress_cents, starts_on, deadline_on, safe_days, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			it.ID, string(it.Kind), cardID, it.Title, it.Note, int64(it.Value), int64(it.Target), int64(it.Progress),
			sqlite.Date(it.Starts), it.Deadline.String(), it.SafeDays, sqlite.Time(s.clock.Now()))
	}
	if _, ok, err := sqlite.One(s.db, `SELECT id FROM dated_items WHERE id = ?`, it.ID); err != nil || !ok {
		if err == nil {
			err = fmt.Errorf("%w: item %q", ErrNotFound, it.ID)
		}
		return it, err
	}
	return it, s.db.Exec(`UPDATE dated_items SET kind = ?, card_id = ?, title = ?, note = ?, value_cents = ?,
		target_cents = ?, progress_cents = ?, starts_on = ?, deadline_on = ?, safe_days = ? WHERE id = ?`,
		string(it.Kind), cardID, it.Title, it.Note, int64(it.Value), int64(it.Target), int64(it.Progress),
		sqlite.Date(it.Starts), it.Deadline.String(), it.SafeDays, it.ID)
}

// SetDone checks an item off, or takes the check back.
func (s *Store) SetDone(id string, done bool) error {
	if _, ok, err := sqlite.One(s.db, `SELECT id FROM dated_items WHERE id = ?`, id); err != nil || !ok {
		if err == nil {
			err = fmt.Errorf("%w: item %q", ErrNotFound, id)
		}
		return err
	}
	var at any
	if done {
		at = sqlite.Time(s.clock.Now())
	}
	return s.db.Exec(`UPDATE dated_items SET done_at = ? WHERE id = ?`, at, id)
}

// Delete removes an item.
func (s *Store) Delete(id string) error {
	return s.db.Exec(`DELETE FROM dated_items WHERE id = ?`, id)
}

// Source puts the owner's dated items in the queue: those not checked off,
// already started, and, for a bonus goal, short of its target.
type Source struct{ DB sqlite.Storage }

var _ queue.Source = Source{}

func (s Source) Items(_ context.Context, today date.Date) ([]queue.Item, error) {
	all, err := list(s.DB)
	if err != nil {
		return nil, err
	}
	var items []queue.Item
	for _, it := range all {
		if !it.DoneAt.IsZero() || (!it.Starts.IsZero() && it.Starts.After(today)) {
			continue
		}
		q := queue.Item{
			Ref: string(it.Kind) + ":" + it.ID, Title: it.Title, Card: it.Card,
			AtRisk: it.Value, Valued: it.Value > 0, Deadline: it.Deadline,
		}
		if by := it.Deadline.AddDays(-it.SafeDays); !by.Before(today) {
			q.SafeBy = by
		} else if !it.Deadline.Before(today) {
			q.SafeBy = today
		}
		switch it.Kind {
		case BonusGoal:
			left := it.Target - it.Progress
			if it.Target > 0 && left <= 0 {
				continue
			}
			q.Kind, q.Action = queue.KindBonusGoal, "Finish the spend"
			if left > 0 {
				q.Action = fmt.Sprintf("Spend %s more", left)
			}
		case Rotation:
			q.Kind, q.Action = queue.KindRotation, "Activate it and use it"
		case Certificate:
			q.Kind, q.Action = queue.KindCertificate, "Book it"
		}
		items = append(items, q)
	}
	return items, nil
}

// FeeSource puts each card's next annual fee date in the queue once it is
// within the FeeNoticeDays setting, so that the owner decides to keep,
// downgrade or close the card before the fee posts (P5).
type FeeSource struct {
	DB sqlite.Storage
	// Captured, when set, returns the value captured on a card in the
	// membership year that starts on a day. The item's title reports it.
	Captured func(c card.ID, yearStart date.Date) (money.Cents, error)
	// Due, when set, returns the day a card's next fee is expected, going
	// by the statements: a year after the fee last posted. A zero day means
	// it cannot tell. Without it the fee is due on the anniversary of the
	// card's year anchor.
	Due func(c card.Card, today date.Date) (date.Date, error)
}

var _ queue.Source = FeeSource{}

func (s FeeSource) Items(_ context.Context, today date.Date) ([]queue.Item, error) {
	cfg, err := settings.Load(s.DB)
	if err != nil {
		return nil, err
	}
	cards, err := card.NewStore(s.DB, time.Now).OpenCards(today)
	if err != nil {
		return nil, err
	}
	var items []queue.Item
	for _, c := range cards {
		anchor := c.YearAnchor()
		if c.AnnualFee <= 0 || anchor.IsZero() {
			continue
		}
		start, end := card.MembershipYear(anchor, today)
		due := end.AddDays(1) // the anniversary
		if s.Due != nil {
			if due, err = s.Due(c, today); err != nil {
				return nil, err
			}
		}
		// A fee that was due and has not shown on a statement yet is past
		// deciding about.
		if due.IsZero() || due.Before(today) || due.DaysSince(today) > cfg.FeeNoticeDays {
			continue
		}
		title := fmt.Sprintf("%s ···%s: %s annual fee", c.Nickname, c.Last4, c.AnnualFee)
		if s.Captured != nil {
			got, err := s.Captured(c.ID, start)
			if err != nil {
				return nil, err
			}
			title += fmt.Sprintf(", %s captured this year", got)
		}
		by := due.AddDays(-7)
		if by.Before(today) {
			by = today
		}
		items = append(items, queue.Item{
			Ref:      fmt.Sprintf("fee_renewal:%s:%d", c.ID, due.Year),
			Kind:     queue.KindFeeRenewal,
			Title:    title,
			Action:   "Keep, downgrade or close",
			Card:     c.ID,
			AtRisk:   c.AnnualFee,
			Valued:   true,
			Deadline: due,
			SafeBy:   by,
		})
	}
	return items, nil
}
