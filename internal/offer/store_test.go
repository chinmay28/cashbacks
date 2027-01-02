package offer

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/clock"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/merchant"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/queue"
	"github.com/chinmay28/cashbacks/internal/sqlite"
	"github.com/chinmay28/cashbacks/internal/testdb"
)

var ctx = context.Background()

// rig is a Store over an empty database with the clock at noon UTC on
// 10 January 2027.
type rig struct {
	t     *testing.T
	db    *sqlite.DB
	clock *clock.Fixed
	s     *Store
	cards *card.Store
	n     int
}

func newRig(t *testing.T) *rig {
	db := testdb.New(t)
	c := clock.At(time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC))
	r := &rig{t: t, db: db, clock: c, s: NewStore(db, c), cards: card.NewStore(db, c.Now)}
	// The tests start from an issuer the owner has switched off and said
	// nothing about; each one that adds turns adding on itself.
	r.issuer("amex", false, card.ScopeUnknown)
	return r
}

func (r *rig) issuer(id card.IssuerID, autoAdd bool, scope card.OfferScope) {
	r.t.Helper()
	if _, err := r.cards.UpdateIssuer(id, card.IssuerPatch{AutoAdd: &autoAdd, OfferScope: &scope}); err != nil {
		r.t.Fatal(err)
	}
}

// sg is an available $15-back sighting at a merchant, expiring 31 January.
func sg(merchantName string, state SightingState) Sighting {
	return Sighting{
		MerchantName: merchantName,
		Title:        "Spend $75, get $15 back",
		Reward:       Reward{Kind: FixedBack, Amount: 1500, MinSpend: 7500},
		Expires:      date.New(2027, 1, 31),
		State:        state,
	}
}

// capture sends a complete capture of a card's page, taken now.
func (r *rig) capture(last4 string, offers ...Sighting) Result {
	r.t.Helper()
	r.n++
	res, err := r.s.Ingest(ctx, Capture{
		ID: "cap-" + string(rune('a'+r.n)), Issuer: "amex", CardLast4: last4, CardLabel: "Card " + last4,
		TakenAt: r.clock.Now(), Complete: true, Adapter: "amex/1", Offers: offers,
	})
	if err != nil {
		r.t.Fatalf("Ingest: %v", err)
	}
	return res
}

func (r *rig) list(f Filter) []Offer {
	r.t.Helper()
	out, err := r.s.List(ctx, f)
	if err != nil {
		r.t.Fatal(err)
	}
	return out
}

// only returns the single offer at a merchant on the card ending last4.
func (r *rig) only(last4, merchantName string) Offer {
	r.t.Helper()
	for _, o := range r.list(Filter{Archived: ArchivedAny}) {
		c, _ := r.cards.Card(o.Card)
		if c.Last4 == last4 && o.MerchantName == merchantName {
			return o
		}
	}
	r.t.Fatalf("no offer at %q on card %s", merchantName, last4)
	return Offer{}
}

