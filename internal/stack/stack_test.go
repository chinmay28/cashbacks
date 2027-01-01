package stack

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/chinmay28/cashbacks/internal/clock"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/merchant"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/queue"
	"github.com/chinmay28/cashbacks/internal/testdb"
)

type flat struct{}

func (flat) Value(program string, n int64) (money.Cents, bool) {
	if program != "miles" {
		return 0, false
	}
	return money.Cents(n * 2), true
}

func TestDealValue(t *testing.T) {
	cases := []struct {
		name   string
		d      Deal
		amount money.Cents
		want   money.Cents
		known  bool
	}{
		{"cash portal", Deal{Kind: PortalCash, Rate: 500}, 20000, 1000, true},
		{"cash portal with no rate", Deal{Kind: PortalCash}, 20000, 0, false},
		{"points portal", Deal{Kind: PortalPoints, PointsX100: 300, Program: "miles"}, 20000, 1200, true},
		{"points portal, program not valued", Deal{Kind: PortalPoints, PointsX100: 300, Program: "other"}, 20000, 0, false},
		{"gift card", Deal{Kind: GiftCard, Price: 8000, Face: 10000}, 5000, 1000, true},
		{"gift card at face", Deal{Kind: GiftCard, Price: 10000, Face: 10000}, 5000, 0, false},
		{"code, fixed", Deal{Kind: PromoCode, Amount: 1500}, 5000, 1500, true},
		{"code, fixed, small purchase", Deal{Kind: PromoCode, Amount: 1500}, 1000, 1000, true},
		{"coupon, percent", Deal{Kind: Coupon, Rate: 2000}, 5000, 1000, true},
		{"unknown kind", Deal{Kind: Earn}, 5000, 0, false},
	}
	for _, c := range cases {
		got, known := c.d.Value(c.amount, flat{})
		if got != c.want || known != c.known {
			t.Errorf("%s: %v, %v; want %v, %v", c.name, got, known, c.want, c.known)
		}
	}
	if _, known := (Deal{Kind: PortalPoints, PointsX100: 300, Program: "miles"}).Value(20000, nil); known {
		t.Error("a points portal has a value without a valuer")
	}
	for d, want := range map[*Deal]string{
		{Kind: PortalCash, Rate: 550, Source: "Rakuten"}:                       "5.5% back through Rakuten",
		{Kind: PortalPoints, PointsX100: 300, Program: "miles", Source: "Air"}: "3 miles points per dollar through Air",
		{Kind: GiftCard, Price: 8000, Face: 10000, Source: "Costco"}:           "$100.00 gift card for $80.00 at Costco",
		{Kind: PromoCode, Code: "SAVE", Amount: 1000, Source: "email"}:         "Code SAVE: $10.00 off (email)",
		{Kind: Coupon, Rate: 2000, Source: "mailer"}:                           "Coupon: 20% off (mailer)",
	} {
		if got := d.Describe(); got != want {
			t.Errorf("Describe = %q, want %q", got, want)
		}
	}
}

func TestCombine(t *testing.T) {
	rules := []Rule{
		{A: GiftCard, B: PortalCash, Combines: false, Confirmed: true},
		{Merchant: "m1", A: PortalCash, B: GiftCard, Combines: true, Confirmed: true},
		{Merchant: "m1", A: Earn, B: Coupon, Combines: false, Confirmed: false},
	}
	cases := []struct {
		name                string
		rules               []Rule
		m                   merchant.ID
		a, b                LayerKind
		combines, confirmed bool
	}{
		{"default: unlisted pairs combine", nil, "m1", Earn, CardOffer, true, true},
		{"default: two portals cancel", nil, "m1", PortalPoints, PortalCash, false, true},
		{"default: gift card cancels the offer", nil, "m1", CardOffer, GiftCard, false, true},
		{"default: gift card and portal is unconfirmed", nil, "m1", GiftCard, PortalCash, true, false},
		{"a general rule outranks the default", rules, "m2", PortalCash, GiftCard, false, true},
		{"a merchant rule outranks the general rule", rules, "m1", GiftCard, PortalCash, true, true},
		{"a merchant rule does not leak to other merchants", rules, "m2", Earn, Coupon, true, true},
		{"a merchant rule applies either way round", rules, "m1", Coupon, Earn, false, false},
	}
	for _, c := range cases {
		combines, confirmed := Combine(c.rules, c.m, c.a, c.b)
		if combines != c.combines || confirmed != c.confirmed {
			t.Errorf("%s: %v, %v; want %v, %v", c.name, combines, confirmed, c.combines, c.confirmed)
		}
	}
}

