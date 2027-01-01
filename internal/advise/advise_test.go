package advise

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/clock"
	"github.com/chinmay28/cashbacks/internal/credit"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/merchant"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/offer"
	"github.com/chinmay28/cashbacks/internal/sqlite"
	"github.com/chinmay28/cashbacks/internal/stack"
	"github.com/chinmay28/cashbacks/internal/testdb"
)

var (
	ctx   = context.Background()
	today = date.New(2027, 1, 10)
)

// rig has two cards. Gold earns 4x example points on dining and 1x on
// everything; Blue earns 2% cash on everything. A point is worth 1.5 cents.
// "Sample Cafe" is a dining merchant and "Example Store" has no category.
type rig struct {
	t          *testing.T
	db         *sqlite.DB
	clock      *clock.Fixed
	s          *Store
	e          *Engine
	offers     *offer.Store
	credits    *credit.Store
	deals      *stack.Store
	gold, blue card.Card
	cafe, shop merchant.ID
}

func newRig(t *testing.T) *rig {
	db := testdb.New(t)
	c := clock.At(time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC))
	r := &rig{t: t, db: db, clock: c, s: NewStore(db, c), e: &Engine{DB: db, Clock: c},
		offers: offer.NewStore(db, c), credits: credit.NewStore(db, c), deals: stack.NewStore(db, c)}
	cards := card.NewStore(db, c.Now)
	r.gold, _ = cards.Create(card.Card{Issuer: "amex", Nickname: "Gold", Last4: "1234", Product: "Example Gold Card",
		OpenedOn: date.New(2025, 3, 3)})
	r.blue, _ = cards.Create(card.Card{Issuer: "chase", Nickname: "Blue", Last4: "5678", Product: "Example Blue Card"})
	ms := merchant.NewStore(db, c.Now)
	cafe, _ := ms.Resolve(ctx, merchant.Sighting{Name: "Sample Cafe", Domain: "samplecafe.example"})
	shop, _ := ms.Resolve(ctx, merchant.Sighting{Name: "Example Store"})
	dining := "dining"
	ms.Update(cafe.Merchant, merchant.Patch{Category: &dining})
	r.cafe, r.shop = cafe.Merchant, shop.Merchant

	r.rate(EarnRate{Product: "Example Gold Card", Category: "dining", Kind: Points, PointsX100: 400, Program: "example"})
	r.rate(EarnRate{Product: "Example Gold Card", Kind: Points, PointsX100: 100, Program: "example"})
	r.rate(EarnRate{Product: "Example Blue Card", Kind: Cash, Rate: 200})
	if err := r.s.SetPointValue(PointValue{Program: "Example", Centicents: 150}); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *rig) rate(e EarnRate) EarnRate {
	r.t.Helper()
	out, err := r.s.SaveEarnRate(e)
	if err != nil {
		r.t.Fatal(err)
	}
	return out
}

func (r *rig) recommend(q Query) []Option {
	r.t.Helper()
	out, err := r.e.Recommend(ctx, q)
	if err != nil {
		r.t.Fatal(err)
	}
	return out
}

func (r *rig) manualOffer(c card.Card, merchantName string, reward offer.Reward, expires date.Date) offer.Offer {
	r.t.Helper()
	o, err := r.offers.AddManual(ctx, offer.Manual{Card: c.ID, MerchantName: merchantName, Title: merchantName + " offer",
		Reward: reward, Expires: expires, Added: true})
	if err != nil {
		r.t.Fatal(err)
	}
	return o
}

func kinds(o Option) string {
	var out []string
	for _, l := range o.Layers {
		out = append(out, string(l.Kind))
	}
	return strings.Join(out, "+")
}

func TestValuer(t *testing.T) {
	v := Valuer{"example": 150, "cheap": 33}
	for _, c := range []struct {
		program string
		n       int64
		want    money.Cents
		ok      bool
	}{
		{"example", 1000, 1500, true},
		{" Example ", 1, 2, true}, // 1.5 cents rounds up
		{"cheap", 1, 0, true},     // 0.33 cents rounds down
		{"cheap", 100, 33, true},
		{"unknown", 1000, 0, false},
	} {
		got, ok := v.Value(c.program, c.n)
		if got != c.want || ok != c.ok {
			t.Errorf("Value(%q, %d) = %v, %v; want %v, %v", c.program, c.n, got, ok, c.want, c.ok)
		}
	}
}

