package reconcile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/clock"
	"github.com/chinmay28/cashbacks/internal/credit"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/ids"
	"github.com/chinmay28/cashbacks/internal/merchant"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/offer"
	"github.com/chinmay28/cashbacks/internal/queue"
	"github.com/chinmay28/cashbacks/internal/settings"
	"github.com/chinmay28/cashbacks/internal/sqlite"
)

// Txn is one posted transaction on a card.
type Txn struct {
	ID       string    `json:"id"`
	Card     card.ID   `json:"card"`
	PostedOn date.Date `json:"posted_on"`
	// Amount is positive for a charge and negative for a credit.
	Amount      money.Cents `json:"amount_cents"`
	Description string      `json:"description"`
	Source      string      `json:"source"`
	// Matched names the expectation this transaction answers, if any.
	Matched string `json:"matched,omitempty"`
}

// Status is where an Expectation stands.
type Status string

const (
	Open      Status = "open"      // waiting for the credit to post
	Matched   Status = "matched"   // a posted credit answers it
	Flagged   Status = "flagged"   // not posted in time (P3)
	Dismissed Status = "dismissed" // the owner gave up on it, or it was never due
)

// Expectation is a credit the owner expects on a statement.
type Expectation struct {
	ID string `json:"id"`
	// Ref names what raised it: "offer:<id>" or "credit_use:<id>".
	Ref   string  `json:"ref"`
	Card  card.ID `json:"card"`
	Title string  `json:"title"`
	// Amount is zero when it is not known in advance, as for a percent-back
	// offer.
	Amount money.Cents `json:"amount_cents"`
	// MatchText is the normalised merchant name to look for in a
	// transaction's description. It may be empty.
	MatchText string    `json:"match_text"`
	From      date.Date `json:"from"`
	Until     date.Date `json:"until"`
	Status    Status    `json:"status"`
	// Txn is the transaction that answers it, once matched.
	Txn *Txn `json:"txn,omitempty"`
}

// Store keeps transactions and expectations in the database.
type Store struct {
	db    sqlite.Storage
	clock clock.Clock
	// Offers, when set, lets Reconcile mark an offer used when a
	// transaction shows its spend (O8).
	Offers *offer.Store
	// Credits, when set, lets Reconcile record a use of a credit when a
	// statement shows it posting.
	Credits *credit.Store
}

// NewStore returns a Store over db.
func NewStore(db sqlite.Storage, c clock.Clock) *Store { return &Store{db: db, clock: c} }

func txnFromRow(r sqlite.Row) Txn {
	return Txn{ID: r.Str("id"), Card: card.ID(r.Str("card_id")), PostedOn: r.Date("posted_on"),
		Amount: money.Cents(r.Int("amount_cents")), Description: r.Str("description"), Source: r.Str("source"),
		Matched: r.Str("expectation_id")}
}

// Imported says what one import did.
type Imported struct {
	Rows     int `json:"rows"`
	Inserted int `json:"inserted"`
}

// Import stores rows as transactions of a card, all or none. A row that was
// imported before is skipped, so overlapping exports can be imported in any
// order and any number of times.
//
// A row with an ExtID is recognised by it. Otherwise a row is recognised by
// its date, amount, description and how many equal rows came before it in
// the same batch, so that two equal purchases on one day stay two.
func (s *Store) Import(c card.ID, rows []Row, source string) (Imported, error) {
	res := Imported{Rows: len(rows)}
	err := s.db.Transaction(func(tx sqlite.Storage) error {
		var err error
		res.Inserted, err = s.importIn(tx, c, rows, source)
		return err
	})
	return res, err
}

