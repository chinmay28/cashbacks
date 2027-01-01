package reconcile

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
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/offer"
	"github.com/chinmay28/cashbacks/internal/queue"
	"github.com/chinmay28/cashbacks/internal/testdb"
)

var ctx = context.Background()

func TestParseCSV(t *testing.T) {
	tests := []struct {
		name string
		in   string
		sign Sign
		want []Row
		bad  bool
	}{
		{name: "amount, charges positive", in: "Date,Description,Amount\n2027-01-05,SAMPLE  CAFE 12,12.50\n01/06/2027,Refund,-3.00\n1/7/27,More,1\n",
			want: []Row{{date.New(2027, 1, 5), 1250, "SAMPLE CAFE 12", ""}, {date.New(2027, 1, 6), -300, "Refund", ""}, {date.New(2027, 1, 7), 100, "More", ""}}},
		{name: "charges negative are flipped", in: "Transaction Date,Post Date,Description,Amount\n01/01/2027,01/03/2027,A,-5.00\n01/01/2027,01/03/2027,B,-6.00\n01/02/2027,01/04/2027,Credit,\"1,000.00\"\n",
			want: []Row{{date.New(2027, 1, 3), 500, "A", ""}, {date.New(2027, 1, 3), 600, "B", ""}, {date.New(2027, 1, 4), -100000, "Credit", ""}}},
		{name: "sign override", in: "date,payee,amount\n2027-01-05,A,-5\n", sign: SignChargesPositive,
			want: []Row{{date.New(2027, 1, 5), -500, "A", ""}}},
		{name: "debit and credit", in: "Date,Description,Debit,Credit\n2027-01-05,A,5.00,\n2027-01-06,B,,2.00\n",
			want: []Row{{date.New(2027, 1, 5), 500, "A", ""}, {date.New(2027, 1, 6), -200, "B", ""}}},
		{name: "parentheses", in: "Date,Description,Amount\n2027-01-05,A,5\n2027-01-05,A,6\n2027-01-06,B,(2.00)\n",
			want: []Row{{date.New(2027, 1, 5), 500, "A", ""}, {date.New(2027, 1, 5), 600, "A", ""}, {date.New(2027, 1, 6), -200, "B", ""}}},
		{name: "no amount column", in: "Date,Description\n2027-01-05,A\n", bad: true},
		{name: "bad date", in: "Date,Description,Amount\nsoon,A,1\n", bad: true},
		{name: "bad amount", in: "Date,Description,Amount\n2027-01-05,A,lots\n", bad: true},
		{name: "unknown sign", in: "Date,Description,Amount\n2027-01-05,A,1\n", sign: "sideways", bad: true},
		{name: "empty", in: "", bad: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseCSV(strings.NewReader(tt.in), tt.sign)
			if tt.bad {
				if !errors.Is(err, ErrInvalid) {
					t.Fatalf("err = %v, want ErrInvalid", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("row %d = %+v, want %+v", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestAnswers(t *testing.T) {
	day := date.New(2027, 1, 10)
	fixed := Expectation{Card: "c", Amount: 1000, From: day, MatchText: "sample cafe"}
	open := Expectation{Card: "c", From: day, MatchText: "sample cafe"}
	tests := []struct {
		name string
		e    Expectation
		t    Txn
		want bool
	}{
		{"equal credit", fixed, Txn{Card: "c", Amount: -1000, PostedOn: day, Description: "STATEMENT CREDIT"}, true},
		{"other amount", fixed, Txn{Card: "c", Amount: -999, PostedOn: day}, false},
		{"a charge", fixed, Txn{Card: "c", Amount: 1000, PostedOn: day}, false},
		{"other card", fixed, Txn{Card: "d", Amount: -1000, PostedOn: day}, false},
		{"too early", fixed, Txn{Card: "c", Amount: -1000, PostedOn: day.AddDays(-1)}, false},
		{"unknown amount, names the merchant", open, Txn{Card: "c", Amount: -432, PostedOn: day, Description: "Credit: Sample Cafe #12"}, true},
		{"unknown amount, other merchant", open, Txn{Card: "c", Amount: -432, PostedOn: day, Description: "Sample Cafeteria"}, false},
		{"unknown amount, no text", Expectation{Card: "c", From: day}, Txn{Card: "c", Amount: -1, PostedOn: day}, false},
	}
	for _, tt := range tests {
		if got := Answers(tt.e, tt.t); got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}

type rig struct {
	t       *testing.T
	clock   *clock.Fixed
	s       *Store
	offers  *offer.Store
	credits *credit.Store
	gold    card.Card
}

func newRig(t *testing.T) *rig {
	db := testdb.New(t)
	c := clock.At(time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC))
	r := &rig{t: t, clock: c, s: NewStore(db, c), offers: offer.NewStore(db, c), credits: credit.NewStore(db, c)}
	r.s.Offers = r.offers
	r.offers.Hooks.Used, r.offers.Hooks.Unused = r.s.ExpectOffer, r.s.UnexpectOffer
	r.credits.Hooks.Used, r.credits.Hooks.Unused = r.s.ExpectCredit, r.s.UnexpectCredit
	var err error
	r.gold, err = card.NewStore(db, c.Now).Create(card.Card{Issuer: "amex", Nickname: "Gold", Last4: "1234",
		Product: "Example Gold Card", OpenedOn: date.New(2025, 3, 3), AnnualFee: 25000})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *rig) imp(rows ...Row) Imported {
	r.t.Helper()
	res, err := r.s.Import(r.gold.ID, rows, "csv")
	if err != nil {
		r.t.Fatal(err)
	}
	return res
}

func (r *rig) reconcile() Report {
	r.t.Helper()
	rep, err := r.s.Reconcile()
	if err != nil {
		r.t.Fatal(err)
	}
	return rep
}

func (r *rig) offer(reward offer.Reward) offer.Offer {
	r.t.Helper()
	o, err := r.offers.AddManual(ctx, offer.Manual{Card: r.gold.ID, MerchantName: "Sample Cafe", Title: "Spend and save",
		Reward: reward, Expires: date.New(2027, 2, 28), Added: true})
	if err != nil {
		r.t.Fatal(err)
	}
	return o
}

func TestImportIsIdempotent(t *testing.T) {
	r := newRig(t)
	day := date.New(2027, 1, 5)
	rows := []Row{{day, 500, "Coffee", ""}, {day, 500, "Coffee", ""}, {day, 700, "Lunch", ""}}
	if got := r.imp(rows...); got != (Imported{3, 3}) {
		t.Fatalf("first import = %+v", got)
	}
	// An overlapping export adds only what is new.
	if got := r.imp(append(rows, Row{day.AddDays(1), 900, "Dinner", ""})...); got != (Imported{4, 1}) {
		t.Fatalf("second import = %+v", got)
	}
	if got := r.imp(Row{day, 1, "x", "feed-1"}, Row{day, 2, "y", "feed-1"}); got.Inserted != 1 {
		t.Fatalf("ext id import = %+v", got)
	}
	if _, err := r.s.Import("nope", rows, "csv"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown card: %v", err)
	}
	txns, _ := r.s.Transactions(r.gold.ID, 50)
	if len(txns) != 5 {
		t.Fatalf("%d transactions, want 5", len(txns))
	}
}

func TestOfferIsMarkedUsedAndMatched(t *testing.T) {
	r := newRig(t)
	o := r.offer(offer.Reward{Kind: offer.FixedBack, Amount: 1000, MinSpend: 5000})
	r.clock.Advance(48 * time.Hour) // 12 January

	// Too small a charge, then one at another store: neither uses the offer.
	r.imp(Row{date.New(2027, 1, 11), 4000, "SAMPLE CAFE 12", ""}, Row{date.New(2027, 1, 11), 9000, "OTHER PLACE", ""})
	if rep := r.reconcile(); rep != (Report{}) {
		t.Fatalf("report = %+v, want nothing", rep)
	}

	r.imp(Row{date.New(2027, 1, 12), 6000, "SQ *SAMPLE CAFE 12", ""})
	if rep := r.reconcile(); rep.MarkedUsed != 1 || rep.Matched != 0 {
		t.Fatalf("report = %+v", rep)
	}
	if got, _ := r.offers.Get(o.ID); got.Status != offer.StatusUsed {
		t.Fatalf("offer status = %s", got.Status)
	}
	open, _ := r.s.Expectations(Open)
	if len(open) != 1 || open[0].Ref != "offer:"+string(o.ID) || open[0].Amount != 1000 || open[0].From != date.New(2027, 1, 12) {
		t.Fatalf("expectations = %+v", open)
	}

	// A credit of another amount is not it; the right one is.
	r.imp(Row{date.New(2027, 1, 14), -500, "CREDIT", ""}, Row{date.New(2027, 1, 15), -1000, "OFFER CREDIT", ""})
	if rep := r.reconcile(); rep.Matched != 1 {
		t.Fatalf("report = %+v", rep)
	}
	done, _ := r.s.Expectations(Matched)
	if len(done) != 1 || done[0].Txn == nil || done[0].Txn.Amount != -1000 {
		t.Fatalf("matched = %+v", done)
	}
	// Running again changes nothing.
	if rep := r.reconcile(); rep != (Report{}) {
		t.Fatalf("second run = %+v", rep)
	}
}

func TestPercentOfferMatchesByMerchant(t *testing.T) {
	r := newRig(t)
	o := r.offer(offer.Reward{Kind: offer.PercentBack, Rate: 1000})
	if err := r.offers.MarkUsed(ctx, o.ID, r.clock.Now()); err != nil {
		t.Fatal(err)
	}
	r.imp(Row{date.New(2027, 1, 12), -432, "CREDIT", ""}, Row{date.New(2027, 1, 13), -250, "Sample Cafe offer credit", ""})
	if rep := r.reconcile(); rep.Matched != 1 {
		t.Fatalf("report = %+v", rep)
	}
	done, _ := r.s.Expectations(Matched)
	if done[0].Txn.Amount != -250 {
		t.Fatalf("matched %+v", done[0].Txn)
	}
	// Unmarking the offer withdraws the expectation.
	if err := r.offers.UnmarkUsed(ctx, o.ID); err != nil {
		t.Fatal(err)
	}
	if all, _ := r.s.Expectations(""); len(all) != 0 {
		t.Fatalf("expectations remain: %+v", all)
	}
}

func TestPointsOfferRaisesNothing(t *testing.T) {
	r := newRig(t)
	o := r.offer(offer.Reward{Kind: offer.FixedPoints, Points: 1000, Program: "Example"})
	if err := r.offers.MarkUsed(ctx, o.ID, r.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if all, _ := r.s.Expectations(""); len(all) != 0 {
		t.Fatalf("expectations = %+v", all)
	}
}

func TestUnpostedIsFlaggedThenResolved(t *testing.T) {
	r := newRig(t)
	rule, err := r.credits.SaveRule(credit.Rule{Product: "Example Gold Card", Name: "Dining credit", Amount: 1000,
		Cycle: credit.Monthly, Basis: credit.Calendar})
	if err != nil {
		t.Fatal(err)
	}
	use, err := r.credits.Record(rule.ID, r.gold.ID, date.New(2027, 1, 10), 1000, "")
	if err != nil {
		t.Fatal(err)
	}
	r.clock.Advance(30 * 24 * time.Hour)
	if rep := r.reconcile(); rep.Flagged != 0 {
		t.Fatalf("flagged on the last day: %+v", rep)
	}
	r.clock.Advance(24 * time.Hour)
	if rep := r.reconcile(); rep.Flagged != 1 {
		t.Fatalf("report = %+v", rep)
	}
	items, err := Source{DB: r.s.db}.Items(ctx, clock.Today(r.clock))
	if err != nil || len(items) != 1 || items[0].Kind != queue.KindUnposted || items[0].AtRisk != 1000 {
		t.Fatalf("queue items = %+v, %v", items, err)
	}
	flagged, _ := r.s.Expectations(Flagged)
	id := flagged[0].ID

	// A charge cannot answer it; a late credit still does, automatically.
	r.imp(Row{date.New(2027, 2, 12), 1000, "CHARGE", ""}, Row{date.New(2027, 2, 12), -1000, "LATE CREDIT", ""})
	txns, _ := r.s.Transactions(r.gold.ID, 10)
	var charge, creditTxn string
	for _, x := range txns {
		if x.Amount > 0 {
			charge = x.ID
		} else {
			creditTxn = x.ID
		}
	}
	if err := r.s.Resolve(id, Matched, charge); !errors.Is(err, ErrInvalid) {
		t.Fatalf("matching a charge: %v", err)
	}
	if err := r.s.Resolve(id, Matched, creditTxn); err != nil {
		t.Fatal(err)
	}
	if items, _ := (Source{DB: r.s.db}).Items(ctx, clock.Today(r.clock)); len(items) != 0 {
		t.Fatalf("still queued: %+v", items)
	}
	// Reopen, and the matcher finds the same credit itself.
	if err := r.s.Resolve(id, Open, ""); err != nil {
		t.Fatal(err)
	}
	if rep := r.reconcile(); rep.Matched != 1 {
		t.Fatalf("report = %+v", rep)
	}
	if err := r.s.Resolve(id, Dismissed, ""); err != nil {
		t.Fatal(err)
	}
	if err := r.s.Resolve("nope", Dismissed, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
	// Deleting the use withdraws the expectation.
	if err := r.credits.DeleteUse(use.ID); err != nil {
		t.Fatal(err)
	}
	if all, _ := r.s.Expectations(""); len(all) != 0 {
		t.Fatalf("expectations remain: %+v", all)
	}
}

func TestValueByMembershipYear(t *testing.T) {
	r := newRig(t) // opened 3 March 2025; today 10 January 2027
	rule, _ := r.credits.SaveRule(credit.Rule{Product: "Example Gold Card", Name: "Dining credit", Amount: 1000,
		Cycle: credit.Monthly, Basis: credit.Calendar})
	record := func(on date.Date, cents money.Cents) {
		t.Helper()
		if _, err := r.credits.Record(rule.ID, r.gold.ID, on, cents, ""); err != nil {
			t.Fatal(err)
		}
	}
	record(date.New(2026, 2, 10), 1000) // first year, will post
	record(date.New(2026, 4, 10), 1000) // second year, will post
	record(date.New(2027, 1, 10), 700)  // second year, not posted
	r.imp(Row{date.New(2026, 2, 14), -1000, "CREDIT", ""}, Row{date.New(2026, 4, 14), -1000, "CREDIT", ""})
	r.reconcile()

	years, err := r.s.Value(r.gold)
	if err != nil {
		t.Fatal(err)
	}
	want := []YearValue{
		{Start: date.New(2026, 3, 3), End: date.New(2027, 3, 2), Fee: 25000, Confirmed: 1000, Claimed: 700, Net: -24000},
		{Start: date.New(2025, 3, 3), End: date.New(2026, 3, 2), Fee: 25000, Confirmed: 1000, Net: -24000},
	}
	if len(years) != len(want) {
		t.Fatalf("years = %+v", years)
	}
	for i := range want {
		if years[i] != want[i] {
			t.Errorf("year %d = %+v, want %+v", i, years[i], want[i])
		}
	}
	got, err := r.s.Captured(r.gold.ID, date.New(2026, 3, 3))
	if err != nil || got != 1700 {
		t.Fatalf("captured = %d, %v", got, err)
	}
}
