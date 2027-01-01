// Package reconcile proves the payoff: it imports posted transactions,
// matches the credits the owner expects to the ones that posted, flags those
// that did not, and totals what each card captured against its fee (P1 to
// P5).
package reconcile

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/money"
)

// Errors the package returns.
var (
	ErrNotFound = errors.New("reconcile: not found")
	ErrInvalid  = errors.New("reconcile: invalid")
)

// Row is one transaction as a file or a feed gives it, before it belongs to
// a card.
type Row struct {
	PostedOn date.Date
	// Amount is positive for a charge and negative for a credit.
	Amount      money.Cents
	Description string
	// ExtID is the source's own id for the transaction, when it has one.
	ExtID string
}

// Sign says how a CSV file writes charges.
type Sign string

const (
	// SignAuto takes the commoner sign in the file to be charges, since a
	// statement holds more purchases than credits.
	SignAuto            Sign = ""
	SignChargesPositive Sign = "charges_positive"
	SignChargesNegative Sign = "charges_negative"
)

var (
	dateColumns = []string{"posted date", "post date", "posting date", "transaction date", "trans. date", "date"}
	descColumns = []string{"description", "merchant", "payee", "name", "details"}
	dateLayouts = []string{"2006-01-02", "01/02/2006", "1/2/2006", "01/02/06", "1/2/06"}
)

func parseDate(s string) (date.Date, error) {
	s = strings.TrimSpace(s)
	for _, layout := range dateLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return date.Of(t), nil
		}
	}
	return date.Date{}, fmt.Errorf("%q is not a date", s)
}

func parseAmount(s string) (money.Cents, error) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		s = "-" + s[1:len(s)-1]
	}
	return money.Parse(strings.TrimPrefix(s, "+"))
}

// ParseCSV reads a card issuer's transaction export. It is pure.
//
// The first row names the columns, and the names are matched without regard
// to case. The file needs a date column ("Posted Date", "Transaction Date"
// or "Date"; a posted date is preferred), a description column
// ("Description", "Merchant", "Payee" or "Name"), and either an "Amount"
// column or a "Debit" and a "Credit" column. Dates may be YYYY-MM-DD or
// month/day/year. A row it cannot read refuses the whole file.
func ParseCSV(in io.Reader, sign Sign) ([]Row, error) {
	r := csv.NewReader(in)
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	head, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("%w: the file has no header row", ErrInvalid)
	}
	col := map[string]int{}
	for i, h := range head {
		col[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))] = i
	}
	find := func(names []string) int {
		for _, n := range names {
			if i, ok := col[n]; ok {
				return i
			}
		}
		return -1
	}
	dateCol, descCol := find(dateColumns), find(descColumns)
	amountCol, debitCol, creditCol := find([]string{"amount"}), find([]string{"debit"}), find([]string{"credit"})
	if dateCol < 0 || descCol < 0 || (amountCol < 0 && (debitCol < 0 || creditCol < 0)) {
		return nil, fmt.Errorf("%w: the header needs a date, a description and an amount (or debit and credit) column", ErrInvalid)
	}
	var rows []Row
	positive, negative := 0, 0
	for line := 2; ; line++ {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: line %d: %v", ErrInvalid, line, err)
		}
		if strings.TrimSpace(strings.Join(rec, "")) == "" {
			continue
		}
		cell := func(i int) string {
			if i < 0 || i >= len(rec) {
				return ""
			}
			return strings.TrimSpace(rec[i])
		}
		day, err := parseDate(cell(dateCol))
		if err != nil {
			return nil, fmt.Errorf("%w: line %d: %v", ErrInvalid, line, err)
		}
		row := Row{PostedOn: day, Description: strings.Join(strings.Fields(cell(descCol)), " ")}
		if amountCol >= 0 {
			if row.Amount, err = parseAmount(cell(amountCol)); err != nil {
				return nil, fmt.Errorf("%w: line %d: %v", ErrInvalid, line, err)
			}
			switch {
			case row.Amount > 0:
				positive++
			case row.Amount < 0:
				negative++
			}
		} else {
			// Separate columns say which is which, whatever the signs.
			debit, credit := cell(debitCol), cell(creditCol)
			switch {
			case debit != "":
				if row.Amount, err = parseAmount(debit); err == nil && row.Amount < 0 {
					row.Amount = -row.Amount
				}
			case credit != "":
				if row.Amount, err = parseAmount(credit); err == nil && row.Amount > 0 {
					row.Amount = -row.Amount
				}
			default:
				err = errors.New("neither a debit nor a credit")
			}
			if err != nil {
				return nil, fmt.Errorf("%w: line %d: %v", ErrInvalid, line, err)
			}
		}
		rows = append(rows, row)
	}
	if amountCol >= 0 {
		flip := sign == SignChargesNegative || (sign == SignAuto && negative > positive)
		if sign != SignAuto && sign != SignChargesPositive && sign != SignChargesNegative {
			return nil, fmt.Errorf("%w: sign %q is not known", ErrInvalid, sign)
		}
		if flip {
			for i := range rows {
				rows[i].Amount = -rows[i].Amount
			}
		}
	}
	return rows, nil
}