func (s *Store) importIn(tx sqlite.Storage, c card.ID, rows []Row, source string) (int, error) {
	if _, err := card.NewStore(tx, s.clock.Now).Card(c); err != nil {
		return 0, fmt.Errorf("%w: card %q", ErrNotFound, c)
	}
	importID := ids.New()
	err := tx.Exec(`INSERT INTO imports (id, source, card_id, row_count, inserted, imported_at) VALUES (?, ?, ?, ?, 0, ?)`,
		importID, source, string(c), len(rows), sqlite.Time(s.clock.Now()))
	if err != nil {
		return 0, err
	}
	seen := map[string]int{}
	inserted := 0
	for _, r := range rows {
		if r.PostedOn.IsZero() {
			return 0, fmt.Errorf("%w: a transaction has no posted date", ErrInvalid)
		}
		key := "ext:" + r.ExtID
		if r.ExtID == "" {
			base := fmt.Sprintf("%s|%d|%s", r.PostedOn, r.Amount, strings.ToLower(r.Description))
			seen[base]++
			sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d", base, seen[base])))
			key = "row:" + hex.EncodeToString(sum[:12])
		}
		_, dup, err := sqlite.One(tx, `SELECT id FROM transactions WHERE card_id = ? AND dedupe_key = ?`, string(c), key)
		if err != nil {
			return 0, err
		}
		if dup {
			continue
		}
		err = tx.Exec(`INSERT INTO transactions (id, card_id, posted_on, amount_cents, description, source, dedupe_key, import_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, ids.New(), string(c), r.PostedOn.String(), int64(r.Amount), r.Description,
			source, key, importID)
		if err != nil {
			return 0, err
		}
		inserted++
	}
	return inserted, tx.Exec(`UPDATE imports SET inserted = ? WHERE id = ?`, inserted, importID)
}

// Transactions returns a card's transactions, newest first. An empty card
// means every card.
func (s *Store) Transactions(c card.ID, limit int) ([]Txn, error) {
	q := `SELECT t.*, m.expectation_id FROM transactions t LEFT JOIN matches m ON m.txn_id = t.id`
	var args []any
	if c != "" {
		q += ` WHERE t.card_id = ?`
		args = append(args, string(c))
	}
	rows, err := s.db.Query(q+` ORDER BY t.posted_on DESC, t.id DESC LIMIT ?`, append(args, limit)...)
	out := make([]Txn, len(rows))
	for i, r := range rows {
		out[i] = txnFromRow(r)
	}
	return out, err
}

// expect raises an expectation, replacing any earlier one with the same ref.
func expect(tx sqlite.Storage, now time.Time, e Expectation) error {
	cfg, err := settings.Load(tx)
	if err != nil {
		return err
	}
	if err := tx.Exec(`DELETE FROM expectations WHERE ref = ?`, e.Ref); err != nil {
		return err
	}
	return tx.Exec(`INSERT INTO expectations (id, ref, card_id, title, amount_cents, match_text, from_on, until_on, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, ids.New(), e.Ref, string(e.Card), e.Title, int64(e.Amount), e.MatchText,
		e.From.String(), e.From.AddDays(cfg.UnpostedAfterDays).String(), sqlite.Time(now))
}

// ExpectOffer is the offer.Hooks.Used hook: a used offer that pays cash
// raises an expectation for its statement credit. A points offer raises
// none, because points do not post as a transaction.
func (s *Store) ExpectOffer(tx sqlite.Storage, o offer.Offer, on date.Date) error {
	if o.Reward.Kind != offer.FixedBack && o.Reward.Kind != offer.PercentBack {
		return nil
	}
	e := Expectation{Ref: "offer:" + string(o.ID), Card: o.Card, Title: o.MerchantName + ": " + o.Title,
		MatchText: merchant.Normalize(o.MerchantName), From: on}
	if o.Reward.Kind == offer.FixedBack {
		e.Amount = o.Reward.Amount
	}
	return expect(tx, s.clock.Now(), e)
}

// UnexpectOffer is the offer.Hooks.Unused hook.
func (s *Store) UnexpectOffer(tx sqlite.Storage, o offer.Offer) error {
	return tx.Exec(`DELETE FROM expectations WHERE ref = ?`, "offer:"+string(o.ID))
}

// ExpectCredit is the credit.Hooks.Used hook: a recorded credit use raises
// an expectation for that amount.
func (s *Store) ExpectCredit(tx sqlite.Storage, u credit.Use, r credit.Rule) error {
	e := Expectation{Ref: "credit_use:" + u.ID, Card: u.Card, Title: r.Product + ": " + r.Name,
		Amount: u.Amount, From: u.UsedOn}
	if r.Merchant != "" {
		if row, ok, err := sqlite.One(tx, `SELECT name FROM merchants WHERE id = ?`, string(r.Merchant)); err != nil {
			return err
		} else if ok {
			e.MatchText = merchant.Normalize(row.Str("name"))
		}
	}
	return expect(tx, s.clock.Now(), e)
}

// UnexpectCredit is the credit.Hooks.Unused hook.
func (s *Store) UnexpectCredit(tx sqlite.Storage, u credit.Use) error {
	return tx.Exec(`DELETE FROM expectations WHERE ref = ?`, "credit_use:"+u.ID)
}

// mentions reports whether a transaction description names a merchant. Both
// are compared in normalised form, on whole words.
func mentions(description, normalizedMerchant string) bool {
	if normalizedMerchant == "" {
		return false
	}
	return strings.Contains(" "+merchant.Normalize(description)+" ", " "+normalizedMerchant+" ")
}

// Answers reports whether a transaction can be the credit an expectation
// waits for. It is pure. The transaction must be a credit on the same card,
// posted on or after the day the expectation was raised. When the amount is
// known the credit must equal it; when it is not, the description must name
// the merchant.
func Answers(e Expectation, t Txn) bool {
	if t.Card != e.Card || t.Amount >= 0 || t.PostedOn.Before(e.From) {
		return false
	}
	if e.Amount > 0 {
		return -t.Amount == e.Amount
	}
	return mentions(t.Description, e.MatchText)
}

// Report says what one Reconcile run did.
type Report struct {
	// MarkedUsed counts the offers marked used because a transaction showed
	// their spend.
	MarkedUsed int `json:"marked_used"`
	Matched    int `json:"matched"`
	Flagged    int `json:"flagged"`
	// FeesRead counts the cards whose annual fee or first fee date was
	// taken from a statement.
	FeesRead int `json:"fees_read"`
	// CreditsRead counts the credit uses recorded because a statement
	// showed the credit posting.
	CreditsRead int `json:"credits_read"`
}

// Reconcile runs the steps that turn transactions into proof, in one
// transaction:
//
//  1. Each card's annual fee postings are read: the earliest one dates the
//     membership year of a card with no open date, and the latest one is the
//     fee of a card the owner entered none for.
//  2. An added offer is marked used when a charge on its card names its
//     merchant, meets its minimum spend and posted while the offer was on
//     the card and before it expired (O8).
//  3. Each expectation that is open or flagged is matched to the earliest
//     credit that answers it. A transaction answers one expectation (P2).
//  4. A posted credit that no expectation claimed, and that holds the
//     statement text of a credit rule of its card's product, is recorded as
//     a use of that credit in the window that holds the day it posted, and
//     counts as confirmed at once. See readCredits.
//  5. An open expectation whose window has passed is flagged (P3).
func (s *Store) Reconcile() (Report, error) {
	var rep Report
	today := clock.Today(s.clock)
	now := s.clock.Now()
	err := s.db.Transaction(func(tx sqlite.Storage) error {
		var err error
		if rep.FeesRead, err = s.readFees(tx); err != nil {
			return err
		}
		if s.Offers != nil {
			rows, err := tx.Query(`SELECT * FROM offers WHERE status = 'added' AND added_at IS NOT NULL`)
			if err != nil {
				return err
			}
			for _, o := range offer.FromRows(rows) {
				aliases, err := tx.Query(`SELECT alias FROM merchant_aliases WHERE merchant_id = ?`, string(o.Merchant))
				if err != nil {
					return err
				}
				charges, err := tx.Query(`SELECT * FROM transactions WHERE card_id = ? AND amount_cents > 0
					AND amount_cents >= ? AND posted_on >= ? AND posted_on <= ? ORDER BY posted_on, id`,
					string(o.Card), int64(o.Reward.MinSpend), date.Of(o.AddedAt.In(now.Location())).String(), o.Expires.String())
				if err != nil {
					return err
				}
			find:
				for _, c := range charges {
					for _, a := range aliases {
						if !mentions(c.Str("description"), a.Str("alias")) {
							continue
						}
						d := c.Date("posted_on")
						at := time.Date(d.Year, d.Month, d.Day, 12, 0, 0, 0, now.Location())
						if err := s.Offers.MarkUsedIn(tx, o.ID, at, "matched transaction "+c.Str("id")); err != nil {
							return err
						}
						rep.MarkedUsed++
						break find
					}
				}
			}
		}

		open, err := expectations(tx, `e.status IN ('open', 'flagged')`)
		if err != nil {
			return err
		}
		for _, e := range open {
			rows, err := tx.Query(`SELECT t.* FROM transactions t
				WHERE t.card_id = ? AND t.amount_cents < 0 AND t.posted_on >= ?
				  AND NOT EXISTS (SELECT 1 FROM matches m WHERE m.txn_id = t.id)
				ORDER BY t.posted_on, t.id`, string(e.Card), e.From.String())
			if err != nil {
				return err
			}
			for _, r := range rows {
				if !Answers(e, txnFromRow(r)) {
					continue
				}
				if err := match(tx, e.ID, r.Str("id"), "auto", now); err != nil {
					return err
				}
				rep.Matched++
				break
			}
		}

		if rep.CreditsRead, err = s.readCredits(tx); err != nil {
			return err
		}

		late, err := tx.Query(`SELECT id FROM expectations WHERE status = 'open' AND until_on < ?`, today.String())
		if err != nil {
			return err
		}
		rep.Flagged = len(late)
		return tx.Exec(`UPDATE expectations SET status = 'flagged' WHERE status = 'open' AND until_on < ?`, today.String())
	})
	return rep, err
}

// readCredits records a use of a credit for each posted credit that says it
// is one. A transaction qualifies when it is a credit no expectation has
// claimed, on a card whose product has a rule with a StatementText, and its
// description holds that text as whole words. The use is what posted, cut
// down to what is left in the window that holds the day it posted, and it
// is confirmed by that transaction from the start.
//
// A credit that posts in parts, one per purchase, is several uses of one
// window. A transaction that finds its window already spent, or no window
// at all, is left alone and is looked at again on the next run. Taking a
// use back by hand does not stick while the rule still holds the text: the
// statement still says the credit posted.
func (s *Store) readCredits(tx sqlite.Storage) (int, error) {
	if s.Credits == nil {
		return 0, nil
	}
	all, err := credit.Rules(tx)
	if err != nil {
		return 0, err
	}
	type textRule struct {
		rule credit.Rule
		text string
	}
	byProduct := map[string][]textRule{}
	for _, r := range all {
		if text := merchant.Normalize(r.StatementText); text != "" {
			key := strings.ToLower(r.Product)
			byProduct[key] = append(byProduct[key], textRule{r, text})
		}
	}
	if len(byProduct) == 0 {
		return 0, nil
	}
	cards, err := card.NewStore(tx, s.clock.Now).Cards()
	if err != nil {
		return 0, err
	}
	read := 0
	for _, c := range cards {
		rules := byProduct[strings.ToLower(c.Product)]
		if c.Product == "" || len(rules) == 0 {
			continue
		}
		rows, err := tx.Query(`SELECT t.* FROM transactions t
			WHERE t.card_id = ? AND t.amount_cents < 0
			  AND NOT EXISTS (SELECT 1 FROM matches m WHERE m.txn_id = t.id)
			ORDER BY t.posted_on, t.id`, string(c.ID))
		if err != nil {
			return 0, err
		}
		for _, row := range rows {
			t := txnFromRow(row)
			for _, tr := range rules {
				if !mentions(t.Description, tr.text) {
					continue
				}
				u, ok, err := s.Credits.RecordPostedIn(tx, tr.rule.ID, c.ID, t.PostedOn, -t.Amount, "posted: "+t.Description)
				if err != nil {
					return 0, err
				}
				if !ok {
					continue
				}
				// The use is its own proof. Raise its expectation here, so
				// that the match does not depend on how the hooks are wired.
				if err := s.ExpectCredit(tx, u, tr.rule); err != nil {
					return 0, err
				}
				e, found, err := sqlite.One(tx, `SELECT id FROM expectations WHERE ref = ?`, "credit_use:"+u.ID)
				if err != nil {
					return 0, err
				}
				if !found {
					return 0, fmt.Errorf("reconcile: the expectation of credit use %s is missing", u.ID)
				}
				if err := match(tx, e.Str("id"), t.ID, "auto", s.clock.Now()); err != nil {
					return 0, err
				}
				read++
				break
			}
		}
	}
	return read, nil
}

func match(tx sqlite.Storage, expectationID, txnID, by string, now time.Time) error {
	err := tx.Exec(`INSERT INTO matches (expectation_id, txn_id, matched_at, by) VALUES (?, ?, ?, ?)`,
		expectationID, txnID, sqlite.Time(now), by)
	if err != nil {
		return err
	}
	return tx.Exec(`UPDATE expectations SET status = 'matched' WHERE id = ?`, expectationID)
}

func expectations(st sqlite.Storage, where string, args ...any) ([]Expectation, error) {
	rows, err := st.Query(`SELECT e.*, t.id AS t_id, t.posted_on AS t_posted_on, t.amount_cents AS t_amount_cents,
			t.description AS t_description, t.source AS t_source
		FROM expectations e
		LEFT JOIN matches m ON m.expectation_id = e.id
		LEFT JOIN transactions t ON t.id = m.txn_id
		WHERE `+where+` ORDER BY e.from_on, e.id`, args...)
	out := make([]Expectation, len(rows))
	for i, r := range rows {
		out[i] = Expectation{ID: r.Str("id"), Ref: r.Str("ref"), Card: card.ID(r.Str("card_id")), Title: r.Str("title"),
			Amount: money.Cents(r.Int("amount_cents")), MatchText: r.Str("match_text"), From: r.Date("from_on"),
			Until: r.Date("until_on"), Status: Status(r.Str("status"))}
		if id := r.Str("t_id"); id != "" {
			out[i].Txn = &Txn{ID: id, Card: out[i].Card, PostedOn: r.Date("t_posted_on"),
				Amount: money.Cents(r.Int("t_amount_cents")), Description: r.Str("t_description"), Source: r.Str("t_source")}
		}
	}
	return out, err
}

// Expectations returns every expectation, oldest first. With a status it
// returns only those in it.
func (s *Store) Expectations(status Status) ([]Expectation, error) {
	if status == "" {
		return expectations(s.db, `1 = 1`)
	}
	return expectations(s.db, `e.status = ?`, string(status))
}

// Resolve lets the owner settle an expectation by hand: match it to a
// transaction, dismiss it, or reopen it. Reopening undoes a match.
func (s *Store) Resolve(id string, to Status, txnID string) error {
	return s.db.Transaction(func(tx sqlite.Storage) error {
		list, err := expectations(tx, `e.id = ?`, id)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return fmt.Errorf("%w: expectation %q", ErrNotFound, id)
		}
		e := list[0]
		if err := tx.Exec(`DELETE FROM matches WHERE expectation_id = ?`, id); err != nil {
			return err
		}
		switch to {
		case Matched:
			row, ok, err := sqlite.One(tx, `SELECT t.*, m.expectation_id FROM transactions t
				LEFT JOIN matches m ON m.txn_id = t.id WHERE t.id = ?`, txnID)
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("%w: transaction %q", ErrNotFound, txnID)
			}
			t := txnFromRow(row)
			if t.Card != e.Card || t.Amount >= 0 || t.Matched != "" {
				return fmt.Errorf("%w: that transaction is not an unmatched credit on the same card", ErrInvalid)
			}
			return match(tx, id, txnID, "manual", s.clock.Now())
		case Dismissed, Open:
			return tx.Exec(`UPDATE expectations SET status = ? WHERE id = ?`, string(to), id)
		}
		return fmt.Errorf("%w: status %q", ErrInvalid, to)
	})
}

