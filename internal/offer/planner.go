package offer

import (
	"context"
	"time"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/settings"
	"github.com/chinmay28/cashbacks/internal/sqlite"
)

// failedAddPause is how long an offer is left alone after an add failed.
const failedAddPause = 24 * time.Hour

// Plan says what the extension may add on a card's offers page. See Planner.
func (s *Store) Plan(_ context.Context, c card.ID, now time.Time) (AddPlan, error) {
	var p AddPlan
	err := s.db.Transaction(func(tx sqlite.Storage) error {
		cards := card.NewStore(tx, s.clock.Now)
		crd, err := cards.Card(c)
		if err != nil {
			return err
		}
		issuer, err := cards.Issuer(crd.Issuer)
		if err != nil {
			return err
		}
		cfg, err := settings.Load(tx)
		if err != nil {
			return err
		}
		p, err = s.plan(tx, crd, issuer, cfg, now)
		return err
	})
	return p, err
}

func (s *Store) plan(tx sqlite.Storage, crd card.Card, is card.Issuer, cfg settings.Settings, now time.Time) (AddPlan, error) {
	p := AddPlan{Add: []PlannedAdd{}, Held: []HeldOffer{}, Sweep: []SweepCard{}}
	if !is.AutoAdd {
		return p, nil
	}
	today := date.Of(now)
	exclusive := is.OfferScope.Exclusive()

	if exclusive {
		since := now.Add(-time.Duration(cfg.SweepWindowHours) * time.Hour)
		rows, err := tx.Query(`SELECT c.id, c.nickname, c.last4 FROM cards c
			WHERE c.issuer_id = ? AND c.owner = ? AND c.id <> ? AND (c.closed_on IS NULL OR c.closed_on > ?)
			  AND NOT EXISTS (SELECT 1 FROM captures k WHERE k.card_id = c.id AND k.complete = 1 AND k.taken_at >= ?)
			ORDER BY c.nickname COLLATE NOCASE, c.id`,
			string(is.ID), crd.Owner, string(crd.ID), today.String(), sqlite.Time(since))
		if err != nil {
			return p, err
		}
		for _, r := range rows {
			p.Sweep = append(p.Sweep, SweepCard{Card: card.ID(r.Str("id")), Nickname: r.Str("nickname"), Last4: r.Str("last4")})
		}
	}

	rows, err := tx.Query(`SELECT * FROM offers WHERE card_id = ? AND status = 'available' AND expires_on >= ?
		ORDER BY expires_on, id`, string(crd.ID), today.String())
	if err != nil {
		return p, err
	}
	for _, o := range fromRows(rows) {
		if o.Hold != HoldNone {
			held, err := s.held(tx, o, is, crd.Owner, today)
			if err != nil {
				return p, err
			}
			p.Held = append(p.Held, held)
			continue
		}
		// Until every card of a one-card issuer has been read, only an offer
		// the owner picked is safe to add.
		if exclusive && len(p.Sweep) > 0 && !o.Picked {
			continue
		}
		_, failed, err := sqlite.One(tx, `SELECT id FROM add_attempts
			WHERE offer_id = ? AND outcome = 'failed' AND finished_at >= ?`,
			string(o.ID), sqlite.Time(now.Add(-failedAddPause)))
		if err != nil {
			return p, err
		}
		if failed {
			continue
		}
		p.Add = append(p.Add, PlannedAdd{
			Offer: o.ID, IssuerRef: o.IssuerRef, Title: o.Title, MerchantName: o.MerchantName, Expires: o.Expires,
		})
	}
	return p, nil
}

// held describes a held offer: every card that shows it, and the card the
// advice engine prefers when it has a view.
func (s *Store) held(tx sqlite.Storage, o Offer, is card.Issuer, owner string, today date.Date) (HeldOffer, error) {
	h := HeldOffer{Offer: o.ID, Title: o.Title, Reason: o.Hold, Cards: []card.ID{}}
	rows, err := tx.Query(`SELECT DISTINCT o.card_id FROM offers o JOIN cards c ON c.id = o.card_id
		WHERE o.group_key = ? AND c.issuer_id = ? AND c.owner = ? AND o.status IN ('available', 'added')
		ORDER BY o.card_id`, o.GroupKey, string(is.ID), owner)
	if err != nil {
		return h, err
	}
	for _, r := range rows {
		h.Cards = append(h.Cards, card.ID(r.Str("card_id")))
	}
	if s.Hooks.Recommend != nil {
		h.Recommended = s.Hooks.Recommend(tx, o.Merchant, h.Cards, today)
	}
	return h, nil
}
