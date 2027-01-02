package credit

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/clock"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/ids"
	"github.com/chinmay28/cashbacks/internal/merchant"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/queue"
	"github.com/chinmay28/cashbacks/internal/sqlite"
)

// Errors a Store returns.
var (
	ErrNotFound = errors.New("credit: not found")
	ErrInvalid  = errors.New("credit: invalid")
)

// Use is an amount used against one window of one credit on one card.
type Use struct {
	ID   string  `json:"id"`
	Rule string  `json:"rule"`
	Card card.ID `json:"card"`
	// WindowStart is the first day of the window the use was recorded
	// against. A use counts in whichever window holds UsedOn.
	WindowStart date.Date   `json:"window_start"`
	Amount      money.Cents `json:"amount_cents"`
	UsedOn      date.Date   `json:"used_on"`
	Note        string      `json:"note"`
}

// State is where one window of a credit stands (C5).
type State string

const (
	Unused     State = "unused"
	PartlyUsed State = "partly_used"
	Used       State = "used"
	Expired    State = "expired"  // closed with value unused
	Upcoming   State = "upcoming" // not open yet
)

// Status is one window of one credit on one card, with what was used.
type Status struct {
	Rule      Rule        `json:"rule"`
	Card      card.ID     `json:"card"`
	Window    Window      `json:"window"`
	Used      money.Cents `json:"used_cents"`
	Remaining money.Cents `json:"remaining_cents"`
	State     State       `json:"state"`
	// Enrolled is true when the credit needs no enrollment, or the owner
	// said this card is enrolled.
	Enrolled bool  `json:"enrolled"`
	Uses     []Use `json:"uses"`
	// LastUse is the latest use of the credit on the card on or before the
	// window's last day, in this window or any earlier one. It is nil when
	// none is on record. A use read from a statement has a Note that
	// starts "posted:".
	LastUse *Use `json:"last_use,omitempty"`
}

// Hooks lets later phases react to credit uses. Each runs inside the
// transaction that made the change. A nil hook is skipped.
type Hooks struct {
	Used   func(tx sqlite.Storage, u Use, r Rule) error
	Unused func(tx sqlite.Storage, u Use) error
}

// Store keeps credit rules and uses in the database.
type Store struct {
	db    sqlite.Storage
	clock clock.Clock
	// Hooks may be set once, before the Store is used.
	Hooks Hooks
}

// NewStore returns a Store over db.
func NewStore(db sqlite.Storage, c clock.Clock) *Store { return &Store{db: db, clock: c} }

func ruleFromRow(r sqlite.Row) Rule {
	return Rule{
		ID: r.Str("id"), Product: r.Str("product"), Name: r.Str("name"),
		Amount: money.Cents(r.Int("amount_cents")), Cycle: Cycle(r.Str("cycle")), EveryN: int(r.Int("every_n")),
		Basis: Basis(r.Str("basis")), Enrollment: r.Bool("enrollment"), Qualifies: r.Str("qualifies"),
		Merchant: merchant.ID(r.Str("merchant_id")), Category: r.Str("category"), SafeDays: int(r.Int("safe_days")),
		StatementText: r.Str("statement_text"),
	}
}

// Rules returns every rule by product and name.
func (s *Store) Rules() ([]Rule, error) { return rules(s.db) }

// Rules returns every rule by product and name, read from any storage: a
// database or a transaction the caller holds.
func Rules(st sqlite.Storage) ([]Rule, error) { return rules(st) }

func rules(st sqlite.Storage) ([]Rule, error) {
	rows, err := st.Query(`SELECT * FROM credit_rules ORDER BY product COLLATE NOCASE, name COLLATE NOCASE`)
	out := make([]Rule, len(rows))
	for i, r := range rows {
		out[i] = ruleFromRow(r)
	}
	return out, err
}

