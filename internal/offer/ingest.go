package offer

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/ids"
	"github.com/chinmay28/cashbacks/internal/merchant"
	"github.com/chinmay28/cashbacks/internal/settings"
	"github.com/chinmay28/cashbacks/internal/sqlite"
)

// Ingest applies a capture in one transaction. See Ingestor.
func (s *Store) Ingest(ctx context.Context, c Capture) (Result, error) {
	now := s.clock.Now()
	if err := c.Validate(now); err != nil {
		return Result{}, err
	}
	var res Result
	err := s.db.Transaction(func(tx sqlite.Storage) error {
		// 1. A capture seen before changes nothing.
		row, seen, err := sqlite.One(tx, `SELECT result_json FROM captures WHERE id = ?`, c.ID)
		if err != nil {
			return err
		}
		if seen {
			if err := json.Unmarshal([]byte(row.Str("result_json")), &res); err != nil {
				return fmt.Errorf("offer: stored result of capture %s: %w", c.ID, err)
			}
			res.Duplicate = true
			return nil
		}

		cfg, err := settings.Load(tx)
		if err != nil {
			return err
		}
		cards := card.NewStore(tx, s.clock.Now)
		issuer, err := cards.Issuer(c.Issuer)
		if err != nil {
			return fmt.Errorf("%w: issuer %q is not known", ErrInvalidCapture, c.Issuer)
		}
		today := date.Of(now)

		// 2. Find the card, or register it.
		crd, _, err := cards.FindOrCreate(c.Issuer, c.CardLast4, cfg.Owner, c.CardLabel)
		if err != nil {
			return err
		}
		// The capture row goes in first: the events below refer to it.
		err = tx.Exec(`INSERT INTO captures
			(id, issuer_id, card_id, taken_at, received_at, complete, adapter, offer_count, result_json)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, '{}')`,
			c.ID, string(c.Issuer), string(crd.ID), sqlite.Time(c.TakenAt), sqlite.Time(now),
			sqlite.Bool(c.Complete), c.Adapter, len(c.Offers))
		if err != nil {
			return err
		}
		res = Result{CaptureID: c.ID}

		// 3. Each offer the capture lists.
		merchants := merchant.NewStore(tx, s.clock.Now)
		listed := map[string]bool{}
		for _, sg := range c.Offers {
			fp := Fingerprint(sg.IssuerRef, sg.MerchantName, sg.Reward, sg.Expires)
			if listed[fp] {
				continue // the page listed one offer twice
			}
			listed[fp] = true
			created, changed, err := s.sight(ctx, tx, merchants, crd, c, sg, fp)
			if err != nil {
				return err
			}
			switch {
			case created:
				res.New++
			case changed:
				res.Updated++
			}
		}

		// 4. Only a complete capture can find an offer missing.
		if c.Complete {
			rows, err := tx.Query(`SELECT * FROM offers
				WHERE card_id = ? AND source = 'capture' AND status IN ('available', 'added')`, string(crd.ID))
			if err != nil {
				return err
			}
			for _, row := range rows {
				if listed[row.Str("fingerprint")] {
					continue
				}
				o := fromRow(row)
				changed, err := apply(tx, &o, EventMissing, c.TakenAt, c.ID, "")
				if err != nil {
					return err
				}
				if changed {
					res.Gone++
				}
			}
		}

		// 5. Whatever is past its date has expired.
		if _, err := expire(tx, crd.ID, today, now, c.ID); err != nil {
			return err
		}

		// 6. Holds, for every card of this owner at the issuer.
		if err := recomputeHolds(tx, issuer, crd.Owner, today); err != nil {
			return err
		}

		// 7. The plan, its add log rows, and the stored result.
		res.Plan, err = s.plan(tx, crd, issuer, cfg, now)
		if err != nil {
			return err
		}
		for i := range res.Plan.Add {
			a := &res.Plan.Add[i]
			a.Attempt = ids.New()
			o, err := get(tx, a.Offer)
			if err != nil {
				return err
			}
			by := "auto"
			if o.Picked {
				by = "pick"
			}
			err = tx.Exec(`UPDATE add_attempts SET outcome = 'skipped', finished_at = ?, error = 'superseded by a newer plan'
				WHERE offer_id = ? AND outcome = 'pending'`, sqlite.Time(now), string(a.Offer))
			if err != nil {
				return err
			}
			err = tx.Exec(`INSERT INTO add_attempts (id, offer_id, card_id, requested_by, planned_at) VALUES (?, ?, ?, ?, ?)`,
				a.Attempt, string(a.Offer), string(crd.ID), by, sqlite.Time(now))
			if err != nil {
				return err
			}
		}
		doc, err := json.Marshal(res)
		if err != nil {
			return err
		}
		return tx.Exec(`UPDATE captures SET result_json = ? WHERE id = ?`, string(doc), c.ID)
	})
	return res, err
}

