// Package product holds the standard set of card products that ships with
// the server, and matches the name a bank's page gives a card to one of
// them.
//
// The set is reference data written by hand: what each product is called,
// its annual fee, and a catalog of its credits and earn rates. It is right
// as of AsOf and goes stale; whatever is taken from it is the owner's to
// change afterwards.
//
// Contract of Match: it names a product only when the words of the text,
// with the bank's own name and filler such as "card" and "Visa" taken out,
// are exactly the words of one of the product's names. "Sapphire Reserve"
// is the Chase Sapphire Reserve; "Delta SkyMiles Platinum Card" is not the
// Platinum Card. A wrong product would bring a wrong fee and wrong credits,
// so a near miss is no match.
package product

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"unicode"
)

//go:embed standard.json
var standardJSON []byte

// Product is one card product.
type Product struct {
	// Issuer is the issuer's id, such as "chase".
	Issuer string `json:"issuer"`
	// Name is what the product is called everywhere in the catalog.
	Name string `json:"name"`
	// Aliases are other ways a bank's page writes it.
	Aliases []string `json:"aliases"`
	// AnnualFee is in cents. Zero is a card with no fee.
	AnnualFee int64 `json:"annual_fee_cents"`

	keys []string // Name and Aliases, as key() writes them
}

// Set is a list of products.
type Set struct {
	// AsOf is the day the list was last checked, as YYYY-MM-DD.
	AsOf     string    `json:"as_of"`
	Products []Product `json:"products"`
	// Catalog is the credits, earn rates and point values of the products,
	// in the format of package catalog.
	Catalog json.RawMessage `json:"catalog"`
}

// Standard returns the set built into the server.
var Standard = sync.OnceValue(func() Set {
	s, err := Parse(standardJSON)
	if err != nil {
		panic(err) // the file is part of the program; a test reads it
	}
	return s
})

// Parse reads a set and refuses one in which a name or an alias is empty or
// is claimed by two products of one issuer.
func Parse(data []byte) (Set, error) {
	var s Set
	if err := json.Unmarshal(data, &s); err != nil {
		return Set{}, fmt.Errorf("product: %w", err)
	}
	seen := map[string]string{}
	for i := range s.Products {
		p := &s.Products[i]
		if p.Issuer == "" || strings.TrimSpace(p.Name) == "" || p.AnnualFee < 0 {
			return Set{}, fmt.Errorf("product: entry %d needs an issuer, a name and a fee that is not negative", i)
		}
		for _, text := range append([]string{p.Name}, p.Aliases...) {
			k := key(text)
			if k == "" {
				return Set{}, fmt.Errorf("product: %s: %q has no word of its own", p.Name, text)
			}
			at := p.Issuer + "|" + k
			if other, ok := seen[at]; ok && other != p.Name {
				return Set{}, fmt.Errorf("product: %q is both %s and %s", text, other, p.Name)
			}
			seen[at] = p.Name
			p.keys = append(p.keys, k)
		}
	}
	return s, nil
}

// Banks' own names, taken out as whole phrases before anything else.
var bankPhrases = []string{"american express", "bank of america", "u s bank", "us bank", "capital one", "wells fargo"}

// Words that say nothing about which product a card is.
var filler = map[string]bool{
	"amex": true, "chase": true, "citi": true, "bofa": true, "usbank": true,
	"card": true, "credit": true, "visa": true, "mastercard": true,
	"signature": true, "infinite": true, "world": true, "the": true, "from": true, "account": true, "rewards": true,
}

// key reduces a card's name to the words that tell products apart, in
// order: lower case, marks and punctuation dropped, the bank's name and
// filler words removed.
func key(text string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(text) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '+':
			b.WriteRune(r)
		case r == '®' || r == '™' || r == '℠' || r == '\'' || r == '’':
			// dropped without a gap: "Dunkin'" and "Card®" stay one word
		default:
			b.WriteByte(' ')
		}
	}
	s := " " + strings.Join(strings.Fields(b.String()), " ") + " "
	for _, phrase := range bankPhrases {
		s = strings.ReplaceAll(s, " "+phrase+" ", " ")
	}
	var words []string
	for _, w := range strings.Fields(s) {
		if !filler[w] {
			words = append(words, w)
		}
	}
	return strings.Join(words, " ")
}

// Match returns the issuer's product that one of the texts names. The texts
// are tried in order and the first that names a product wins.
func (s Set) Match(issuer string, texts ...string) (Product, bool) {
	for _, text := range texts {
		k := key(text)
		if k == "" {
			continue
		}
		for _, p := range s.Products {
			if p.Issuer != issuer {
				continue
			}
			for _, pk := range p.keys {
				if pk == k {
					return p, true
				}
			}
		}
	}
	return Product{}, false
}

// Find returns the product with exactly this name.
func (s Set) Find(name string) (Product, bool) {
	for _, p := range s.Products {
		if p.Name == name {
			return p, true
		}
	}
	return Product{}, false
}
