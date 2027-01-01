package merchant

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/chinmay28/cashbacks/internal/ids"
	"github.com/chinmay28/cashbacks/internal/sqlite"
)

// Errors a Store returns.
var (
	ErrNotFound = errors.New("merchant: not found")
	ErrInvalid  = errors.New("merchant: invalid")
)

// Store keeps merchants in the database. It is the Resolver.
type Store struct {
	st  sqlite.Storage
	now func() time.Time
}

// NewStore returns a Store over st. Pass a transaction to work inside one.
func NewStore(st sqlite.Storage, now func() time.Time) *Store {
	return &Store{st: st, now: now}
}

var _ Resolver = (*Store)(nil)

// Resolve finds the merchant a sighting names: by its normalised name, then
// by its domain. When neither matches it makes a new, unconfirmed merchant.
func (s *Store) Resolve(_ context.Context, sg Sighting) (Match, error) {
	alias := Normalize(sg.Name)
	domain := NormalizeDomain(sg.Domain)
	if alias == "" && domain == "" {
		return Match{}, fmt.Errorf("%w: a sighting needs a name or a domain", ErrInvalid)
	}
	var m Match
	err := s.st.Transaction(func(tx sqlite.Storage) error {
		if alias != "" {
			row, ok, err := sqlite.One(tx, `SELECT merchant_id FROM merchant_aliases WHERE alias = ?`, alias)
			if err != nil {
				return err
			}
			if ok {
				m.Merchant = ID(row.Str("merchant_id"))
				return learnDomain(tx, m.Merchant, domain)
			}
		}
		if domain != "" {
			row, ok, err := sqlite.One(tx, `SELECT merchant_id FROM merchant_domains WHERE domain = ?`, domain)
			if err != nil {
				return err
			}
			if ok {
				m.Merchant = ID(row.Str("merchant_id"))
				return learnAlias(tx, m.Merchant, alias)
			}
		}
		name := strings.TrimSpace(sg.Name)
		if name == "" {
			name = domain
		}
		m = Match{Merchant: ID(ids.New()), Created: true}
		err := tx.Exec(`INSERT INTO merchants (id, name, created_at) VALUES (?, ?, ?)`,
			string(m.Merchant), name, sqlite.Time(s.now()))
		if err != nil {
			return err
		}
		if err := learnAlias(tx, m.Merchant, alias); err != nil {
			return err
		}
		return learnDomain(tx, m.Merchant, domain)
	})
	return m, err
}

func learnAlias(tx sqlite.Storage, id ID, alias string) error {
	if alias == "" {
		return nil
	}
	return tx.Exec(`INSERT OR IGNORE INTO merchant_aliases (alias, merchant_id) VALUES (?, ?)`, alias, string(id))
}

func learnDomain(tx sqlite.Storage, id ID, domain string) error {
	if domain == "" {
		return nil
	}
	return tx.Exec(`INSERT OR IGNORE INTO merchant_domains (domain, merchant_id) VALUES (?, ?)`, domain, string(id))
}

// Merge folds the merchant from into the merchant into. Everything that
// pointed at from points at into afterwards, and from is deleted.
func (s *Store) Merge(_ context.Context, from, into ID) error {
	if from == into {
		return fmt.Errorf("%w: a merchant cannot be merged into itself", ErrInvalid)
	}
	return s.st.Transaction(func(tx sqlite.Storage) error {
		src, err := get(tx, from)
		if err != nil {
			return err
		}
		if _, err := get(tx, into); err != nil {
			return err
		}
		stmts := []string{
			`UPDATE merchant_aliases SET merchant_id = ?1 WHERE merchant_id = ?2`,
			`UPDATE merchant_domains SET merchant_id = ?1 WHERE merchant_id = ?2`,
			`UPDATE offers SET merchant_id = ?1 WHERE merchant_id = ?2`,
			`UPDATE credit_rules SET merchant_id = ?1 WHERE merchant_id = ?2`,
			`UPDATE deals SET merchant_id = ?1 WHERE merchant_id = ?2`,
			`UPDATE places SET merchant_id = ?1 WHERE merchant_id = ?2`,
			`UPDATE planned_purchases SET merchant_id = ?1 WHERE merchant_id = ?2`,
			// A layer rule the target already has wins; the rest move.
			`UPDATE OR IGNORE layer_rules SET merchant_id = ?1 WHERE merchant_id = ?2`,
			`DELETE FROM layer_rules WHERE merchant_id = ?2`,
		}
		for _, q := range stmts {
			if err := tx.Exec(q, string(into), string(from)); err != nil {
				return err
			}
		}
		if src.Watch {
			if err := tx.Exec(`UPDATE merchants SET watch = 1 WHERE id = ?`, string(into)); err != nil {
				return err
			}
		}
		return tx.Exec(`DELETE FROM merchants WHERE id = ?`, string(from))
	})
}

