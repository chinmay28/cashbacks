package dated

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/clock"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/queue"
	"github.com/chinmay28/cashbacks/internal/testdb"
)

var today = date.New(2027, 1, 10)

func TestStoreAndSource(t *testing.T) {
	db := testdb.New(t)
	c := clock.At(time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC))
	s := NewStore(db, c)
	crd, _ := card.NewStore(db, c.Now).Create(card.Card{Issuer: "chase", Nickname: "New", Last4: "1234"})

	bonus, err := s.Save(Item{Kind: BonusGoal, Card: crd.ID, Title: "Sign-up bonus", Value: 75000,
		Target: 400000, Progress: 150000, Deadline: date.New(2027, 3, 1), SafeDays: 10})
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := s.Save(Item{Kind: Certificate, Title: "Free night", Deadline: date.New(2027, 6, 30)})
	s.Save(Item{Kind: Rotation, Title: "Q2 groceries", Starts: date.New(2027, 4, 1), Deadline: date.New(2027, 6, 30)})
	s.Save(Item{Kind: Rotation, Title: "Q1 dining", Starts: date.New(2027, 1, 1), Deadline: date.New(2027, 3, 31), Value: 7500})

	for name, bad := range map[string]Item{
		"kind":     {Kind: "other", Title: "x", Deadline: today},
		"title":    {Kind: Rotation, Deadline: today},
		"deadline": {Kind: Rotation, Title: "x"},
		"negative": {Kind: Rotation, Title: "x", Deadline: today, Value: -1},
		"order":    {Kind: Rotation, Title: "x", Deadline: today, Starts: today.AddDays(1)},
	} {
		if _, err := s.Save(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.Save(Item{Kind: Rotation, Title: "x", Deadline: today, Card: "nope"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown card: %v", err)
	}

	items := func() map[string]queue.Item {
		got, err := Source{DB: db}.Items(context.Background(), today)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]queue.Item{}
		for _, it := range got {
			out[it.Title] = it
		}
		return out
	}
	got := items()
	if len(got) != 3 {
		t.Fatalf("items = %+v; the rotation that has not started stays out", got)
	}
	b := got["Sign-up bonus"]
	if b.Kind != queue.KindBonusGoal || b.Action != "Spend $2500.00 more" || b.AtRisk != 75000 || !b.Valued ||
		b.SafeBy != date.New(2027, 2, 19) || b.Card != crd.ID || b.Ref != "bonus_goal:"+bonus.ID {
		t.Errorf("bonus = %+v", b)
	}
	if c := got["Free night"]; c.Valued || c.Action != "Book it" || c.Kind != queue.KindCertificate {
		t.Errorf("certificate = %+v", c)
	}

	// A bonus goal that reached its target leaves the queue; so does a done item.
	bonus.Progress = 400000
	s.Save(bonus)
	s.SetDone(cert.ID, true)
	if got := items(); len(got) != 1 {
		t.Errorf("items = %+v, want only the open rotation", got)
	}
	s.SetDone(cert.ID, false)
	if got := items(); len(got) != 2 {
		t.Errorf("%d items after the check was taken back", len(got))
	}
	if err := s.SetDone("nope", true); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown item: %v", err)
	}
	s.Delete(cert.ID)
	if all, _ := s.List(); len(all) != 3 {
		t.Errorf("%d items after a delete, want 3", len(all))
	}
}

func TestFeeSource(t *testing.T) {
	db := testdb.New(t)
	cards := card.NewStore(db, time.Now)
	gold, _ := cards.Create(card.Card{Issuer: "amex", Nickname: "Gold", Last4: "1234",
		OpenedOn: date.New(2025, 3, 3), AnnualFee: money.Dollars(250)})
	cards.Create(card.Card{Issuer: "amex", Nickname: "No fee", Last4: "2222", OpenedOn: date.New(2025, 2, 1)})
	nodate, _ := cards.Create(card.Card{Issuer: "amex", Nickname: "No date", Last4: "3333", AnnualFee: 9500})

	src := FeeSource{DB: db}
	at := func(d date.Date) []queue.Item {
		got, err := src.Items(context.Background(), d)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := at(date.New(2027, 1, 1)); len(got) != 0 {
		t.Errorf("61 days before the fee: %+v", got)
	}
	got := at(date.New(2027, 1, 2))
	if len(got) != 1 {
		t.Fatalf("60 days before the fee: %+v", got)
	}
	it := got[0]
	if it.Kind != queue.KindFeeRenewal || it.AtRisk != 25000 || it.Deadline != date.New(2027, 3, 3) ||
		it.SafeBy != date.New(2027, 2, 24) || it.Ref != "fee_renewal:"+string(gold.ID)+":2027" ||
		it.Title != "Gold ···1234: $250.00 annual fee" {
		t.Errorf("item = %+v", it)
	}
	// On the fee date itself the item is about next year's fee, which is far off.
	if got := at(date.New(2027, 3, 3)); len(got) != 0 {
		t.Errorf("on the fee date: %+v", got)
	}
	// The statements know the fee date better than the anniversary does.
	src.Due = func(c card.Card, today date.Date) (date.Date, error) {
		if c.ID != gold.ID {
			t.Errorf("Due asked about %s", c.Nickname)
		}
		return date.New(2027, 3, 20), nil
	}
	if got := at(date.New(2027, 1, 2)); len(got) != 0 {
		t.Errorf("77 days before the day the statements give: %+v", got)
	}
	if got := at(date.New(2027, 1, 19)); len(got) != 1 || got[0].Deadline != date.New(2027, 3, 20) {
		t.Errorf("60 days before the day the statements give: %+v", got)
	}
	// A fee that was due and is not on a statement yet is not reviewed.
	if got := at(date.New(2027, 3, 21)); len(got) != 0 {
		t.Errorf("after the fee was due: %+v", got)
	}
	src.Due = nil
	// A card with no open date is dated by its first fee.
	cards.SetFeeRead(nodate.ID, date.New(2025, 2, 10), 9500)
	if got := at(date.New(2027, 2, 1)); len(got) != 2 || got[1].Card != nodate.ID || got[1].Deadline != date.New(2027, 2, 10) {
		t.Errorf("a card dated by its fee: %+v", got)
	}
	cards.SetFeeRead(nodate.ID, date.Date{}, 9500)

	src.Captured = func(c card.ID, start date.Date) (money.Cents, error) {
		if c != gold.ID || start != date.New(2026, 3, 3) {
			t.Errorf("Captured(%s, %v)", c, start)
		}
		return 31000, nil
	}
	if got := at(date.New(2027, 2, 28)); got[0].Title != "Gold ···1234: $250.00 annual fee, $310.00 captured this year" ||
		got[0].SafeBy != date.New(2027, 2, 28) {
		t.Errorf("item = %+v", got[0])
	}
}
