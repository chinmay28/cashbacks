package year

import (
	"reflect"
	"testing"
	"time"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/clock"
	"github.com/chinmay28/cashbacks/internal/credit"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/reconcile"
	"github.com/chinmay28/cashbacks/internal/testdb"
)

var d = date.New

func TestOf(t *testing.T) {
	today := d(2027, 1, 10)
	travel := credit.Rule{ID: "travel", Name: "Travel credit", Amount: 30000, Cycle: credit.Annual, Basis: credit.Anniversary}
	dining := credit.Rule{ID: "dining", Name: "Dining credit", Amount: 1000, Cycle: credit.Monthly, Basis: credit.Calendar}
	rules := []credit.Rule{travel, dining}
	c := card.Card{ID: "x", OpenedOn: d(2025, 3, 3), AnnualFee: 39500}
	current := []credit.Status{
		{Rule: travel, Card: "x", Window: credit.Window{Start: d(2026, 3, 3), End: d(2027, 3, 2)}, Used: 30000, State: credit.Used},
		{Rule: dining, Card: "x", Window: credit.Window{Start: d(2027, 1, 1), End: d(2027, 1, 31)}, Used: 400, Remaining: 600, State: credit.PartlyUsed},
		{Rule: dining, Card: "other", Window: credit.Window{Start: d(2027, 1, 1), End: d(2027, 1, 31)}, Remaining: 1000},
	}
	fees := []reconcile.FeePosting{{Txn: "a", PostedOn: d(2025, 3, 20), Amount: 35000}, {Txn: "b", PostedOn: d(2026, 3, 19), Amount: 39500},
		{Txn: "c", PostedOn: d(2026, 3, 25), Amount: -100}}

	got := Of(c, rules, current, fees, today)
	if got.Start != d(2026, 3, 3) || got.End != d(2027, 3, 2) || got.Basis != FromOpened {
		t.Errorf("year = %v to %v, %s", got.Start, got.End, got.Basis)
	}
	if f := got.Fee; f.Amount != 39500 || f.Posted == nil || f.Posted.Txn != "b" || f.Due != d(2027, 3, 19) ||
		f.DueBasis != reconcile.DueFromPosted || f.Overdue {
		t.Errorf("fee = %+v", f)
	}
	// Credits come by name, each with its own card's window and its renewal.
	if len(got.Credits) != 2 || got.Credits[0].Rule.ID != "dining" || got.Credits[1].Rule.ID != "travel" {
		t.Fatalf("credits = %+v", got.Credits)
	}
	if di := got.Credits[0]; di.Current == nil || di.Current.Card != "x" || di.Current.Remaining != 600 || di.Renews != d(2027, 2, 1) {
		t.Errorf("dining = %+v", di)
	}
	if tr := got.Credits[1]; tr.Current == nil || tr.Current.State != credit.Used || tr.Renews != d(2027, 3, 3) {
		t.Errorf("travel = %+v", tr)
	}
	want := []Event{
		{d(2027, 1, 31), CreditLapses, "Dining credit: $6.00 left lapses", 600},
		{d(2027, 2, 1), CreditRenews, "Dining credit renews", 1000},
		{d(2027, 3, 3), CreditRenews, "Travel credit renews", 30000},
		{d(2027, 3, 3), YearStarts, "Membership year begins", 0},
		{d(2027, 3, 19), FeeDue, "Annual fee", 39500},
	}
	if !reflect.DeepEqual(got.Events, want) {
		t.Errorf("events =\n%+v\nwant\n%+v", got.Events, want)
	}

	// The fee was due and no statement shows it: it is overdue, and not
	// among what is ahead.
	late := Of(c, nil, nil, fees[:2], d(2027, 4, 1))
	if !late.Fee.Overdue || late.Fee.Due != d(2027, 3, 19) || len(late.Events) != 1 || late.Events[0].Kind != YearStarts {
		t.Errorf("late fee = %+v, events %+v", late.Fee, late.Events)
	}

	// No statement yet: the fee is expected on the anniversary.
	plain := Of(c, nil, nil, nil, today)
	if plain.Fee.Posted != nil || plain.Fee.Due != d(2027, 3, 3) || plain.Fee.DueBasis != reconcile.DueFromAnniversary {
		t.Errorf("fee with no statement = %+v", plain.Fee)
	}
	if plain.Credits == nil || plain.Events == nil {
		t.Error("an empty list is nil; it must be sent as []")
	}

	// A card with no open date is dated by its first fee, and the fee of a
	// card with none entered is the one that posted.
	read := Of(card.Card{ID: "x", FeeFirstOn: d(2025, 8, 14)}, []credit.Rule{travel}, nil,
		[]reconcile.FeePosting{{PostedOn: d(2026, 8, 14), Amount: 9500}}, today)
	if read.Basis != FromFee || read.Start != d(2026, 8, 14) || read.End != d(2027, 8, 13) {
		t.Errorf("year from the fee = %v to %v, %s", read.Start, read.End, read.Basis)
	}
	if len(read.Events) != 3 || read.Events[0] != (Event{d(2027, 8, 14), CreditRenews, "Travel credit renews", 30000}) ||
		read.Events[1] != (Event{d(2027, 8, 14), FeeDue, "Annual fee", 9500}) {
		t.Errorf("events = %+v", read.Events)
	}

	// Nothing is known: the calendar year, no fee date, and an anniversary
	// credit with no window and no renewal.
	bare := Of(card.Card{ID: "x"}, []credit.Rule{travel, dining}, nil, nil, today)
	if bare.Basis != FromCalendar || bare.Start != d(2027, 1, 1) || bare.End != d(2027, 12, 31) || !bare.Fee.Due.IsZero() {
		t.Errorf("bare card = %+v", bare)
	}
	if tr := bare.Credits[1]; tr.Current != nil || !tr.Renews.IsZero() {
		t.Errorf("an anniversary credit with no date = %+v", tr)
	}
	if len(bare.Events) != 1 || bare.Events[0].Kind != CreditRenews || bare.Events[0].On != d(2027, 2, 1) {
		t.Errorf("events = %+v", bare.Events)
	}
}

