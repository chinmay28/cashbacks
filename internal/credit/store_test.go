package credit

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/clock"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/queue"
	"github.com/chinmay28/cashbacks/internal/sqlite"
	"github.com/chinmay28/cashbacks/internal/testdb"
)

type rig struct {
	db    *sqlite.DB
	clock *clock.Fixed
	s     *Store
	gold  card.Card
}

// newRig has one card of the product "Example Gold Card", opened 3 March
// 2025, and the clock at 10 January 2027.
func newRig(t *testing.T) *rig {
	db := testdb.New(t)
	c := clock.At(time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC))
	cards := card.NewStore(db, c.Now)
	gold, err := cards.Create(card.Card{Issuer: "amex", Nickname: "Gold", Last4: "1234",
		Product: "Example Gold Card", OpenedOn: date.New(2025, 3, 3)})
	if err != nil {
		t.Fatal(err)
	}
	// A card of another product, and a closed card of the same product, get nothing.
	cards.Create(card.Card{Issuer: "amex", Nickname: "Blue", Last4: "5678", Product: "Example Blue Card"})
	cards.Create(card.Card{Issuer: "chase", Nickname: "Old", Last4: "1111", Product: "Example Gold Card",
		ClosedOn: date.New(2026, 6, 1)})
	return &rig{db: db, clock: c, s: NewStore(db, c), gold: gold}
}