// sight applies one listed offer: it inserts an offer the card has not
// carried before, and otherwise moves the known one through Transition and
// refreshes what the page says about it.
func (s *Store) sight(ctx context.Context, tx sqlite.Storage, merchants *merchant.Store, crd card.Card,
	c Capture, sg Sighting, fp string) (created, changed bool, err error) {

	ev, status := EventSeenAvailable, StatusAvailable
	if sg.State == SeenAdded {
		ev, status = EventSeenAdded, StatusAdded
	}
	row, known, err := sqlite.One(tx, `SELECT * FROM offers WHERE card_id = ? AND fingerprint = ?`, string(crd.ID), fp)
	if err != nil {
		return false, false, err
	}
	group := GroupKey(c.Issuer, sg.MerchantName, sg.Reward, sg.Expires)
	if !known {
		m, err := merchants.Resolve(ctx, merchant.Sighting{Name: sg.MerchantName})
		if err != nil {
			return false, false, err
		}
		// The issuer's category fills in a store that has none, so that
		// card advice knows a restaurant from a grocer. The owner's own
		// choice is never overwritten.
		if cat := strings.ToLower(strings.TrimSpace(sg.Category)); cat != "" {
			err := tx.Exec(`UPDATE merchants SET category = ? WHERE id = ? AND category = ''`, cat, string(m.Merchant))
			if err != nil {
				return false, false, err
			}
		}
		o := Offer{
			ID: ID(ids.New()), Card: crd.ID, IssuerRef: sg.IssuerRef, GroupKey: group,
			Merchant: m.Merchant, MerchantName: sg.MerchantName, Title: sg.Title, Terms: sg.Terms,
			Category: sg.Category, Reward: sg.Reward, Expires: sg.Expires, Status: status,
			Source: SourceCapture, FirstSeen: c.TakenAt, LastSeen: c.TakenAt,
		}
		if status == StatusAdded {
			o.AddedAt = c.TakenAt
		}
		return true, false, insert(tx, o, ev, c.ID)
	}

	o := fromRow(row)
	changed, err = apply(tx, &o, ev, c.TakenAt, c.ID, "")
	if err != nil {
		return false, false, err
	}
	// An offer the issuer gives an id keeps its row when its wording, terms
	// or expiry change.
	if o.Title != sg.Title || o.Terms != sg.Terms || o.Category != sg.Category ||
		o.Reward != sg.Reward || o.Expires != sg.Expires || o.MerchantName != sg.MerchantName {
		changed = true
		if o.MerchantName != sg.MerchantName {
			m, err := merchants.Resolve(ctx, merchant.Sighting{Name: sg.MerchantName})
			if err != nil {
				return false, false, err
			}
			o.Merchant = m.Merchant
		}
	}
	last := o.LastSeen
	if c.TakenAt.After(last) {
		last = c.TakenAt
	}
	err = tx.Exec(`UPDATE offers SET merchant_id = ?, merchant_name = ?, title = ?, terms = ?, category = ?, group_key = ?,
			reward_kind = ?, rate_bp = ?, amount_cents = ?, points = ?, points_program = ?,
			min_spend_cents = ?, max_reward_cents = ?, max_points = ?, expires_on = ?, last_seen_at = ?
		WHERE id = ?`,
		string(o.Merchant), sg.MerchantName, sg.Title, sg.Terms, sg.Category, group,
		string(sg.Reward.Kind), int64(sg.Reward.Rate), int64(sg.Reward.Amount), sg.Reward.Points, sg.Reward.Program,
		int64(sg.Reward.MinSpend), int64(sg.Reward.MaxReward), sg.Reward.MaxPoints, sg.Expires.String(),
		sqlite.Time(last), string(o.ID))
	return false, changed, err
}