// YearValue is what one card captured in one membership year, against its
// fee (P4).
type YearValue struct {
	Start date.Date   `json:"start"`
	End   date.Date   `json:"end"`
	Fee   money.Cents `json:"fee_cents"`
	// Confirmed is the total of credits that posted and were matched.
	Confirmed money.Cents `json:"confirmed_cents"`
	// Claimed is the total the owner marked used that has not posted yet.
	Claimed money.Cents `json:"claimed_cents"`
	// Net is Confirmed less Fee.
	Net money.Cents `json:"net_cents"`
}

// Value returns a card's captured value for each membership year from its
// first recorded credit to the year that holds today, newest first. A
// matched credit counts in the year it posted, and an unposted one in the
// year it was marked used.
func (s *Store) Value(c card.Card) ([]YearValue, error) {
	today := clock.Today(s.clock)
	list, err := expectations(s.db, `e.card_id = ? AND e.status <> 'dismissed'`, string(c.ID))
	if err != nil {
		return nil, err
	}
	first := today
	for _, e := range list {
		if e.From.Before(first) {
			first = e.From
		}
	}
	var out []YearValue
	anchor := c.YearAnchor()
	for start, end := card.MembershipYear(anchor, today); ; start, end = card.MembershipYear(anchor, start.AddDays(-1)) {
		y := YearValue{Start: start, End: end, Fee: c.AnnualFee}
		for _, e := range list {
			on, amount, confirmed := e.From, e.Amount, false
			if e.Txn != nil {
				on, amount, confirmed = e.Txn.PostedOn, -e.Txn.Amount, true
			}
			if on.Before(start) || on.After(end) {
				continue
			}
			if confirmed {
				y.Confirmed += amount
			} else {
				y.Claimed += amount
			}
		}
		y.Net = y.Confirmed - y.Fee
		out = append(out, y)
		if !first.Before(start) || (!anchor.IsZero() && !anchor.Before(start)) {
			break
		}
	}
	return out, nil
}

