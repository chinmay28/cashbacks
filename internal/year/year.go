// Package year answers where each card's membership year stands: when it
// began and ends and how that is known, when the annual fee last posted and
// is next due, and for each credit of the card what is used in the window
// open today and the day it renews.
//
// It keeps nothing. Of is pure; All reads the cards, the credit windows and
// the fee postings that other packages keep, and hands them to Of.
package year

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/credit"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/reconcile"
	"github.com/chinmay28/cashbacks/internal/sqlite"
)

// Basis says how a card's membership year is known.
type Basis string

const (
	// FromOpened counts from the open date the owner entered.
	FromOpened Basis = "opened"
	// FromFee counts from the day the first annual fee posted. The year can
	// start up to a statement late, until the owner enters the open date.
	FromFee Basis = "fee"
	// FromCalendar is the calendar year, for a card with neither.
	FromCalendar Basis = "calendar"
)

// Fee is a card's annual fee: what the statements show and what to expect.
type Fee struct {
	// Amount is the card's annual fee.
	Amount money.Cents `json:"amount_cents"`
	// Posted is the fee as it last posted. It is nil when no imported
	// statement shows one.
	Posted *reconcile.FeePosting `json:"posted,omitempty"`
	// Due is the day the next fee is expected. It is zero when the card has
	// no fee, or nothing to date one by.
	Due      date.Date          `json:"due,omitzero"`
	DueBasis reconcile.DueBasis `json:"due_basis,omitempty"`
	// Overdue is true when Due has passed and no statement shows the fee
	// yet: the statements are behind, or the fee was waived.
	Overdue bool `json:"overdue"`
}

// Credit is one credit of the card's product.
type Credit struct {
	Rule credit.Rule `json:"rule"`
	// Current is the window open today, with what is used and what is left.
	// It is nil when no window is open: an anniversary credit on a card
	// with no known date.
	Current *credit.Status `json:"current,omitempty"`
	// Renews is the first day of the next window. It is zero when the
	// credit has no windows on this card.
	Renews date.Date `json:"renews,omitzero"`
}

// EventKind says what an Event is.
type EventKind string

const (
	// CreditLapses is the last day of a window that still has value left.
	CreditLapses EventKind = "credit_lapses"
	// CreditRenews is the first day of a credit's next window.
	CreditRenews EventKind = "credit_renews"
	// FeeDue is the day the next annual fee is expected.
	FeeDue EventKind = "fee_due"
	// YearStarts is the first day of the next membership year.
	YearStarts EventKind = "year_starts"
)

// Event is one dated thing ahead of a card.
type Event struct {
	On    date.Date `json:"on"`
	Kind  EventKind `json:"kind"`
	Title string    `json:"title"`
	// Amount is what lapses, renews or is charged. It is zero for
	// YearStarts.
	Amount money.Cents `json:"amount_cents"`
}

// Card is where one card's membership year stands today.
type Card struct {
	Card card.Card `json:"card"`
	// Start and End are the first and last day of the membership year that
	// holds today.
	Start date.Date `json:"start"`
	End   date.Date `json:"end"`
	Basis Basis     `json:"basis"`
	Fee   Fee       `json:"fee"`
	// Credits are the credits of the card's product, by name.
	Credits []Credit `json:"credits"`
	// Events are what is ahead, soonest first: each credit's lapse and
	// renewal, the fee, and the next membership year.
	Events []Event `json:"events"`
}

// Of works out where a card's year stands on a day. It is pure.
//
// rules are the credit rules of the card's product, current the credit
// windows of this card that are open on the day, and fees the annual fee
// postings of the card, oldest first.
func Of(c card.Card, rules []credit.Rule, current []credit.Status, fees []reconcile.FeePosting, today date.Date) Card {
	anchor := c.YearAnchor()
	out := Card{Card: c, Basis: FromCalendar, Fee: Fee{Amount: c.AnnualFee}, Credits: []Credit{}, Events: []Event{}}
	out.Start, out.End = card.MembershipYear(anchor, today)
	switch {
	case !c.OpenedOn.IsZero():
		out.Basis = FromOpened
	case !anchor.IsZero():
		out.Basis = FromFee
	}

	for i := len(fees) - 1; i >= 0; i-- {
		if fees[i].Amount > 0 {
			last := fees[i]
			out.Fee.Posted = &last
			break
		}
	}
	out.Fee.Due, out.Fee.DueBasis = reconcile.FeeDue(c, fees, today)
	if !out.Fee.Due.IsZero() {
		out.Fee.Overdue = out.Fee.Due.Before(today)
		amount := c.AnnualFee
		if amount == 0 && out.Fee.Posted != nil {
			amount = out.Fee.Posted.Amount
		}
		if !out.Fee.Overdue {
			out.Events = append(out.Events, Event{On: out.Fee.Due, Kind: FeeDue, Title: "Annual fee", Amount: amount})
		}
	}
	if out.Basis != FromCalendar {
		out.Events = append(out.Events, Event{On: out.End.AddDays(1), Kind: YearStarts, Title: "Membership year begins"})
	}

	open := map[string]*credit.Status{}
	for _, st := range current {
		if st.Card == c.ID {
			open[st.Rule.ID] = &st
		}
	}
	for _, r := range rules {
		cr := Credit{Rule: r, Current: open[r.ID]}
		if next, ok := credit.Next(r, anchor, today); ok {
			cr.Renews = next.Start
			out.Events = append(out.Events, Event{On: next.Start, Kind: CreditRenews, Title: r.Name + " renews", Amount: r.Amount})
		}
		if cr.Current != nil && cr.Current.Remaining > 0 {
			out.Events = append(out.Events, Event{On: cr.Current.Window.End, Kind: CreditLapses,
				Title: fmt.Sprintf("%s: %s left lapses", r.Name, cr.Current.Remaining), Amount: cr.Current.Remaining})
		}
		out.Credits = append(out.Credits, cr)
	}
	sort.SliceStable(out.Credits, func(i, j int) bool {
		return strings.ToLower(out.Credits[i].Rule.Name) < strings.ToLower(out.Credits[j].Rule.Name)
	})
	sort.SliceStable(out.Events, func(i, j int) bool {
		a, b := out.Events[i], out.Events[j]
		if n := a.On.Compare(b.On); n != 0 {
			return n < 0
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.Title < b.Title
	})
	return out
}

// All returns where the year of every card open on a day stands, in the
// order cards are listed.
func All(st sqlite.Storage, today date.Date) ([]Card, error) {
	var out []Card
	err := st.Transaction(func(tx sqlite.Storage) error {
		cards, err := card.NewStore(tx, time.Now).OpenCards(today)
		if err != nil {
			return err
		}
		current, err := credit.Current(tx, today)
		if err != nil {
			return err
		}
		rules, err := credit.Rules(tx)
		if err != nil {
			return err
		}
		byProduct := map[string][]credit.Rule{}
		for _, r := range rules {
			key := strings.ToLower(r.Product)
			byProduct[key] = append(byProduct[key], r)
		}
		out = make([]Card, 0, len(cards))
		for _, c := range cards {
			fees, err := reconcile.Fees(tx, c.ID)
			if err != nil {
				return err
			}
			var mine []credit.Rule
			if c.Product != "" {
				mine = byProduct[strings.ToLower(c.Product)]
			}
			out = append(out, Of(c, mine, current, fees, today))
		}
		return nil
	})
	return out, err
}
