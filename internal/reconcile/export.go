package reconcile

import (
	"fmt"

	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/sqlite"
)

// ExportLimit is the most transactions one export returns. It is the most
// CountRoster's import takes in one request.
const ExportLimit = 5000

// Exported is one transaction as another program reads it. The fields
// date, description, amount and account are an item of CountRoster's
// transaction import, as they stand.
type Exported struct {
	// ID is this server's id for the transaction. It never changes.
	ID   string `json:"id"`
	Date string `json:"date"` // YYYY-MM-DD, the day it posted
	// Description is the transaction as the bank words it.
	Description string `json:"description"`
	// Amount is in dollars and signed as a bank's export signs it: a
	// purchase is negative, a credit or a payment positive.
	Amount float64 `json:"amount"`
	// Account names the card the same way every time: "Chase 0806".
	Account   string `json:"account"`
	Issuer    string `json:"issuer"`
	CardLast4 string `json:"card_last4"`
}

// Export returns the transactions that posted from the first day to the
// last, both included, oldest first and in the same order every time.
//
// It is read-only, and it is how another program takes transactions from
// this one: on demand, for the days it asks for. Nothing is sent anywhere
// unasked. A range that holds more than ExportLimit transactions is
// refused, so that a caller never gets part of a day without knowing.
func (s *Store) Export(from, to date.Date) ([]Exported, error) {
	if from.IsZero() || to.IsZero() || to.Before(from) {
		return nil, fmt.Errorf("%w: an export needs a first and a last day, in that order", ErrInvalid)
	}
	rows, err := s.db.Query(`
		SELECT t.id, t.posted_on, t.amount_cents, t.description, c.last4, c.issuer_id, i.name AS issuer_name
		FROM transactions t
		JOIN cards c ON c.id = t.card_id
		JOIN issuers i ON i.id = c.issuer_id
		WHERE t.posted_on >= ? AND t.posted_on <= ?
		ORDER BY t.posted_on, t.id
		LIMIT ?`, from.String(), to.String(), ExportLimit+1)
	if err != nil {
		return nil, err
	}
	if len(rows) > ExportLimit {
		return nil, fmt.Errorf("%w: more than %d transactions posted in those days; ask for fewer days", ErrInvalid, ExportLimit)
	}
	out := make([]Exported, len(rows))
	for i, r := range rows {
		out[i] = exportedFromRow(r)
	}
	return out, nil
}

func exportedFromRow(r sqlite.Row) Exported {
	return Exported{
		ID:          r.Str("id"),
		Date:        r.Date("posted_on").String(),
		Description: r.Str("description"),
		Amount:      -float64(r.Int("amount_cents")) / 100,
		Account:     r.Str("issuer_name") + " " + r.Str("last4"),
		Issuer:      r.Str("issuer_id"),
		CardLast4:   r.Str("last4"),
	}
}
