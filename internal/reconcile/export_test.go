package reconcile

import (
	"errors"
	"testing"

	"github.com/chinmay28/cashbacks/internal/date"
)

func TestExport(t *testing.T) {
	r := newRig(t)
	r.imp(
		Row{PostedOn: date.New(2026, 12, 31), Amount: 1000, Description: "BEFORE"},
		Row{PostedOn: date.New(2027, 1, 1), Amount: 450, Description: "EXAMPLE COFFEE"},
		Row{PostedOn: date.New(2027, 1, 1), Amount: 450, Description: "EXAMPLE COFFEE"},
		Row{PostedOn: date.New(2027, 1, 5), Amount: -30000, Description: "TRAVEL CREDIT"},
		Row{PostedOn: date.New(2027, 1, 6), Amount: 999, Description: "AFTER"},
	)

	got, err := r.s.Export(date.New(2027, 1, 1), date.New(2027, 1, 5))
	if err != nil || len(got) != 3 {
		t.Fatalf("export = %+v, %v; want the three that posted in those days", got, err)
	}
	// Both ends are included, equal purchases are both there, a purchase
	// is negative and a credit positive, and the card is named the same
	// way every time.
	for i, want := range []Exported{
		{Date: "2027-01-01", Description: "EXAMPLE COFFEE", Amount: -4.5},
		{Date: "2027-01-01", Description: "EXAMPLE COFFEE", Amount: -4.5},
		{Date: "2027-01-05", Description: "TRAVEL CREDIT", Amount: 300},
	} {
		g := got[i]
		if g.Date != want.Date || g.Description != want.Description || g.Amount != want.Amount ||
			g.Account != "American Express 1234" || g.Issuer != "amex" || g.CardLast4 != "1234" || g.ID == "" {
			t.Errorf("row %d = %+v, want %+v on American Express 1234", i, g, want)
		}
	}
	if got[0].ID == got[1].ID {
		t.Error("two equal purchases share an id")
	}

	// The same question gets the same answer, in the same order.
	again, err := r.s.Export(date.New(2027, 1, 1), date.New(2027, 1, 5))
	if err != nil || len(again) != 3 || again[0].ID != got[0].ID || again[2].ID != got[2].ID {
		t.Errorf("a second export differs: %+v, %v", again, err)
	}
	// One day is a range; days with nothing are an empty list, not nil.
	if one, err := r.s.Export(date.New(2027, 1, 6), date.New(2027, 1, 6)); err != nil || len(one) != 1 {
		t.Errorf("one day = %+v, %v", one, err)
	}
	if none, err := r.s.Export(date.New(2027, 2, 1), date.New(2027, 2, 28)); err != nil || none == nil || len(none) != 0 {
		t.Errorf("empty days = %#v, %v", none, err)
	}
}

func TestExportRefuses(t *testing.T) {
	r := newRig(t)
	for name, days := range map[string][2]date.Date{
		"no first day":  {{}, date.New(2027, 1, 5)},
		"no last day":   {date.New(2027, 1, 1), {}},
		"days reversed": {date.New(2027, 1, 5), date.New(2027, 1, 1)},
	} {
		if _, err := r.s.Export(days[0], days[1]); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
}