// Get returns one merchant with its domains.
func (s *Store) Get(id ID) (Merchant, error) { return get(s.st, id) }

func get(st sqlite.Storage, id ID) (Merchant, error) {
	row, ok, err := sqlite.One(st, `SELECT * FROM merchants WHERE id = ?`, string(id))
	if err != nil {
		return Merchant{}, err
	}
	if !ok {
		return Merchant{}, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	m := fromRow(row)
	rows, err := st.Query(`SELECT domain FROM merchant_domains WHERE merchant_id = ? ORDER BY domain`, string(id))
	for _, r := range rows {
		m.Domains = append(m.Domains, r.Str("domain"))
	}
	return m, err
}

func fromRow(r sqlite.Row) Merchant {
	return Merchant{
		ID:        ID(r.Str("id")),
		Name:      r.Str("name"),
		Category:  r.Str("category"),
		Watch:     r.Bool("watch"),
		Confirmed: r.Bool("confirmed"),
		Domains:   []string{},
	}
}

// List returns every merchant by name, with its domains.
func (s *Store) List() ([]Merchant, error) {
	rows, err := s.st.Query(`SELECT * FROM merchants ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	out := make([]Merchant, len(rows))
	at := map[ID]int{}
	for i, r := range rows {
		out[i] = fromRow(r)
		at[out[i].ID] = i
	}
	doms, err := s.st.Query(`SELECT merchant_id, domain FROM merchant_domains ORDER BY domain`)
	for _, r := range doms {
		if i, ok := at[ID(r.Str("merchant_id"))]; ok {
			out[i].Domains = append(out[i].Domains, r.Str("domain"))
		}
	}
	return out, err
}

// ByDomain returns the merchant whose site a host belongs to. It tries the
// host, then each parent domain down to two labels, so that
// "shop.example.com" finds "example.com".
func (s *Store) ByDomain(host string) (Merchant, bool, error) {
	d := NormalizeDomain(host)
	for d != "" {
		row, ok, err := sqlite.One(s.st, `SELECT merchant_id FROM merchant_domains WHERE domain = ?`, d)
		if err != nil {
			return Merchant{}, false, err
		}
		if ok {
			m, err := get(s.st, ID(row.Str("merchant_id")))
			return m, err == nil, err
		}
		_, rest, found := strings.Cut(d, ".")
		if !found || !strings.Contains(rest, ".") {
			break
		}
		d = rest
	}
	return Merchant{}, false, nil
}

// Patch changes a merchant. A nil field is left alone.
type Patch struct {
	Name     *string `json:"name"`
	Category *string `json:"category"`
	Watch    *bool   `json:"watch"`
	// Domains replaces the merchant's site hosts.
	Domains *[]string `json:"domains"`
}

// Update applies a patch and marks the merchant confirmed: the owner has
// looked at it. A new name is also learned as a spelling.
func (s *Store) Update(id ID, p Patch) (Merchant, error) {
	var out Merchant
	err := s.st.Transaction(func(tx sqlite.Storage) error {
		m, err := get(tx, id)
		if err != nil {
			return err
		}
		if p.Name != nil {
			name := strings.TrimSpace(*p.Name)
			if Normalize(name) == "" {
				return fmt.Errorf("%w: the name is empty", ErrInvalid)
			}
			row, ok, err := sqlite.One(tx, `SELECT merchant_id FROM merchant_aliases WHERE alias = ?`, Normalize(name))
			if err != nil {
				return err
			}
			if ok && ID(row.Str("merchant_id")) != id {
				return fmt.Errorf("%w: another merchant is already called %q; merge them instead", ErrInvalid, name)
			}
			m.Name = name
			if err := learnAlias(tx, id, Normalize(name)); err != nil {
				return err
			}
		}
		if p.Category != nil {
			m.Category = strings.ToLower(strings.TrimSpace(*p.Category))
		}
		if p.Watch != nil {
			m.Watch = *p.Watch
		}
		err = tx.Exec(`UPDATE merchants SET name = ?, category = ?, watch = ?, confirmed = 1 WHERE id = ?`,
			m.Name, m.Category, sqlite.Bool(m.Watch), string(id))
		if err != nil {
			return err
		}
		if p.Domains != nil {
			if err := tx.Exec(`DELETE FROM merchant_domains WHERE merchant_id = ?`, string(id)); err != nil {
				return err
			}
			for _, d := range *p.Domains {
				d = NormalizeDomain(d)
				if d == "" {
					continue
				}
				row, ok, err := sqlite.One(tx, `SELECT merchant_id FROM merchant_domains WHERE domain = ?`, d)
				if err != nil {
					return err
				}
				if ok && ID(row.Str("merchant_id")) != id {
					return fmt.Errorf("%w: %s already belongs to another merchant", ErrInvalid, d)
				}
				if err := learnDomain(tx, id, d); err != nil {
					return err
				}
			}
		}
		out, err = get(tx, id)
		return err
	})
	return out, err
}
