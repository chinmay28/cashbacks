// Package merchant gives every store one identity, however an issuer, a
// portal or a gift card seller spells its name.
//
// Merchants are the join between offers, stacking deals, the watchlist and
// card advice, so a merchant that resolves wrongly breaks all four.
package merchant

import "context"

// ID identifies a merchant.
type ID string

// Merchant is one store.
type Merchant struct {
	ID   ID
	Name string
	// Category is free text until earn rates arrive in phase 3.
	Category string
	// Domains are the store's site hosts, used for advice while shopping
	// online.
	Domains []string
	// Watch is true when the store is on the owner's watchlist. Offers and
	// deals at a watched store count as wanted.
	Watch bool
}

// Sighting is a merchant as some source names it.
type Sighting struct {
	Name string
	// Domain is the store's site host when the source gives one.
	Domain string
}

// Match is the answer to a Sighting.
type Match struct {
	Merchant ID
	// Created is true when nothing matched and a new, unconfirmed merchant
	// was made for the sighting.
	Created bool
}

// Resolver maps names to merchants.
type Resolver interface {
	// Resolve returns the merchant a sighting refers to. It makes a new,
	// unconfirmed merchant when nothing matches. The same sighting always
	// resolves to the same merchant.
	Resolve(ctx context.Context, s Sighting) (Match, error)
	// Merge folds the merchant from into the merchant into. Its names,
	// domains, offers and deals follow, and its watch flag is kept if
	// either was watched.
	Merge(ctx context.Context, from, into ID) error
}
