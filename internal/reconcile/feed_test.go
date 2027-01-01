package reconcile

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chinmay28/cashbacks/internal/date"
)

const feedBody = `{"errors":[],"accounts":[
 {"org":{"name":"Example Bank"},"id":"acct-1","name":"Gold Card (1234)","transactions":[
   {"id":"t1","posted":1799150400,"amount":"-60.00","description":"SAMPLE  CAFE"},
   {"id":"t2","posted":1799236800,"amount":"10.00","description":"OFFER CREDIT"},
   {"id":"t3","posted":0,"amount":"-1.00","description":"pending"}]},
 {"org":{"domain":"other.example"},"id":"acct-2","name":"Checking","transactions":[
   {"id":"t9","posted":1799150400,"amount":"-5.00","description":"x"}]}]}`

func TestSimpleFINAndSync(t *testing.T) {
	var gotAuth, gotQuery string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, _ := r.BasicAuth()
		gotAuth, gotQuery = user+":"+pass+" "+r.URL.Path, r.URL.RawQuery
		w.Write([]byte(feedBody))
	}))
	defer srv.Close()
	feed := SimpleFIN{AccessURL: strings.Replace(srv.URL, "https://", "https://demo:secret@", 1) + "/simplefin", Client: srv.Client()}

	r := newRig(t)
	since := date.New(2027, 1, 1)
	got, err := r.s.Sync(ctx, feed, since)
	if err != nil {
		t.Fatal(err)
	}
	if gotAuth != "demo:secret /simplefin/accounts" || gotQuery != "start-date=1798761600" {
		t.Fatalf("request = %q ? %q", gotAuth, gotQuery)
	}
	if got != (Synced{Accounts: 2, Unmapped: 1, Inserted: 2}) {
		t.Fatalf("sync = %+v", got)
	}
	txns, _ := r.s.Transactions(r.gold.ID, 10)
	if len(txns) != 2 || txns[1].Amount != 6000 || txns[1].Description != "SAMPLE CAFE" || txns[0].Amount != -1000 {
		t.Fatalf("transactions = %+v", txns)
	}
	// A second sync stores nothing twice.
	if got, _ := r.s.Sync(ctx, feed, since); got.Inserted != 0 {
		t.Fatalf("second sync = %+v", got)
	}
	// Mapping the other account brings its transactions in on the next sync.
	if err := r.s.MapAccount("acct-2", r.gold.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.s.Sync(ctx, feed, since); got.Inserted != 1 || got.Unmapped != 0 {
		t.Fatalf("third sync = %+v", got)
	}
	accounts, _ := r.s.FeedAccounts()
	if len(accounts) != 2 || accounts[0].Org != "Example Bank" || accounts[0].Card != r.gold.ID || accounts[1].Org != "other.example" {
		t.Fatalf("accounts = %+v", accounts)
	}
	if err := r.s.MapAccount("nope", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown account: %v", err)
	}
	if err := r.s.MapAccount("acct-2", "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown card: %v", err)
	}
}

func TestSimpleFINRefusesBadURL(t *testing.T) {
	for _, u := range []string{"", "http://a:b@host/x", "https://host/x"} {
		if _, err := (SimpleFIN{AccessURL: u}).Fetch(ctx, date.New(2027, 1, 1)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", u, err)
		}
	}
}
