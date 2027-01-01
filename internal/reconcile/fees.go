package reconcile

import (
	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/merchant"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/settings"
	"github.com/chinmay28/cashbacks/internal/sqlite"
)

// FeePosting is a card's annual fee as a statement shows it.
type FeePosting struct {
	// Txn is the transaction it is.
	Txn      string    `json:"txn"`
	PostedOn date.Date `json:"posted_on"`
	// Amount is what was charged. It is negative when the issuer gave a fee
	// back.
	Amount      money.Cents `json:"amount_cents"`
	Description string      `json:"description"`
}

// IsFee reports whether a transaction description is an annual fee: whether
// it holds one of the texts as whole words, whatever the case and the
// punctuation. It is pure.
func IsFee(description string, texts []string) bool {
	for _, t := range texts {
		if mentions(description, merchant.Normalize(t)) {
			return true
		}
	}
	return false
}

// Fees returns the annual fees the imported statements show on a card,
// oldest first, refunds included. What counts as a fee is the owner's
// fee_texts setting.
func Fees(st sqlite.Storage, c card.ID) ([]FeePosting, error) {
	cfg, err := settings.Load(st)
	if err != nil {
		return nil, err
	}
	return fees(st, c, cfg.FeeTexts)
}

func fees(st sqlite.Storage, c card.ID, texts []string) ([]FeePosting, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	rows, err := st.Query(`SELECT id, posted_on, amount_cents, description FROM transactions
		WHERE card_id = ? AND amount_cents <> 0 ORDER BY posted_on, id`, string(c))
	if err != nil {
		return nil, err
	}
	var out []FeePosting
	for _, r := range rows {
		if IsFee(r.Str("description"), texts) {
			out = append(out, FeePosting{Txn: r.Str("id"), PostedOn: r.Date("posted_on"),
				Amount: money.Cents(r.Int("amount_cents")), Description: r.Str("description")})
		}
	}
	return out, nil
}

// charged returns the first and the last posting that is a charge, leaving
// refunds out. ok is false when there is none.
func charged(fees []FeePosting) (first, last FeePosting, ok bool) {
	for _, f := range fees {
		if f.Amount <= 0 {
			continue
		}
		if !ok {
			first = f
		}
		last, ok = f, true
	}
	return first, last, ok
}

// DueBasis says what a fee date is worked out from.
type DueBasis string

const (
	// DueFromPosted is a year after the fee last posted.
	DueFromPosted DueBasis = "posted"
	// DueFromAnniversary is the next anniversary of the card's open date.
	// No statement has shown a fee yet.
	DueFromAnniversary DueBasis = "anniversary"
)

// feeGraceDays is how long after a fee was due it may still be missing from
// the statements before the next year's fee is the one to expect.
const feeGraceDays = 45

// FeeDue returns the day a card's next annual fee is expected, and what
// that day is worked out from. It is pure.
//
// A fee that has posted before is expected a year after it last posted,
// which is the day issuers keep to; the anniversary of the open date is
// only the fallback, since a fee posts up to a statement after it. The day
// can be in the past: a fee due within the last 45 days that no statement
// shows yet is still the one expected. It is zero when the card has no fee
// on record, or a fee but no date to count from.
func FeeDue(c card.Card, fees []FeePosting, today date.Date) (date.Date, DueBasis) {
	if _, last, ok := charged(fees); ok {
		due := last.PostedOn.AddMonths(12)
		for k := 2; due.AddDays(feeGraceDays).Before(today); k++ {
			due = last.PostedOn.AddMonths(12 * k)
		}
		return due, DueFromPosted
	}
	anchor := c.YearAnchor()
	if c.AnnualFee <= 0 || anchor.IsZero() {
		return date.Date{}, ""
	}
	_, end := card.MembershipYear(anchor, today)
	return end.AddDays(1), DueFromAnniversary
}

// FeeDue returns the day a card's next annual fee is expected, from the
// statements imported so far. See the function FeeDue.
func (s *Store) FeeDue(c card.Card, today date.Date) (date.Date, error) {
	list, err := Fees(s.db, c.ID)
	if err != nil {
		return date.Date{}, err
	}
	due, _ := FeeDue(c, list, today)
	return due, nil
}

// readFees stores on each card what its statements say about the annual
// fee: the earliest day one posted, which a card with no open date counts
// its membership year from, and the fee itself when the owner entered none.
// It returns how many cards it changed. Running it twice changes nothing.
func (s *Store) readFees(tx sqlite.Storage) (int, error) {
	cfg, err := settings.Load(tx)
	if err != nil {
		return 0, err
	}
	cards := card.NewStore(tx, s.clock.Now)
	all, err := cards.Cards()
	if err != nil {
		return 0, err
	}
	changed := 0
	for _, c := range all {
		list, err := fees(tx, c.ID, cfg.FeeTexts)
		if err != nil {
			return 0, err
		}
		firstOn, fee := date.Date{}, c.AnnualFee
		if first, last, ok := charged(list); ok {
			firstOn = first.PostedOn
			if fee == 0 {
				fee = last.Amount
			}
		}
		if firstOn == c.FeeFirstOn && fee == c.AnnualFee {
			continue
		}
		if err := cards.SetFeeRead(c.ID, firstOn, fee); err != nil {
			return 0, err
		}
		changed++
	}
	return changed, nil
}
