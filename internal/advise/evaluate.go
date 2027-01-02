package advise

import (
	"fmt"
	"sort"
	"strings"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/credit"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/merchant"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/offer"
	"github.com/chinmay28/cashbacks/internal/stack"
)

// Query asks which card to use for one purchase.
type Query struct {
	// Merchant is empty for a lookup by category alone.
	Merchant merchant.ID
	// Category overrides the merchant's own category when set.
	Category string
	// Amount is the purchase. Zero means unknown: figures then assume $100.
	Amount money.Cents
	On     date.Date
}

// Layer is one way the purchase earns or saves.
type Layer struct {
	Kind  stack.LayerKind `json:"kind"`
	Value money.Cents     `json:"value_cents"`
	Note  string          `json:"note"`
	// Ref is the offer, credit window or deal the layer comes from.
	Ref string `json:"ref,omitempty"`
	// Expires is the last day the layer's value can be had. Zero means it
	// does not lapse.
	Expires date.Date `json:"expires,omitzero"`
}

// Option is one card with the best set of layers that stack on it.
type Option struct {
	Card card.ID `json:"card"`
	// Return is the total of Layers.
	Return money.Cents `json:"return_cents"`
	Layers []Layer     `json:"layers"`
	// Unconfirmed is true when two of the layers are not confirmed to
	// combine (K4). ConfirmedReturn is then the best total that uses
	// confirmed combinations only.
	Unconfirmed     bool        `json:"unconfirmed"`
	ConfirmedReturn money.Cents `json:"confirmed_return_cents"`
	// Reasons say why, layer by layer, and what was left out (A3).
	Reasons []string `json:"reasons"`
}

// assumed is the purchase the figures are worked on when none is given.
const assumed = money.Cents(10000)

// snapshot is everything an evaluation reads, loaded once.
type snapshot struct {
	cards     []card.Card
	merchants map[merchant.ID]merchant.Merchant
	rates     map[string][]EarnRate // by product in lower case
	states    map[[2]string]EarnState
	points    Valuer
	offers    []offer.Offer   // live, at any merchant
	credits   []credit.Status // windows open on the day
	deals     []stack.Deal
	rules     []stack.Rule
}

// consumed is what earlier purchases of a plan have used up.
type consumed struct {
	offers  map[string]bool
	credits map[string]money.Cents
}

func creditRef(s credit.Status) string {
	return fmt.Sprintf("credit:%s:%s:%s", s.Rule.ID, s.Card, s.Window.Start)
}

// rateValue returns what a rate pays on an amount, and a hint when its
// points have no value set.
func (s *snapshot) rateValue(r EarnRate, amount money.Cents) (money.Cents, string) {
	if r.Kind == Cash {
		return r.Rate.Of(amount), ""
	}
	v, ok := s.points.Value(r.Program, int64(amount)*r.PointsX100/10000)
	if !ok {
		return 0, fmt.Sprintf("No value is set for %s points, so they count as nothing.", r.Program)
	}
	return v, ""
}

// earn returns the card's best earn layer for a category, its base-rate
// layer, and hints about rates that did not apply.
func (s *snapshot) earn(c card.Card, category string, amount money.Cents, on date.Date) (best, base Layer, hints []string) {
	best, base = Layer{Kind: stack.Earn, Note: "No earn rate recorded"}, Layer{Kind: stack.Earn, Note: "No earn rate recorded"}
	var baseRate *EarnRate
	rates := s.rates[strings.ToLower(c.Product)]
	for i, r := range rates {
		if r.Category == "" && r.active(on) {
			baseRate = &rates[i]
			v, hint := s.rateValue(r, amount)
			if hint != "" {
				hints = append(hints, hint)
			}
			base = Layer{Kind: stack.Earn, Value: v, Note: r.describe()}
		}
	}
	best = base
	if category == "" {
		return best, base, hints
	}
	for _, r := range rates {
		if r.Category != category || !r.active(on) {
			continue
		}
		st := s.states[[2]string{r.ID, string(c.ID)}]
		if r.NeedsActivation && !st.Activated {
			hints = append(hints, fmt.Sprintf("Activate %s on this card to earn it.", r.describe()))
			continue
		}
		at, note := amount, r.describe()
		var rest money.Cents
		if r.Cap > 0 {
			spent := money.Cents(0)
			if st.PeriodStart == periodStart(on, r.CapPeriod) {
				spent = st.CapSpent
			}
			room := r.Cap - spent
			if room < 0 {
				room = 0
			}
			if room < amount {
				at, rest = room, amount-room
				note += fmt.Sprintf(" on the %s left under its %s cap", room, r.Cap)
			}
		}
		v, hint := s.rateValue(r, at)
		if hint != "" {
			hints = append(hints, hint)
		}
		if rest > 0 && baseRate != nil {
			bv, _ := s.rateValue(*baseRate, rest)
			v += bv
		}
		if v > best.Value {
			best = Layer{Kind: stack.Earn, Value: v, Note: note, Expires: r.Ends}
		}
	}
	return best, base, hints
}

