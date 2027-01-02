package reconcile

import (
	"errors"
	"testing"
	"time"

	"github.com/chinmay28/cashbacks/internal/date"
)

func reading(txns ...ReadTxn) Reading {
	return Reading{Issuer: "chase", CardLast4: "0806", CardLabel: "Example Reserve", Adapter: "chase-activity/1",
		TakenAt: time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC), Transactions: txns}
}

func TestImportReading(t *testing.T) {
	r := newRig(t)
	day := date.New(2027, 1, 5)
	coffee := ReadTxn{Posted: day, AmountCents: 450, Description: "EXAMPLE COFFEE"}
	credit := ReadTxn{Posted: day, AmountCents: -30000, Description: "TRAVEL CREDIT $300/YEAR"}

	got, err := r.s.ImportReading(reading(coffee, coffee, credit))
	if err != nil || !got.CardCreated || got.Card == "" || got.Rows != 3 || got.Inserted != 3 {
		t.Fatalf("first reading = %+v, %v; want a new card and three rows", got, err)
	}
	// The same page again adds nothing, and finds the same card.
	again, err := r.s.ImportReading(reading(coffee, coffee, credit))
	if err != nil || again.CardCreated || again.Card != got.Card || again.Inserted != 0 {
		t.Errorf("second reading = %+v, %v; want nothing new", again, err)
	}
	// A third equal purchase that day is one more row; a reworded one is not.
	reworded := coffee
	reworded.Description = "Example Coffee #12"
	more, err := r.s.ImportReading(reading(reworded, coffee, coffee, credit))
	if err != nil || more.Inserted != 1 {
		t.Errorf("third reading = %+v, %v; want one new row", more, err)
	}

	// A file that covers the same day is recognised too, in either order.
	if n, err := r.s.Import(got.Card, []Row{{PostedOn: date.New(2027, 1, 6), Amount: 1299, Description: "EXAMPLE BOOKS"}}, "csv"); err != nil || n.Inserted != 1 {
		t.Fatalf("csv import = %+v, %v", n, err)
	}
	after, err := r.s.ImportReading(reading(ReadTxn{Posted: date.New(2027, 1, 6), AmountCents: 1299, Description: "Example Books"}))
	if err != nil || after.Inserted != 0 {
		t.Errorf("reading after a file = %+v, %v; want nothing new", after, err)
	}

	txns, err := r.s.Transactions(got.Card, 50)
	if err != nil || len(txns) != 5 {
		t.Errorf("card holds %d transactions, %v; want 5", len(txns), err)
	}
}

func TestImportReadingRefuses(t *testing.T) {
	r := newRig(t)
	ok := ReadTxn{Posted: date.New(2027, 1, 5), AmountCents: 450, Description: "EXAMPLE COFFEE"}
	for name, rd := range map[string]Reading{
		"a bad card":        func() Reading { x := reading(ok); x.CardLast4 = "08067"; return x }(),
		"no time":           func() Reading { x := reading(ok); x.TakenAt = time.Time{}; return x }(),
		"an unknown issuer": func() Reading { x := reading(ok); x.Issuer = "nobody"; return x }(),
		"no date":           reading(ReadTxn{AmountCents: 450, Description: "X"}),
		"a future date":     reading(ReadTxn{Posted: date.New(2027, 2, 1), AmountCents: 450, Description: "X"}),
		"no description":    reading(ReadTxn{Posted: date.New(2027, 1, 5), AmountCents: 450, Description: "  "}),
		"no amount":         reading(ReadTxn{Posted: date.New(2027, 1, 5), Description: "X"}),
	} {
		if _, err := r.s.ImportReading(rd); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	// A refused reading leaves nothing behind, not even the card.
	good, err := r.s.ImportReading(reading(ok))
	if err != nil || !good.CardCreated {
		t.Errorf("after the refusals = %+v, %v; want the card to be new", good, err)
	}
}
