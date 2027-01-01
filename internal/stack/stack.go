// Package stack holds the deals that stack on top of a card: cashback and
// points portals, discounted gift cards, promo codes and coupons, and the
// rules for which layers combine (K1 to K6).
//
// Only deals the owner saved are stored. Portal rates move too often to keep,
// so they are looked up by link.
package stack

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/chinmay28/cashbacks/internal/clock"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/ids"
	"github.com/chinmay28/cashbacks/internal/merchant"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/queue"
	"github.com/chinmay28/cashbacks/internal/sqlite"
)

// LayerKind names one way a purchase earns or saves.
type LayerKind string

const (
	Earn         LayerKind = "earn"          // what the card earns on the purchase
	CardOffer    LayerKind = "card_offer"    // a card-linked offer
	Credit       LayerKind = "credit"        // a recurring statement credit
	PortalCash   LayerKind = "portal_cash"   // a cashback portal
	PortalPoints LayerKind = "portal_points" // a points or miles portal
	GiftCard     LayerKind = "gift_card"     // a gift card bought below face value
	PromoCode    LayerKind = "promo_code"
	Coupon       LayerKind = "coupon"
)

// dealKinds are the kinds a saved deal can have. The other three layers come
// from the card.
var dealKinds = map[LayerKind]bool{PortalCash: true, PortalPoints: true, GiftCard: true, PromoCode: true, Coupon: true}

// Errors a Store returns.
var (
	ErrNotFound = errors.New("stack: not found")
	ErrInvalid  = errors.New("stack: invalid")
)

// Deal is one stacking deal at one merchant.
type Deal struct {
	ID       string      `json:"id"`
	Merchant merchant.ID `json:"merchant"`
	Kind     LayerKind   `json:"kind"`
	// Source is who gives the deal: "Rakuten", "Costco".
	Source string `json:"source"`
	// Rate is the share of the purchase that comes back, for a cashback
	// portal, a promo code or a coupon.
	Rate money.BasisPoints `json:"rate_bp"`
	// Amount is a fixed sum off, for a promo code or a coupon.
	Amount money.Cents `json:"amount_cents"`
	// PointsX100 is points per dollar times 100, for a points portal, and
	// Program is the points currency.
	PointsX100 int64  `json:"points_x100"`
	Program    string `json:"program"`
	// Price is what is paid for a gift card of Face value.
	Price money.Cents `json:"price_cents"`
	Face  money.Cents `json:"face_cents"`
	Code  string      `json:"code"`
	Limit string      `json:"limit"`
	// Ends is zero when the deal has no end date.
	Ends date.Date `json:"ends,omitzero"`
	URL  string    `json:"url"`
}

// Pointer values points. It is offer.PointValuer, restated here so that this
// package does not depend on offers.
type Pointer interface {
	Value(program string, n int64) (money.Cents, bool)
}

// Value returns what the deal saves on a purchase of an amount, and whether
// that is known. Points are valued by p.
func (d Deal) Value(amount money.Cents, p Pointer) (money.Cents, bool) {
	switch d.Kind {
	case PortalCash:
		return d.Rate.Of(amount), d.Rate > 0
	case PortalPoints:
		if p == nil || d.PointsX100 <= 0 {
			return 0, false
		}
		return p.Value(d.Program, int64(amount)*d.PointsX100/10000)
	case GiftCard:
		if d.Face <= 0 || d.Price >= d.Face {
			return 0, false
		}
		return money.Cents(int64(amount) * int64(d.Face-d.Price) / int64(d.Face)), true
	case PromoCode, Coupon:
		if d.Amount > 0 {
			if d.Amount > amount {
				return amount, true
			}
			return d.Amount, true
		}
		return d.Rate.Of(amount), d.Rate > 0
	}
	return 0, false
}

