package offer

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/clock"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/ids"
	"github.com/chinmay28/cashbacks/internal/merchant"
	"github.com/chinmay28/cashbacks/internal/sqlite"
)

// List returns the offers a filter keeps, soonest expiry first.
func (s *Store) List(_ context.Context, f Filter) ([]Offer, error) {
	q := `SELECT o.* FROM offers o JOIN merchants m ON m.id = o.merchant_id WHERE 1 = 1`
	var args []any
	if len(f.Statuses) > 0 {
		marks := make([]string, len(f.Statuses))
		for i, st := range f.Statuses {
			marks[i] = "?"
			args = append(args, string(st))
		}
		q += ` AND o.status IN (` + strings.Join(marks, ", ") + `)`
	}
	if f.Card != "" {
		q += ` AND o.card_id = ?`
		args = append(args, string(f.Card))
	}
	if f.Merchant != "" {
		q += ` AND o.merchant_id = ?`
		args = append(args, string(f.Merchant))
	}
	if f.Category != "" {
		q += ` AND (o.category = ? COLLATE NOCASE OR m.category = ? COLLATE NOCASE)`
		args = append(args, f.Category, f.Category)
	}
	if !f.ExpiresBy.IsZero() {
		q += ` AND o.expires_on <= ?`
		args = append(args, f.ExpiresBy.String())
	}
	if f.Wanted {
		q += ` AND (o.starred = 1 OR m.watch = 1)`
	}
	if f.Held {
		q += ` AND o.hold <> 'none'`
	}
	switch f.Archived {
	case ArchivedHidden:
		q += ` AND o.archived = 0`
	case ArchivedOnly:
		q += ` AND o.archived = 1`
	}
	if t := strings.TrimSpace(f.Text); t != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(t) + "%"
		q += ` AND (o.merchant_name LIKE ? ESCAPE '\' OR o.title LIKE ? ESCAPE '\' OR m.name LIKE ? ESCAPE '\')`
		args = append(args, like, like, like)
	}
	q += ` ORDER BY o.expires_on, o.merchant_name COLLATE NOCASE, o.id`
	rows, err := s.db.Query(q, args...)
	return fromRows(rows), err
}

