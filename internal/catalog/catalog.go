// Package catalog moves the owner's reference data in and out as one JSON
// file: credit rules, earn rates, point values, deals and layer rules. It
// is how a catalog is backed up, edited in bulk, or shared without any card
// or account in it.
//
// A file names merchants, not merchant ids, so it can be imported into any
// installation. Importing a file twice changes nothing.
package catalog

import (
	"context"
	"errors"
	"fmt"

	"github.com/chinmay28/cashbacks/internal/advise"
	"github.com/chinmay28/cashbacks/internal/clock"
	"github.com/chinmay28/cashbacks/internal/credit"
	"github.com/chinmay28/cashbacks/internal/merchant"
	"github.com/chinmay28/cashbacks/internal/sqlite"
	"github.com/chinmay28/cashbacks/internal/stack"
)

// Version is the file format this package writes and the only one it
// reads.
const Version = 1

// ErrInvalid is wrapped by the error Import returns for a file it refuses.
var ErrInvalid = errors.New("catalog: invalid")

// CreditRule is a credit.Rule that names its merchant.
type CreditRule struct {
	credit.Rule
	MerchantName string `json:"merchant_name,omitempty"`
}

// Deal is a stack.Deal that names its merchant.
type Deal struct {
	stack.Deal
	MerchantName string `json:"merchant_name"`
}

// LayerRule is a stack.Rule that names its merchant, if it has one.
type LayerRule struct {
	stack.Rule
	MerchantName string `json:"merchant_name,omitempty"`
}

// File is a whole catalog.
type File struct {
	Version     int                 `json:"version"`
	CreditRules []CreditRule        `json:"credit_rules"`
	EarnRates   []advise.EarnRate   `json:"earn_rates"`
	PointValues []advise.PointValue `json:"point_values"`
	Deals       []Deal              `json:"deals"`
	LayerRules  []LayerRule         `json:"layer_rules"`
}

// Export reads the whole catalog. Ids are left out, since they mean nothing
// elsewhere.
func Export(db sqlite.Storage, c clock.Clock) (File, error) {
	f := File{Version: Version, CreditRules: []CreditRule{}, EarnRates: []advise.EarnRate{},
		PointValues: []advise.PointValue{}, Deals: []Deal{}, LayerRules: []LayerRule{}}
	err := db.Transaction(func(tx sqlite.Storage) error {
		names := map[merchant.ID]string{}
		rows, err := tx.Query(`SELECT id, name FROM merchants`)
		if err != nil {
			return err
		}
		for _, r := range rows {
			names[merchant.ID(r.Str("id"))] = r.Str("name")
		}
		rules, err := credit.NewStore(tx, c).Rules()
		if err != nil {
			return err
		}
		for _, r := range rules {
			out := CreditRule{Rule: r, MerchantName: names[r.Merchant]}
			out.ID, out.Merchant = "", ""
			f.CreditRules = append(f.CreditRules, out)
		}
		as := advise.NewStore(tx, c)
		rates, err := as.EarnRates()
		if err != nil {
			return err
		}
		for _, r := range rates {
			r.ID = ""
			f.EarnRates = append(f.EarnRates, r)
		}
		values, err := as.PointValues()
		if err != nil {
			return err
		}
		f.PointValues = append(f.PointValues, values...)
		deals, err := stack.Deals(tx, "")
		if err != nil {
			return err
		}
		for _, d := range deals {
			out := Deal{Deal: d, MerchantName: names[d.Merchant]}
			out.ID, out.Merchant = "", ""
			f.Deals = append(f.Deals, out)
		}
		layers, err := stack.Rules(tx)
		if err != nil {
			return err
		}
		for _, r := range layers {
			out := LayerRule{Rule: r, MerchantName: names[r.Merchant]}
			out.ID, out.Merchant = "", ""
			f.LayerRules = append(f.LayerRules, out)
		}
		return nil
	})
	return f, err
}

// Counts says how many entries of each kind an import stored.
type Counts struct {
	CreditRules int `json:"credit_rules"`
	EarnRates   int `json:"earn_rates"`
	PointValues int `json:"point_values"`
	Deals       int `json:"deals"`
	LayerRules  int `json:"layer_rules"`
}

// Import stores a catalog, all or none. An entry replaces the one it
// matches and is added otherwise; nothing is removed. A credit rule matches
// by product and name, an earn rate by product, category and start date, a
// point value by program, a layer rule by its pair and merchant, and a deal
// by merchant, kind, source and end date. A merchant named in the file that
// is not known yet is created.
func Import(db sqlite.Storage, c clock.Clock, f File) (Counts, error) {
	if f.Version != Version {
		return Counts{}, fmt.Errorf("%w: version %d is not %d", ErrInvalid, f.Version, Version)
	}
	n := Counts{len(f.CreditRules), len(f.EarnRates), len(f.PointValues), len(f.Deals), len(f.LayerRules)}
	err := db.Transaction(func(tx sqlite.Storage) error {
		merchants := merchant.NewStore(tx, c.Now)
		resolve := func(name string) (merchant.ID, error) {
			if merchant.Normalize(name) == "" {
				return "", nil
			}
			m, err := merchants.Resolve(context.Background(), merchant.Sighting{Name: name})
			return m.Merchant, err
		}
		fail := func(kind string, i int, err error) error {
			return fmt.Errorf("%w: %s %d: %v", ErrInvalid, kind, i+1, err)
		}
		for i, r := range f.CreditRules {
			var err error
			r.ID = ""
			if r.Rule.Merchant, err = resolve(r.MerchantName); err != nil {
				return err
			}
			if err := credit.SaveRulesIn(tx, []credit.Rule{r.Rule}); err != nil {
				return fail("credit rule", i, err)
			}
		}
		for i, r := range f.EarnRates {
			r.ID = ""
			if _, err := advise.SaveEarnRateIn(tx, r); err != nil {
				return fail("earn rate", i, err)
			}
		}
		for i, p := range f.PointValues {
			if err := advise.SetPointValueIn(tx, p); err != nil {
				return fail("point value", i, err)
			}
		}
		for i, d := range f.Deals {
			id, err := resolve(d.MerchantName)
			if err != nil {
				return err
			}
			if id == "" {
				return fail("deal", i, errors.New("a deal needs a merchant_name"))
			}
			d.Deal.Merchant, d.ID = id, ""
			row, ok, err := sqlite.One(tx, `SELECT id FROM deals WHERE merchant_id = ? AND kind = ? AND source = ?
				AND COALESCE(ends_on, '') = ?`, string(id), string(d.Kind), d.Source, d.Ends.String())
			if err != nil {
				return err
			}
			if ok {
				d.ID = row.Str("id")
			}
			if _, err := stack.SaveDealIn(tx, d.Deal, c); err != nil {
				return fail("deal", i, err)
			}
		}
		for i, r := range f.LayerRules {
			var err error
			if r.Rule.Merchant, err = resolve(r.MerchantName); err != nil {
				return err
			}
			if _, err := stack.SaveRuleIn(tx, r.Rule); err != nil {
				return fail("layer rule", i, err)
			}
		}
		return nil
	})
	if err != nil {
		return Counts{}, err
	}
	return n, nil
}