// Describe says what the deal is in a few words.
func (d Deal) Describe() string {
	pct := func(bp money.BasisPoints) string {
		return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%d.%02d", bp/100, bp%100), "0"), ".") + "%"
	}
	switch d.Kind {
	case PortalCash:
		return fmt.Sprintf("%s back through %s", pct(d.Rate), d.Source)
	case PortalPoints:
		x := strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%d.%02d", d.PointsX100/100, d.PointsX100%100), "0"), ".")
		return fmt.Sprintf("%s %s points per dollar through %s", x, d.Program, d.Source)
	case GiftCard:
		return fmt.Sprintf("%s gift card for %s at %s", d.Face, d.Price, d.Source)
	default:
		what := "Coupon"
		if d.Kind == PromoCode {
			what = "Code " + d.Code
		}
		if d.Amount > 0 {
			return fmt.Sprintf("%s: %s off (%s)", what, d.Amount, d.Source)
		}
		return fmt.Sprintf("%s: %s off (%s)", what, pct(d.Rate), d.Source)
	}
}

// Rule says whether two kinds of layer combine.
type Rule struct {
	ID string `json:"id"`
	// Merchant is empty for a rule that holds at every merchant.
	Merchant merchant.ID `json:"merchant,omitempty"`
	A        LayerKind   `json:"kind_a"`
	B        LayerKind   `json:"kind_b"`
	Combines bool        `json:"combines"`
	// Confirmed is false while nobody has checked the answer.
	Confirmed bool   `json:"confirmed"`
	Note      string `json:"note"`
}

func pair(a, b LayerKind) [2]LayerKind {
	if b < a {
		a, b = b, a
	}
	return [2]LayerKind{a, b}
}

type verdict struct{ combines, confirmed bool }

// defaults are the answers for pairs the owner has no rule for. Any pair not
// listed combines and counts as confirmed.
var defaults = map[[2]LayerKind]verdict{
	// One purchase goes through one portal.
	pair(PortalCash, PortalPoints): {false, true},
	// Paying with a gift card is not paying with the card, so its offer and
	// its credit do not trigger.
	pair(GiftCard, CardOffer): {false, true},
	pair(GiftCard, Credit):    {false, true},
	// Portals often exclude gift card payment and codes they did not issue.
	pair(GiftCard, PortalCash):    {true, false},
	pair(GiftCard, PortalPoints):  {true, false},
	pair(PromoCode, PortalCash):   {true, false},
	pair(PromoCode, PortalPoints): {true, false},
	pair(Coupon, PortalCash):      {true, false},
	pair(Coupon, PortalPoints):    {true, false},
	pair(Coupon, PromoCode):       {true, false},
}

// Combine reports whether two kinds of layer stack at a merchant, and
// whether that answer is confirmed (K4). It is pure. A rule for the merchant
// outranks a rule for every merchant, which outranks the defaults.
func Combine(rules []Rule, m merchant.ID, a, b LayerKind) (combines, confirmed bool) {
	p := pair(a, b)
	var general *Rule
	for i, r := range rules {
		if pair(r.A, r.B) != p {
			continue
		}
		if r.Merchant == m && m != "" {
			return r.Combines, r.Confirmed
		}
		if r.Merchant == "" {
			general = &rules[i]
		}
	}
	if general != nil {
		return general.Combines, general.Confirmed
	}
	if v, ok := defaults[p]; ok {
		return v.combines, v.confirmed
	}
	return true, true
}

// Store keeps deals and layer rules in the database.
type Store struct {
	db    sqlite.Storage
	clock clock.Clock
}

// NewStore returns a Store over db.
func NewStore(db sqlite.Storage, c clock.Clock) *Store { return &Store{db: db, clock: c} }

func dealFromRow(r sqlite.Row) Deal {
	return Deal{
		ID: r.Str("id"), Merchant: merchant.ID(r.Str("merchant_id")), Kind: LayerKind(r.Str("kind")),
		Source: r.Str("source"), Rate: money.BasisPoints(r.Int("rate_bp")), Amount: money.Cents(r.Int("amount_cents")),
		PointsX100: r.Int("points_x100"), Program: r.Str("program"), Price: money.Cents(r.Int("price_cents")),
		Face: money.Cents(r.Int("face_cents")), Code: r.Str("code"), Limit: r.Str("limit_note"),
		Ends: r.Date("ends_on"), URL: r.Str("url"),
	}
}

