package catalog

import (
	"encoding/json"
	"fmt"

	"github.com/chinmay28/cashbacks/internal/advise"
	"github.com/chinmay28/cashbacks/internal/clock"
	"github.com/chinmay28/cashbacks/internal/product"
	"github.com/chinmay28/cashbacks/internal/sqlite"
)

// SeedStandard offers the credits and earn rates of the standard products
// to this catalog, and returns what it stored.
//
// Each product is offered once, ever: the first time the server sees it.
// A product the catalog already has a rule or a rate for is left exactly as
// the owner wrote it, and what the owner later changes or deletes is not
// put back. A point value is stored only for a program that has none.
func SeedStandard(db sqlite.Storage, c clock.Clock, set product.Set) (Counts, error) {
	var std File
	if err := json.Unmarshal(set.Catalog, &std); err != nil {
		return Counts{}, fmt.Errorf("%w: the standard catalog: %v", ErrInvalid, err)
	}

	skip := map[string]bool{} // products offered before, or that the owner already wrote
	for _, q := range []string{
		`SELECT name AS product FROM standard_products`,
		`SELECT DISTINCT product FROM credit_rules`,
		`SELECT DISTINCT product FROM earn_rates`,
	} {
		rows, err := db.Query(q)
		if err != nil {
			return Counts{}, err
		}
		for _, r := range rows {
			skip[r.Str("product")] = true
		}
	}
	valued := map[string]bool{}
	rows, err := db.Query(`SELECT program FROM point_values`)
	if err != nil {
		return Counts{}, err
	}
	for _, r := range rows {
		valued[r.Str("program")] = true
	}

	f := File{Version: Version}
	programs := map[string]bool{}
	for _, r := range std.CreditRules {
		if !skip[r.Product] {
			f.CreditRules = append(f.CreditRules, r)
		}
	}
	for _, r := range std.EarnRates {
		if !skip[r.Product] {
			f.EarnRates = append(f.EarnRates, r)
			programs[r.Program] = r.Kind == advise.Points
		}
	}
	for _, v := range std.PointValues {
		if programs[v.Program] && !valued[v.Program] {
			f.PointValues = append(f.PointValues, v)
		}
	}
	n, err := Import(db, c, f)
	if err != nil {
		return Counts{}, err
	}
	for _, p := range set.Products {
		if err := db.Exec(`INSERT OR IGNORE INTO standard_products (name, seeded_at) VALUES (?, ?)`,
			p.Name, sqlite.Time(c.Now())); err != nil {
			return n, err
		}
	}
	return n, nil
}