// Captured returns what a card captured, confirmed and claimed together, in
// the membership year that starts on a day. The fee review shows it.
func (s *Store) Captured(id card.ID, yearStart date.Date) (money.Cents, error) {
	c, err := card.NewStore(s.db, s.clock.Now).Card(id)
	if err != nil {
		return 0, err
	}
	years, err := s.Value(c)
	for _, y := range years {
		if y.Start == yearStart {
			return y.Confirmed + y.Claimed, err
		}
	}
	return 0, err
}

// Source puts each flagged expectation in the queue: a credit that should
// have posted by now and has not.
type Source struct{ DB sqlite.Storage }

var _ queue.Source = Source{}

func (s Source) Items(context.Context, date.Date) ([]queue.Item, error) {
	list, err := expectations(s.DB, `e.status = 'flagged'`)
	if err != nil {
		return nil, err
	}
	items := make([]queue.Item, len(list))
	for i, e := range list {
		items[i] = queue.Item{
			Ref: "unposted:" + e.ID, Kind: queue.KindUnposted, Card: e.Card,
			Title:  fmt.Sprintf("%s: credit expected since %s has not posted", e.Title, e.From),
			Action: "Check the statement, then ask the issuer", AtRisk: e.Amount, Valued: e.Amount > 0,
		}
	}
	return items, nil
}
