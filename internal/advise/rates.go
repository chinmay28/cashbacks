// Package advise names the best card for a purchase. It counts what each
// card earns, the offers and credits on it, and the stacking deals at the
// merchant, and it always says why (A1 to A7, K3 to K5).
//
// One evaluator serves every surface: the lookup at checkout, the extension
// on a merchant's site, the weekly plan and the notice on arrival.
package advise

import (
	"errors"
	"fmt"
	"strings"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/clock"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/ids"
	"github.com/chinmay28/cashbacks/internal/merchant"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/sqlite"
)

// Errors the package returns.
var (
	ErrNotFound = errors.New("advise: not found")
	ErrInvalid  = errors.New("advise: invalid")
)

// EarnKind says whether a rate pays cash or points.
type EarnKind string

const (
	Cash   EarnKind = "cash"
	Points EarnKind = "points"
)

// EarnRate is what a card product earns in one category (A1).
type EarnRate struct {
	ID      string `json:"id"`
	Product string `json:"product"`
	// Category is matched against the merchant's category. Empty is the
	// base rate, which applies to everything.
	Category string   `json:"category"`
	Kind     EarnKind `json:"kind"`
	// Rate is cash back in basis points of the purchase.
	Rate money.BasisPoints `json:"rate_bp"`
	// PointsX100 is points per dollar times 100, and Program their currency.
	PointsX100 int64  `json:"points_x100"`
	Program    string `json:"program"`
	// Cap is the spend per CapPeriod that earns this rate. Beyond it the
	// base rate applies. Zero means no cap.
	Cap       money.Cents `json:"cap_cents"`
	CapPeriod string      `json:"cap_period"`
	// Starts and Ends bound a rotating category. Zero means unbounded.
	Starts date.Date `json:"starts,omitzero"`
	Ends   date.Date `json:"ends,omitzero"`
	// NeedsActivation is true when the rate pays only on a card the owner
	// activated it on.
	NeedsActivation bool `json:"needs_activation"`
}

func (r EarnRate) active(on date.Date) bool {
	return (r.Starts.IsZero() || !r.Starts.After(on)) && (r.Ends.IsZero() || !r.Ends.Before(on))
}

func x100(n int64) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%d.%02d", n/100, n%100), "0"), ".")
}

// describe says what the rate is: "3% on dining", "4x miles on travel".
func (r EarnRate) describe() string {
	what := "everything"
	if r.Category != "" {
		what = r.Category
	}
	if r.Kind == Points {
		return fmt.Sprintf("%sx %s on %s", x100(r.PointsX100), r.Program, what)
	}
	return fmt.Sprintf("%s%% on %s", x100(int64(r.Rate)), what)
}

// EarnState is what one card has done with one rate.
type EarnState struct {
	Rate      string      `json:"rate"`
	Card      card.ID     `json:"card"`
	Activated bool        `json:"activated"`
	CapSpent  money.Cents `json:"cap_spent_cents"`
	// PeriodStart is the first day of the cap period CapSpent counts in.
	PeriodStart date.Date `json:"period_start,omitzero"`
}

// periodStart returns the first day of the calendar month, quarter or year
// that holds a day.
func periodStart(on date.Date, period string) date.Date {
	switch period {
	case "month":
		return date.New(on.Year, on.Month, 1)
	case "quarter":
		return date.New(on.Year, on.Month-(on.Month-1)%3, 1)
	case "year":
		return date.New(on.Year, 1, 1)
	}
	return date.Date{}
}

// Valuer is the owner's points value table: what one point of each program
// is worth, in hundredths of a cent (A7). It is an offer.PointValuer.
type Valuer map[string]int64

// Value returns what n points of a program are worth, rounded to the nearest
// cent.
func (v Valuer) Value(program string, n int64) (money.Cents, bool) {
	cc, ok := v[strings.ToLower(strings.TrimSpace(program))]
	if !ok {
		return 0, false
	}
	return money.Cents((n*cc + 50) / 100), true
}

// LoadValuer reads the points value table.
func LoadValuer(st sqlite.Storage) (Valuer, error) {
	rows, err := st.Query(`SELECT program, centicents FROM point_values`)
	v := make(Valuer, len(rows))
	for _, r := range rows {
		v[r.Str("program")] = r.Int("centicents")
	}
	return v, err
}

// Store keeps earn rates, point values, places and planned purchases.
type Store struct {
	db    sqlite.Storage
	clock clock.Clock
}

// NewStore returns a Store over db.
func NewStore(db sqlite.Storage, c clock.Clock) *Store { return &Store{db: db, clock: c} }

func rateFromRow(r sqlite.Row) EarnRate {
	return EarnRate{
		ID: r.Str("id"), Product: r.Str("product"), Category: r.Str("category"), Kind: EarnKind(r.Str("kind")),
		Rate: money.BasisPoints(r.Int("rate_bp")), PointsX100: r.Int("points_x100"), Program: r.Str("program"),
		Cap: money.Cents(r.Int("cap_cents")), CapPeriod: r.Str("cap_period"), Starts: r.Date("starts_on"),
		Ends: r.Date("ends_on"), NeedsActivation: r.Bool("needs_activation"),
	}
}