func golden(t *testing.T) Capture {
	t.Helper()
	raw, err := os.ReadFile("testdata/capture_gold.json")
	if err != nil {
		t.Fatal(err)
	}
	var c Capture
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestIdentity(t *testing.T) {
	r := Reward{Kind: FixedBack, Amount: 1500, MinSpend: 7500}
	exp := date.New(2027, 1, 31)
	if got := Fingerprint(" A1 ", "x", r, exp); got != "ref:A1" {
		t.Errorf("Fingerprint with a ref = %q", got)
	}
	base := Fingerprint("", "Macy's", r, exp)
	if base != Fingerprint("", "MACYS", r, exp) {
		t.Error("two spellings of one merchant give two fingerprints")
	}
	r2 := r
	r2.Amount = 2000
	for name, other := range map[string]string{
		"merchant": Fingerprint("", "Other", r, exp),
		"terms":    Fingerprint("", "Macy's", r2, exp),
		"expiry":   Fingerprint("", "Macy's", r, exp.AddDays(1)),
	} {
		if other == base {
			t.Errorf("a different %s gives the same fingerprint", name)
		}
	}
	if GroupKey("amex", "Macy's", r, exp) == GroupKey("chase", "Macy's", r, exp) {
		t.Error("group key ignores the issuer")
	}
}

func TestCaptureValidate(t *testing.T) {
	now := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	good := golden(t)
	if err := good.Validate(now); err != nil {
		t.Fatalf("the golden capture is refused: %v", err)
	}
	cases := map[string]func(*Capture){
		"no id":           func(c *Capture) { c.ID = " " },
		"no issuer":       func(c *Capture) { c.Issuer = "" },
		"no adapter":      func(c *Capture) { c.Adapter = "" },
		"three digits":    func(c *Capture) { c.CardLast4 = "123" },
		"letters":         func(c *Capture) { c.CardLast4 = "12a4" },
		"no taken_at":     func(c *Capture) { c.TakenAt = time.Time{} },
		"far future":      func(c *Capture) { c.TakenAt = now.Add(25 * time.Hour) },
		"no merchant":     func(c *Capture) { c.Offers[0].MerchantName = "  " },
		"no expiry":       func(c *Capture) { c.Offers[1].Expires = date.Date{} },
		"unknown state":   func(c *Capture) { c.Offers[0].State = "used" },
		"unknown kind":    func(c *Capture) { c.Offers[2].Reward.Kind = "miles" },
		"negative reward": func(c *Capture) { c.Offers[0].Reward.Amount = -1 },
	}
	for name, mutate := range cases {
		c := golden(t)
		mutate(&c)
		if err := c.Validate(now); !errors.Is(err, ErrInvalidCapture) {
			t.Errorf("%s: err = %v, want ErrInvalidCapture", name, err)
		}
	}
	c := golden(t)
	c.TakenAt = now.Add(23 * time.Hour)
	if err := c.Validate(now); err != nil {
		t.Errorf("a capture less than a day ahead is refused: %v", err)
	}
}

func TestIngestGolden(t *testing.T) {
	r := newRig(t)
	res, err := r.s.Ingest(ctx, golden(t))
	if err != nil {
		t.Fatal(err)
	}
	if res.New != 3 || res.Updated != 0 || res.Gone != 0 || res.Duplicate {
		t.Errorf("result = %+v, want 3 new", res)
	}
	if len(res.Plan.Add)+len(res.Plan.Held)+len(res.Plan.Sweep) != 0 {
		t.Errorf("plan = %+v; with adding off it must be empty", res.Plan)
	}
	cards, _ := r.cards.Cards()
	if len(cards) != 1 || cards[0].Nickname != "Example Gold Card" || cards[0].Last4 != "1234" {
		t.Fatalf("cards = %+v, want the card registered from the capture", cards)
	}

	store := r.only("1234", "Example Store")
	if store.Status != StatusAvailable || store.IssuerRef != "A1B2C3" || store.Reward.Amount != 1500 || !store.AddedAt.IsZero() {
		t.Errorf("Example Store = %+v", store)
	}
	cafe := r.only("1234", "Sample Cafe")
	if cafe.Status != StatusAdded || cafe.AddedAt.IsZero() || cafe.Category != "dining" {
		t.Errorf("Sample Cafe = %+v", cafe)
	}
	// Step 5: the offer already past its date is expired on arrival.
	air := r.only("1234", "Placeholder Air")
	if air.Status != StatusExpired {
		t.Errorf("Placeholder Air is %s, want expired", air.Status)
	}
	hist, _ := r.s.History(air.ID)
	if len(hist) != 2 || hist[0].Event != EventSeenAvailable || hist[1].Event != EventExpired || hist[1].Capture == "" {
		t.Errorf("history = %+v", hist)
	}

	// The same capture again changes nothing and gets the first result back.
	again, err := r.s.Ingest(ctx, golden(t))
	if err != nil {
		t.Fatal(err)
	}
	res.Duplicate = true
	if !reflect.DeepEqual(again, res) {
		t.Errorf("duplicate = %+v, want %+v", again, res)
	}
	if n := len(r.list(Filter{})); n != 3 {
		t.Errorf("%d offers after the duplicate, want 3", n)
	}
	rows, _ := r.db.Query(`SELECT id FROM offer_events`)
	if len(rows) != 4 {
		t.Errorf("%d events after the duplicate, want 4", len(rows))
	}
}

func TestIngestRefusesWhole(t *testing.T) {
	r := newRig(t)
	c := golden(t)
	c.Offers[2].Expires = date.Date{}
	if _, err := r.s.Ingest(ctx, c); !errors.Is(err, ErrInvalidCapture) {
		t.Fatalf("err = %v", err)
	}
	c = golden(t)
	c.Issuer = "nobank"
	if _, err := r.s.Ingest(ctx, c); !errors.Is(err, ErrInvalidCapture) {
		t.Fatalf("unknown issuer: %v", err)
	}
	for _, table := range []string{"offers", "cards", "captures", "merchants"} {
		rows, _ := r.db.Query(`SELECT * FROM ` + table)
		if len(rows) != 0 {
			t.Errorf("a refused capture left %d rows in %s", len(rows), table)
		}
	}
}

func TestIngestSecondCapture(t *testing.T) {
	r := newRig(t)
	r.capture("1234", sg("Keeps", SeenAvailable), sg("Leaves", SeenAvailable), sg("Gets Added", SeenAvailable))

	// An incomplete capture cannot conclude that anything is gone.
	r.clock.Advance(time.Hour)
	r.n++
	res, err := r.s.Ingest(ctx, Capture{ID: "partial", Issuer: "amex", CardLast4: "1234", TakenAt: r.clock.Now(),
		Adapter: "amex/1", Offers: []Sighting{sg("Keeps", SeenAvailable)}})
	if err != nil || res.Gone != 0 || res.New != 0 || res.Updated != 0 {
		t.Fatalf("partial capture = %+v, %v", res, err)
	}
	if got := r.only("1234", "Leaves").Status; got != StatusAvailable {
		t.Fatalf("Leaves is %s after a partial capture", got)
	}

	r.clock.Advance(time.Hour)
	res = r.capture("1234", sg("Keeps", SeenAvailable), sg("Gets Added", SeenAdded), sg("Keeps", SeenAvailable))
	if res.New != 0 || res.Updated != 1 || res.Gone != 1 {
		t.Errorf("result = %+v, want 1 updated and 1 gone", res)
	}
	if got := r.only("1234", "Leaves").Status; got != StatusGone {
		t.Errorf("Leaves is %s, want gone", got)
	}
	added := r.only("1234", "Gets Added")
	if added.Status != StatusAdded || added.AddedAt.IsZero() {
		t.Errorf("Gets Added = %+v", added)
	}
	keeps := r.only("1234", "Keeps")
	if !keeps.LastSeen.Equal(r.clock.Now()) || !keeps.FirstSeen.Before(keeps.LastSeen) {
		t.Errorf("Keeps seen %v to %v", keeps.FirstSeen, keeps.LastSeen)
	}

	// A used offer stays used whatever the page says, and a vanished offer
	// that is seen again is live again.
	r.s.MarkUsed(ctx, added.ID, time.Time{})
	r.clock.Advance(time.Hour)
	res = r.capture("1234", sg("Leaves", SeenAvailable))
	if got := r.only("1234", "Gets Added").Status; got != StatusUsed {
		t.Errorf("used offer became %s", got)
	}
	if got := r.only("1234", "Leaves").Status; got != StatusAvailable {
		t.Errorf("Leaves is %s after it came back", got)
	}
	if res.Gone != 1 || res.Updated != 1 {
		t.Errorf("result = %+v, want Keeps gone and Leaves updated", res)
	}
}

func TestIngestRefOfferKeepsRowWhenTermsChange(t *testing.T) {
	r := newRig(t)
	s := sg("Example Store", SeenAvailable)
	s.IssuerRef = "R1"
	r.capture("1234", s)
	id := r.only("1234", "Example Store").ID

	s.Expires = date.New(2027, 2, 28)
	s.Reward.Amount = 2000
	res := r.capture("1234", s)
	if res.New != 0 || res.Updated != 1 || res.Gone != 0 {
		t.Errorf("result = %+v, want 1 updated", res)
	}
	o := r.only("1234", "Example Store")
	if o.ID != id || o.Expires != s.Expires || o.Reward.Amount != 2000 {
		t.Errorf("offer = %+v, want the same row with the new terms", o)
	}

	// Without an id, changed terms are a new offer and the old one is gone.
	plain := sg("Plain", SeenAvailable)
	r.capture("1234", s, plain)
	plain.Reward.Amount = 2500
	res = r.capture("1234", s, plain)
	if res.New != 1 || res.Gone != 1 {
		t.Errorf("result = %+v, want 1 new and 1 gone", res)
	}
}

func TestManualOffersSurviveCaptures(t *testing.T) {
	r := newRig(t)
	r.capture("1234", sg("Example Store", SeenAvailable))
	c := r.only("1234", "Example Store").Card
	m, err := r.s.AddManual(ctx, Manual{Card: c, MerchantName: "Hand Typed", Reward: Reward{Kind: FixedBack, Amount: 500},
		Expires: date.New(2027, 3, 1), Added: true})
	if err != nil || m.Status != StatusAdded || m.Source != SourceManual || !m.Starred || m.Title != "Hand Typed" {
		t.Fatalf("AddManual = %+v, %v", m, err)
	}
	r.capture("1234", sg("Example Store", SeenAvailable))
	if got, _ := r.s.Get(m.ID); got.Status != StatusAdded {
		t.Errorf("a complete capture turned the manual offer %s", got.Status)
	}
	if _, err := r.s.AddManual(ctx, Manual{Card: c, MerchantName: "hand typed", Reward: Reward{Kind: FixedBack, Amount: 500},
		Expires: date.New(2027, 3, 1)}); !errors.Is(err, ErrConflict) {
		t.Errorf("the same manual offer twice: %v", err)
	}
	for name, bad := range map[string]Manual{
		"no merchant": {Card: c, Expires: date.New(2027, 3, 1), Reward: Reward{Kind: FixedBack}},
		"no expiry":   {Card: c, MerchantName: "x", Reward: Reward{Kind: FixedBack}},
		"bad kind":    {Card: c, MerchantName: "x", Expires: date.New(2027, 3, 1)},
	} {
		if _, err := r.s.AddManual(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := r.s.AddManual(ctx, Manual{Card: "nope", MerchantName: "x", Expires: date.New(2027, 3, 1),
		Reward: Reward{Kind: FixedBack}}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown card: %v", err)
	}
}

func planned(p AddPlan) []string {
	out := []string{}
	for _, a := range p.Add {
		out = append(out, a.MerchantName)
	}
	return out
}

func TestPlanPerCardIssuer(t *testing.T) {
	r := newRig(t)
	r.issuer("amex", true, card.ScopePerCard)
	expired := sg("Old", SeenAvailable)
	expired.Expires = date.New(2027, 1, 9)
	late := sg("Later", SeenAvailable)
	late.Expires = date.New(2027, 2, 20)
	res := r.capture("1234", late, sg("Sooner", SeenAvailable), sg("Has It", SeenAdded), expired)
	if got := planned(res.Plan); !reflect.DeepEqual(got, []string{"Sooner", "Later"}) {
		t.Errorf("planned = %v; want the available, unexpired offers, soonest expiry first", got)
	}
	if len(res.Plan.Sweep) != 0 || len(res.Plan.Held) != 0 {
		t.Errorf("plan = %+v; a per-card issuer has no sweep and no holds", res.Plan)
	}
	for _, a := range res.Plan.Add {
		if a.Attempt == "" || a.Offer == "" || a.Title == "" || a.Expires.IsZero() {
			t.Errorf("planned add = %+v", a)
		}
	}
	// The same offer on a second card is planned there too.
	res = r.capture("5678", sg("Sooner", SeenAvailable))
	if got := planned(res.Plan); !reflect.DeepEqual(got, []string{"Sooner"}) {
		t.Errorf("second card planned = %v", got)
	}
	log, _ := r.s.AddLog(10)
	if len(log) != 3 || log[0].Outcome != "pending" || log[0].RequestedBy != "auto" {
		t.Errorf("add log = %+v", log)
	}
}

func TestPlanOffWhenAutoAddOff(t *testing.T) {
	r := newRig(t)
	res := r.capture("1234", sg("Example Store", SeenAvailable))
	if len(res.Plan.Add) != 0 {
		t.Errorf("planned = %v with adding off", planned(res.Plan))
	}
	if log, _ := r.s.AddLog(10); len(log) != 0 {
		t.Errorf("add log has %d rows with adding off", len(log))
	}
}

func TestOneCardRule(t *testing.T) {
	r := newRig(t)
	r.issuer("amex", true, card.ScopeUnknown) // unknown is treated as one-card
	// Register a second card, so that the first capture has a sweep to wait for.
	blue, _, _ := r.cards.FindOrCreate("amex", "5678", "me", "Blue Card")

	res := r.capture("1234", sg("Both Cards", SeenAvailable), sg("Gold Only", SeenAvailable))
	if len(res.Plan.Add) != 0 {
		t.Errorf("planned %v before the other card was read", planned(res.Plan))
	}
	if len(res.Plan.Sweep) != 1 || res.Plan.Sweep[0].Card != blue.ID || res.Plan.Sweep[0].Last4 != "5678" {
		t.Errorf("sweep = %+v, want the unread card", res.Plan.Sweep)
	}

	// Reading the second card completes the sweep.
	r.clock.Advance(time.Minute)
	res = r.capture("5678", sg("Both Cards", SeenAvailable), sg("Blue Only", SeenAvailable))
	if got := planned(res.Plan); !reflect.DeepEqual(got, []string{"Blue Only"}) {
		t.Errorf("blue planned = %v, want only the offer no other card shows", got)
	}
	if len(res.Plan.Held) != 1 || res.Plan.Held[0].Title == "" || len(res.Plan.Held[0].Cards) != 2 ||
		res.Plan.Held[0].Reason != HoldOneCard || res.Plan.Held[0].Recommended != "" {
		t.Errorf("held = %+v", res.Plan.Held)
	}
	if len(res.Plan.Sweep) != 0 {
		t.Errorf("sweep = %+v after both cards were read", res.Plan.Sweep)
	}
	for _, last4 := range []string{"1234", "5678"} {
		if o := r.only(last4, "Both Cards"); o.Hold != HoldOneCard {
			t.Errorf("Both Cards on %s has hold %q", last4, o.Hold)
		}
	}
	held := r.list(Filter{Held: true})
	if len(held) != 2 {
		t.Errorf("%d held offers, want 2", len(held))
	}

	// Back on the first card, its own offer can now be added.
	r.clock.Advance(time.Minute)
	res = r.capture("1234", sg("Both Cards", SeenAvailable), sg("Gold Only", SeenAvailable))
	if got := planned(res.Plan); !reflect.DeepEqual(got, []string{"Gold Only"}) {
		t.Errorf("gold planned = %v", got)
	}

	// The owner picks the gold card for the shared offer.
	gold := r.only("1234", "Both Cards")
	if err := r.s.Pick(ctx, gold.ID); err != nil {
		t.Fatal(err)
	}
	if o := r.only("1234", "Both Cards"); o.Hold != HoldNone || !o.Picked {
		t.Errorf("picked copy = hold %q picked %v", o.Hold, o.Picked)
	}
	if o := r.only("5678", "Both Cards"); o.Hold != HoldOneCard {
		t.Errorf("the other copy has hold %q, want it still held", o.Hold)
	}
	r.clock.Advance(time.Minute)
	res = r.capture("1234", sg("Both Cards", SeenAvailable), sg("Gold Only", SeenAvailable))
	if got := planned(res.Plan); !reflect.DeepEqual(got, []string{"Both Cards", "Gold Only"}) {
		t.Errorf("after the pick planned = %v", got)
	}
	log, _ := r.s.AddLog(1)
	pickLogged := false
	all, _ := r.s.AddLog(50)
	for _, a := range all {
		if a.Merchant == "Both Cards" && a.RequestedBy == "pick" {
			pickLogged = true
		}
	}
	if !pickLogged || len(log) != 1 {
		t.Errorf("the add log does not show the pick: %+v", all)
	}

	// Picking the other copy moves the pick.
	if err := r.s.Pick(ctx, r.only("5678", "Both Cards").ID); err != nil {
		t.Fatal(err)
	}
	if o := r.only("1234", "Both Cards"); o.Picked || o.Hold != HoldOneCard {
		t.Errorf("first copy after the pick moved = picked %v hold %q", o.Picked, o.Hold)
	}
	if err := r.s.Pick(ctx, r.only("1234", "Gold Only").ID); !errors.Is(err, ErrNotHeld) {
		t.Errorf("picking an offer that is not held: %v", err)
	}

	// Once the sweep window passes, the other card has to be read again.
	r.clock.Advance(25 * time.Hour)
	res = r.capture("1234", sg("Gold Only", SeenAvailable))
	if len(res.Plan.Add) != 0 || len(res.Plan.Sweep) != 1 {
		t.Errorf("after the window: planned %v, sweep %+v", planned(res.Plan), res.Plan.Sweep)
	}
}

func TestHoldClearsWhenOtherCopyGoes(t *testing.T) {
	r := newRig(t)
	r.issuer("amex", true, card.ScopeOneCard)
	r.capture("1234", sg("Shared", SeenAvailable))
	r.capture("5678", sg("Shared", SeenAvailable))
	if r.only("1234", "Shared").Hold != HoldOneCard {
		t.Fatal("the shared offer is not held")
	}
	// The second card stops showing it: the first copy is free again.
	res := r.capture("5678")
	if res.Gone != 1 {
		t.Fatalf("result = %+v", res)
	}
	if o := r.only("1234", "Shared"); o.Hold != HoldNone {
		t.Errorf("hold = %q after the other copy went", o.Hold)
	}
	// Switching the issuer to per-card clears every hold at the next capture.
	r.capture("5678", sg("Shared", SeenAvailable))
	r.issuer("amex", true, card.ScopePerCard)
	res = r.capture("1234", sg("Shared", SeenAvailable))
	if got := planned(res.Plan); !reflect.DeepEqual(got, []string{"Shared"}) {
		t.Errorf("planned = %v at a per-card issuer", got)
	}
	if o := r.only("5678", "Shared"); o.Hold != HoldNone {
		t.Errorf("hold = %q at a per-card issuer", o.Hold)
	}
}

func TestReport(t *testing.T) {
	r := newRig(t)
	r.issuer("amex", true, card.ScopePerCard)
	res := r.capture("1234", sg("One", SeenAvailable), sg("Two", SeenAvailable), sg("Three", SeenAvailable))
	if len(res.Plan.Add) != 3 {
		t.Fatalf("planned %d", len(res.Plan.Add))
	}
	at := r.clock.Now().Add(time.Minute)
	reports := []AddReport{
		{Attempt: res.Plan.Add[0].Attempt, Outcome: OutcomeAdded, At: at},
		{Attempt: res.Plan.Add[1].Attempt, Outcome: OutcomeFailed, Error: "no confirmation", At: at},
		{Attempt: res.Plan.Add[2].Attempt, Outcome: OutcomeSkipped, At: at},
	}
	for i := 0; i < 2; i++ { // reporting twice changes nothing
		if err := r.s.Report(ctx, reports); err != nil {
			t.Fatal(err)
		}
	}
	one := r.only("1234", "One")
	if one.Status != StatusAdded || !one.AddedAt.Equal(at) {
		t.Errorf("One = %s added at %v", one.Status, one.AddedAt)
	}
	for _, name := range []string{"Two", "Three"} {
		if got := r.only("1234", name).Status; got != StatusAvailable {
			t.Errorf("%s is %s; a failed or skipped add changes nothing", name, got)
		}
	}
	hist, _ := r.s.History(one.ID)
	if len(hist) != 2 || hist[1].Event != EventAddSucceeded {
		t.Errorf("history = %+v", hist)
	}
	log, _ := r.s.AddLog(10)
	outcomes := map[string]string{}
	for _, a := range log {
		outcomes[a.Merchant] = a.Outcome
		if a.FinishedAt.IsZero() {
			t.Errorf("%s has no finish time", a.Merchant)
		}
	}
	if !reflect.DeepEqual(outcomes, map[string]string{"One": "added", "Two": "failed", "Three": "skipped"}) {
		t.Errorf("add log outcomes = %v", outcomes)
	}

	if err := r.s.Report(ctx, []AddReport{{Attempt: "nope", Outcome: OutcomeAdded}}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown attempt: %v", err)
	}
	if err := r.s.Report(ctx, []AddReport{{Attempt: res.Plan.Add[0].Attempt, Outcome: "done"}}); !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown outcome: %v", err)
	}

	// The failed offer is left alone for a day; the skipped one is planned again.
	r.clock.Advance(time.Hour)
	res = r.capture("1234", sg("One", SeenAdded), sg("Two", SeenAvailable), sg("Three", SeenAvailable))
	if got := planned(res.Plan); !reflect.DeepEqual(got, []string{"Three"}) {
		t.Errorf("planned = %v right after a failure", got)
	}
	r.clock.Advance(25 * time.Hour)
	res = r.capture("1234", sg("One", SeenAdded), sg("Two", SeenAvailable), sg("Three", SeenAvailable))
	if got := planned(res.Plan); !reflect.DeepEqual(got, []string{"Three", "Two"}) && !reflect.DeepEqual(got, []string{"Two", "Three"}) {
		t.Errorf("planned = %v a day after the failure", got)
	}
	// The attempt for Three that was never reported is closed by the newer plan.
	rows, _ := r.db.Query(`SELECT id FROM add_attempts WHERE outcome = 'pending'`)
	if len(rows) != 2 {
		t.Errorf("%d pending attempts, want 2: one per planned add", len(rows))
	}
}

func TestServiceUsedStarList(t *testing.T) {
	r := newRig(t)
	var usedHook, unusedHook int
	r.s.Hooks.Used = func(_ sqlite.Storage, o Offer, on date.Date) error {
		usedHook++
		if on != date.New(2027, 1, 10) {
			t.Errorf("used on %v", on)
		}
		return nil
	}
	r.s.Hooks.Unused = func(sqlite.Storage, Offer) error { unusedHook++; return nil }

	dining := sg("Sample Cafe", SeenAdded)
	dining.Category = "dining"
	dining.Expires = date.New(2027, 1, 15)
	r.capture("1234", sg("Example Store", SeenAdded), dining)
	r.capture("5678", sg("Example Store", SeenAvailable))
	store := r.only("1234", "Example Store")

	if err := r.s.MarkUsed(ctx, store.ID, time.Time{}); err != nil {
		t.Fatal(err)
	}
	r.s.MarkUsed(ctx, store.ID, time.Time{}) // twice is one change
	if got, _ := r.s.Get(store.ID); got.Status != StatusUsed || got.UsedAt.IsZero() {
		t.Errorf("after MarkUsed = %+v", got)
	}
	if err := r.s.UnmarkUsed(ctx, store.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.s.Get(store.ID); got.Status != StatusAdded || !got.UsedAt.IsZero() {
		t.Errorf("after UnmarkUsed = %+v", got)
	}
	if usedHook != 1 || unusedHook != 1 {
		t.Errorf("hooks ran %d and %d times, want once each", usedHook, unusedHook)
	}
	if err := r.s.UnmarkUsed(ctx, store.ID); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("unmarking an offer that is not used: %v", err)
	}
	if err := r.s.MarkUsed(ctx, "nope", time.Time{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown offer: %v", err)
	}

	// A hook that fails undoes the mark.
	r.s.Hooks.Used = func(sqlite.Storage, Offer, date.Date) error { return errors.New("boom") }
	if err := r.s.MarkUsed(ctx, store.ID, time.Time{}); err == nil {
		t.Error("the hook's error was dropped")
	}
	if got, _ := r.s.Get(store.ID); got.Status != StatusAdded {
		t.Errorf("status = %s after a failed hook", got.Status)
	}

	cafe := r.only("1234", "Sample Cafe")
	if err := r.s.Star(ctx, cafe.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := r.s.Star(ctx, "nope", true); !errors.Is(err, ErrNotFound) {
		t.Errorf("starring an unknown offer: %v", err)
	}
	yes := true
	merchant.NewStore(r.db, r.clock.Now).Update(store.Merchant, merchant.Patch{Watch: &yes})

	count := func(f Filter) int { return len(r.list(f)) }
	for name, c := range map[string]struct {
		f    Filter
		want int
	}{
		"all":       {Filter{}, 3},
		"status":    {Filter{Statuses: []Status{StatusAdded}}, 2},
		"card":      {Filter{Card: store.Card}, 2},
		"merchant":  {Filter{Merchant: store.Merchant}, 2},
		"category":  {Filter{Category: "Dining"}, 1},
		"expiry":    {Filter{ExpiresBy: date.New(2027, 1, 20)}, 1},
		"wanted":    {Filter{Wanted: true}, 3},
		"text":      {Filter{Text: "cafe"}, 1},
		"text none": {Filter{Text: "100%"}, 0},
		"combined":  {Filter{Wanted: true, Statuses: []Status{StatusAvailable}}, 1},
	} {
		if got := count(c.f); got != c.want {
			t.Errorf("filter %s keeps %d, want %d", name, got, c.want)
		}
	}
	if first := r.list(Filter{})[0]; first.MerchantName != "Sample Cafe" {
		t.Errorf("list starts with %s, want the soonest expiry", first.MerchantName)
	}
}

func TestExpireAll(t *testing.T) {
	r := newRig(t)
	r.capture("1234", sg("Example Store", SeenAdded))
	r.clock.Set(time.Date(2027, 1, 31, 23, 0, 0, 0, time.UTC))
	if n, _ := r.s.ExpireAll(); n != 0 {
		t.Errorf("%d expired on the last day", n)
	}
	r.clock.Set(time.Date(2027, 2, 1, 1, 0, 0, 0, time.UTC))
	if n, err := r.s.ExpireAll(); n != 1 || err != nil {
		t.Errorf("ExpireAll = %d, %v", n, err)
	}
	o := r.only("1234", "Example Store")
	if o.Status != StatusExpired {
		t.Errorf("status = %s", o.Status)
	}
	// A spend that happened in time can still be recorded.
	if err := r.s.MarkUsed(ctx, o.ID, time.Time{}); err != nil {
		t.Errorf("marking an expired offer used: %v", err)
	}
}

type flatValuer struct{}

func (flatValuer) Value(program string, n int64) (money.Cents, bool) {
	return money.Cents(n), program == "example_points"
}

func TestQueueSource(t *testing.T) {
	r := newRig(t)
	today := date.New(2027, 1, 10)
	src := QueueSource{DB: r.db}
	items := func() map[string]queue.Item {
		t.Helper()
		got, err := src.Items(ctx, today)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]queue.Item{}
		for _, it := range got {
			out[it.Title] = it
		}
		return out
	}

	points := sg("Points Place", SeenAdded)
	points.Reward = Reward{Kind: FixedPoints, Points: 5000, Program: "example_points"}
	soon := sg("Ends Tomorrow", SeenAdded)
	soon.Expires = date.New(2027, 1, 11)
	r.capture("1234", sg("Watched", SeenAdded), sg("Unwatched", SeenAdded), sg("To Add", SeenAvailable), points, soon)
	if got := items(); len(got) != 0 {
		t.Fatalf("queue = %v; nothing is wanted yet", got)
	}

	yes := true
	ms := merchant.NewStore(r.db, r.clock.Now)
	for _, name := range []string{"Watched", "To Add", "Ends Tomorrow"} {
		ms.Update(r.only("1234", name).Merchant, merchant.Patch{Watch: &yes})
	}
	r.s.Star(ctx, r.only("1234", "Points Place").ID, true)

	got := items()
	if len(got) != 4 {
		t.Fatalf("queue has %d items, want 4: %v", len(got), got)
	}
	w := got["Watched: Spend $75, get $15 back"]
	if w.Kind != queue.KindOffer || w.Action != "Use it" || w.AtRisk != 1500 || !w.Valued ||
		w.Deadline != date.New(2027, 1, 31) || w.SafeBy != date.New(2027, 1, 29) || w.Card == "" || w.Merchant == "" {
		t.Errorf("watched item = %+v", w)
	}
	if a := got["To Add: Spend $75, get $15 back"]; a.Action != "Add it, then use it" {
		t.Errorf("available item = %+v", a)
	}
	if p := got["Points Place: Spend $75, get $15 back"]; p.Valued {
		t.Errorf("points item = %+v; points have no dollar figure without a valuer", p)
	}
	// The margin never pushes the safe-by date before today.
	if s := got["Ends Tomorrow: Spend $75, get $15 back"]; s.SafeBy != today {
		t.Errorf("safe-by = %v, want today", s.SafeBy)
	}

	src.Points = func(sqlite.Storage) (PointValuer, error) { return flatValuer{}, nil }
	if p := items()["Points Place: Spend $75, get $15 back"]; !p.Valued || p.AtRisk != 5000 {
		t.Errorf("points item with a valuer = %+v", p)
	}

	// With adding on, an available offer waits for its page and leaves the queue.
	r.issuer("amex", true, card.ScopeOneCard)
	if _, ok := items()["To Add: Spend $75, get $15 back"]; ok {
		t.Error("an available offer at an auto-add issuer is in the queue")
	}
	// A held offer is one pick item, however many cards show it.
	r.capture("5678", sg("To Add", SeenAvailable))
	pick := items()["To Add: Spend $75, get $15 back"]
	if pick.Kind != queue.KindOfferPick || pick.Action != "Pick a card" || pick.Card != "" ||
		pick.Ref != "offer_pick:"+r.only("1234", "To Add").GroupKey {
		t.Errorf("pick item = %+v", pick)
	}

	n, total, err := src.Outside(today, 30)
	if err != nil || n != 1 || total != 1500 {
		t.Errorf("Outside = %d, %v, %v; want the one unwatched added offer", n, total, err)
	}
	r.db.Exec(`INSERT INTO settings VALUES ('queue_all_added', 'true')`)
	if _, ok := items()["Unwatched: Spend $75, get $15 back"]; !ok {
		t.Error("queue_all_added did not widen the queue")
	}
	if n, _, _ := src.Outside(today, 30); n != 0 {
		t.Errorf("Outside = %d with every added offer in the queue", n)
	}

	// Used and expired offers leave the queue.
	r.s.MarkUsed(ctx, r.only("1234", "Watched").ID, time.Time{})
	if _, ok := items()["Watched: Spend $75, get $15 back"]; ok {
		t.Error("a used offer is still in the queue")
	}
}

func TestStaleSource(t *testing.T) {
	r := newRig(t)
	src := StaleSource{DB: r.db}
	r.capture("1234", sg("Example Store", SeenAvailable))
	never, _, _ := r.cards.FindOrCreate("amex", "5678", "me", "Never Read")
	r.cards.CreateIssuer("citi", "Citi")
	r.cards.Create(card.Card{Issuer: "citi", Nickname: "Manual", Last4: "9999"})
	closed, _, _ := r.cards.FindOrCreate("chase", "4321", "me", "Closed")
	day := date.New(2027, 1, 1)
	r.cards.Update(closed.ID, card.Patch{ClosedOn: &day})

	at := func(d date.Date) []queue.Item {
		got, err := src.Items(ctx, d)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := at(date.New(2027, 1, 10))
	if len(got) != 1 || got[0].Ref != "capture_stale:"+string(never.ID) || got[0].Valued || !got[0].Deadline.IsZero() {
		t.Fatalf("items = %+v; want only the card that was never read", got)
	}
	if got := at(date.New(2027, 1, 16)); len(got) != 1 {
		t.Errorf("%d stale cards six days after a capture, want 1", len(got))
	}
	if got := at(date.New(2027, 1, 17)); len(got) != 2 {
		t.Errorf("%d stale cards seven days after a capture, want 2", len(got))
	}
	last, _ := r.s.LastCaptures()
	if len(last) != 1 {
		t.Errorf("LastCaptures = %v", last)
	}
}

// An offer whose page shows no end date stays live, and promises no deadline.
func TestNoExpiry(t *testing.T) {
	r := newRig(t)
	open := sg("No Date Shown", SeenAdded)
	open.Expires = NoExpiry
	r.capture("1234", open)

	o := r.only("1234", "No Date Shown")
	if o.HasEnd() || o.Expires != NoExpiry {
		t.Fatalf("offer = %+v, want no end date", o)
	}
	if n, err := r.s.ExpireAll(); err != nil || n != 0 {
		t.Errorf("ExpireAll = %d, %v; an offer with no end date does not lapse", n, err)
	}
	if got := r.only("1234", "No Date Shown").Status; got != StatusAdded {
		t.Errorf("status = %q, want added", got)
	}

	r.s.Star(ctx, o.ID, true)
	items, err := QueueSource{DB: r.db}.Items(ctx, date.New(2027, 1, 10))
	if err != nil || len(items) != 1 {
		t.Fatalf("items = %v, %v; want one", items, err)
	}
	if it := items[0]; !it.Deadline.IsZero() || !it.SafeBy.IsZero() || it.Action != "Use it" {
		t.Errorf("item = %+v; want no deadline", it)
	}

	// Seen again with the same terms it is the same offer, and it goes gone
	// when the page stops showing it.
	if res := r.capture("1234", open); res.New != 0 {
		t.Errorf("second capture = %+v, want nothing new", res)
	}
	if res := r.capture("1234", sg("Another", SeenAvailable)); res.Gone != 1 {
		t.Errorf("capture without it = %+v, want one gone", res)
	}
}

// An archived offer leaves the list and the queue, stays archived through
// later readings, takes its copies on other cards with it, and comes back.
func TestArchive(t *testing.T) {
	r := newRig(t)
	r.capture("1234", sg("Put Away", SeenAdded), sg("Kept", SeenAdded))
	put, kept := r.only("1234", "Put Away"), r.only("1234", "Kept")
	r.s.Star(ctx, put.ID, true)
	r.s.Star(ctx, kept.ID, true)
	today := date.New(2027, 1, 10)

	if err := r.s.Archive(ctx, put.ID, true); err != nil {
		t.Fatal(err)
	}
	if got := r.list(Filter{}); len(got) != 1 || got[0].ID != kept.ID {
		t.Fatalf("list = %+v; want only the offer in view", got)
	}
	if got := r.list(Filter{Archived: ArchivedOnly}); len(got) != 1 || got[0].ID != put.ID || !got[0].Archived {
		t.Fatalf("archived = %+v; want the one put away", got)
	}
	if got := r.list(Filter{Archived: ArchivedAny}); len(got) != 2 {
		t.Fatalf("any = %d offers, want both", len(got))
	}
	items, err := QueueSource{DB: r.db}.Items(ctx, today)
	if err != nil || len(items) != 1 || items[0].Ref != "offer:"+string(kept.ID) {
		t.Fatalf("queue = %+v, %v; want only the offer in view", items, err)
	}

	// Read again, and seen on a second card: still put away, on both.
	r.capture("1234", sg("Put Away", SeenAdded), sg("Kept", SeenAdded))
	r.capture("5678", sg("Put Away", SeenAvailable))
	if got := r.list(Filter{Archived: ArchivedOnly}); len(got) != 2 {
		t.Fatalf("after more readings %d offers are archived, want the offer on both cards", len(got))
	}

	// Brought back from either copy, both return.
	if err := r.s.Archive(ctx, r.only("5678", "Put Away").ID, false); err != nil {
		t.Fatal(err)
	}
	if got := r.list(Filter{Archived: ArchivedOnly}); len(got) != 0 {
		t.Fatalf("%d offers still archived after bringing it back", len(got))
	}
	if items, _ := (QueueSource{DB: r.db}).Items(ctx, today); len(items) != 2 {
		t.Fatalf("queue has %d items after bringing it back, want 2", len(items))
	}
	if err := r.s.Archive(ctx, "no-such-offer", true); !errors.Is(err, ErrNotFound) {
		t.Errorf("archiving an unknown offer: %v", err)
	}
}
