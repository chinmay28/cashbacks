package reconcile

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/ids"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/settings"
	"github.com/chinmay28/cashbacks/internal/sqlite"
)

// maxReadRows bounds one reading. An activity page shows a few hundred rows
// at most.
const maxReadRows = 2000

// ReadTxn is one posted transaction as the extension read it from an
// issuer's activity page.
type ReadTxn struct {
	Posted date.Date `json:"posted"`
	// AmountCents is positive for a charge and negative for a credit.
	AmountCents money.Cents `json:"amount_cents"`
	Description string      `json:"description"`
	// ExtID is the page's own id for the row, when it shows one.
	ExtID string `json:"ext_id,omitempty"`
}

// Reading is one look at one card's activity page by the extension. It holds
// posted transactions only: a pending one can still change or vanish.
type Reading struct {
	Issuer card.IssuerID `json:"issuer"`
	// CardLast4 is the last four digits the page shows for the card.
	CardLast4 string `json:"card_last4"`
	CardLabel string `json:"card_label,omitempty"`
	// Adapter names the adapter and its version, such as "chase-activity/1".
	Adapter      string    `json:"adapter"`
	TakenAt      time.Time `json:"taken_at"`
	Transactions []ReadTxn `json:"transactions"`
}

// ReadResult says what a reading added.
type ReadResult struct {
	Card card.ID `json:"card"`
	// CardCreated is true when the reading registered the card.
	CardCreated bool `json:"card_created"`
	Imported
}

// ImportReading stores the transactions of a reading, all or none, on the
// card the page named, registering the card if it is new.
//
// A page is read again and again, its rows overlap a CSV export of the same
// card, and the page and the file may word a description differently. So a
// row is not recognised by its text. For each day and amount, the card's
// stored transactions of that day and amount are counted, whatever their
// source, and only the reading's rows beyond that count are new. Reading a
// page twice adds nothing, and two equal purchases on one day stay two.
//
// The transactions are stored with the source "feed": a reading is a feed
// the owner's browser carries.
func (s *Store) ImportReading(rd Reading) (ReadResult, error) {
	var res ReadResult
	if err := validateReading(rd, s.clock.Now()); err != nil {
		return res, err
	}
	err := s.db.Transaction(func(tx sqlite.Storage) error {
		cards := card.NewStore(tx, s.clock.Now)
		is, err := cards.Issuer(rd.Issuer)
		if err != nil || !is.Captures {
			return fmt.Errorf("%w: issuer %q is not one the extension reads", ErrInvalid, rd.Issuer)
		}
		cfg, err := settings.Load(tx)
		if err != nil {
			return err
		}
		crd, created, err := cards.FindOrCreate(rd.Issuer, rd.CardLast4, cfg.Owner, rd.CardLabel)
		if err != nil {
			return err
		}
		res.Card, res.CardCreated, res.Rows = crd.ID, created, len(rd.Transactions)
		res.Inserted, err = s.importReadIn(tx, crd.ID, rd.Transactions)
		return err
	})
	return res, err
}

func validateReading(rd Reading, now time.Time) error {
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, a...)...)
	}
	switch {
	case !card.ValidLast4(rd.CardLast4):
		return bad("card_last4 must be exactly four digits")
	case rd.TakenAt.IsZero():
		return bad("taken_at is missing")
	case len(rd.Transactions) > maxReadRows:
		return bad("a reading holds at most %d transactions", maxReadRows)
	}
	latest := date.Of(now).AddDays(1)
	for i, t := range rd.Transactions {
		switch {
		case t.Posted.IsZero():
			return bad("transaction %d has no posted date", i)
		case t.Posted.After(latest):
			return bad("transaction %d is posted in the future", i)
		case strings.TrimSpace(t.Description) == "":
			return bad("transaction %d has no description", i)
		case len(t.Description) > 300:
			return bad("transaction %d has a description over 300 bytes", i)
		case t.AmountCents == 0:
			return bad("transaction %d has no amount", i)
		}
	}
	return nil
}

func (s *Store) importReadIn(tx sqlite.Storage, c card.ID, txns []ReadTxn) (int, error) {
	importID := ids.New()
	err := tx.Exec(`INSERT INTO imports (id, source, card_id, row_count, inserted, imported_at) VALUES (?, 'feed', ?, ?, 0, ?)`,
		importID, string(c), len(txns), sqlite.Time(s.clock.Now()))
	if err != nil {
		return 0, err
	}
	// How many of each day and amount the card already holds, then how many
	// of them this reading has accounted for.
	type slot struct {
		on     date.Date
		amount money.Cents
	}
	stored, met := map[slot]int{}, map[slot]int{}
	inserted := 0
	for _, t := range txns {
		k := slot{t.Posted, t.AmountCents}
		if _, ok := stored[k]; !ok {
			row, _, err := sqlite.One(tx, `SELECT COUNT(*) AS n FROM transactions WHERE card_id = ? AND posted_on = ? AND amount_cents = ?`,
				string(c), t.Posted.String(), int64(t.AmountCents))
			if err != nil {
				return 0, err
			}
			stored[k] = int(row.Int("n"))
		}
		met[k]++
		if met[k] <= stored[k] {
			continue // already held, from an earlier reading or a file
		}
		key := "page:" + t.ExtID
		if t.ExtID == "" {
			sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%d", t.Posted, t.AmountCents, met[k])))
			key = "read:" + hex.EncodeToString(sum[:12])
		}
		if _, dup, err := sqlite.One(tx, `SELECT id FROM transactions WHERE card_id = ? AND dedupe_key = ?`, string(c), key); err != nil {
			return 0, err
		} else if dup {
			continue
		}
		err = tx.Exec(`INSERT INTO transactions (id, card_id, posted_on, amount_cents, description, source, dedupe_key, import_id)
			VALUES (?, ?, ?, ?, ?, 'feed', ?, ?)`, ids.New(), string(c), t.Posted.String(), int64(t.AmountCents),
			strings.TrimSpace(t.Description), key, importID)
		if err != nil {
			return 0, err
		}
		inserted++
	}
	return inserted, tx.Exec(`UPDATE imports SET inserted = ? WHERE id = ?`, inserted, importID)
}
