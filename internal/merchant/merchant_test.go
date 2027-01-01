package merchant

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/chinmay28/cashbacks/internal/testdb"
)

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"Macy's":              "macys",
		"MACYS":               "macys",
		"Macy’s":              "macys",
		"  Example   Store ":  "example store",
		"Example-Store, Inc.": "example store inc",
		"AT&T":                "at t",
		"Café Olé":            "café olé",
		"7-Eleven #1234":      "7 eleven 1234",
		"---":                 "",
		"":                    "",
	}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeDomain(t *testing.T) {
	cases := map[string]string{
		"WWW.Example.com":      "example.com",
		"shop.example.com:443": "shop.example.com",
		"example.com.":         "example.com",
		" example.com ":        "example.com",
	}
	for in, want := range cases {
		if got := NormalizeDomain(in); got != want {
			t.Errorf("NormalizeDomain(%q) = %q, want %q", in, got, want)
		}
	}
	if got := Slug("Example Store's Outlet"); got != "example-stores-outlet" {
		t.Errorf("Slug = %q", got)
	}
}

func store(t *testing.T) *Store {
	return NewStore(testdb.New(t), func() time.Time { return time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC) })
}

func TestResolve(t *testing.T) {
	s := store(t)
	ctx := context.Background()
	a, err := s.Resolve(ctx, Sighting{Name: "Example Store"})
	if err != nil || !a.Created {
		t.Fatalf("first sighting: %+v, %v", a, err)
	}
	// The same sighting, and another spelling of it, resolve to the same merchant.
	for _, name := range []string{"Example Store", "EXAMPLE  STORE", "example-store"} {
		b, err := s.Resolve(ctx, Sighting{Name: name})
		if err != nil || b.Created || b.Merchant != a.Merchant {
			t.Errorf("Resolve(%q) = %+v, %v", name, b, err)
		}
	}
	// A domain is learned from a sighting and then resolves alone, under a new name too.
	s.Resolve(ctx, Sighting{Name: "Example Store", Domain: "www.example.com"})
	c, _ := s.Resolve(ctx, Sighting{Name: "Example Online", Domain: "example.com"})
	if c.Created || c.Merchant != a.Merchant {
		t.Errorf("resolve by domain = %+v", c)
	}
	d, _ := s.Resolve(ctx, Sighting{Name: "example online"})
	if d.Merchant != a.Merchant {
		t.Error("the new spelling was not learned")
	}
	m, ok, err := s.ByDomain("shop.example.com")
	if err != nil || !ok || m.ID != a.Merchant {
		t.Errorf("ByDomain(subdomain) = %+v, %v, %v", m, ok, err)
	}
	if _, ok, _ := s.ByDomain("other.com"); ok {
		t.Error("ByDomain matched an unknown host")
	}
	if _, err := s.Resolve(ctx, Sighting{Name: "!!"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("empty sighting: %v", err)
	}
	m, _ = s.Get(a.Merchant)
	if m.Confirmed || m.Watch || m.Name != "Example Store" {
		t.Errorf("new merchant = %+v, want unconfirmed and unwatched", m)
	}
}

func TestUpdateAndMerge(t *testing.T) {
	s := store(t)
	ctx := context.Background()
	a, _ := s.Resolve(ctx, Sighting{Name: "Example Store"})
	b, _ := s.Resolve(ctx, Sighting{Name: "Example Store Outlet", Domain: "outlet.example.com"})

	yes, cat, name := true, " Dining ", "Example"
	m, err := s.Update(b.Merchant, Patch{Watch: &yes, Category: &cat})
	if err != nil || !m.Watch || !m.Confirmed || m.Category != "dining" {
		t.Fatalf("Update = %+v, %v", m, err)
	}
	if _, err := s.Update(a.Merchant, Patch{Name: &name}); err != nil {
		t.Fatal(err)
	}
	taken := "example store outlet"
	if _, err := s.Update(a.Merchant, Patch{Name: &taken}); !errors.Is(err, ErrInvalid) {
		t.Errorf("renaming onto another merchant: %v", err)
	}
	doms := []string{"WWW.example.com", "outlet.example.com"}
	if _, err := s.Update(a.Merchant, Patch{Domains: &doms}); !errors.Is(err, ErrInvalid) {
		t.Errorf("taking another merchant's domain: %v", err)
	}

	if err := s.Merge(ctx, b.Merchant, a.Merchant); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(b.Merchant); !errors.Is(err, ErrNotFound) {
		t.Errorf("merged merchant still there: %v", err)
	}
	m, _ = s.Get(a.Merchant)
	if !m.Watch || !reflect.DeepEqual(m.Domains, []string{"outlet.example.com"}) {
		t.Errorf("after merge = %+v, want the watch flag and the domain carried over", m)
	}
	for _, spelling := range []string{"Example Store Outlet", "Example Store", "Example"} {
		got, _ := s.Resolve(ctx, Sighting{Name: spelling})
		if got.Merchant != a.Merchant {
			t.Errorf("%q no longer resolves to the merged merchant", spelling)
		}
	}
	if err := s.Merge(ctx, a.Merchant, a.Merchant); !errors.Is(err, ErrInvalid) {
		t.Errorf("self merge: %v", err)
	}
	list, _ := s.List()
	if len(list) != 1 {
		t.Errorf("List holds %d merchants, want 1", len(list))
	}
}
