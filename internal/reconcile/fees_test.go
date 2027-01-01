package reconcile

import (
	"testing"
	"time"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/credit"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/settings"
)

func TestIsFee(t *testing.T) {
	texts := settings.Defaults().FeeTexts
	tests := []struct {
		description string
		want        bool
	}{
		{"ANNUAL MEMBERSHIP FEE", true},
		{"Annual Fee", true},
		{"SAMPLE BANK MEMBER FEE", true},
		{"ANNUAL-FEE  ADJUSTMENT", true},
		{"SEMIANNUAL FEE", false},
		{"LATE FEE", false},
		{"FOREIGN TRANSACTION FEE", false},
		{"SAMPLE CLUB MEMBERSHIP", false},
		{"ANNUAL FEEDER SALE", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := IsFee(tt.description, texts); got != tt.want {
			t.Errorf("IsFee(%q) = %v, want %v", tt.description, got, tt.want)
		}
	}
	if IsFee("ANNUAL FEE", nil) {
		t.Error("with no texts nothing is a fee")
	}
	if !IsFee("YEARLY CHARGE 2027", []string{"Yearly  charge"}) {
		t.Error("the owner's own text is not matched")
	}
}

func TestFeeDue(t *testing.T) {
	d := date.New
	opened := card.Card{OpenedOn: d(2025, 3, 3), AnnualFee: 39500}
	fee := func(day date.Date, amount money.Cents) FeePosting { return FeePosting{PostedOn: day, Amount: amount} }
	tests := []struct {
		name  string
		card  card.Card
		fees  []FeePosting
		today date.Date
		due   date.Date
		basis DueBasis
	}{
		{"a year after it last posted", opened, []FeePosting{fee(d(2025, 3, 20), 39500), fee(d(2026, 3, 19), 39500)},
			d(2027, 1, 10), d(2027, 3, 19), DueFromPosted},
		{"the day it posts, the next is a year off", opened, []FeePosting{fee(d(2026, 3, 19), 39500)},
			d(2026, 3, 19), d(2027, 3, 19), DueFromPosted},
		{"due lately and not on a statement yet", opened, []FeePosting{fee(d(2026, 3, 19), 39500)},
			d(2027, 4, 20), d(2027, 3, 19), DueFromPosted},
		{"45 days is still lately", opened, []FeePosting{fee(d(2026, 3, 19), 39500)},
			d(2027, 5, 3), d(2027, 3, 19), DueFromPosted},
		{"long overdue means a year was missed", opened, []FeePosting{fee(d(2026, 3, 19), 39500)},
			d(2027, 5, 4), d(2028, 3, 19), DueFromPosted},
		{"statements that stop years ago", opened, []FeePosting{fee(d(2022, 2, 28), 39500)},
			d(2027, 1, 10), d(2027, 2, 28), DueFromPosted},
		{"a refund is not a posting", opened, []FeePosting{fee(d(2026, 3, 19), 39500), fee(d(2026, 4, 2), -39500)},
			d(2027, 1, 10), d(2027, 3, 19), DueFromPosted},
		{"only a refund", opened, []FeePosting{fee(d(2026, 4, 2), -39500)}, d(2027, 1, 10), d(2027, 3, 3), DueFromAnniversary},
		{"no statement: the anniversary", opened, nil, d(2027, 1, 10), d(2027, 3, 3), DueFromAnniversary},
		{"no statement, on the anniversary", opened, nil, d(2027, 3, 3), d(2028, 3, 3), DueFromAnniversary},
		{"dated by its first fee", card.Card{FeeFirstOn: d(2025, 8, 14), AnnualFee: 9500}, nil, d(2027, 1, 10), d(2027, 8, 14), DueFromAnniversary},
		{"a posted fee on a card with no fee entered", card.Card{}, []FeePosting{fee(d(2026, 6, 1), 9500)},
			d(2027, 1, 10), d(2027, 6, 1), DueFromPosted},
		{"no fee", card.Card{OpenedOn: d(2025, 3, 3)}, nil, d(2027, 1, 10), date.Date{}, ""},
		{"a fee and no date", card.Card{AnnualFee: 9500}, nil, d(2027, 1, 10), date.Date{}, ""},
	}
	for _, tt := range tests {
		due, basis := FeeDue(tt.card, tt.fees, tt.today)
		if due != tt.due || basis != tt.basis {
			t.Errorf("%s: FeeDue = %v, %q; want %v, %q", tt.name, due, basis, tt.due, tt.basis)
		}
	}
}

// A statement dates the membership year of a card with no open date, and
// gives the fee of a card with none entered.
func TestFeesAreRead(t *testing.T) {
	r := newRig(t)
	cards := card.NewStore(r.s.db, r.clock.Now)
	blank, err := cards.Create(card.Card{Issuer: "chase", Nickname: "Blank", Last4: "4321"})
	if err != nil {
		t.Fatal(err)
	}
	imp := func(c card.ID, rows ...Row) {
		t.Helper()
		if _, err := r.s.Import(c, rows, "csv"); err != nil {
			t.Fatal(err)
		}
	}
	imp(blank.ID,
		Row{date.New(2026, 2, 1), 9500, "ANNUAL MEMBERSHIP FEE", ""},
		Row{date.New(2025, 2, 1), 8900, "ANNUAL MEMBERSHIP FEE", ""},
		Row{date.New(2026, 2, 9), -9500, "ANNUAL MEMBERSHIP FEE REFUND", ""},
		Row{date.New(2026, 2, 3), 3900, "LATE FEE", ""},
		Row{date.New(2026, 1, 3), 6500, "SAMPLE CLUB MEMBERSHIP", ""})
	// The gold card has an open date and a fee the owner entered; the
	// statement shows another amount on another day.
	r.imp(Row{date.New(2026, 3, 20), 32500, "ANNUAL FEE", ""})

	if rep := r.reconcile(); rep.FeesRead != 2 {
		t.Fatalf("report = %+v, want two cards read", rep)
	}
	got, _ := cards.Card(blank.ID)
	if got.FeeFirstOn != date.New(2025, 2, 1) || got.AnnualFee != 9500 || got.YearAnchor() != date.New(2025, 2, 1) {
		t.Errorf("blank card = %+v; want the first fee's day and the latest fee", got)
	}
	gold, _ := cards.Card(r.gold.ID)
	if gold.FeeFirstOn != date.New(2026, 3, 20) || gold.AnnualFee != 25000 || gold.YearAnchor() != date.New(2025, 3, 3) {
		t.Errorf("gold card = %+v; what the owner entered must stand", gold)
	}
	if rep := r.reconcile(); rep != (Report{}) {
		t.Errorf("a second run = %+v, want nothing", rep)
	}

	list, err := Fees(r.s.db, blank.ID)
	if err != nil || len(list) != 3 || list[0].Amount != 8900 || list[1].Amount != 9500 || list[2].Amount != -9500 {
		t.Fatalf("Fees = %+v, %v", list, err)
	}
	if due, err := r.s.FeeDue(got, date.New(2027, 1, 10)); err != nil || due != date.New(2027, 2, 1) {
		t.Errorf("FeeDue = %v, %v", due, err)
	}
	if due, _ := r.s.FeeDue(gold, date.New(2027, 1, 10)); due != date.New(2027, 3, 20) {
		t.Errorf("FeeDue of the gold card = %v; want a year after the fee posted, not the anniversary", due)
	}

	// The year's value now counts from the fee date.
	years, err := r.s.Value(got)
	if err != nil || len(years) != 1 || years[0].Start != date.New(2026, 2, 1) || years[0].End != date.New(2027, 1, 31) || years[0].Fee != 9500 {
		t.Errorf("Value = %+v, %v", years, err)
	}

	// The owner's words for a fee decide what is one. With none, what was
	// read from the statements is taken back; the fee stays.
	cfg := settings.Defaults()
	cfg.FeeTexts = nil
	if err := settings.Save(r.s.db, cfg); err != nil {
		t.Fatal(err)
	}
	if rep := r.reconcile(); rep.FeesRead != 2 {
		t.Fatalf("report = %+v", rep)
	}
	if got, _ := cards.Card(blank.ID); !got.FeeFirstOn.IsZero() || got.AnnualFee != 9500 {
		t.Errorf("with no fee texts: %+v", got)
	}
}

// A credit that posts on a statement is a use of the credit, with nobody
// checking it off.
func TestPostedCreditsAreRead(t *testing.T) {
	r := newRig(t)
	r.s.Credits = r.credits
	travel, err := r.credits.SaveRule(credit.Rule{Product: "Example Gold Card", Name: "Travel credit", Amount: 30000,
		Cycle: credit.Annual, Basis: credit.Anniversary, StatementText: "travel credit"})
	if err != nil {
		t.Fatal(err)
	}
	dining, _ := r.credits.SaveRule(credit.Rule{Product: "Example Gold Card", Name: "Dining credit", Amount: 1000,
		Cycle: credit.Monthly, Basis: credit.Calendar})
	window := func(rule string, on date.Date) credit.Status {
		t.Helper()
		all, err := r.credits.Statuses(on, on)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range all {
			if s.Rule.ID == rule && s.Card == r.gold.ID {
				return s
			}
		}
		t.Fatalf("no window of %s on %v", rule, on)
		return credit.Status{}
	}
	today := date.New(2027, 1, 10)

	// The credit comes back purchase by purchase. A charge that names it, a
	// credit that does not, and a credit on a card of another product are
	// not it.
	other, _ := card.NewStore(r.s.db, r.clock.Now).Create(card.Card{Issuer: "chase", Nickname: "Blue", Last4: "9999", Product: "Example Blue Card"})
	r.s.Import(other.ID, []Row{{date.New(2026, 4, 2), -5000, "TRAVEL CREDIT $300/YEAR", ""}}, "csv")
	r.imp(
		Row{date.New(2026, 4, 2), -12000, "TRAVEL CREDIT $300/YEAR", ""},
		Row{date.New(2026, 4, 2), 12000, "SAMPLE AIR", ""},
		Row{date.New(2026, 4, 9), 4500, "TRAVEL CREDIT UNION ATM", ""},
		Row{date.New(2026, 4, 11), -2500, "RETURN: SAMPLE STORE", ""},
		Row{date.New(2026, 5, 9), -6000, "Travel Credit $300/Year", ""})
	if rep := r.reconcile(); rep.CreditsRead != 2 || rep.Matched != 0 {
		t.Fatalf("report = %+v", rep)
	}
	st := window(travel.ID, today)
	if st.Used != 18000 || st.Remaining != 12000 || st.State != credit.PartlyUsed || len(st.Uses) != 2 ||
		st.Uses[0].UsedOn != date.New(2026, 4, 2) || st.Uses[0].Note != "posted: TRAVEL CREDIT $300/YEAR" {
		t.Fatalf("travel window = %+v", st)
	}
	// Each use is confirmed by the transaction it was read from.
	done, _ := r.s.Expectations(Matched)
	if len(done) != 2 || done[0].Txn == nil || done[0].Txn.Amount != -12000 || done[0].Ref != "credit_use:"+st.Uses[0].ID {
		t.Fatalf("matched = %+v", done)
	}
	if open, _ := r.s.Expectations(Open); len(open) != 0 {
		t.Errorf("open = %+v", open)
	}
	// Reading the same statements again records nothing twice.
	if rep := r.reconcile(); rep != (Report{}) {
		t.Errorf("a second run = %+v", rep)
	}

	// More posts than is left: the use is what was left, and the year is
	// used up. A credit after that has no room and is left alone.
	r.imp(Row{date.New(2026, 6, 1), -15000, "TRAVEL CREDIT $300/YEAR", ""}, Row{date.New(2026, 6, 2), -100, "TRAVEL CREDIT $300/YEAR", ""})
	if rep := r.reconcile(); rep.CreditsRead != 1 {
		t.Fatalf("report = %+v", rep)
	}
	if st := window(travel.ID, today); st.State != credit.Used || st.Used != 30000 {
		t.Fatalf("travel window = %+v", st)
	}
	years, _ := r.s.Value(r.gold)
	if len(years) == 0 || years[0].Start != date.New(2026, 3, 3) || years[0].Confirmed != 33000 || years[0].Claimed != 0 {
		t.Errorf("Value = %+v; want what posted, confirmed", years)
	}

	// The next membership year's credit lands in the next window.
	r.clock.Set(time.Date(2027, 3, 20, 12, 0, 0, 0, time.UTC))
	r.imp(Row{date.New(2027, 3, 15), -30000, "TRAVEL CREDIT $300/YEAR", ""})
	if rep := r.reconcile(); rep.CreditsRead != 1 {
		t.Fatalf("report = %+v", rep)
	}
	if st := window(travel.ID, date.New(2027, 3, 20)); st.Window.Start != date.New(2027, 3, 3) || st.State != credit.Used {
		t.Errorf("next year's window = %+v", st)
	}

	// A use the owner checked off by hand keeps its own expectation, and a
	// rule with no statement text is never read.
	if _, err := r.credits.Record(dining.ID, r.gold.ID, date.New(2027, 3, 18), 1000, ""); err != nil {
		t.Fatal(err)
	}
	r.imp(Row{date.New(2027, 3, 19), -1000, "DINING CREDIT", ""})
	if rep := r.reconcile(); rep.Matched != 1 || rep.CreditsRead != 0 {
		t.Errorf("report = %+v", rep)
	}

	// Without a credit store nothing is read.
	r.s.Credits = nil
	r.imp(Row{date.New(2027, 3, 19), -1, "TRAVEL CREDIT", ""})
	if rep := r.reconcile(); rep != (Report{}) {
		t.Errorf("report = %+v", rep)
	}
}
