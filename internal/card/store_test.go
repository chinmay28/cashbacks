package card

import (
	"errors"
	"testing"
	"time"

	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/testdb"
)

func store(t *testing.T) *Store {
	return NewStore(testdb.New(t), func() time.Time { return time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC) })
}

func TestIssuers(t *testing.T) {
	s := store(t)
	all, err := s.Issuers()
	if err != nil || len(all) != 10 {
		t.Fatalf("Issuers = %d, %v; want the ten seeded", len(all), err)
	}
	amex, _ := s.Issuer("amex")
	if !amex.AutoAdd || amex.OfferScope != ScopeOneCard || amex.StaleAfterDays != 7 || !amex.Captures {
		t.Errorf("amex starts as %+v; want adding on, one card only", amex)
	}
	if chase, _ := s.Issuer("chase"); !chase.AutoAdd || chase.OfferScope != ScopePerCard {
		t.Errorf("chase starts as %+v; want adding on, every card", chase)
	}
	if bofa, _ := s.Issuer("bofa"); bofa.AutoAdd || bofa.OfferScope != ScopePerCard {
		t.Errorf("bofa starts as %+v; want adding off: its list has no add control", bofa)
	}
	on, scope, days := true, ScopePerCard, 3
	got, err := s.UpdateIssuer("amex", IssuerPatch{AutoAdd: &on, OfferScope: &scope, StaleAfterDays: &days})
	if err != nil || !got.AutoAdd || got.OfferScope != ScopePerCard || got.StaleAfterDays != 3 {
		t.Errorf("UpdateIssuer = %+v, %v", got, err)
	}
	bad := OfferScope("some")
	if _, err := s.UpdateIssuer("amex", IssuerPatch{OfferScope: &bad}); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad scope: %v", err)
	}
	if _, err := s.UpdateIssuer("nope", IssuerPatch{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown issuer: %v", err)
	}

	citi, err := s.CreateIssuer("discover", "Discover")
	if err != nil || citi.Captures {
		t.Fatalf("CreateIssuer = %+v, %v; want a manual issuer", citi, err)
	}
	if _, err := s.UpdateIssuer("discover", IssuerPatch{AutoAdd: &on}); !errors.Is(err, ErrInvalid) {
		t.Errorf("auto add at a manual issuer: %v", err)
	}
	if _, err := s.CreateIssuer("discover", "Discover"); !errors.Is(err, ErrConflict) {
		t.Errorf("duplicate issuer: %v", err)
	}
	if _, err := s.CreateIssuer("Bad Id", "x"); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad id: %v", err)
	}
}

