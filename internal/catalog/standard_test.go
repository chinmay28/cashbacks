package catalog

import (
	"testing"
	"time"

	"github.com/chinmay28/cashbacks/internal/clock"
	"github.com/chinmay28/cashbacks/internal/product"
	"github.com/chinmay28/cashbacks/internal/testdb"
)

// The standard catalog is valid, is offered once, and never overwrites or
// restores what the owner wrote or removed.
func TestSeedStandard(t *testing.T) {
	db := testdb.New(t)
	c := clock.At(time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC))
	std := product.Standard()

	// The owner already keeps one of the standard products their own way.
	own := File{Version: Version, CreditRules: []CreditRule{{}}}
	own.CreditRules[0].Product, own.CreditRules[0].Name = "Chase Sapphire Preferred", "My own credit"
	own.CreditRules[0].Amount, own.CreditRules[0].Cycle, own.CreditRules[0].Basis, own.CreditRules[0].EveryN = 100, "annual", "calendar", 1
	if _, err := Import(db, c, own); err != nil {
		t.Fatal(err)
	}

	n, err := SeedStandard(db, c, std)
	if err != nil || n.CreditRules < 20 || n.EarnRates < 80 || n.PointValues < 5 {
		t.Fatalf("first seeding = %+v, %v", n, err)
	}
	f, err := Export(db, c)
	if err != nil {
		t.Fatal(err)
	}
	named := map[string]bool{}
	preferred := 0
	for _, r := range f.CreditRules {
		named[r.Product] = true
		if r.Product == "Chase Sapphire Preferred" {
			preferred++
		}
	}
	for _, r := range f.EarnRates {
		named[r.Product] = true
		if r.Product == "Chase Sapphire Preferred" {
			t.Fatalf("a product the owner wrote got a standard rate: %+v", r)
		}
	}
	if preferred != 1 {
		t.Fatalf("the owner's product has %d credit rules, want its own one", preferred)
	}
	// Every product a rule or a rate names is in the list, so a card can
	// be matched to it.
	for name := range named {
		if _, ok := std.Find(name); !ok {
			t.Errorf("the catalog names %q, which is not a standard product", name)
		}
	}

	// Offered once: what the owner deletes is not put back.
	if err := db.Exec(`DELETE FROM credit_rules WHERE product = 'Chase Sapphire Reserve'`); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`DELETE FROM earn_rates WHERE product = 'Chase Sapphire Reserve'`); err != nil {
		t.Fatal(err)
	}
	n, err = SeedStandard(db, c, std)
	if err != nil || n != (Counts{}) {
		t.Fatalf("second seeding = %+v, %v; want nothing", n, err)
	}
}