// EarnRates returns every rate by product and category.
func (s *Store) EarnRates() ([]EarnRate, error) { return earnRates(s.db) }

func earnRates(st sqlite.Storage) ([]EarnRate, error) {
	rows, err := st.Query(`SELECT * FROM earn_rates ORDER BY product COLLATE NOCASE, category, starts_on`)
	out := make([]EarnRate, len(rows))
	for i, r := range rows {
		out[i] = rateFromRow(r)
	}
	return out, err
}

// SaveEarnRate stores a rate. With an ID it replaces that rate. Without one
// it replaces the rate of the same product, category and start date, or adds
// a new rate, so that importing one file twice changes nothing.
func (s *Store) SaveEarnRate(r EarnRate) (EarnRate, error) { return SaveEarnRateIn(s.db, r) }

// SaveEarnRateIn is SaveEarnRate through any Storage.
func SaveEarnRateIn(st sqlite.Storage, r EarnRate) (EarnRate, error) {
	r.Product = strings.TrimSpace(r.Product)
	r.Category = strings.ToLower(strings.TrimSpace(r.Category))
	r.Program = strings.ToLower(strings.TrimSpace(r.Program))
	bad := func(msg string) (EarnRate, error) { return r, fmt.Errorf("%w: %s", ErrInvalid, msg) }
	switch {
	case r.Product == "":
		return bad("an earn rate needs a product")
	case r.Kind == Cash && r.Rate <= 0:
		return bad("a cash rate needs rate_bp")
	case r.Kind == Points && (r.PointsX100 <= 0 || r.Program == ""):
		return bad("a points rate needs points_x100 and a program")
	case r.Kind != Cash && r.Kind != Points:
		return bad(fmt.Sprintf("kind %q is not known", r.Kind))
	case r.Cap < 0 || (r.Cap > 0 && periodStart(date.New(2027, 1, 1), r.CapPeriod).IsZero()):
		return bad("a cap needs a cap_period of month, quarter or year")
	case !r.Starts.IsZero() && !r.Ends.IsZero() && r.Ends.Before(r.Starts):
		return bad("the rate ends before it starts")
	}
	if r.Cap == 0 {
		r.CapPeriod = ""
	}
	if r.ID == "" {
		row, ok, err := sqlite.One(st, `SELECT id FROM earn_rates
			WHERE product = ? AND category = ? AND COALESCE(starts_on, '') = ?`, r.Product, r.Category, r.Starts.String())
		if err != nil {
			return r, err
		}
		if ok {
			r.ID = row.Str("id")
		}
	}
	args := []any{r.Product, r.Category, string(r.Kind), int64(r.Rate), r.PointsX100, r.Program, int64(r.Cap),
		r.CapPeriod, sqlite.Date(r.Starts), sqlite.Date(r.Ends), sqlite.Bool(r.NeedsActivation)}
	if r.ID == "" {
		r.ID = ids.New()
		return r, st.Exec(`INSERT INTO earn_rates (product, category, kind, rate_bp, points_x100, program, cap_cents,
			cap_period, starts_on, ends_on, needs_activation, id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			append(args, r.ID)...)
	}
	if _, ok, err := sqlite.One(st, `SELECT id FROM earn_rates WHERE id = ?`, r.ID); err != nil || !ok {
		if err == nil {
			err = fmt.Errorf("%w: earn rate %q", ErrNotFound, r.ID)
		}
		return r, err
	}
	return r, st.Exec(`UPDATE earn_rates SET product = ?, category = ?, kind = ?, rate_bp = ?, points_x100 = ?, program = ?,
		cap_cents = ?, cap_period = ?, starts_on = ?, ends_on = ?, needs_activation = ? WHERE id = ?`, append(args, r.ID)...)
}

// DeleteEarnRate removes a rate.
func (s *Store) DeleteEarnRate(id string) error {
	return s.db.Exec(`DELETE FROM earn_rates WHERE id = ?`, id)
}

// EarnStates returns what each card has done with each rate.
func (s *Store) EarnStates() ([]EarnState, error) { return earnStates(s.db) }

func earnStates(st sqlite.Storage) ([]EarnState, error) {
	rows, err := st.Query(`SELECT * FROM earn_state`)
	out := make([]EarnState, len(rows))
	for i, r := range rows {
		out[i] = EarnState{Rate: r.Str("rate_id"), Card: card.ID(r.Str("card_id")), Activated: r.Bool("activated"),
			CapSpent: money.Cents(r.Int("cap_spent_cents")), PeriodStart: r.Date("period_start_on")}
	}
	return out, err
}

// SetEarnState records whether a card activated a rate, and how much it has
// spent against the rate's cap in the current period. A nil field is left
// alone.
func (s *Store) SetEarnState(rateID string, c card.ID, activated *bool, capSpent *money.Cents) error {
	row, ok, err := sqlite.One(s.db, `SELECT * FROM earn_rates WHERE id = ?`, rateID)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: earn rate %q", ErrNotFound, rateID)
	}
	rate := rateFromRow(row)
	start := periodStart(clock.Today(s.clock), rate.CapPeriod)
	cur := EarnState{Rate: rateID, Card: c}
	if row, ok, err := sqlite.One(s.db, `SELECT * FROM earn_state WHERE rate_id = ? AND card_id = ?`, rateID, string(c)); err != nil {
		return err
	} else if ok {
		cur.Activated = row.Bool("activated")
		if row.Date("period_start_on") == start {
			cur.CapSpent = money.Cents(row.Int("cap_spent_cents"))
		}
	}
	if activated != nil {
		cur.Activated = *activated
	}
	if capSpent != nil {
		if *capSpent < 0 {
			return fmt.Errorf("%w: cap spend is negative", ErrInvalid)
		}
		cur.CapSpent = *capSpent
	}
	return s.db.Exec(`INSERT INTO earn_state (rate_id, card_id, activated, cap_spent_cents, period_start_on)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT (rate_id, card_id) DO UPDATE SET
		activated = excluded.activated, cap_spent_cents = excluded.cap_spent_cents, period_start_on = excluded.period_start_on`,
		rateID, string(c), sqlite.Bool(cur.Activated), int64(cur.CapSpent), sqlite.Date(start))
}

// PointValue is what one point of a program is worth, in hundredths of a
// cent: 125 is 1.25 cents.
type PointValue struct {
	Program    string `json:"program"`
	Centicents int64  `json:"centicents"`
}

// PointValues returns the table by program.
func (s *Store) PointValues() ([]PointValue, error) {
	rows, err := s.db.Query(`SELECT * FROM point_values ORDER BY program`)
	out := make([]PointValue, len(rows))
	for i, r := range rows {
		out[i] = PointValue{Program: r.Str("program"), Centicents: r.Int("centicents")}
	}
	return out, err
}

// SetPointValue sets what a program's points are worth.
func (s *Store) SetPointValue(p PointValue) error { return SetPointValueIn(s.db, p) }

// SetPointValueIn is SetPointValue through any Storage.
func SetPointValueIn(st sqlite.Storage, p PointValue) error {
	p.Program = strings.ToLower(strings.TrimSpace(p.Program))
	if p.Program == "" || p.Centicents < 0 {
		return fmt.Errorf("%w: a point value needs a program and a value that is not negative", ErrInvalid)
	}
	return st.Exec(`INSERT INTO point_values (program, centicents) VALUES (?, ?)
		ON CONFLICT (program) DO UPDATE SET centicents = excluded.centicents`, p.Program, p.Centicents)
}

// DeletePointValue removes a program from the table.
func (s *Store) DeletePointValue(program string) error {
	return s.db.Exec(`DELETE FROM point_values WHERE program = ?`, strings.ToLower(strings.TrimSpace(program)))
}

// Purchase is something the owner plans to buy (A5).
type Purchase struct {
	ID       string      `json:"id"`
	Merchant merchant.ID `json:"merchant,omitempty"`
	Category string      `json:"category"`
	Amount   money.Cents `json:"amount_cents"`
	Note     string      `json:"note"`
}

// Purchases returns the planned purchases that are not done, oldest first.
func (s *Store) Purchases() ([]Purchase, error) { return purchases(s.db) }

func purchases(st sqlite.Storage) ([]Purchase, error) {
	rows, err := st.Query(`SELECT * FROM planned_purchases WHERE done_at IS NULL ORDER BY id`)
	out := make([]Purchase, len(rows))
	for i, r := range rows {
		out[i] = Purchase{ID: r.Str("id"), Merchant: merchant.ID(r.Str("merchant_id")), Category: r.Str("category"),
			Amount: money.Cents(r.Int("amount_cents")), Note: r.Str("note")}
	}
	return out, err
}

// AddPurchase plans a purchase at a merchant or in a category.
func (s *Store) AddPurchase(p Purchase) (Purchase, error) {
	p.Category = strings.ToLower(strings.TrimSpace(p.Category))
	if p.Amount <= 0 || (p.Merchant == "" && p.Category == "") {
		return p, fmt.Errorf("%w: a planned purchase needs an amount and a merchant or a category", ErrInvalid)
	}
	var m any
	if p.Merchant != "" {
		if _, ok, err := sqlite.One(s.db, `SELECT id FROM merchants WHERE id = ?`, string(p.Merchant)); err != nil || !ok {
			if err == nil {
				err = fmt.Errorf("%w: merchant %q", ErrNotFound, p.Merchant)
			}
			return p, err
		}
		m = string(p.Merchant)
	}
	p.ID = ids.New()
	return p, s.db.Exec(`INSERT INTO planned_purchases (id, merchant_id, category, amount_cents, note, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, p.ID, m, p.Category, int64(p.Amount), p.Note, sqlite.Time(s.clock.Now()))
}

// FinishPurchase marks a planned purchase done, or with remove deletes it.
func (s *Store) FinishPurchase(id string, remove bool) error {
	if remove {
		return s.db.Exec(`DELETE FROM planned_purchases WHERE id = ?`, id)
	}
	return s.db.Exec(`UPDATE planned_purchases SET done_at = ? WHERE id = ?`, sqlite.Time(s.clock.Now()), id)
}
