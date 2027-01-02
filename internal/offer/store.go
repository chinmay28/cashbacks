package offer

import (
	"fmt"
	"time"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/clock"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/merchant"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/sqlite"
)

// Hooks lets later phases react to offers without this package knowing them.
// Every hook runs inside the transaction that made the change, so a hook that
// fails undoes the change. A nil hook is skipped.
type Hooks struct {
	// Used runs when an offer is marked used on a day.
	Used func(tx sqlite.Storage, o Offer, on date.Date) error
	// Unused runs when a used mark is taken back.
	Unused func(tx sqlite.Storage, o Offer) error
	// Recommend names the card to prefer for a held offer at a merchant,
	// among the cards that show it. It returns "" when it has no basis.
	Recommend func(tx sqlite.Storage, m merchant.ID, cards []card.ID, on date.Date) card.ID
}

// Store keeps offers in the database. It is the Ingestor, the Planner and
// the Service.
type Store struct {
	db    sqlite.Storage
	clock clock.Clock
	// Hooks may be set once, before the Store is used.
	Hooks Hooks
}

// NewStore returns a Store over db.
func NewStore(db sqlite.Storage, c clock.Clock) *Store {
	return &Store{db: db, clock: c}
}

var (
	_ Ingestor = (*Store)(nil)
	_ Planner  = (*Store)(nil)
	_ Service  = (*Store)(nil)
)

func fromRow(r sqlite.Row) Offer {
	return Offer{
		ID:           ID(r.Str("id")),
		Card:         card.ID(r.Str("card_id")),
		IssuerRef:    r.Str("issuer_ref"),
		GroupKey:     r.Str("group_key"),
		Merchant:     merchant.ID(r.Str("merchant_id")),
		MerchantName: r.Str("merchant_name"),
		Title:        r.Str("title"),
		Terms:        r.Str("terms"),
		Category:     r.Str("category"),
		Reward: Reward{
			Kind:      RewardKind(r.Str("reward_kind")),
			Rate:      money.BasisPoints(r.Int("rate_bp")),
			Amount:    money.Cents(r.Int("amount_cents")),
			Points:    r.Int("points"),
			Program:   r.Str("points_program"),
			MinSpend:  money.Cents(r.Int("min_spend_cents")),
			MaxReward: money.Cents(r.Int("max_reward_cents")),
			MaxPoints: r.Int("max_points"),
		},
		Expires:   r.Date("expires_on"),
		Status:    Status(r.Str("status")),
		Hold:      Hold(r.Str("hold")),
		Starred:   r.Bool("starred"),
		Archived:  r.Bool("archived"),
		Picked:    r.Bool("picked"),
		Source:    Source(r.Str("source")),
		FirstSeen: r.Time("first_seen_at"),
		LastSeen:  r.Time("last_seen_at"),
		AddedAt:   r.Time("added_at"),
		UsedAt:    r.Time("used_at"),
	}
}

// FromRows reads offers from rows of the offers table.
func FromRows(rows []sqlite.Row) []Offer { return fromRows(rows) }

func fromRows(rows []sqlite.Row) []Offer {
	out := make([]Offer, len(rows))
	for i, r := range rows {
		out[i] = fromRow(r)
	}
	return out
}

// Get returns one offer.
func (s *Store) Get(id ID) (Offer, error) { return get(s.db, id) }

func get(st sqlite.Storage, id ID) (Offer, error) {
	row, ok, err := sqlite.One(st, `SELECT * FROM offers WHERE id = ?`, string(id))
	if err != nil {
		return Offer{}, err
	}
	if !ok {
		return Offer{}, fmt.Errorf("%w: offer %q", ErrNotFound, id)
	}
	return fromRow(row), nil
}

// insert writes a new offer and the event that records its first status.
func insert(tx sqlite.Storage, o Offer, ev Event, captureID string) error {
	fp := Fingerprint(o.IssuerRef, o.MerchantName, o.Reward, o.Expires)
	err := tx.Exec(`INSERT INTO offers
		(id, card_id, issuer_ref, fingerprint, group_key, merchant_id, merchant_name, title, terms, category,
		 reward_kind, rate_bp, amount_cents, points, points_program, min_spend_cents, max_reward_cents, max_points,
		 expires_on, status, hold, starred, source, first_seen_at, last_seen_at, added_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'none', ?, ?, ?, ?, ?)`,
		string(o.ID), string(o.Card), o.IssuerRef, fp, o.GroupKey, string(o.Merchant), o.MerchantName,
		o.Title, o.Terms, o.Category,
		string(o.Reward.Kind), int64(o.Reward.Rate), int64(o.Reward.Amount), o.Reward.Points, o.Reward.Program,
		int64(o.Reward.MinSpend), int64(o.Reward.MaxReward), o.Reward.MaxPoints,
		o.Expires.String(), string(o.Status), sqlite.Bool(o.Starred), string(o.Source),
		sqlite.Time(o.FirstSeen), sqlite.Time(o.LastSeen), sqlite.Time(o.AddedAt))
	if err != nil {
		return err
	}
	// The same offer turning up on another card is the offer the owner
	// already put away.
	err = tx.Exec(`UPDATE offers SET archived = 1 WHERE id = ? AND EXISTS
		(SELECT 1 FROM offers x WHERE x.group_key = ? AND x.id <> ? AND x.archived = 1)`,
		string(o.ID), o.GroupKey, string(o.ID))
	if err != nil {
		return err
	}
	return logEvent(tx, o.ID, ev, "", o.Status, o.FirstSeen, captureID, "")
}