// AddManual records an offer the owner typed in.
func (s *Store) AddManual(ctx context.Context, m Manual) (Offer, error) {
	m.MerchantName = strings.TrimSpace(m.MerchantName)
	m.Title = strings.TrimSpace(m.Title)
	if merchant.Normalize(m.MerchantName) == "" || m.Expires.IsZero() {
		return Offer{}, fmt.Errorf("%w: a manual offer needs a merchant and an expiry date", ErrInvalid)
	}
	if err := m.Reward.Validate(); err != nil {
		return Offer{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if m.Title == "" {
		m.Title = m.MerchantName
	}
	now := s.clock.Now()
	var out Offer
	err := s.db.Transaction(func(tx sqlite.Storage) error {
		cards := card.NewStore(tx, s.clock.Now)
		crd, err := cards.Card(m.Card)
		if err != nil {
			return fmt.Errorf("%w: card %q", ErrNotFound, m.Card)
		}
		fp := Fingerprint("", m.MerchantName, m.Reward, m.Expires)
		_, dup, err := sqlite.One(tx, `SELECT id FROM offers WHERE card_id = ? AND fingerprint = ?`, string(crd.ID), fp)
		if err != nil {
			return err
		}
		if dup {
			return fmt.Errorf("%w: %s on this card with the same terms and expiry", ErrConflict, m.MerchantName)
		}
		match, err := merchant.NewStore(tx, s.clock.Now).Resolve(ctx, merchant.Sighting{Name: m.MerchantName})
		if err != nil {
			return err
		}
		out = Offer{
			ID: ID(ids.New()), Card: crd.ID, GroupKey: GroupKey(crd.Issuer, m.MerchantName, m.Reward, m.Expires),
			Merchant: match.Merchant, MerchantName: m.MerchantName, Title: m.Title, Terms: m.Terms,
			Reward: m.Reward, Expires: m.Expires, Status: StatusAvailable, Hold: HoldNone,
			// An offer worth typing in is one the owner wants.
			Starred: true, Source: SourceManual, FirstSeen: now, LastSeen: now,
		}
		ev := EventSeenAvailable
		if m.Added {
			out.Status, out.AddedAt, ev = StatusAdded, now, EventSeenAdded
		}
		if err := insert(tx, out, ev, ""); err != nil {
			return err
		}
		issuer, err := cards.Issuer(crd.Issuer)
		if err != nil {
			return err
		}
		if err := recomputeHolds(tx, issuer, crd.Owner, date.Of(now)); err != nil {
			return err
		}
		out, err = get(tx, out.ID)
		return err
	})
	return out, err
}

// MarkUsed records that the spend for an offer happened at an instant.
func (s *Store) MarkUsed(_ context.Context, id ID, at time.Time) error {
	if at.IsZero() {
		at = s.clock.Now()
	}
	return s.db.Transaction(func(tx sqlite.Storage) error {
		return s.markUsed(tx, id, at, "")
	})
}

// MarkUsedIn marks an offer used inside a transaction the caller holds. The
// reconciler uses it when a transaction shows the spend.
func (s *Store) MarkUsedIn(tx sqlite.Storage, id ID, at time.Time, note string) error {
	return s.markUsed(tx, id, at, note)
}

func (s *Store) markUsed(tx sqlite.Storage, id ID, at time.Time, note string) error {
	o, err := get(tx, id)
	if err != nil {
		return err
	}
	changed, err := apply(tx, &o, EventMarkedUsed, at, "", note)
	if err != nil || !changed {
		return err
	}
	if s.Hooks.Used != nil {
		return s.Hooks.Used(tx, o, date.Of(at.In(s.clock.Now().Location())))
	}
	return nil
}

// UnmarkUsed takes a used mark back.
func (s *Store) UnmarkUsed(_ context.Context, id ID) error {
	return s.db.Transaction(func(tx sqlite.Storage) error {
		o, err := get(tx, id)
		if err != nil {
			return err
		}
		changed, err := apply(tx, &o, EventUnmarkedUsed, s.clock.Now(), "", "")
		if err != nil || !changed {
			return err
		}
		if s.Hooks.Unused != nil {
			return s.Hooks.Unused(tx, o)
		}
		return nil
	})
}

// Star marks one offer as wanted, or clears the mark.
func (s *Store) Star(_ context.Context, id ID, on bool) error {
	if _, err := s.Get(id); err != nil {
		return err
	}
	return s.db.Exec(`UPDATE offers SET starred = ? WHERE id = ?`, sqlite.Bool(on), string(id))
}

// Archive puts an offer away, or brings it back. The same offer on the
// owner's other cards goes with it, so that it is put away once.
func (s *Store) Archive(_ context.Context, id ID, on bool) error {
	o, err := s.Get(id)
	if err != nil {
		return err
	}
	return s.db.Exec(`UPDATE offers SET archived = ? WHERE id = ? OR group_key = ?`, sqlite.Bool(on), string(id), o.GroupKey)
}

// Pick chooses the card for a held offer. See Service.
func (s *Store) Pick(_ context.Context, id ID) error {
	return s.db.Transaction(func(tx sqlite.Storage) error {
		o, err := get(tx, id)
		if err != nil {
			return err
		}
		if o.Picked {
			return nil
		}
		if o.Status != StatusAvailable || o.Hold == HoldNone {
			return fmt.Errorf("%w: offer %q is %s and is not waiting for a pick", ErrNotHeld, id, o.Status)
		}
		cards := card.NewStore(tx, s.clock.Now)
		crd, err := cards.Card(o.Card)
		if err != nil {
			return err
		}
		// One pick per offer: a copy picked earlier on another card is held
		// again.
		err = tx.Exec(`UPDATE offers SET picked = 0 WHERE group_key = ? AND id <> ?
			AND card_id IN (SELECT id FROM cards WHERE issuer_id = ? AND owner = ?)`,
			o.GroupKey, string(id), string(crd.Issuer), crd.Owner)
		if err != nil {
			return err
		}
		if err := tx.Exec(`UPDATE offers SET picked = 1 WHERE id = ?`, string(id)); err != nil {
			return err
		}
		issuer, err := cards.Issuer(crd.Issuer)
		if err != nil {
			return err
		}
		return recomputeHolds(tx, issuer, crd.Owner, clock.Today(s.clock))
	})
}

// EventRecord is one line of an offer's history.
type EventRecord struct {
	At      time.Time `json:"at"`
	Event   Event     `json:"event"`
	From    Status    `json:"from,omitempty"`
	To      Status    `json:"to"`
	Capture string    `json:"capture,omitempty"`
	Note    string    `json:"note,omitempty"`
}

// History returns every status change of an offer, oldest first.
func (s *Store) History(id ID) ([]EventRecord, error) {
	rows, err := s.db.Query(`SELECT * FROM offer_events WHERE offer_id = ? ORDER BY id`, string(id))
	out := make([]EventRecord, len(rows))
	for i, r := range rows {
		out[i] = EventRecord{
			At: r.Time("at"), Event: Event(r.Str("event")), From: Status(r.Str("from_status")),
			To: Status(r.Str("to_status")), Capture: r.Str("capture_id"), Note: r.Str("note"),
		}
	}
	return out, err
}