func (r *rig) rule(t *testing.T, rule Rule) Rule {
	t.Helper()
	rule.Product = "Example Gold Card"
	out, err := r.s.SaveRule(rule)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSaveRule(t *testing.T) {
	r := newRig(t)
	a := r.rule(t, Rule{Name: "Dining credit", Amount: 1000, Cycle: Monthly, Basis: Calendar})
	// The same product and name again replaces the rule.
	b := r.rule(t, Rule{Name: "Dining credit", Amount: 1500, Cycle: Monthly, Basis: Calendar})
	if a.ID == "" || b.ID != a.ID {
		t.Errorf("ids %q and %q; want one rule", a.ID, b.ID)
	}
	all, _ := r.s.Rules()
	if len(all) != 1 || all[0].Amount != 1500 || all[0].EveryN != 1 {
		t.Errorf("rules = %+v", all)
	}
	b.Name = "Restaurant credit"
	if _, err := r.s.SaveRule(b); err != nil {
		t.Fatal(err)
	}
	if all, _ := r.s.Rules(); len(all) != 1 || all[0].Name != "Restaurant credit" {
		t.Errorf("rename by id: %+v", all)
	}
	for name, bad := range map[string]Rule{
		"no name":   {Product: "p", Amount: 1, Cycle: Monthly, Basis: Calendar},
		"no amount": {Product: "p", Name: "n", Cycle: Monthly, Basis: Calendar},
		"bad cycle": {Product: "p", Name: "n", Amount: 1, Cycle: "weekly", Basis: Calendar},
		"bad basis": {Product: "p", Name: "n", Amount: 1, Cycle: Monthly, Basis: "fiscal"},
		"neg safe":  {Product: "p", Name: "n", Amount: 1, Cycle: Monthly, Basis: Calendar, SafeDays: -1},
	} {
		if _, err := r.s.SaveRule(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := r.s.SaveRule(Rule{ID: "nope", Product: "p", Name: "n", Amount: 1, Cycle: Monthly, Basis: Calendar}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown id: %v", err)
	}
}

func TestStatusesAndRecord(t *testing.T) {
	r := newRig(t)
	dining := r.rule(t, Rule{Name: "Dining credit", Amount: 1000, Cycle: Monthly, Basis: Calendar, SafeDays: 3})
	travel := r.rule(t, Rule{Name: "Travel credit", Amount: 20000, Cycle: Annual, Basis: Anniversary, Enrollment: true})
	today := date.New(2027, 1, 10)

	find := func(ruleID string, start date.Date) Status {
		t.Helper()
		all, err := r.s.Statuses(date.New(2026, 12, 1), date.New(2027, 2, 28))
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range all {
			if s.Rule.ID == ruleID && s.Window.Start == start {
				if s.Card != r.gold.ID {
					t.Errorf("status on card %s; want only the open card of the product", s.Card)
				}
				return s
			}
		}
		t.Fatalf("no window of %s starting %v", ruleID, start)
		return Status{}
	}
	all, _ := r.s.Statuses(date.New(2026, 12, 1), date.New(2027, 2, 28))
	if len(all) != 4 { // three months of dining, one membership year of travel
		t.Fatalf("%d statuses, want 4: %+v", len(all), all)
	}
	for start, want := range map[date.Date]State{
		date.New(2026, 12, 1): Expired, date.New(2027, 1, 1): Unused, date.New(2027, 2, 1): Upcoming,
	} {
		if got := find(dining.ID, start).State; got != want {
			t.Errorf("dining window from %v is %s, want %s", start, got, want)
		}
	}
	tr := find(travel.ID, date.New(2026, 3, 3))
	if tr.Window.End != date.New(2027, 3, 2) || tr.Enrolled || tr.Remaining != 20000 {
		t.Errorf("travel = %+v", tr)
	}

	var hooked []Use
	r.s.Hooks.Used = func(_ sqlite.Storage, u Use, rule Rule) error {
		if rule.ID != u.Rule {
			t.Errorf("hook got rule %s for use of %s", rule.ID, u.Rule)
		}
		hooked = append(hooked, u)
		return nil
	}
	u, err := r.s.Record(dining.ID, r.gold.ID, today, 400, "lunch")
	if err != nil || u.WindowStart != date.New(2027, 1, 1) {
		t.Fatalf("Record = %+v, %v", u, err)
	}
	if s := find(dining.ID, date.New(2027, 1, 1)); s.State != PartlyUsed || s.Used != 400 || s.Remaining != 600 || len(s.Uses) != 1 {
		t.Errorf("after a partial use = %+v", s)
	}
	if _, err := r.s.Record(dining.ID, r.gold.ID, today, 601, ""); !errors.Is(err, ErrInvalid) {
		t.Errorf("using more than is left: %v", err)
	}
	// An amount of zero means the rest of the window.
	rest, err := r.s.Record(dining.ID, r.gold.ID, date.Date{}, 0, "")
	if err != nil || rest.Amount != 600 || rest.UsedOn != today {
		t.Fatalf("Record of the rest = %+v, %v", rest, err)
	}
	if s := find(dining.ID, date.New(2027, 1, 1)); s.State != Used || s.Remaining != 0 {
		t.Errorf("after using the rest = %+v", s)
	}
	if _, err := r.s.Record(dining.ID, r.gold.ID, today, 0, ""); !errors.Is(err, ErrInvalid) {
		t.Errorf("using a spent window: %v", err)
	}
	// A use dated last month lands in last month's window.
	if old, err := r.s.Record(dining.ID, r.gold.ID, date.New(2026, 12, 20), 1000, ""); err != nil || old.WindowStart != date.New(2026, 12, 1) {
		t.Errorf("backdated use = %+v, %v", old, err)
	}
	if s := find(dining.ID, date.New(2026, 12, 1)); s.State != Used {
		t.Errorf("last month after a backdated use is %s", s.State)
	}
	if _, err := r.s.Record("nope", r.gold.ID, today, 100, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown rule: %v", err)
	}
	if len(hooked) != 3 {
		t.Errorf("the hook ran %d times, want 3", len(hooked))
	}

	var unhooked int
	r.s.Hooks.Unused = func(sqlite.Storage, Use) error { unhooked++; return nil }
	if err := r.s.DeleteUse(rest.ID); err != nil {
		t.Fatal(err)
	}
	if s := find(dining.ID, date.New(2027, 1, 1)); s.State != PartlyUsed || unhooked != 1 {
		t.Errorf("after deleting a use = %+v, hook ran %d times", s, unhooked)
	}
	if err := r.s.DeleteUse("nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleting an unknown use: %v", err)
	}

	if err := r.s.SetEnrolled(travel.ID, r.gold.ID, true); err != nil {
		t.Fatal(err)
	}
	if !find(travel.ID, date.New(2026, 3, 3)).Enrolled {
		t.Error("the card is not shown as enrolled")
	}
	r.s.SetEnrolled(travel.ID, r.gold.ID, false)
	if find(travel.ID, date.New(2026, 3, 3)).Enrolled {
		t.Error("the enrollment was not taken back")
	}
}

func TestSource(t *testing.T) {
	r := newRig(t)
	dining := r.rule(t, Rule{Name: "Dining credit", Amount: 1000, Cycle: Monthly, Basis: Calendar, SafeDays: 3,
		Qualifies: "restaurants"})
	r.rule(t, Rule{Name: "Travel credit", Amount: 20000, Cycle: Annual, Basis: Anniversary, Enrollment: true})
	today := date.New(2027, 1, 10)
	src := Source{DB: r.db}
	items := func() map[string]queue.Item {
		got, err := src.Items(context.Background(), today)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]queue.Item{}
		for _, it := range got {
			out[strings.SplitN(it.Title, " (", 2)[0]] = it
		}
		return out
	}
	got := items()
	if len(got) != 2 {
		t.Fatalf("items = %+v", got)
	}
	di := got["Example Gold Card: Dining credit"]
	if di.Kind != queue.KindCredit || di.AtRisk != 1000 || !di.Valued || di.Deadline != date.New(2027, 1, 31) ||
		di.SafeBy != date.New(2027, 1, 28) || di.Action != "Use it: restaurants" || di.Card != r.gold.ID ||
		di.Ref != "credit:"+dining.ID+":"+string(r.gold.ID)+":2027-01-01" {
		t.Errorf("dining item = %+v", di)
	}
	if di.Note != "No use on record" {
		t.Errorf("note of a credit never used = %q", di.Note)
	}
	if tr := got["Example Gold Card: Travel credit"]; tr.Action != "Enroll at the issuer, then use it" || tr.Deadline != date.New(2027, 3, 2) {
		t.Errorf("travel item = %+v", tr)
	}

	r.s.Record(dining.ID, r.gold.ID, today, 400, "")
	if di := items()["Example Gold Card: Dining credit"]; di.AtRisk != 600 || di.Title != "Example Gold Card: Dining credit ($6.00 of $10.00 left)" {
		t.Errorf("after a partial use = %+v", di)
	}
	r.s.Record(dining.ID, r.gold.ID, today, 0, "")
	if _, ok := items()["Example Gold Card: Dining credit"]; ok {
		t.Error("a used-up credit is still in the queue")
	}
	// Next month the window is new and the credit is back, and it still
	// says when it was last used.
	today = date.New(2027, 2, 1)
	if di := items()["Example Gold Card: Dining credit"]; di.AtRisk != 1000 || di.Deadline != date.New(2027, 2, 28) ||
		di.Note != "Last used Jan 10, 2027: $6.00" {
		t.Errorf("next month = %+v", di)
	}
}

func TestImportCSV(t *testing.T) {
	r := newRig(t)
	good := "Product, Name, Amount, Cycle, Basis, Enrollment, Qualifies, Safe_Days, Every_N, Category, Statement_Text\n" +
		"Example Gold Card, Dining credit, $10, monthly, calendar, no, restaurants, 3, , Dining, dining credit\n" +
		"\n" +
		"Example Gold Card, Trusted traveler, 120.00, every_n_years, anniversary, yes, application fee, , 4,\n"
	for i := 0; i < 2; i++ { // importing twice changes nothing
		n, err := r.s.ImportCSV(strings.NewReader(good))
		if err != nil || n != 2 {
			t.Fatalf("import %d = %d, %v", i, n, err)
		}
	}
	all, _ := r.s.Rules()
	if len(all) != 2 {
		t.Fatalf("%d rules after two imports, want 2", len(all))
	}
	di, tt := all[0], all[1]
	if di.Amount != money.Dollars(10) || di.Cycle != Monthly || di.SafeDays != 3 || di.Enrollment || di.Category != "dining" ||
		di.StatementText != "dining credit" || tt.StatementText != "" {
		t.Errorf("dining = %+v", di)
	}
	if tt.Amount != money.Dollars(120) || tt.EveryN != 4 || !tt.Enrollment || tt.Basis != Anniversary {
		t.Errorf("trusted traveler = %+v", tt)
	}

	for name, bad := range map[string]string{
		"empty":          "",
		"missing column": "product,name,amount,cycle\nA,B,1,monthly\n",
		"bad amount":     "product,name,amount,cycle,basis\nA,B,ten,monthly,calendar\n",
		"bad cycle":      "product,name,amount,cycle,basis\nA,B,10,weekly,calendar\n",
		"bad number":     "product,name,amount,cycle,basis,safe_days\nA,B,10,monthly,calendar,x\n",
		// One bad line refuses the whole file.
		"second line bad": "product,name,amount,cycle,basis\nA,New rule,10,monthly,calendar\nA,B,0,monthly,calendar\n",
	} {
		if _, err := r.s.ImportCSV(strings.NewReader(bad)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if all, _ := r.s.Rules(); len(all) != 2 {
		t.Errorf("%d rules after refused imports, want 2", len(all))
	}
}

func TestRecordPosted(t *testing.T) {
	r := newRig(t)
	travel := r.rule(t, Rule{Name: "Travel credit", Amount: 30000, Cycle: Annual, Basis: Anniversary,
		StatementText: "  Travel   Credit "})
	if travel.StatementText != "Travel Credit" {
		t.Errorf("StatementText = %q; want the spaces tidied", travel.StatementText)
	}
	if all, _ := r.s.Rules(); len(all) != 1 || all[0].StatementText != "Travel Credit" {
		t.Errorf("stored rules = %+v", all)
	}
	var hooked int
	r.s.Hooks.Used = func(sqlite.Storage, Use, Rule) error { hooked++; return nil }
	post := func(day date.Date, amount money.Cents) (Use, bool) {
		t.Helper()
		u, ok, err := r.s.RecordPostedIn(r.db, travel.ID, r.gold.ID, day, amount, "posted")
		if err != nil {
			t.Fatal(err)
		}
		return u, ok
	}
	// Two parts of one year's credit, as an issuer that pays it back purchase
	// by purchase posts them.
	if u, ok := post(date.New(2026, 4, 2), 12000); !ok || u.Amount != 12000 || u.WindowStart != date.New(2026, 3, 3) {
		t.Fatalf("first part = %+v, %v", u, ok)
	}
	// More posted than is left: the use is what was left.
	if u, ok := post(date.New(2026, 5, 9), 25000); !ok || u.Amount != 18000 {
		t.Fatalf("second part = %+v, %v", u, ok)
	}
	// Nothing is left, and no window holds a day before the card was opened.
	if _, ok := post(date.New(2026, 6, 1), 100); ok {
		t.Error("a spent window took another use")
	}
	if _, ok := post(date.New(2024, 6, 1), 100); ok {
		t.Error("a day before the card was opened took a use")
	}
	if hooked != 2 {
		t.Errorf("the hook ran %d times, want 2", hooked)
	}
	for _, bad := range []struct {
		day    date.Date
		amount money.Cents
	}{{date.Date{}, 100}, {date.New(2026, 4, 2), 0}} {
		if _, _, err := r.s.RecordPostedIn(r.db, travel.ID, r.gold.ID, bad.day, bad.amount, ""); !errors.Is(err, ErrInvalid) {
			t.Errorf("RecordPostedIn(%v, %v): %v", bad.day, bad.amount, err)
		}
	}
}

// A card with no open date counts its anniversary credits from the day its
// first annual fee posted.
func TestWindowsFollowTheFeeWhenNoOpenDate(t *testing.T) {
	r := newRig(t)
	cards := card.NewStore(r.db, r.clock.Now)
	nodate, err := cards.Create(card.Card{Issuer: "chase", Nickname: "No date", Last4: "4321", Product: "Example Gold Card"})
	if err != nil {
		t.Fatal(err)
	}
	travel := r.rule(t, Rule{Name: "Travel credit", Amount: 30000, Cycle: Annual, Basis: Anniversary})
	on := func() []Status {
		all, err := r.s.Statuses(date.New(2027, 1, 10), date.New(2027, 1, 10))
		if err != nil {
			t.Fatal(err)
		}
		var out []Status
		for _, s := range all {
			if s.Card == nodate.ID && s.Rule.ID == travel.ID {
				out = append(out, s)
			}
		}
		return out
	}
	if got := on(); len(got) != 0 {
		t.Fatalf("windows with no date at all: %+v", got)
	}
	if err := cards.SetFeeRead(nodate.ID, date.New(2025, 8, 14), 39500); err != nil {
		t.Fatal(err)
	}
	got := on()
	if len(got) != 1 || got[0].Window.Start != date.New(2026, 8, 14) || got[0].Window.End != date.New(2027, 8, 13) {
		t.Fatalf("windows from the fee date: %+v", got)
	}
}

func TestLastUse(t *testing.T) {
	r := newRig(t)
	dining := r.rule(t, Rule{Name: "Dining credit", Amount: 1000, Cycle: Monthly, Basis: Calendar})
	if _, err := r.s.Record(dining.ID, r.gold.ID, date.New(2026, 11, 3), 250, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.Record(dining.ID, r.gold.ID, date.New(2026, 12, 20), 700, "posted: DINING CREDIT"); err != nil {
		t.Fatal(err)
	}
	all, err := statuses(r.db, date.New(2027, 1, 10), date.New(2026, 11, 1), date.New(2027, 1, 31))
	if err != nil {
		t.Fatal(err)
	}
	// Each window says the latest use up to its own end: November its
	// own, December its own, and January, with none, December's.
	want := map[string]string{
		"2026-11-01": "Last used Nov 3, 2026: $2.50",
		"2026-12-01": "Last used Dec 20, 2026: $7.00 (posted: DINING CREDIT)",
		"2027-01-01": "Last used Dec 20, 2026: $7.00 (posted: DINING CREDIT)",
	}
	seen := 0
	for _, st := range all {
		if st.Rule.ID != dining.ID {
			continue
		}
		seen++
		if got := LastUsed(st.LastUse); got != want[st.Window.Start.String()] {
			t.Errorf("window %s: %q, want %q", st.Window.Start, got, want[st.Window.Start.String()])
		}
	}
	if seen != 3 {
		t.Errorf("windows seen = %d, want 3", seen)
	}
	if st := all[len(all)-1]; st.Used != 0 || len(st.Uses) != 0 {
		t.Errorf("an earlier window's use counts in January: %+v", st)
	}
}