func (r *Rule) normalize() error {
	r.Product, r.Name = strings.TrimSpace(r.Product), strings.TrimSpace(r.Name)
	r.Category = strings.ToLower(strings.TrimSpace(r.Category))
	r.StatementText = strings.Join(strings.Fields(r.StatementText), " ")
	if r.EveryN < 1 || r.Cycle != EveryNYears {
		r.EveryN = 1
	}
	switch {
	case r.Product == "" || r.Name == "":
		return fmt.Errorf("%w: a credit needs a product and a name", ErrInvalid)
	case r.Amount <= 0:
		return fmt.Errorf("%w: %s: the amount must be more than zero", ErrInvalid, r.Name)
	case r.months() == 0:
		return fmt.Errorf("%w: %s: cycle %q is not known", ErrInvalid, r.Name, r.Cycle)
	case r.Basis != Calendar && r.Basis != Anniversary:
		return fmt.Errorf("%w: %s: basis %q is not known", ErrInvalid, r.Name, r.Basis)
	case r.SafeDays < 0:
		return fmt.Errorf("%w: %s: safe_days is negative", ErrInvalid, r.Name)
	}
	return nil
}

// SaveRule stores a rule. With an ID it replaces that rule. Without one it
// replaces the rule of the same product and name, or adds a new rule, so
// that importing one file twice changes nothing.
func (s *Store) SaveRule(r Rule) (Rule, error) {
	err := s.db.Transaction(func(tx sqlite.Storage) error {
		var err error
		r, err = saveRule(tx, r)
		return err
	})
	return r, err
}