func TestCards(t *testing.T) {
	s := store(t)
	c, created, err := s.FindOrCreate("amex", "1234", "me", "Example Gold Card")
	if err != nil || !created || c.Nickname != "Example Gold Card" {
		t.Fatalf("FindOrCreate = %+v, %v, %v", c, created, err)
	}
	again, created, _ := s.FindOrCreate("amex", "1234", "me", "Another Label")
	if created || again.ID != c.ID || again.Nickname != "Example Gold Card" {
		t.Errorf("second FindOrCreate = %+v, %v; want the same card unchanged", again, created)
	}
	// The same digits under another owner are another card.
	other, created, _ := s.FindOrCreate("amex", "1234", "partner", "")
	if !created || other.ID == c.ID || other.Nickname == "" {
		t.Errorf("other owner = %+v, %v", other, created)
	}

	for _, bad := range []Card{
		{Issuer: "amex", Nickname: "x", Last4: "12345"},
		{Issuer: "amex", Nickname: "", Last4: "1111"},
		{Issuer: "amex", Nickname: "x", Last4: "1111", AnnualFee: -1},
	} {
		if _, err := s.Create(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("Create(%+v): %v", bad, err)
		}
	}
	if _, err := s.Create(Card{Issuer: "nope", Nickname: "x", Last4: "1111"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown issuer: %v", err)
	}
	if _, err := s.Create(Card{Issuer: "amex", Nickname: "x", Last4: "1234"}); !errors.Is(err, ErrConflict) {
		t.Errorf("duplicate card: %v", err)
	}

	opened, fee, product := date.New(2025, 3, 3), money.Dollars(250), "Example Gold Card"
	got, err := s.Update(c.ID, Patch{OpenedOn: &opened, AnnualFee: &fee, Product: &product})
	if err != nil || got.OpenedOn != opened || got.AnnualFee != fee || got.Product != product {
		t.Errorf("Update = %+v, %v", got, err)
	}

	// What a statement says about the fee is stored apart from what the
	// owner typed, and an edit leaves it alone.
	first := date.New(2025, 3, 20)
	if err := s.SetFeeRead(other.ID, first, 9500); err != nil {
		t.Fatal(err)
	}
	nick := "Partner's"
	read, _ := s.Update(other.ID, Patch{Nickname: &nick})
	if read.FeeFirstOn != first || read.AnnualFee != 9500 || read.YearAnchor() != first {
		t.Errorf("after SetFeeRead and an edit: %+v", read)
	}
	if got.YearAnchor() != opened {
		t.Errorf("YearAnchor = %v, want the open date", got.YearAnchor())
	}
	s.SetFeeRead(c.ID, first, fee)
	if both, _ := s.Card(c.ID); both.YearAnchor() != opened {
		t.Errorf("YearAnchor = %v; the open date the owner entered outranks the statement", both.YearAnchor())
	}
	if err := s.SetFeeRead("nope", first, 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown card: %v", err)
	}
	if err := s.SetFeeRead(c.ID, first, -1); !errors.Is(err, ErrInvalid) {
		t.Errorf("negative fee: %v", err)
	}

	owner := "partner"
	if _, err := s.Update(c.ID, Patch{Owner: &owner}); !errors.Is(err, ErrConflict) {
		t.Errorf("moving onto another owner's card: %v", err)
	}

	closed := date.New(2027, 1, 5)
	s.Update(other.ID, Patch{ClosedOn: &closed})
	open, _ := s.OpenCards(date.New(2027, 1, 10))
	if len(open) != 1 || open[0].ID != c.ID {
		t.Errorf("OpenCards = %+v, want only the open card", open)
	}
	if open, _ := s.OpenCards(date.New(2027, 1, 4)); len(open) != 2 {
		t.Errorf("before the close date %d cards are open, want 2", len(open))
	}
}

// A card's product is found from the name the bank's page gives it, with
// the product's fee, and the owner's own choice is never overridden.
func TestProductIsMatched(t *testing.T) {
	s := store(t)

	// A new card read from a page.
	c, created, err := s.FindOrCreate("chase", "0806", "me", "Sapphire Reserve")
	if err != nil || !created || c.Product != "Chase Sapphire Reserve" || c.ProductBy != ProductMatched || c.AnnualFee != 79500 {
		t.Fatalf("new card = %+v, %v, %v", c, created, err)
	}
	// Read again: nothing changes.
	again, created, err := s.FindOrCreate("chase", "0806", "me", "Sapphire Reserve")
	if err != nil || created || again != c {
		t.Fatalf("read again = %+v, %v, %v", again, created, err)
	}

	// A page that names no product leaves the card without one.
	plain, _, err := s.FindOrCreate("usbank", "1111", "me", "")
	if err != nil || plain.Product != "" || plain.ProductBy != "" || plain.AnnualFee != 0 {
		t.Fatalf("unnamed card = %+v, %v", plain, err)
	}
	// ...until a later reading does name it.
	named, _, err := s.FindOrCreate("usbank", "1111", "me", "Altitude® Go Visa Signature® Card")
	if err != nil || named.Product != "U.S. Bank Altitude Go" || named.ProductBy != ProductMatched {
		t.Fatalf("named later = %+v, %v", named, err)
	}

	// The owner's choice stands, whatever the page says afterwards.
	other := "Chase Sapphire Preferred"
	if _, err := s.Update(c.ID, Patch{Product: &other}); err != nil {
		t.Fatal(err)
	}
	kept, _, err := s.FindOrCreate("chase", "0806", "me", "Sapphire Reserve")
	if err != nil || kept.Product != other || kept.ProductBy != ProductOwner || kept.AnnualFee != 79500 {
		t.Fatalf("after the owner's choice = %+v, %v", kept, err)
	}

	// A fee the owner typed is kept when the product is matched.
	fee := money.Cents(55000)
	typed, err := s.Create(Card{Issuer: "amex", Last4: "2222", Nickname: "Platinum Card®", AnnualFee: fee})
	if err != nil {
		t.Fatal(err)
	}
	// A product typed loosely before there was a list, as it is stored
	// with nobody recorded as having chosen it.
	loose, err := s.Create(Card{Issuer: "chase", Last4: "3333", Nickname: "travel"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.Exec(`UPDATE cards SET product = 'Chase sapphire reserve' WHERE id = ?`, string(loose.ID)); err != nil {
		t.Fatal(err)
	}
	n, err := s.MatchAll()
	if err != nil || n != 1 {
		t.Fatalf("MatchAll = %d, %v; want the one unmatched card", n, err)
	}
	loose, _ = s.Card(loose.ID)
	if typed.Product != "The Platinum Card" || typed.AnnualFee != fee {
		t.Fatalf("typed fee = %+v", typed)
	}
	if loose.Product != "Chase Sapphire Reserve" || loose.AnnualFee != 79500 {
		t.Fatalf("loose product = %+v", loose)
	}
	if n, err := s.MatchAll(); err != nil || n != 0 {
		t.Fatalf("second MatchAll = %d, %v", n, err)
	}

	// Picking a standard product by hand brings its fee while none is known.
	gold := "American Express Gold Card"
	zero := money.Cents(0)
	hand, err := s.Create(Card{Issuer: "amex", Last4: "4444", Nickname: "everyday"})
	if err != nil {
		t.Fatal(err)
	}
	hand, err = s.Update(hand.ID, Patch{Product: &gold, AnnualFee: &zero})
	if err != nil || hand.AnnualFee != 32500 || hand.ProductBy != ProductOwner {
		t.Fatalf("picked by hand = %+v, %v", hand, err)
	}
}