// offerValue returns what an offer pays on a purchase, and whether that is
// known.
func offerValue(r offer.Reward, amount money.Cents, p offer.PointValuer) (money.Cents, bool) {
	switch r.Kind {
	case offer.FixedBack:
		return r.Amount, r.Amount > 0
	case offer.PercentBack:
		v := r.Rate.Of(amount)
		if r.MaxReward > 0 && v > r.MaxReward {
			v = r.MaxReward
		}
		return v, r.Rate > 0
	case offer.FixedPoints:
		return p.Value(r.Program, r.Points)
	case offer.PointsPerDollar:
		n := r.Points * (int64(amount) / 100)
		if r.MaxPoints > 0 && n > r.MaxPoints {
			n = r.MaxPoints
		}
		return p.Value(r.Program, n)
	}
	return 0, false
}

// evaluate returns one Option per open card, best first. It is pure over the
// snapshot: it reads nothing else and changes nothing.
func (s *snapshot) evaluate(q Query, used consumed) []Option {
	amount := q.Amount
	var notes []string
	if amount <= 0 {
		amount = assumed
		notes = append(notes, fmt.Sprintf("No amount given: figures assume a %s purchase.", assumed))
	}
	category := strings.ToLower(strings.TrimSpace(q.Category))
	if category == "" && q.Merchant != "" {
		category = s.merchants[q.Merchant].Category
	}

	// The best deal of each kind at the merchant. These do not depend on
	// the card.
	var shared []Layer
	if q.Merchant != "" {
		best := map[stack.LayerKind]Layer{}
		for _, d := range s.deals {
			if d.Merchant != q.Merchant || (!d.Ends.IsZero() && d.Ends.Before(q.On)) {
				continue
			}
			v, ok := d.Value(amount, s.points)
			if !ok {
				continue
			}
			if cur, have := best[d.Kind]; !have || v > cur.Value {
				best[d.Kind] = Layer{Kind: d.Kind, Value: v, Note: d.Describe(), Ref: "deal:" + d.ID, Expires: d.Ends}
			}
		}
		for _, k := range []stack.LayerKind{stack.PortalCash, stack.PortalPoints, stack.GiftCard, stack.PromoCode, stack.Coupon} {
			if l, ok := best[k]; ok {
				shared = append(shared, l)
			}
		}
	}

	out := make([]Option, 0, len(s.cards))
	for _, c := range s.cards {
		if !c.Open(q.On) {
			continue
		}
		bestEarn, baseEarn, hints := s.earn(c, category, amount, q.On)
		reasons := append(append([]string{}, notes...), hints...)
		var extra []Layer

		// The best offer on this card at the merchant.
		var off *Layer
		for _, o := range s.offers {
			if o.Card != c.ID || q.Merchant == "" || o.Merchant != q.Merchant || used.offers[string(o.ID)] ||
				o.Expires.Before(q.On) || (o.Status == offer.StatusAvailable && o.Hold != offer.HoldNone) {
				continue
			}
			if o.Reward.MinSpend > amount {
				reasons = append(reasons, fmt.Sprintf("%q needs a purchase of %s.", o.Title, o.Reward.MinSpend))
				continue
			}
			v, ok := offerValue(o.Reward, amount, s.points)
			if !ok {
				continue
			}
			note, ends := o.Title+" (no end date shown)", date.Date{}
			if o.HasEnd() {
				note, ends = fmt.Sprintf("%s (expires %s)", o.Title, o.Expires), o.Expires
			}
			if o.Status == offer.StatusAvailable {
				note += ": add it to the card first"
			}
			if off == nil || v > off.Value {
				off = &Layer{Kind: stack.CardOffer, Value: v, Note: note, Ref: "offer:" + string(o.ID), Expires: ends}
			}
		}
		if off != nil {
			extra = append(extra, *off)
		}

		// The best credit on this card that this purchase would trigger.
		var cred *Layer
		for _, st := range s.credits {
			if st.Card != c.ID {
				continue
			}
			hit := (q.Merchant != "" && st.Rule.Merchant == q.Merchant) || (category != "" && st.Rule.Category == category)
			left := st.Remaining - used.credits[creditRef(st)]
			if !hit || left <= 0 {
				continue
			}
			if !st.Enrolled {
				reasons = append(reasons, fmt.Sprintf("%s would apply once this card is enrolled.", st.Rule.Name))
				continue
			}
			v := left
			if v > amount {
				v = amount
			}
			if cred == nil || v > cred.Value {
				cred = &Layer{Kind: stack.Credit, Value: v, Ref: creditRef(st), Expires: st.Window.End,
					Note: fmt.Sprintf("%s: %s left until %s", st.Rule.Name, left, st.Window.End)}
			}
		}
		if cred != nil {
			extra = append(extra, *cred)
		}
		extra = append(extra, shared...)

		opt, ok := s.bestSet(q.Merchant, bestEarn, baseEarn, extra)
		if !ok {
			continue
		}
		opt.Card = c.ID
		for _, l := range opt.Layers {
			opt.Reasons = append(opt.Reasons, fmt.Sprintf("%s: %s", l.Value, l.Note))
		}
		opt.Reasons = append(opt.Reasons, reasons...)
		if opt.Unconfirmed {
			opt.Reasons = append(opt.Reasons, fmt.Sprintf(
				"Two of these layers are not confirmed to combine. Counting confirmed combinations only, the return is %s.",
				opt.ConfirmedReturn))
		}
		out = append(out, opt)
	}

	nick := map[card.ID]string{}
	for _, c := range s.cards {
		nick[c.ID] = c.Nickname
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Return != b.Return {
			return a.Return > b.Return
		}
		if a.ConfirmedReturn != b.ConfirmedReturn {
			return a.ConfirmedReturn > b.ConfirmedReturn
		}
		if nick[a.Card] != nick[b.Card] {
			return nick[a.Card] < nick[b.Card]
		}
		return a.Card < b.Card
	})
	return out
}