func TestEarnOnly(t *testing.T) {
	r := newRig(t)
	// $50 of dining: Gold earns 200 points worth $3.00, Blue earns $1.00.
	got := r.recommend(Query{Merchant: r.cafe, Amount: 5000})
	if len(got) != 2 || got[0].Card != r.gold.ID || got[0].Return != 300 || got[1].Return != 100 {
		t.Fatalf("dining = %+v", got)
	}
	if got[0].Reasons[0] != "$3.00: 4x example on dining" || got[0].Unconfirmed {
		t.Errorf("reasons = %q", got[0].Reasons)
	}
	// A store with no category: Gold earns 1x worth $0.75, Blue earns $1.00.
	got = r.recommend(Query{Merchant: r.shop, Amount: 5000})
	if got[0].Card != r.blue.ID || got[0].Return != 100 || got[1].Return != 75 {
		t.Errorf("no category = %+v", got)
	}
	// A lookup by category alone, and with no amount.
	got = r.recommend(Query{Category: " Dining "})
	if got[0].Card != r.gold.ID || got[0].Return != 600 || !strings.Contains(strings.Join(got[0].Reasons, " "), "assume a $100.00 purchase") {
		t.Errorf("category lookup = %+v", got[0])
	}
	// A closed card is not an option.
	closed := today
	card.NewStore(r.db, r.clock.Now).Update(r.gold.ID, card.Patch{ClosedOn: &closed})
	if got := r.recommend(Query{Merchant: r.cafe, Amount: 5000}); len(got) != 1 || got[0].Card != r.blue.ID {
		t.Errorf("with Gold closed = %+v", got)
	}
}