func logEvent(tx sqlite.Storage, id ID, ev Event, from, to Status, at time.Time, captureID, note string) error {
	var capture any
	if captureID != "" {
		capture = captureID
	}
	return tx.Exec(`INSERT INTO offer_events (offer_id, at, event, from_status, to_status, capture_id, note)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		string(id), sqlite.Time(at), string(ev), string(from), string(to), capture, note)
}

// apply runs an event through Transition. When the status changes it updates
// the offer, keeps added_at and used_at in step, and writes the event. It
// reports whether anything changed.
func apply(tx sqlite.Storage, o *Offer, ev Event, at time.Time, captureID, note string) (bool, error) {
	to, err := Transition(o.Status, ev)
	if err != nil {
		return false, err
	}
	if to == o.Status {
		return false, nil
	}
	from := o.Status
	o.Status = to
	switch to {
	case StatusAdded:
		if o.AddedAt.IsZero() {
			o.AddedAt = at
		}
		o.UsedAt = time.Time{}
	case StatusAvailable:
		o.AddedAt, o.UsedAt = time.Time{}, time.Time{}
	case StatusUsed:
		o.UsedAt = at
	}
	if to != StatusAvailable {
		// Only an available offer waits for a pick.
		o.Hold, o.Picked = HoldNone, false
	}
	err = tx.Exec(`UPDATE offers SET status = ?, hold = ?, picked = ?, added_at = ?, used_at = ? WHERE id = ?`,
		string(o.Status), string(o.Hold), sqlite.Bool(o.Picked), sqlite.Time(o.AddedAt), sqlite.Time(o.UsedAt), string(o.ID))
	if err != nil {
		return false, err
	}
	return true, logEvent(tx, o.ID, ev, from, to, at, captureID, note)
}

// expire raises EventExpired on every offer past its expiry date, on one card
// or, with an empty card, on all of them.
func expire(tx sqlite.Storage, c card.ID, today date.Date, at time.Time, captureID string) (int, error) {
	q := `SELECT * FROM offers WHERE expires_on < ? AND status IN ('available', 'added', 'gone')`
	args := []any{today.String()}
	if c != "" {
		q += ` AND card_id = ?`
		args = append(args, string(c))
	}
	rows, err := tx.Query(q, args...)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, o := range fromRows(rows) {
		changed, err := apply(tx, &o, EventExpired, at, captureID, "")
		if err != nil {
			return n, err
		}
		if changed {
			n++
		}
	}
	return n, nil
}

// ExpireAll raises EventExpired on every offer past its expiry date. The
// nightly job calls it, for cards whose offers pages are not being opened.
func (s *Store) ExpireAll() (int, error) {
	var n int
	err := s.db.Transaction(func(tx sqlite.Storage) error {
		var err error
		n, err = expire(tx, "", clock.Today(s.clock), s.clock.Now(), "")
		return err
	})
	return n, err
}

// recomputeHolds sets the hold of every available offer on one owner's cards
// at one issuer.
//
// At an issuer that allows an offer on every card nothing is held. Otherwise
// an available offer is held when another open card shows the same live
// offer, unless the owner picked this copy.
func recomputeHolds(tx sqlite.Storage, is card.Issuer, owner string, today date.Date) error {
	const cardsOf = `(SELECT id FROM cards WHERE issuer_id = ?1 AND owner = ?2)`
	if !is.OfferScope.Exclusive() {
		return tx.Exec(`UPDATE offers SET hold = 'none' WHERE hold <> 'none' AND card_id IN `+cardsOf,
			string(is.ID), owner)
	}
	return tx.Exec(`UPDATE offers SET hold = CASE
			WHEN picked = 1 THEN 'none'
			WHEN group_key IN (
				SELECT o.group_key FROM offers o JOIN cards c ON c.id = o.card_id
				WHERE c.issuer_id = ?1 AND c.owner = ?2 AND (c.closed_on IS NULL OR c.closed_on > ?3)
				  AND o.status IN ('available', 'added') AND o.expires_on >= ?3
				GROUP BY o.group_key HAVING COUNT(DISTINCT o.card_id) > 1
			) THEN 'one_card'
			ELSE 'none' END
		WHERE status = 'available' AND card_id IN `+cardsOf,
		string(is.ID), owner, today.String())
}

// LastCaptures returns when each card's offers were last read in full.
func (s *Store) LastCaptures() (map[card.ID]time.Time, error) {
	rows, err := s.db.Query(`SELECT card_id, MAX(taken_at) AS at FROM captures WHERE complete = 1 GROUP BY card_id`)
	out := make(map[card.ID]time.Time, len(rows))
	for _, r := range rows {
		out[card.ID(r.Str("card_id"))] = r.Time("at")
	}
	return out, err
}
