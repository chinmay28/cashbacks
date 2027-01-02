package product

import (
	"strings"
	"testing"
)

func TestStandardParses(t *testing.T) {
	s := Standard()
	if len(s.Products) < 30 || s.AsOf == "" || len(s.Catalog) == 0 {
		t.Fatalf("standard set: %d products, as of %q, %d bytes of catalog", len(s.Products), s.AsOf, len(s.Catalog))
	}
	for _, p := range s.Products {
		if got, ok := s.Match(p.Issuer, p.Name); !ok || got.Name != p.Name {
			t.Errorf("%s does not match itself: %q %v", p.Name, got.Name, ok)
		}
	}
}

func TestMatch(t *testing.T) {
	s := Standard()
	for _, tc := range []struct{ issuer, text, want string }{
		{"chase", "Sapphire Reserve", "Chase Sapphire Reserve"},
		{"chase", "Chase sapphire reserve", "Chase Sapphire Reserve"},
		{"chase", "CHASE SAPPHIRE RESERVE® Visa Infinite Card", "Chase Sapphire Reserve"},
		{"chase", "Sapphire Preferred", "Chase Sapphire Preferred"},
		{"chase", "Freedom Unlimited", "Chase Freedom Unlimited"},
		{"chase", "Amazon Prime Visa", "Prime Visa"},
		{"amex", "Platinum Card®", "The Platinum Card"},
		{"amex", "American Express® Gold Card", "American Express Gold Card"},
		{"amex", "Blue Cash Preferred® Card", "Blue Cash Preferred"},
		{"amex", "Business Platinum Card®", "The Business Platinum Card"},
		{"usbank", "U.S. Bank Altitude® Go Visa Signature® Card", "U.S. Bank Altitude Go"},
		{"usbank", "Cash+ Visa Signature Card", "U.S. Bank Cash+"},
		{"bofa", "Customized Cash Rewards", "Bank of America Customized Cash Rewards"},
		{"bofa", "Premium Rewards Elite", "Bank of America Premium Rewards Elite"},
		{"capitalone", "Venture X", "Capital One Venture X"},
		{"capitalone", "VentureOne", "Capital One VentureOne"},
		{"paypal", "PayPal Cashback Mastercard®", "PayPal Cashback Mastercard"},
	} {
		got, ok := s.Match(tc.issuer, tc.text)
		if !ok || got.Name != tc.want {
			t.Errorf("Match(%s, %q) = %q, %v; want %q", tc.issuer, tc.text, got.Name, ok, tc.want)
		}
	}
}

func TestMatchRefusesANearMiss(t *testing.T) {
	s := Standard()
	for _, tc := range []struct{ issuer, text string }{
		{"amex", "Delta SkyMiles® Platinum Card"},  // another product with "Platinum" in it
		{"amex", "Hilton Honors Card"},             // not in the set
		{"chase", "Sapphire"},                      // could be either Sapphire
		{"chase", "Freedom"},                       // the old Freedom, not Unlimited or Flex
		{"amex", "Sapphire Reserve"},               // another bank's product
		{"chase", "chase ···0806"},                 // the name given to a card with no label
		{"chase", "Sapphire Reserve for Business"}, // a different product
		{"capitalone", "Venture One X"},            // not one product's words
		{"chase", ""},
	} {
		if got, ok := s.Match(tc.issuer, tc.text); ok {
			t.Errorf("Match(%s, %q) = %q; want no match", tc.issuer, tc.text, got.Name)
		}
	}
}

func TestMatchTakesTheFirstTextThatNamesAProduct(t *testing.T) {
	s := Standard()
	got, ok := s.Match("chase", "my travel card", "Sapphire Preferred", "Sapphire Reserve")
	if !ok || got.Name != "Chase Sapphire Preferred" {
		t.Fatalf("got %q, %v", got.Name, ok)
	}
}

func TestFind(t *testing.T) {
	p, ok := Standard().Find("Chase Sapphire Reserve")
	if !ok || p.AnnualFee != 79500 {
		t.Fatalf("got %+v, %v", p, ok)
	}
	if _, ok := Standard().Find("chase sapphire reserve"); ok {
		t.Fatal("Find is exact")
	}
}

func TestParseRefuses(t *testing.T) {
	for name, data := range map[string]string{
		"not JSON":       `{`,
		"no issuer":      `{"products":[{"name":"A Card One"}]}`,
		"only filler":    `{"products":[{"issuer":"x","name":"The Card"}]}`,
		"a shared alias": `{"products":[{"issuer":"x","name":"One","aliases":["Gold"]},{"issuer":"x","name":"Two","aliases":["gold card"]}]}`,
		"a negative fee": `{"products":[{"issuer":"x","name":"One","annual_fee_cents":-1}]}`,
	} {
		if _, err := Parse([]byte(data)); err == nil || !strings.HasPrefix(err.Error(), "product:") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := Parse([]byte(`{"products":[{"issuer":"x","name":"One","aliases":["Gold"]},{"issuer":"y","name":"Two","aliases":["Gold"]}]}`)); err != nil {
		t.Errorf("two issuers may share an alias: %v", err)
	}
}