func TestStoreAndSource(t *testing.T) {
	db := testdb.New(t)
	c := clock.At(time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC))
	s := NewStore(db, c)
	m, _ := merchant.NewStore(db, c.Now).Resolve(context.Background(), merchant.Sighting{Name: "Example Store"})

	portal, err := s.SaveDeal(Deal{Merchant: m.Merchant, Kind: PortalCash, Source: "Rakuten", Rate: 500})
	if err != nil {
		t.Fatal(err)
	}
	gift, _ := s.SaveDeal(Deal{Merchant: m.Merchant, Kind: GiftCard, Source: "Costco", Price: 8000, Face: 10000,
		Ends: date.New(2027, 1, 20)})
	s.SaveDeal(Deal{Merchant: m.Merchant, Kind: Coupon, Source: "mailer", Rate: 1000, Ends: date.New(2027, 1, 9)})
	portal.Rate, portal.Ends = 800, date.New(2027, 2, 1)
	if _, err := s.SaveDeal(portal); err != nil {
		t.Fatal(err)
	}
	all, _ := s.Deals(m.Merchant)
	if len(all) != 3 || all[1].ID != gift.ID || all[2].Rate != 800 {
		t.Errorf("deals = %+v; want soonest end first and the update kept", all)
	}
	for name, bad := range map[string]Deal{
		"kind":      {Merchant: m.Merchant, Kind: Earn, Source: "x"},
		"source":    {Merchant: m.Merchant, Kind: PortalCash, Rate: 1},
		"no rate":   {Merchant: m.Merchant, Kind: PortalCash, Source: "x"},
		"gift card": {Merchant: m.Merchant, Kind: GiftCard, Source: "x", Price: 100, Face: 100},
		"points":    {Merchant: m.Merchant, Kind: PortalPoints, Source: "x", PointsX100: 100},
		"code":      {Merchant: m.Merchant, Kind: PromoCode, Source: "x"},
	} {
		if _, err := s.SaveDeal(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.SaveDeal(Deal{Merchant: "nope", Kind: PortalCash, Source: "x", Rate: 1}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown merchant: %v", err)
	}

	items, err := Source{DB: db}.Items(context.Background(), date.New(2027, 1, 10))
	if err != nil || len(items) != 2 {
		t.Fatalf("items = %+v, %v; the ended coupon and nothing undated", items, err)
	}
	byKind := map[bool]queue.Item{}
	for _, it := range items {
		byKind[it.Valued] = it
	}
	if g := byKind[true]; g.AtRisk != 2000 || g.Deadline != date.New(2027, 1, 20) || g.Kind != queue.KindDeal ||
		g.Title != "Example Store: $100.00 gift card for $80.00 at Costco" {
		t.Errorf("gift card item = %+v", g)
	}
	if p := byKind[false]; p.Ref != "deal:"+portal.ID {
		t.Errorf("portal item = %+v", p)
	}

	// A rule replaces the earlier answer for the same pair and scope.
	s.SaveRule(Rule{A: PortalCash, B: GiftCard, Combines: false})
	s.SaveRule(Rule{A: GiftCard, B: PortalCash, Combines: true, Confirmed: true})
	s.SaveRule(Rule{Merchant: m.Merchant, A: GiftCard, B: PortalCash, Combines: false, Confirmed: true})
	rules, _ := s.Rules()
	if len(rules) != 2 {
		t.Fatalf("rules = %+v, want one general and one for the merchant", rules)
	}
	if ok, _ := Combine(rules, m.Merchant, GiftCard, PortalCash); ok {
		t.Error("the merchant's rule is not in force")
	}
	if ok, confirmed := Combine(rules, "other", GiftCard, PortalCash); !ok || !confirmed {
		t.Error("the general rule is not in force")
	}
	if _, err := s.SaveRule(Rule{A: Earn, B: Earn}); !errors.Is(err, ErrInvalid) {
		t.Errorf("a rule for one kind: %v", err)
	}
}