// Deals returns the saved deals, soonest end first. With a merchant it
// returns only that merchant's.
func (s *Store) Deals(m merchant.ID) ([]Deal, error) { return Deals(s.db, m) }

// Deals reads deals through any Storage.
func Deals(st sqlite.Storage, m merchant.ID) ([]Deal, error) {
	q, args := `SELECT * FROM deals`, []any{}
	if m != "" {
		q += ` WHERE merchant_id = ?`
		args = append(args, string(m))
	}
	rows, err := st.Query(q+` ORDER BY ends_on IS NULL, ends_on, id`, args...)
	out := make([]Deal, len(rows))
	for i, r := range rows {
		out[i] = dealFromRow(r)
	}
	return out, err
}

// SaveDeal stores a deal: a new one without an ID, a replacement with one.
func (s *Store) SaveDeal(d Deal) (Deal, error) {
	var err error
	d, err = SaveDealIn(s.db, d, s.clock)
	return d, err
}

// SaveDealIn is SaveDeal through any Storage.
func SaveDealIn(st sqlite.Storage, d Deal, c clock.Clock) (Deal, error) {
	d.Source = strings.TrimSpace(d.Source)
	bad := func(msg string) (Deal, error) { return d, fmt.Errorf("%w: %s", ErrInvalid, msg) }
	switch {
	case !dealKinds[d.Kind]:
		return bad(fmt.Sprintf("kind %q is not a deal kind", d.Kind))
	case d.Source == "":
		return bad("a deal needs a source")
	case d.Rate < 0 || d.Amount < 0 || d.PointsX100 < 0 || d.Price < 0 || d.Face < 0:
		return bad("a number is negative")
	case d.Kind == PortalCash && d.Rate == 0:
		return bad("a cashback portal needs a rate")
	case d.Kind == PortalPoints && (d.PointsX100 == 0 || d.Program == ""):
		return bad("a points portal needs points per dollar and a program")
	case d.Kind == GiftCard && (d.Face == 0 || d.Price == 0 || d.Price >= d.Face):
		return bad("a gift card deal needs a price below its face value")
	case (d.Kind == PromoCode || d.Kind == Coupon) && d.Rate == 0 && d.Amount == 0:
		return bad("a code or coupon needs a rate or an amount")
	}
	if _, ok, err := sqlite.One(st, `SELECT id FROM merchants WHERE id = ?`, string(d.Merchant)); err != nil || !ok {
		if err == nil {
			err = fmt.Errorf("%w: merchant %q", ErrNotFound, d.Merchant)
		}
		return d, err
	}
	args := []any{string(d.Merchant), string(d.Kind), d.Source, int64(d.Rate), int64(d.Amount), d.PointsX100, d.Program,
		int64(d.Price), int64(d.Face), d.Code, d.Limit, sqlite.Date(d.Ends), d.URL}
	if d.ID == "" {
		d.ID = ids.New()
		return d, st.Exec(`INSERT INTO deals (merchant_id, kind, source, rate_bp, amount_cents, points_x100, program,
			price_cents, face_cents, code, limit_note, ends_on, url, id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			append(args, d.ID, sqlite.Time(c.Now()))...)
	}
	if _, ok, err := sqlite.One(st, `SELECT id FROM deals WHERE id = ?`, d.ID); err != nil || !ok {
		if err == nil {
			err = fmt.Errorf("%w: deal %q", ErrNotFound, d.ID)
		}
		return d, err
	}
	return d, st.Exec(`UPDATE deals SET merchant_id = ?, kind = ?, source = ?, rate_bp = ?, amount_cents = ?, points_x100 = ?,
		program = ?, price_cents = ?, face_cents = ?, code = ?, limit_note = ?, ends_on = ?, url = ? WHERE id = ?`,
		append(args, d.ID)...)
}

// DeleteDeal removes a deal.
func (s *Store) DeleteDeal(id string) error { return s.db.Exec(`DELETE FROM deals WHERE id = ?`, id) }

// Rules returns every layer rule.
func (s *Store) Rules() ([]Rule, error) { return Rules(s.db) }

// Rules reads layer rules through any Storage.
func Rules(st sqlite.Storage) ([]Rule, error) {
	rows, err := st.Query(`SELECT * FROM layer_rules ORDER BY kind_a, kind_b, merchant_id`)
	out := make([]Rule, len(rows))
	for i, r := range rows {
		out[i] = Rule{ID: r.Str("id"), Merchant: merchant.ID(r.Str("merchant_id")), A: LayerKind(r.Str("kind_a")),
			B: LayerKind(r.Str("kind_b")), Combines: r.Bool("combines"), Confirmed: r.Bool("confirmed"), Note: r.Str("note")}
	}
	return out, err
}

var layerKinds = map[LayerKind]bool{Earn: true, CardOffer: true, Credit: true, PortalCash: true, PortalPoints: true,
	GiftCard: true, PromoCode: true, Coupon: true}

// SaveRule stores the answer for a pair of layer kinds, at one merchant or
// at all of them, replacing any earlier answer for the same pair and scope.
func (s *Store) SaveRule(r Rule) (Rule, error) { return SaveRuleIn(s.db, r) }

// SaveRuleIn is SaveRule through any Storage.
func SaveRuleIn(st sqlite.Storage, r Rule) (Rule, error) {
	if !layerKinds[r.A] || !layerKinds[r.B] || r.A == r.B {
		return r, fmt.Errorf("%w: a rule needs two different layer kinds", ErrInvalid)
	}
	p := pair(r.A, r.B)
	r.A, r.B = p[0], p[1]
	var m any
	if r.Merchant != "" {
		m = string(r.Merchant)
	}
	r.ID = ids.New()
	return r, st.Transaction(func(tx sqlite.Storage) error {
		err := tx.Exec(`DELETE FROM layer_rules WHERE COALESCE(merchant_id, '') = ? AND kind_a = ? AND kind_b = ?`,
			string(r.Merchant), string(r.A), string(r.B))
		if err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO layer_rules (id, merchant_id, kind_a, kind_b, combines, confirmed, note)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, r.ID, m, string(r.A), string(r.B), sqlite.Bool(r.Combines),
			sqlite.Bool(r.Confirmed), r.Note)
	})
}

// DeleteRule removes a layer rule, which puts its pair back on the defaults.
func (s *Store) DeleteRule(id string) error {
	return s.db.Exec(`DELETE FROM layer_rules WHERE id = ?`, id)
}

// Source puts every saved deal that has an end date in the queue (K6). A
// gift card deal is valued at its discount; the rest depend on a purchase
// and carry no figure.
type Source struct{ DB sqlite.Storage }

var _ queue.Source = Source{}

func (s Source) Items(_ context.Context, today date.Date) ([]queue.Item, error) {
	rows, err := s.DB.Query(`SELECT d.*, m.name AS m_name FROM deals d JOIN merchants m ON m.id = d.merchant_id
		WHERE d.ends_on IS NOT NULL AND d.ends_on >= ? ORDER BY d.id`, today.String())
	if err != nil {
		return nil, err
	}
	var items []queue.Item
	for _, r := range rows {
		d := dealFromRow(r)
		it := queue.Item{
			Ref: "deal:" + d.ID, Kind: queue.KindDeal, Title: r.Str("m_name") + ": " + d.Describe(),
			Action: "Use it if you are buying there", Merchant: d.Merchant, Deadline: d.Ends,
		}
		if d.Kind == GiftCard {
			it.AtRisk, it.Valued = d.Face-d.Price, true
			it.Action = "Buy it if you will spend there"
		}
		items = append(items, it)
	}
	return items, nil
}