func TestAll(t *testing.T) {
	db := testdb.New(t)
	c := clock.At(time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC))
	today := clock.Today(c)
	cards := card.NewStore(db, c.Now)
	gold, _ := cards.Create(card.Card{Issuer: "amex", Nickname: "Gold", Last4: "1234", Product: "Example Gold Card",
		OpenedOn: d(2025, 3, 3), AnnualFee: 39500})
	cards.Create(card.Card{Issuer: "amex", Nickname: "Plain", Last4: "5678"})
	cards.Create(card.Card{Issuer: "chase", Nickname: "Closed", Last4: "1111", Product: "Example Gold Card", ClosedOn: d(2026, 6, 1)})

	credits := credit.NewStore(db, c)
	travel, err := credits.SaveRule(credit.Rule{Product: "example gold card", Name: "Travel credit", Amount: 30000,
		Cycle: credit.Annual, Basis: credit.Anniversary})
	if err != nil {
		t.Fatal(err)
	}
	credits.SaveRule(credit.Rule{Product: "Another Card", Name: "Other credit", Amount: 100, Cycle: credit.Monthly, Basis: credit.Calendar})
	if _, err := credits.Record(travel.ID, gold.ID, d(2026, 4, 2), 12000, ""); err != nil {
		t.Fatal(err)
	}
	proof := reconcile.NewStore(db, c)
	if _, err := proof.Import(gold.ID, []reconcile.Row{{PostedOn: d(2026, 3, 19), Amount: 39500, Description: "ANNUAL MEMBERSHIP FEE"}}, "csv"); err != nil {
		t.Fatal(err)
	}

	got, err := All(db, today)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Card.ID != gold.ID || got[1].Card.Nickname != "Plain" {
		t.Fatalf("cards = %+v; want the two open ones", got)
	}
	g := got[0]
	if g.Fee.Posted == nil || g.Fee.Posted.PostedOn != d(2026, 3, 19) || g.Fee.Due != d(2027, 3, 19) {
		t.Errorf("fee = %+v", g.Fee)
	}
	if len(g.Credits) != 1 || g.Credits[0].Current == nil || g.Credits[0].Current.Used != 12000 ||
		g.Credits[0].Current.Remaining != 18000 || g.Credits[0].Renews != d(2027, 3, 3) {
		t.Errorf("credits = %+v", g.Credits)
	}
	if p := got[1]; len(p.Credits) != 0 || len(p.Events) != 0 || p.Basis != FromCalendar {
		t.Errorf("a card with no product = %+v", p)
	}
}
