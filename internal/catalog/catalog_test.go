package catalog

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/chinmay28/cashbacks/internal/clock"
	"github.com/chinmay28/cashbacks/internal/testdb"
)

func load(t *testing.T) File {
	t.Helper()
	raw, err := os.ReadFile("../../examples/catalog.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var f File
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// The example file imports, importing it again changes nothing, and what
// comes out can go into a second database and come out the same.
func TestExampleRoundTrips(t *testing.T) {
	c := clock.At(time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC))
	db := testdb.New(t)
	f := load(t)
	want := Counts{CreditRules: 2, EarnRates: 4, PointValues: 1, Deals: 2, LayerRules: 2}
	for range 2 {
		got, err := Import(db, c, f)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("counts = %+v, want %+v", got, want)
		}
	}
	out, err := Export(db, c)
	if err != nil {
		t.Fatal(err)
	}
	if got := (Counts{len(out.CreditRules), len(out.EarnRates), len(out.PointValues), len(out.Deals), len(out.LayerRules)}); got != want {
		t.Fatalf("exported %+v, want %+v", got, want)
	}
	if texts := []string{out.CreditRules[0].StatementText, out.CreditRules[1].StatementText}; !reflect.DeepEqual(texts, []string{"", "travel credit"}) {
		t.Errorf("statement texts = %q", texts)
	}
	for _, d := range out.Deals {
		if d.MerchantName != "Example Store" || d.ID != "" || d.Merchant != "" {
			t.Errorf("deal = %+v", d)
		}
	}

	other := testdb.New(t)
	if _, err := Import(other, c, out); err != nil {
		t.Fatal(err)
	}
	again, err := Export(other, c)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out, again) {
		a, _ := json.Marshal(out)
		b, _ := json.Marshal(again)
		t.Fatalf("round trip differs:\n%s\n%s", a, b)
	}
}

func TestImportRefusesWhole(t *testing.T) {
	c := clock.At(time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC))
	db := testdb.New(t)
	f := load(t)
	f.Deals[1].Face = 0 // a gift card with no face value
	if _, err := Import(db, c, f); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
	out, _ := Export(db, c)
	if len(out.CreditRules)+len(out.EarnRates)+len(out.PointValues)+len(out.Deals) != 0 {
		t.Fatalf("a refused file left something behind: %+v", out)
	}
	f = load(t)
	f.Version = 2
	if _, err := Import(db, c, f); !errors.Is(err, ErrInvalid) {
		t.Fatalf("version: %v", err)
	}
}