// bestSet picks the subset of the extra layers that pays most together with
// the earn layer, leaving out any set in which two layers cancel. A purchase
// paid with a gift card earns the card's base rate, because the card is
// charged by the gift card's seller and not by the merchant.
func (s *snapshot) bestSet(m merchant.ID, bestEarn, baseEarn Layer, extra []Layer) (Option, bool) {
	var best Option
	var bestConfirmed money.Cents
	found, foundConfirmed := false, false
	for mask := 0; mask < 1<<len(extra); mask++ {
		earn := bestEarn
		var set []Layer
		for i, l := range extra {
			if mask&(1<<i) == 0 {
				continue
			}
			if l.Kind == stack.GiftCard {
				earn = baseEarn
				if earn.Note != bestEarn.Note {
					earn.Note += " (base rate: the card pays the gift card's seller)"
				}
			}
			set = append(set, l)
		}
		set = append([]Layer{earn}, set...)
		valid, confirmed := true, true
		for i := 0; i < len(set) && valid; i++ {
			for j := i + 1; j < len(set); j++ {
				ok, sure := stack.Combine(s.rules, m, set[i].Kind, set[j].Kind)
				if !ok {
					valid = false
					break
				}
				confirmed = confirmed && sure
			}
		}
		if !valid {
			continue
		}
		var total money.Cents
		for _, l := range set {
			total += l.Value
		}
		if confirmed && (!foundConfirmed || total > bestConfirmed) {
			bestConfirmed, foundConfirmed = total, true
		}
		better := !found || total > best.Return ||
			(total == best.Return && best.Unconfirmed && confirmed) ||
			(total == best.Return && best.Unconfirmed == !confirmed && len(set) < len(best.Layers))
		if better {
			best = Option{Return: total, Layers: set, Unconfirmed: !confirmed}
			found = true
		}
	}
	best.ConfirmedReturn = bestConfirmed
	return best, found
}