func TestEarnRotationActivationAndCap(t *testing.T) {
	r := newRig(t)
	q1 := r.rate(EarnRate{Product: "Example Blue Card", Category: "dining", Kind: Cash, Rate: 500, Cap: 150000,
		CapPeriod: "quarter", Starts: date.New(2027, 1, 1), Ends: date.New(2027, 3, 31), NeedsActivation: true})
	blue := func(on date.Date, amount money.Cents) Option {
		for _, o := range r.recommend(Query{Merchant: r.cafe, Amount: amount, On: on}) {
			if o.Card == r.blue.ID {
				return o
			}
		}
		t.Fatal("no option for Blue")
		return Option{}
	}
	// Not activated: the base rate, and a hint.
	o := blue(today, 10000)
	if o.Return != 200 || !strings.Contains(strings.Join(o.Reasons, " "), "Activate 5% on dining") {
		t.Errorf("not activated = %+v", o)
	}
	yes := true
	if err := r.s.SetEarnState(q1.ID, r.blue.ID, &yes, nil); err != nil {
		t.Fatal(err)
	}
	if o := blue(today, 10000); o.Return != 500 || o.Layers[0].Expires != date.New(2027, 3, 31) {
		t.Errorf("activated = %+v", o)
	}
	// Outside the rotation's dates the base rate is back.
	if o := blue(date.New(2027, 4, 1), 10000); o.Return != 200 {
		t.Errorf("after the quarter = %+v", o)
	}
	// $1,450 of the $1,500 cap is spent: 5% on $50, 2% on the other $50.
	spent := money.Cents(145000)
	r.s.SetEarnState(q1.ID, r.blue.ID, nil, &spent)
	if o := blue(today, 10000); o.Return != 350 || !strings.Contains(o.Layers[0].Note, "$50.00 left under its $1500.00 cap") {
		t.Errorf("near the cap = %+v", o)
	}
	states, _ := r.s.EarnStates()
	if len(states) != 1 || !states[0].Activated || states[0].PeriodStart != date.New(2027, 1, 1) {
		t.Errorf("states = %+v", states)
	}
	for name, bad := range map[string]EarnRate{
		"no product":  {Kind: Cash, Rate: 100},
		"no rate":     {Product: "p", Kind: Cash},
		"no program":  {Product: "p", Kind: Points, PointsX100: 100},
		"cap, period": {Product: "p", Kind: Cash, Rate: 100, Cap: 100},
		"dates":       {Product: "p", Kind: Cash, Rate: 100, Starts: today, Ends: today.AddDays(-1)},
	} {
		if _, err := r.s.SaveEarnRate(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Saving the same product, category and start again replaces the rate.
	r.rate(EarnRate{Product: "Example Blue Card", Kind: Cash, Rate: 150})
	if all, _ := r.s.EarnRates(); len(all) != 4 {
		t.Errorf("%d rates, want 4", len(all))
	}
}

func TestOffersAndCredits(t *testing.T) {
	r := newRig(t)
	// Blue carries $15 back on $75 at the cafe; Gold a 10% offer capped at $5.
	fixed := r.manualOffer(r.blue, "Sample Cafe", offer.Reward{Kind: offer.FixedBack, Amount: 1500, MinSpend: 7500}, date.New(2027, 1, 31))
	r.manualOffer(r.gold, "Sample Cafe", offer.Reward{Kind: offer.PercentBack, Rate: 1000, MaxReward: 500}, date.New(2027, 2, 15))

	// $80: Blue earns $1.60 + $15; Gold earns $4.80 + $5.
	got := r.recommend(Query{Merchant: r.cafe, Amount: 8000})
	if got[0].Card != r.blue.ID || got[0].Return != 1660 || kinds(got[0]) != "earn+card_offer" ||
		got[0].Layers[1].Ref != "offer:"+string(fixed.ID) || got[0].Layers[1].Expires != date.New(2027, 1, 31) {
		t.Errorf("$80 best = %+v", got[0])
	}
	if got[1].Return != 980 {
		t.Errorf("$80 second = %+v", got[1])
	}
	// $50 is under Blue's minimum spend: its offer is left out, with the reason.
	got = r.recommend(Query{Merchant: r.cafe, Amount: 5000})
	if got[0].Card != r.gold.ID || got[0].Return != 800 {
		t.Errorf("$50 best = %+v", got[0])
	}
	if !strings.Contains(strings.Join(got[1].Reasons, " "), "needs a purchase of $75.00") {
		t.Errorf("Blue's reasons = %q", got[1].Reasons)
	}
	// The offer counts only at its merchant, and not once it is used.
	if got := r.recommend(Query{Merchant: r.shop, Amount: 8000}); kinds(got[0]) != "earn" {
		t.Errorf("at another merchant = %+v", got[0])
	}
	r.offers.MarkUsed(ctx, fixed.ID, time.Time{})
	if got := r.recommend(Query{Merchant: r.cafe, Amount: 8000}); got[0].Card != r.gold.ID {
		t.Errorf("after the offer was used = %+v", got[0])
	}

	// A $10 monthly dining credit on Gold, which needs enrollment.
	rule, _ := r.credits.SaveRule(credit.Rule{Product: "Example Gold Card", Name: "Dining credit", Amount: 1000,
		Cycle: credit.Monthly, Basis: credit.Calendar, Category: "dining", Enrollment: true})
	got = r.recommend(Query{Merchant: r.cafe, Amount: 5000})
	if kinds(got[0]) != "earn+card_offer" || !strings.Contains(strings.Join(got[0].Reasons, " "), "once this card is enrolled") {
		t.Errorf("not enrolled = %+v", got[0])
	}
	r.credits.SetEnrolled(rule.ID, r.gold.ID, true)
	got = r.recommend(Query{Merchant: r.cafe, Amount: 5000})
	if kinds(got[0]) != "earn+card_offer+credit" || got[0].Return != 1800 || got[0].Layers[2].Expires != date.New(2027, 1, 31) {
		t.Errorf("enrolled = %+v", got[0])
	}
	// A purchase smaller than the credit gets only its own amount back.
	if got := r.recommend(Query{Merchant: r.cafe, Amount: 600}); got[0].Layers[2].Value != 600 {
		t.Errorf("small purchase = %+v", got[0])
	}
	// What is left of a part-used credit is what counts.
	r.credits.Record(rule.ID, r.gold.ID, today, 700, "")
	if got := r.recommend(Query{Merchant: r.cafe, Amount: 5000}); got[0].Layers[2].Value != 300 {
		t.Errorf("part-used credit = %+v", got[0])
	}
}

func TestStacking(t *testing.T) {
	r := newRig(t)
	r.manualOffer(r.blue, "Example Store", offer.Reward{Kind: offer.FixedBack, Amount: 1000}, date.New(2027, 1, 31))
	save := func(d stack.Deal) {
		t.Helper()
		d.Merchant = r.shop
		if _, err := r.deals.SaveDeal(d); err != nil {
			t.Fatal(err)
		}
	}
	save(stack.Deal{Kind: stack.PortalCash, Source: "Rakuten", Rate: 500})
	save(stack.Deal{Kind: stack.PortalCash, Source: "Other Portal", Rate: 300})
	save(stack.Deal{Kind: stack.PortalPoints, Source: "Air Portal", PointsX100: 200, Program: "example"})
	save(stack.Deal{Kind: stack.Coupon, Source: "mailer", Rate: 1000, Ends: date.New(2027, 1, 9)}) // ended

	// $100 on Blue: 2% + the $10 offer + the better cash portal. The two
	// portals never combine, and the 5% one beats 200 points worth $3.
	best := r.recommend(Query{Merchant: r.shop, Amount: 10000})[0]
	if best.Card != r.blue.ID || best.Return != 1700 || kinds(best) != "earn+card_offer+portal_cash" || best.Unconfirmed ||
		best.ConfirmedReturn != 1700 || !strings.Contains(best.Layers[2].Note, "Rakuten") {
		t.Errorf("portal stack = %+v", best)
	}

	// A 20%-off gift card cancels the card offer and drops earn to the base
	// rate, and whether a portal still pays is unconfirmed.
	save(stack.Deal{Kind: stack.GiftCard, Source: "Costco", Price: 8000, Face: 10000})
	best = r.recommend(Query{Merchant: r.shop, Amount: 10000})[0]
	if best.Return != 2700 || kinds(best) != "earn+portal_cash+gift_card" || !best.Unconfirmed || best.ConfirmedReturn != 2200 {
		t.Errorf("gift card stack = %+v", best)
	}
	if last := best.Reasons[len(best.Reasons)-1]; !strings.Contains(last, "not confirmed") || !strings.Contains(last, "$22.00") {
		t.Errorf("last reason = %q", last)
	}
	// The owner confirms that the portal does not pay on gift card payment.
	r.deals.SaveRule(stack.Rule{Merchant: r.shop, A: stack.GiftCard, B: stack.PortalCash, Combines: false, Confirmed: true})
	best = r.recommend(Query{Merchant: r.shop, Amount: 10000})[0]
	// The points portal is still there, and still unconfirmed with a gift card.
	if best.Return != 2500 || kinds(best) != "earn+portal_points+gift_card" || !best.Unconfirmed || best.ConfirmedReturn != 2200 {
		t.Errorf("after the rule = %+v", best)
	}
	r.deals.SaveRule(stack.Rule{A: stack.GiftCard, B: stack.PortalPoints, Combines: false, Confirmed: true})
	best = r.recommend(Query{Merchant: r.shop, Amount: 10000})[0]
	if best.Return != 2200 || kinds(best) != "earn+gift_card" || best.Unconfirmed {
		t.Errorf("after both rules = %+v", best)
	}
	// On Gold the gift card purchase earns the base rate, not a category rate.
	cat := "dining"
	merchant.NewStore(r.db, r.clock.Now).Update(r.shop, merchant.Patch{Category: &cat})
	for _, o := range r.recommend(Query{Merchant: r.shop, Amount: 10000}) {
		if o.Card == r.gold.ID && (o.Layers[0].Value != 150 || !strings.Contains(o.Layers[0].Note, "base rate")) {
			t.Errorf("Gold with a gift card = %+v", o)
		}
	}
}

func TestPlan(t *testing.T) {
	r := newRig(t)
	// One $15 offer at the cafe on Blue, expiring soon, and a $10 dining credit on Gold.
	r.manualOffer(r.blue, "Sample Cafe", offer.Reward{Kind: offer.FixedBack, Amount: 1500}, date.New(2027, 1, 12))
	r.credits.SaveRule(credit.Rule{Product: "Example Gold Card", Name: "Dining credit", Amount: 1000,
		Cycle: credit.Monthly, Basis: credit.Calendar, Category: "dining"})

	add := func(p Purchase) Purchase {
		t.Helper()
		out, err := r.s.AddPurchase(p)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	groceries := add(Purchase{Category: "groceries", Amount: 20000, Note: "weekly shop"})
	dinner := add(Purchase{Merchant: r.cafe, Amount: 6000})
	lunch := add(Purchase{Merchant: r.cafe, Amount: 2000})
	if _, err := r.s.AddPurchase(Purchase{Amount: 100}); !errors.Is(err, ErrInvalid) {
		t.Errorf("a purchase with no merchant or category: %v", err)
	}

	plan, err := r.e.Plan(ctx, today)
	if err != nil || len(plan) != 3 {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	// The purchases that capture expiring value come first, the soonest
	// expiry first; the offer is used once and the credit once.
	if plan[0].Purchase.ID != dinner.ID || plan[0].Best.Card != r.blue.ID || kinds(*plan[0].Best) != "earn+card_offer" {
		t.Errorf("first = %+v / %+v", plan[0].Purchase, plan[0].Best)
	}
	if plan[1].Purchase.ID != lunch.ID || plan[1].Best.Card != r.gold.ID || kinds(*plan[1].Best) != "earn+credit" {
		t.Errorf("second = %+v / %+v", plan[1].Purchase, plan[1].Best)
	}
	if plan[2].Purchase.ID != groceries.ID || plan[2].Best.Card != r.blue.ID || plan[2].Best.Return != 400 {
		t.Errorf("third = %+v / %+v", plan[2].Purchase, plan[2].Best)
	}

	r.s.FinishPurchase(dinner.ID, false)
	r.s.FinishPurchase(lunch.ID, true)
	if left, _ := r.s.Purchases(); len(left) != 1 || left[0].ID != groceries.ID {
		t.Errorf("purchases left = %+v", left)
	}
}

func TestPrefer(t *testing.T) {
	r := newRig(t)
	both := []card.ID{r.gold.ID, r.blue.ID}
	if got := Prefer(r.db, r.cafe, both, today); got != r.gold.ID {
		t.Errorf("at a dining merchant = %q, want Gold", got)
	}
	if got := Prefer(r.db, r.shop, both, today); got != r.blue.ID {
		t.Errorf("at a store with no category = %q, want Blue", got)
	}
	if got := Prefer(r.db, r.cafe, []card.ID{r.blue.ID}, today); got != r.blue.ID {
		t.Errorf("among one card = %q", got)
	}
	// With no basis to choose there is no recommendation.
	r.db.Exec(`DELETE FROM earn_rates`)
	if got := Prefer(r.db, r.cafe, both, today); got != "" {
		t.Errorf("with no earn rates = %q, want none", got)
	}
	r.rate(EarnRate{Product: "Example Gold Card", Kind: Cash, Rate: 200})
	r.rate(EarnRate{Product: "Example Blue Card", Kind: Cash, Rate: 200})
	if got := Prefer(r.db, r.cafe, both, today); got != "" {
		t.Errorf("with equal rates = %q, want none", got)
	}
}

func TestPlaces(t *testing.T) {
	r := newRig(t)
	near, err := r.s.AddPlace(Place{Merchant: r.cafe, Label: "Main St", LatE6: 40_000_000, LonE6: -75_000_000})
	if err != nil || near.RadiusM != 150 {
		t.Fatalf("AddPlace = %+v, %v", near, err)
	}
	r.s.AddPlace(Place{Merchant: r.shop, LatE6: 40_001_000, LonE6: -75_000_000, RadiusM: 500})
	if _, err := r.s.AddPlace(Place{Merchant: r.cafe, LatE6: 91_000_000}); !errors.Is(err, ErrInvalid) {
		t.Errorf("out of range: %v", err)
	}
	if _, err := r.s.AddPlace(Place{Merchant: "nope"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown merchant: %v", err)
	}
	// 0.001 degrees of latitude is about 111 metres.
	if m := Metres(40_000_000, -75_000_000, 40_001_000, -75_000_000); m < 110 || m > 112 {
		t.Errorf("Metres = %v", m)
	}
	// Both radii hold this point; the closer place wins.
	p, ok, _ := r.s.Nearest(40_000_100, -75_000_000)
	if !ok || p.ID != near.ID {
		t.Errorf("Nearest = %+v, %v", p, ok)
	}
	// 300 m north: outside the cafe's radius, inside the store's.
	if p, ok, _ := r.s.Nearest(40_002_700, -75_000_000); !ok || p.Merchant != r.shop {
		t.Errorf("Nearest further north = %+v, %v", p, ok)
	}
	if _, ok, _ := r.s.Nearest(41_000_000, -75_000_000); ok {
		t.Error("Nearest matched a point far from every place")
	}
}