func saveRule(tx sqlite.Storage, r Rule) (Rule, error) {
	if err := r.normalize(); err != nil {
		return r, err
	}
	var merch any
	if r.Merchant != "" {
		merch = string(r.Merchant)
	}
	if r.ID == "" {
		row, ok, err := sqlite.One(tx, `SELECT id FROM credit_rules WHERE product = ? AND name = ?`, r.Product, r.Name)
		if err != nil {
			return r, err
		}
		if ok {
			r.ID = row.Str("id")
		}
	}
	if r.ID == "" {
		r.ID = ids.New()
		return r, tx.Exec(`INSERT INTO credit_rules
			(id, product, name, amount_cents, cycle, every_n, basis, enrollment, qualifies, merchant_id, category, safe_days,
			 statement_text)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.ID, r.Product, r.Name, int64(r.Amount), string(r.Cycle), r.EveryN, string(r.Basis),
			sqlite.Bool(r.Enrollment), r.Qualifies, merch, r.Category, r.SafeDays, r.StatementText)
	}
	if _, ok, err := sqlite.One(tx, `SELECT id FROM credit_rules WHERE id = ?`, r.ID); err != nil || !ok {
		if err == nil {
			err = fmt.Errorf("%w: credit rule %q", ErrNotFound, r.ID)
		}
		return r, err
	}
	return r, tx.Exec(`UPDATE credit_rules SET product = ?, name = ?, amount_cents = ?, cycle = ?, every_n = ?, basis = ?,
		enrollment = ?, qualifies = ?, merchant_id = ?, category = ?, safe_days = ?, statement_text = ? WHERE id = ?`,
		r.Product, r.Name, int64(r.Amount), string(r.Cycle), r.EveryN, string(r.Basis),
		sqlite.Bool(r.Enrollment), r.Qualifies, merch, r.Category, r.SafeDays, r.StatementText, r.ID)
}

// SaveRulesIn stores rules inside a transaction the caller holds.
func SaveRulesIn(tx sqlite.Storage, rs []Rule) error {
	for _, r := range rs {
		if _, err := saveRule(tx, r); err != nil {
			return err
		}
	}
	return nil
}

// DeleteRule removes a rule and everything recorded against it.
func (s *Store) DeleteRule(id string) error {
	return s.db.Exec(`DELETE FROM credit_rules WHERE id = ?`, id)
}

// ImportCSV reads rules from CSV and stores them all, or none. The first row
// names the columns. product, name, amount, cycle and basis are required;
// enrollment, qualifies, safe_days, every_n, category and statement_text are
// optional. An
// amount is dollars, such as "15" or "$15.00". It returns how many rules it
// stored.
func (s *Store) ImportCSV(in io.Reader) (int, error) {
	r := csv.NewReader(in)
	r.TrimLeadingSpace = true
	r.FieldsPerRecord = -1
	head, err := r.Read()
	if err != nil {
		return 0, fmt.Errorf("%w: the file has no header row", ErrInvalid)
	}
	col := map[string]int{}
	for i, h := range head {
		col[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))] = i
	}
	for _, need := range []string{"product", "name", "amount", "cycle", "basis"} {
		if _, ok := col[need]; !ok {
			return 0, fmt.Errorf("%w: the header has no %q column", ErrInvalid, need)
		}
	}
	var out []Rule
	for line := 2; ; line++ {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, fmt.Errorf("%w: line %d: %v", ErrInvalid, line, err)
		}
		get := func(name string) string {
			i, ok := col[name]
			if !ok || i >= len(rec) {
				return ""
			}
			return strings.TrimSpace(rec[i])
		}
		if strings.Join(rec, "") == "" {
			continue
		}
		amount, err := money.Parse(get("amount"))
		if err != nil {
			return 0, fmt.Errorf("%w: line %d: %v", ErrInvalid, line, err)
		}
		rule := Rule{
			Product: get("product"), Name: get("name"), Amount: amount,
			Cycle: Cycle(strings.ToLower(get("cycle"))), Basis: Basis(strings.ToLower(get("basis"))),
			Qualifies: get("qualifies"), Category: get("category"), StatementText: get("statement_text"),
		}
		switch strings.ToLower(get("enrollment")) {
		case "1", "true", "yes", "y":
			rule.Enrollment = true
		}
		for name, dst := range map[string]*int{"safe_days": &rule.SafeDays, "every_n": &rule.EveryN} {
			if v := get(name); v != "" {
				if *dst, err = strconv.Atoi(v); err != nil {
					return 0, fmt.Errorf("%w: line %d: %s %q is not a number", ErrInvalid, line, name, v)
				}
			}
		}
		if err := rule.normalize(); err != nil {
			return 0, fmt.Errorf("line %d: %w", line, err)
		}
		out = append(out, rule)
	}
	return len(out), s.db.Transaction(func(tx sqlite.Storage) error { return SaveRulesIn(tx, out) })
}

func useFromRow(r sqlite.Row) Use {
	return Use{
		ID: r.Str("id"), Rule: r.Str("rule_id"), Card: card.ID(r.Str("card_id")),
		WindowStart: r.Date("window_start_on"), Amount: money.Cents(r.Int("amount_cents")),
		UsedOn: r.Date("used_on"), Note: r.Str("note"),
	}
}

// Statuses returns, for every open card and every rule of its product, the
// windows that overlap the days from through to, with what was used in each.
func (s *Store) Statuses(from, to date.Date) ([]Status, error) {
	return statuses(s.db, clock.Today(s.clock), from, to)
}

func statuses(st sqlite.Storage, today, from, to date.Date) ([]Status, error) {
	all, err := rules(st)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	byProduct := map[string][]Rule{}
	for _, r := range all {
		key := strings.ToLower(r.Product)
		byProduct[key] = append(byProduct[key], r)
	}
	cards, err := card.NewStore(st, time.Now).OpenCards(today)
	if err != nil {
		return nil, err
	}
	useRows, err := st.Query(`SELECT * FROM credit_uses ORDER BY used_on, id`)
	if err != nil {
		return nil, err
	}
	// A use belongs to the window that holds the day it was used, whatever
	// window it was recorded against: a card's windows move when its open
	// date is entered or corrected, and what was used must not be lost.
	uses := map[[2]string][]Use{}
	for _, row := range useRows {
		u := useFromRow(row)
		k := [2]string{u.Rule, string(u.Card)}
		uses[k] = append(uses[k], u)
	}
	enrolled := map[[2]string]bool{}
	enRows, err := st.Query(`SELECT rule_id, card_id FROM credit_enrollments`)
	if err != nil {
		return nil, err
	}
	for _, row := range enRows {
		enrolled[[2]string{row.Str("rule_id"), row.Str("card_id")}] = true
	}

	var out []Status
	for _, c := range cards {
		for _, r := range byProduct[strings.ToLower(c.Product)] {
			if c.Product == "" {
				continue
			}
			for _, w := range Windows(r, c.YearAnchor(), from, to) {
				s := Status{
					Rule: r, Card: c.ID, Window: w,
					Enrolled: !r.Enrollment || enrolled[[2]string{r.ID, string(c.ID)}],
					Uses:     []Use{},
				}
				// Uses are in order of the day used, so the last one kept
				// is the latest.
				for _, u := range uses[[2]string{r.ID, string(c.ID)}] {
					if u.UsedOn.After(w.End) {
						continue
					}
					last := u
					s.LastUse = &last
					if !u.UsedOn.Before(w.Start) {
						s.Uses = append(s.Uses, u)
						s.Used += u.Amount
					}
				}
				if s.Remaining = r.Amount - s.Used; s.Remaining < 0 {
					s.Remaining = 0
				}
				switch {
				case s.Remaining == 0:
					s.State = Used
				case w.End.Before(today):
					s.State = Expired
				case w.Start.After(today):
					s.State = Upcoming
				case s.Used > 0:
					s.State = PartlyUsed
				default:
					s.State = Unused
				}
				out = append(out, s)
			}
		}
	}
	return out, nil
}

// LastUsed says when a credit was last used, for a person to read: "Last
// used Dec 14, 2026: $300.00 (posted: TRAVEL CREDIT)", or that no use is
// on record.
func LastUsed(u *Use) string {
	if u == nil {
		return "No use on record"
	}
	day := time.Date(u.UsedOn.Year, u.UsedOn.Month, u.UsedOn.Day, 0, 0, 0, 0, time.UTC).Format("Jan 2, 2006")
	s := fmt.Sprintf("Last used %s: %s", day, u.Amount)
	if u.Note != "" {
		s += " (" + u.Note + ")"
	}
	return s
}

// Current returns the window of each credit on each open card that is open
// today.
func Current(st sqlite.Storage, today date.Date) ([]Status, error) {
	return statuses(st, today, today, today)
}

// Record notes an amount used against the window of a credit on a card that
// holds the day used. It refuses an amount larger than what is left in that
// window.
func (s *Store) Record(ruleID string, c card.ID, used date.Date, amount money.Cents, note string) (Use, error) {
	var u Use
	err := s.db.Transaction(func(tx sqlite.Storage) error {
		var err error
		u, err = s.RecordIn(tx, ruleID, c, used, amount, note)
		return err
	})
	return u, err
}

// RecordIn is Record inside a transaction the caller holds.
func (s *Store) RecordIn(tx sqlite.Storage, ruleID string, c card.ID, used date.Date, amount money.Cents, note string) (Use, error) {
	return s.record(tx, ruleID, c, used, amount, note, false)
}

// RecordPostedIn notes a credit that a statement shows, inside a transaction
// the caller holds: the amount that posted, against the window that holds
// the day it posted, cut down to what is left in that window. ok is false,
// and nothing is stored, when nothing is left or no window of that credit on
// that card holds the day.
func (s *Store) RecordPostedIn(tx sqlite.Storage, ruleID string, c card.ID, posted date.Date, amount money.Cents, note string) (u Use, ok bool, err error) {
	if amount <= 0 || posted.IsZero() {
		return Use{}, false, fmt.Errorf("%w: a posted credit needs a day and an amount", ErrInvalid)
	}
	u, err = s.record(tx, ruleID, c, posted, amount, note, true)
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrInvalid) {
		return Use{}, false, nil
	}
	return u, err == nil, err
}

// record stores a use. With capped set, an amount larger than what is left
// is cut down to it; otherwise it is refused.
func (s *Store) record(tx sqlite.Storage, ruleID string, c card.ID, used date.Date, amount money.Cents, note string, capped bool) (Use, error) {
	if used.IsZero() {
		used = clock.Today(s.clock)
	}
	all, err := statuses(tx, clock.Today(s.clock), used, used)
	if err != nil {
		return Use{}, err
	}
	for _, st := range all {
		if st.Rule.ID != ruleID || st.Card != c {
			continue
		}
		if amount <= 0 || (capped && amount > st.Remaining) {
			amount = st.Remaining // "used it all"
		}
		if amount <= 0 || amount > st.Remaining {
			return Use{}, fmt.Errorf("%w: %s has %s left in this window", ErrInvalid, st.Rule.Name, st.Remaining)
		}
		u := Use{ID: ids.New(), Rule: ruleID, Card: c, WindowStart: st.Window.Start, Amount: amount, UsedOn: used, Note: note}
		err := tx.Exec(`INSERT INTO credit_uses (id, rule_id, card_id, window_start_on, amount_cents, used_on, note, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			u.ID, u.Rule, string(u.Card), u.WindowStart.String(), int64(u.Amount), u.UsedOn.String(), u.Note,
			sqlite.Time(s.clock.Now()))
		if err != nil {
			return Use{}, err
		}
		if s.Hooks.Used != nil {
			return u, s.Hooks.Used(tx, u, st.Rule)
		}
		return u, nil
	}
	return Use{}, fmt.Errorf("%w: no window of that credit on that card holds %s", ErrNotFound, used)
}

// DeleteUse takes a recorded use back.
func (s *Store) DeleteUse(id string) error {
	return s.db.Transaction(func(tx sqlite.Storage) error {
		row, ok, err := sqlite.One(tx, `SELECT * FROM credit_uses WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: credit use %q", ErrNotFound, id)
		}
		if err := tx.Exec(`DELETE FROM credit_uses WHERE id = ?`, id); err != nil {
			return err
		}
		if s.Hooks.Unused != nil {
			return s.Hooks.Unused(tx, useFromRow(row))
		}
		return nil
	})
}

// SetEnrolled records whether a card has switched on a credit that needs
// enrollment.
func (s *Store) SetEnrolled(ruleID string, c card.ID, on bool) error {
	if !on {
		return s.db.Exec(`DELETE FROM credit_enrollments WHERE rule_id = ? AND card_id = ?`, ruleID, string(c))
	}
	if _, ok, err := sqlite.One(s.db, `SELECT id FROM credit_rules WHERE id = ?`, ruleID); err != nil || !ok {
		if err == nil {
			err = fmt.Errorf("%w: credit rule %q", ErrNotFound, ruleID)
		}
		return err
	}
	return s.db.Exec(`INSERT OR IGNORE INTO credit_enrollments (rule_id, card_id) VALUES (?, ?)`, ruleID, string(c))
}

// Source puts each open credit window that still has value in the queue
// (C6).
type Source struct{ DB sqlite.Storage }

var _ queue.Source = Source{}

// Items returns one item per credit window that is open today with value
// left.
func (s Source) Items(_ context.Context, today date.Date) ([]queue.Item, error) {
	all, err := Current(s.DB, today)
	if err != nil {
		return nil, err
	}
	var items []queue.Item
	for _, st := range all {
		if st.Remaining == 0 {
			continue
		}
		action := "Use it"
		if st.Rule.Qualifies != "" {
			action = "Use it: " + st.Rule.Qualifies
		}
		if !st.Enrolled {
			action = "Enroll at the issuer, then use it"
		}
		title := st.Rule.Product + ": " + st.Rule.Name
		if st.Used > 0 {
			title += fmt.Sprintf(" (%s of %s left)", st.Remaining, st.Rule.Amount)
		}
		items = append(items, queue.Item{
			Ref:      fmt.Sprintf("credit:%s:%s:%s", st.Rule.ID, st.Card, st.Window.Start),
			Kind:     queue.KindCredit,
			Title:    title,
			Action:   action,
			Card:     st.Card,
			Merchant: st.Rule.Merchant,
			Note:     LastUsed(st.LastUse),
			AtRisk:   st.Remaining,
			Valued:   true,
			Deadline: st.Window.End,
			SafeBy:   st.Window.SafeBy,
		})
	}
	return items, nil
}