// Report records how planned adds ended. See Ingestor.
func (s *Store) Report(_ context.Context, reports []AddReport) error {
	now := s.clock.Now()
	return s.db.Transaction(func(tx sqlite.Storage) error {
		for _, r := range reports {
			switch r.Outcome {
			case OutcomeAdded, OutcomeFailed, OutcomeSkipped:
			default:
				return fmt.Errorf("%w: outcome %q", ErrInvalid, r.Outcome)
			}
			row, ok, err := sqlite.One(tx, `SELECT offer_id, outcome FROM add_attempts WHERE id = ?`, r.Attempt)
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("%w: add attempt %q", ErrNotFound, r.Attempt)
			}
			if row.Str("outcome") != "pending" {
				continue // reported before, or superseded
			}
			at := r.At
			if at.IsZero() {
				at = now
			}
			err = tx.Exec(`UPDATE add_attempts SET outcome = ?, error = ?, finished_at = ? WHERE id = ?`,
				string(r.Outcome), r.Error, sqlite.Time(at), r.Attempt)
			if err != nil {
				return err
			}
			if r.Outcome != OutcomeAdded {
				continue // a failed add changes nothing but the log
			}
			o, err := get(tx, ID(row.Str("offer_id")))
			if err != nil {
				return err
			}
			if _, err := Transition(o.Status, EventAddSucceeded); err != nil {
				continue // the offer lapsed meanwhile; the log still says it was added
			}
			if _, err := apply(tx, &o, EventAddSucceeded, at, "", "attempt "+r.Attempt); err != nil {
				return err
			}
		}
		return nil
	})
}

// Attempt is one line of the add log (O11).
type Attempt struct {
	ID          string    `json:"id"`
	Offer       ID        `json:"offer"`
	Card        card.ID   `json:"card"`
	Merchant    string    `json:"merchant_name"`
	Title       string    `json:"title"`
	RequestedBy string    `json:"requested_by"`
	PlannedAt   time.Time `json:"planned_at"`
	FinishedAt  time.Time `json:"finished_at,omitzero"`
	Outcome     string    `json:"outcome"`
	Error       string    `json:"error,omitempty"`
}

// AddLog returns the most recent planned adds, newest first.
func (s *Store) AddLog(limit int) ([]Attempt, error) {
	rows, err := s.db.Query(`SELECT a.*, o.merchant_name, o.title FROM add_attempts a JOIN offers o ON o.id = a.offer_id
		ORDER BY a.planned_at DESC, a.id DESC LIMIT ?`, limit)
	out := make([]Attempt, len(rows))
	for i, r := range rows {
		out[i] = Attempt{
			ID: r.Str("id"), Offer: ID(r.Str("offer_id")), Card: card.ID(r.Str("card_id")),
			Merchant: r.Str("merchant_name"), Title: r.Str("title"), RequestedBy: r.Str("requested_by"),
			PlannedAt: r.Time("planned_at"), FinishedAt: r.Time("finished_at"),
			Outcome: r.Str("outcome"), Error: r.Str("error"),
		}
	}
	return out, err
}
