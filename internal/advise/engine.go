package advise

import (
	"context"
	"strings"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/clock"
	"github.com/chinmay28/cashbacks/internal/credit"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/merchant"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/offer"
	"github.com/chinmay28/cashbacks/internal/sqlite"
	"github.com/chinmay28/cashbacks/internal/stack"
)

// Advisor recommends cards for a purchase.
type Advisor interface {
	// Recommend returns one Option per open card, best first. Every Option
	// says why in its Reasons.
	Recommend(ctx context.Context, q Query) ([]Option, error)
}

// Engine is the Advisor over the database.
type Engine struct {
	DB    sqlite.Storage
	Clock clock.Clock
}

var _ Advisor = (*Engine)(nil)

func load(st sqlite.Storage, on date.Date) (*snapshot, error) {
	s := &snapshot{
		merchants: map[merchant.ID]merchant.Merchant{},
		rates:     map[string][]EarnRate{},
		states:    map[[2]string]EarnState{},
	}
	var err error
	if s.cards, err = card.NewStore(st, nil).OpenCards(on); err != nil {
		return nil, err
	}
	ms, err := merchant.NewStore(st, nil).List()
	if err != nil {
		return nil, err
	}
	for _, m := range ms {
		s.merchants[m.ID] = m
	}
	rates, err := earnRates(st)
	if err != nil {
		return nil, err
	}
	for _, r := range rates {
		key := strings.ToLower(r.Product)
		s.rates[key] = append(s.rates[key], r)
	}
	states, err := earnStates(st)
	if err != nil {
		return nil, err
	}
	for _, e := range states {
		s.states[[2]string{e.Rate, string(e.Card)}] = e
	}
	if s.points, err = LoadValuer(st); err != nil {
		return nil, err
	}
	rows, err := st.Query(`SELECT * FROM offers WHERE status IN ('available', 'added') AND expires_on >= ?`, on.String())
	if err != nil {
		return nil, err
	}
	s.offers = offer.FromRows(rows)
	if s.credits, err = credit.Current(st, on); err != nil {
		return nil, err
	}
	if s.deals, err = stack.Deals(st, ""); err != nil {
		return nil, err
	}
	s.rules, err = stack.Rules(st)
	return s, err
}

func (e *Engine) on(d date.Date) date.Date {
	if d.IsZero() {
		return clock.Today(e.Clock)
	}
	return d
}

// Recommend answers a Query. See Advisor.
func (e *Engine) Recommend(_ context.Context, q Query) ([]Option, error) {
	q.On = e.on(q.On)
	s, err := load(e.DB, q.On)
	if err != nil {
		return nil, err
	}
	return s.evaluate(q, consumed{}), nil
}

// Assignment is one planned purchase and the card chosen for it.
type Assignment struct {
	Purchase Purchase `json:"purchase"`
	// Best is nil when the owner has no open card.
	Best *Option `json:"best"`
}

// Plan assigns every planned purchase to a card so that expiring value is
// captured first (A5). It is greedy: among the purchases not yet assigned it
// takes the one whose best option holds the layer that lapses soonest, and
// among equals the larger return. An offer is used by one purchase, and a
// credit only up to what is left of it.
func (e *Engine) Plan(_ context.Context, on date.Date) ([]Assignment, error) {
	on = e.on(on)
	s, err := load(e.DB, on)
	if err != nil {
		return nil, err
	}
	todo, err := purchases(e.DB)
	if err != nil {
		return nil, err
	}
	used := consumed{offers: map[string]bool{}, credits: map[string]money.Cents{}}
	out := make([]Assignment, 0, len(todo))
	for len(todo) > 0 {
		pick, pickAt := -1, -1
		var pickOpt *Option
		var pickEnds date.Date
		for i, p := range todo {
			opts := s.evaluate(Query{Merchant: p.Merchant, Category: p.Category, Amount: p.Amount, On: on}, used)
			var best *Option
			var ends date.Date
			if len(opts) > 0 {
				best = &opts[0]
				for _, l := range best.Layers {
					if l.Kind != stack.Earn && !l.Expires.IsZero() && (ends.IsZero() || l.Expires.Before(ends)) {
						ends = l.Expires
					}
				}
			}
			better := pick < 0
			if !better && best != nil {
				switch {
				case pickOpt == nil:
					better = true
				case ends != pickEnds:
					better = !ends.IsZero() && (pickEnds.IsZero() || ends.Before(pickEnds))
				default:
					better = best.Return > pickOpt.Return
				}
			}
			if better {
				pick, pickAt, pickOpt, pickEnds = i, i, best, ends
			}
		}
		if pickOpt != nil {
			for _, l := range pickOpt.Layers {
				switch l.Kind {
				case stack.CardOffer:
					used.offers[strings.TrimPrefix(l.Ref, "offer:")] = true
				case stack.Credit:
					used.credits[l.Ref] += l.Value
				}
			}
		}
		out = append(out, Assignment{Purchase: todo[pick], Best: pickOpt})
		todo = append(todo[:pickAt], todo[pickAt+1:]...)
	}
	return out, nil
}

// Prefer names the card to add a held offer to, among the cards that show
// it: the one that earns most at the merchant. It returns "" when no card
// earns more than the rest, so that it never recommends without a basis.
func Prefer(st sqlite.Storage, m merchant.ID, cards []card.ID, on date.Date) card.ID {
	s, err := load(st, on)
	if err != nil {
		return ""
	}
	among := map[card.ID]bool{}
	for _, c := range cards {
		among[c] = true
	}
	var best card.ID
	var bestValue, second = int64(-1), int64(-1)
	category := s.merchants[m].Category
	for _, c := range s.cards {
		if !among[c.ID] {
			continue
		}
		l, _, _ := s.earn(c, category, assumed, on)
		v := int64(l.Value)
		switch {
		case v > bestValue:
			best, second, bestValue = c.ID, bestValue, v
		case v > second:
			second = v
		}
	}
	if bestValue <= 0 || bestValue == second {
		return ""
	}
	return best
}
