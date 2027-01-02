package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chinmay28/cashbacks/internal/clock"
	"github.com/chinmay28/cashbacks/internal/notify"
	"github.com/chinmay28/cashbacks/internal/sqlite"
)

const token = "test-token-0123456789"

type recorder struct {
	mu   sync.Mutex
	sent []notify.Message
}

func (r *recorder) Send(_ context.Context, m notify.Message) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, m)
	return nil
}

type rig struct {
	t     *testing.T
	app   *App
	srv   *httptest.Server
	clock *clock.Fixed
	push  *recorder
}

// newRig starts the whole server over an empty database on Sunday 10
// January 2027, just after the golden capture was taken.
func newRig(t *testing.T) *rig {
	db, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	r := &rig{t: t, clock: clock.At(time.Date(2027, 1, 10, 18, 5, 0, 0, time.UTC)), push: &recorder{}}
	r.app, err = New(db, r.clock, Options{Token: token, Version: "test", Notifier: r.push, EmptyCatalog: true, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	r.srv = httptest.NewServer(r.app.Handler)
	t.Cleanup(r.srv.Close)
	return r
}

// call makes a request and returns the status and the raw body.
func (r *rig) call(method, path, auth string, body any) (int, []byte) {
	r.t.Helper()
	var in io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		in = strings.NewReader(b)
	case []byte:
		in = bytes.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			r.t.Fatal(err)
		}
		in = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, r.srv.URL+path, in)
	if err != nil {
		r.t.Fatal(err)
	}
	if auth != "" {
		req.Header.Set("Authorization", "Bearer "+auth)
	}
	resp, err := r.srv.Client().Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

// do makes an authorised API request, insists on the status, and decodes
// the answer into out when out is not nil.
func (r *rig) do(method, path string, body any, want int, out any) {
	r.t.Helper()
	status, raw := r.call(method, "/api/v1"+path, token, body)
	if status != want {
		r.t.Fatalf("%s %s = %d, want %d: %s", method, path, status, want, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			r.t.Fatalf("%s %s: %v in %s", method, path, err, raw)
		}
	}
}

type obj = map[string]any

func TestAuthAndErrors(t *testing.T) {
	r := newRig(t)
	if status, raw := r.call("GET", "/api/v1/health", "", nil); status != 200 || !strings.Contains(string(raw), `"ok":true`) {
		t.Fatalf("health = %d %s", status, raw)
	}
	for _, auth := range []string{"", "wrong", token + "x"} {
		status, raw := r.call("GET", "/api/v1/queue", auth, nil)
		if status != 401 || !strings.Contains(string(raw), `"code":"unauthorized"`) {
			t.Errorf("token %q: %d %s", auth, status, raw)
		}
	}
	var e struct {
		Error struct{ Code, Message string }
	}
	r.do("GET", "/nope", nil, 404, &e)
	if e.Error.Code != "not_found" {
		t.Errorf("unknown route: %+v", e)
	}
	r.do("POST", "/offers/nope/used", nil, 404, &e)
	r.do("POST", "/captures", "{", 400, &e)
	if e.Error.Code != "invalid" || e.Error.Message == "" {
		t.Errorf("bad body: %+v", e)
	}
	r.do("POST", "/captures", obj{"id": "x"}, 400, nil)
	r.do("PUT", "/settings", obj{"digest_hour": 99}, 400, nil)
	r.do("POST", "/feed/sync", nil, 409, nil)
	r.do("GET", "/advice", nil, 400, nil)

	// An empty list is [], never null.
	for _, path := range []string{"/queue", "/offers", "/cards", "/merchants", "/credits", "/credit-rules", "/dated",
		"/earn-rates", "/earn-states", "/point-values", "/deals", "/layer-rules", "/places", "/plan", "/transactions",
		"/expectations", "/value", "/add-log"} {
		if status, raw := r.call("GET", "/api/v1"+path, token, nil); status != 200 || strings.TrimSpace(string(raw)) != "[]" {
			t.Errorf("GET %s = %d %s, want []", path, status, raw)
		}
	}
}

func TestDashboardIsServed(t *testing.T) {
	r := newRig(t)
	for _, path := range []string{"/", "/offers", "/index.html"} {
		status, raw := r.call("GET", path, "", nil)
		if status != 200 || !strings.Contains(strings.ToLower(string(raw)), "<!doctype html>") {
			t.Errorf("GET %s = %d %.60s", path, status, raw)
		}
	}
	if status, _ := r.call("POST", "/", "", nil); status != 405 {
		t.Errorf("POST / = %d", status)
	}
}

// TestEndToEnd walks one owner through all four phases over HTTP.
func TestEndToEnd(t *testing.T) {
	r := newRig(t)
	golden, err := os.ReadFile("../offer/testdata/capture_gold.json")
	if err != nil {
		t.Fatal(err)
	}

	// Phase 1: a capture registers the card and its offers.
	var result struct {
		Duplicate bool
		New       int
		Plan      struct{ Add, Held, Sweep []any }
	}
	r.do("POST", "/captures", golden, 200, &result)
	if result.New != 3 || result.Duplicate || result.Plan.Add == nil {
		t.Fatalf("capture result = %+v", result)
	}
	r.do("POST", "/captures", golden, 200, &result)
	if !result.Duplicate {
		t.Fatal("the same capture was ingested twice")
	}
	var cards []obj
	r.do("GET", "/cards", nil, 200, &cards)
	if len(cards) != 1 || cards[0]["last4"] != "1234" {
		t.Fatalf("cards = %v", cards)
	}
	cardID := cards[0]["id"].(string)
	var offers []obj
	r.do("GET", "/offers?status=added", nil, 200, &offers)
	if len(offers) != 1 || offers[0]["merchant_name"] != "Sample Cafe" {
		t.Fatalf("added offers = %v", offers)
	}
	cafeOffer, cafe := offers[0]["id"].(string), offers[0]["merchant"].(string)
	r.do("PUT", "/offers/"+cafeOffer+"/star", nil, 204, nil)
	var queue []obj
	r.do("GET", "/queue", nil, 200, &queue)
	found := false
	for _, it := range queue {
		found = found || it["ref"] == "offer:"+cafeOffer
	}
	if !found {
		t.Fatalf("the starred offer is not queued: %v", queue)
	}
	var summary obj
	r.do("GET", "/summary", nil, 200, &summary)
	for _, key := range []string{"today", "at_risk_week_cents", "items_week", "queue_size", "stale_cards", "next"} {
		if _, ok := summary[key]; !ok {
			t.Errorf("summary lacks %q: %v", key, summary)
		}
	}
	if summary["today"] != "2027-01-10" || summary["next"] == nil {
		t.Errorf("summary = %v", summary)
	}

	// Phase 2: the catalog gives the card's product its credits.
	r.do("PATCH", "/cards/"+cardID, obj{"nickname": "Gold", "product": "Example Gold Card", "opened_on": "2025-03-03",
		"annual_fee_cents": 25000}, 200, nil)
	catalog, err := os.ReadFile("../../examples/catalog.example.json")
	if err != nil {
		t.Fatal(err)
	}
	r.do("POST", "/catalog", catalog, 200, nil)
	var credits []struct {
		Rule      struct{ ID, Name string }
		Remaining int `json:"remaining_cents"`
		State     string
	}
	r.do("GET", "/credits", nil, 200, &credits)
	if len(credits) != 2 {
		t.Fatalf("credits = %+v", credits)
	}
	var dining string
	for _, c := range credits {
		if c.Rule.Name == "Dining credit" {
			dining = c.Rule.ID
		}
	}
	r.do("POST", "/credits/uses", obj{"rule": dining, "card": cardID, "amount_cents": 1000}, 200, nil)
	r.do("GET", "/credits", nil, 200, &credits)
	for _, c := range credits {
		if c.Rule.ID == dining && (c.State != "used" || c.Remaining != 0) {
			t.Errorf("dining credit after use = %+v", c)
		}
	}

	// Phase 3: which card at the cafe, asked the way the extension asks.
	// The capture already said the cafe is dining.
	var merchants []obj
	r.do("GET", "/merchants", nil, 200, &merchants)
	for _, m := range merchants {
		if m["id"] == cafe && m["category"] != "dining" {
			t.Errorf("the cafe's category = %v", m["category"])
		}
	}
	r.do("PATCH", "/merchants/"+cafe, obj{"domains": []string{"samplecafe.example"}}, 200, nil)
	var advice struct {
		Merchant *struct{ Name string }
		Options  []struct {
			Card   struct{ Nickname, Last4 string }
			Return int `json:"return_cents"`
			Layers []obj
		}
		Offers     []obj
		Deals      []obj
		PortalLink string `json:"portal_link"`
	}
	r.do("GET", "/advice?domain=www.samplecafe.example&amount_cents=5000", nil, 200, &advice)
	if advice.Merchant == nil || advice.Merchant.Name != "Sample Cafe" || len(advice.Options) != 1 || len(advice.Offers) != 1 {
		t.Fatalf("advice = %+v", advice)
	}
	// 4x points at 1.5 cents on $50 is $3.00, and the 10% offer adds $5.00.
	if o := advice.Options[0]; o.Card.Nickname != "Gold" || o.Return != 800 || len(o.Layers) != 2 {
		t.Errorf("best option = %+v", o)
	}
	if !strings.HasSuffix(advice.PortalLink, "/sample-cafe/") {
		t.Errorf("portal link = %q", advice.PortalLink)
	}
	r.do("GET", "/advice?domain=unknown.example", nil, 200, &advice)
	if advice.Merchant != nil || advice.Offers == nil || advice.Deals == nil {
		t.Errorf("advice for an unknown site = %+v", advice)
	}
	r.do("POST", "/purchases", obj{"merchant": cafe, "amount_cents": 5000, "note": "lunch"}, 200, nil)
	var plan []struct{ Best *obj }
	r.do("GET", "/plan", nil, 200, &plan)
	if len(plan) != 1 || plan[0].Best == nil {
		t.Fatalf("plan = %+v", plan)
	}

	// Arriving at the cafe notifies once a day.
	r.do("POST", "/places", obj{"merchant": cafe, "label": "Cafe downtown", "lat_e6": 47600000, "lon_e6": -122330000,
		"radius_m": 150}, 200, nil)
	var places []struct{ ID string }
	r.do("GET", "/places", nil, 200, &places)
	var atPlace struct {
		Place  struct{ Label string }
		Advice struct {
			Merchant struct{ Name string }
			Options  []struct {
				Card struct{ Nickname string }
			}
		}
	}
	r.do("GET", "/places/"+places[0].ID+"/advice", nil, 200, &atPlace)
	if atPlace.Place.Label != "Cafe downtown" || atPlace.Advice.Merchant.Name != "Sample Cafe" ||
		len(atPlace.Advice.Options) != 1 || atPlace.Advice.Options[0].Card.Nickname != "Gold" || len(r.push.sent) != 0 {
		t.Fatalf("advice at a place = %+v, pushes = %d", atPlace, len(r.push.sent))
	}
	r.do("GET", "/places/nope/advice", nil, 404, nil)
	var arrived struct {
		Place    *obj
		Notified bool
	}
	r.do("POST", "/location", obj{"lat": 47.6001, "lon": -122.3301}, 200, &arrived)
	if arrived.Place == nil || !arrived.Notified {
		t.Fatalf("arrival = %+v", arrived)
	}
	r.do("POST", "/location", obj{"lat": 47.6001, "lon": -122.3301}, 200, &arrived)
	if arrived.Notified || len(r.push.sent) != 1 || !strings.Contains(r.push.sent[0].Title, "Gold") {
		t.Fatalf("second arrival = %+v, pushes = %+v", arrived, r.push.sent)
	}
	r.do("POST", "/location", obj{"lat": 10.0, "lon": 10.0}, 200, &arrived)
	r.do("POST", "/location", obj{"lat": 100.0, "lon": 10.0}, 400, nil)

	// Phase 4: the statement shows the cafe charge and the dining credit.
	csv := "Date,Description,Amount\n2027-01-11,SAMPLE CAFE 12,60.00\n2027-01-12,TRAVEL,5.00\n2027-01-13,DINING CREDIT,-10.00\n"
	var imported struct {
		Imported   struct{ Rows, Inserted int }
		Reconciled struct {
			MarkedUsed int `json:"marked_used"`
			Matched    int
		}
	}
	r.do("POST", "/transactions/import?card="+cardID, csv, 200, &imported)
	if imported.Imported.Inserted != 3 || imported.Reconciled.MarkedUsed != 1 || imported.Reconciled.Matched != 1 {
		t.Fatalf("import = %+v", imported)
	}
	r.do("POST", "/transactions/import?card="+cardID, csv, 200, &imported)
	if imported.Imported.Inserted != 0 {
		t.Fatalf("second import = %+v", imported)
	}
	r.do("GET", "/offers?status=used", nil, 200, &offers)
	if len(offers) != 1 || offers[0]["id"] != cafeOffer {
		t.Fatalf("used offers = %v", offers)
	}
	var open []obj
	r.do("GET", "/expectations?status=open", nil, 200, &open)
	if len(open) != 1 || open[0]["ref"] != "offer:"+cafeOffer {
		t.Fatalf("open expectations = %v", open)
	}
	var value []struct {
		Years []struct {
			Confirmed int `json:"confirmed_cents"`
			Fee       int `json:"fee_cents"`
			Net       int `json:"net_cents"`
		}
	}
	r.do("GET", "/value", nil, 200, &value)
	if len(value) != 1 || len(value[0].Years) == 0 || value[0].Years[0].Confirmed != 1000 || value[0].Years[0].Net != -24000 {
		t.Fatalf("value = %+v", value)
	}

	// Settings change one field at a time.
	var cfg struct {
		Floor int   `json:"floor_cents"`
		Leads []int `json:"lead_days"`
	}
	r.do("PUT", "/settings", obj{"floor_cents": 500}, 200, nil)
	r.do("GET", "/settings", nil, 200, &cfg)
	if cfg.Floor != 500 || len(cfg.Leads) != 2 {
		t.Fatalf("settings = %+v", cfg)
	}

	// The catalog comes back out with what went in.
	var out struct {
		CreditRules []obj `json:"credit_rules"`
		Deals       []obj
	}
	r.do("GET", "/catalog", nil, 200, &out)
	if len(out.CreditRules) != 2 || len(out.Deals) != 2 {
		t.Fatalf("catalog = %+v", out)
	}
}

func TestTick(t *testing.T) {
	r := newRig(t)
	golden, _ := os.ReadFile("../offer/testdata/capture_gold.json")
	r.do("POST", "/captures", golden, 200, nil)
	backups := 0
	r.app.opts.Backup = func() error { backups++; return nil }

	// Sunday evening: the digest of that morning has not gone out yet.
	r.app.Tick(context.Background())
	r.app.Tick(context.Background())
	if len(r.push.sent) != 1 || r.push.sent[0].Priority != notify.PriorityDigest || backups != 1 {
		t.Fatalf("pushes = %+v, backups = %d", r.push.sent, backups)
	}
	// Past an offer's expiry, the daily job expires it.
	r.clock.Set(time.Date(2027, 2, 16, 8, 0, 0, 0, time.UTC))
	r.app.Tick(context.Background())
	var live []obj
	r.do("GET", "/offers?status=available,added", nil, 200, &live)
	if len(live) != 0 || backups != 2 {
		t.Fatalf("live offers = %v, backups = %d", live, backups)
	}
}

func TestNewNeedsAToken(t *testing.T) {
	db, _ := sqlite.Open(":memory:")
	defer db.Close()
	if _, err := New(db, clock.At(time.Now()), Options{}); err == nil {
		t.Fatal("a server with no token was built")
	}
}

// A statement alone tells the card's year: when its fee hit and is due
// again, and that the travel credit was used and when it renews.
func TestStatementsTellTheYear(t *testing.T) {
	r := newRig(t)
	var c obj
	r.do("POST", "/cards", obj{"issuer": "chase", "nickname": "Travel card", "last4": "4321", "product": "Example Travel Card"}, 200, &c)
	cardID := c["id"].(string)
	r.do("POST", "/credit-rules", obj{"product": "Example Travel Card", "name": "Travel credit", "amount_cents": 30000,
		"cycle": "annual", "basis": "anniversary", "statement_text": "travel credit"}, 200, nil)

	type yearCard struct {
		Card  obj
		Start string
		End   string
		Basis string
		Fee   struct {
			Amount int `json:"amount_cents"`
			Posted *struct {
				PostedOn string `json:"posted_on"`
			}
			Due      string
			DueBasis string `json:"due_basis"`
		}
		Credits []struct {
			Rule    obj
			Current *struct {
				Used      int `json:"used_cents"`
				Remaining int `json:"remaining_cents"`
				State     string
			}
			Renews string
		}
		Events []struct {
			On, Kind, Title string
			Amount          int `json:"amount_cents"`
		}
	}
	var years []yearCard
	r.do("GET", "/years", nil, 200, &years)
	if len(years) != 1 || years[0].Basis != "calendar" || years[0].Credits[0].Current != nil || years[0].Fee.Due != "" {
		t.Fatalf("before any statement: %+v", years)
	}

	csv := "Posted Date,Description,Amount\n" +
		"08/14/2026,ANNUAL MEMBERSHIP FEE,395.00\n" +
		"09/02/2026,SAMPLE AIR,212.40\n" +
		"09/04/2026,TRAVEL CREDIT $300/YEAR,-212.40\n" +
		"11/20/2026,SAMPLE HOTEL,150.00\n" +
		"11/22/2026,TRAVEL CREDIT $300/YEAR,-87.60\n"
	var imported struct {
		Reconciled struct {
			FeesRead    int `json:"fees_read"`
			CreditsRead int `json:"credits_read"`
		}
	}
	r.do("POST", "/transactions/import?card="+cardID, csv, 200, &imported)
	if imported.Reconciled.FeesRead != 1 || imported.Reconciled.CreditsRead != 2 {
		t.Fatalf("import = %+v", imported)
	}

	r.do("GET", "/years", nil, 200, &years)
	y := years[0]
	if y.Start != "2026-08-14" || y.End != "2027-08-13" || y.Basis != "fee" || y.Card["annual_fee_cents"] != float64(39500) {
		t.Errorf("year = %+v", y)
	}
	if y.Fee.Posted == nil || y.Fee.Posted.PostedOn != "2026-08-14" || y.Fee.Due != "2027-08-14" || y.Fee.DueBasis != "posted" || y.Fee.Amount != 39500 {
		t.Errorf("fee = %+v", y.Fee)
	}
	if len(y.Credits) != 1 || y.Credits[0].Current == nil || y.Credits[0].Current.State != "used" ||
		y.Credits[0].Current.Used != 30000 || y.Credits[0].Renews != "2027-08-14" {
		t.Errorf("credits = %+v", y.Credits)
	}
	if len(y.Events) != 3 || y.Events[0].Kind != "credit_renews" || y.Events[0].On != "2027-08-14" {
		t.Errorf("events = %+v", y.Events)
	}
	// The used credit is out of the queue, and counts as confirmed value.
	var queue []obj
	r.do("GET", "/queue", nil, 200, &queue)
	for _, it := range queue {
		if it["kind"] == "credit" {
			t.Errorf("a used credit is queued: %v", it)
		}
	}
	var value []struct {
		Years []struct {
			Start     string
			Confirmed int `json:"confirmed_cents"`
		}
	}
	r.do("GET", "/value", nil, 200, &value)
	if len(value) != 1 || value[0].Years[0].Start != "2026-08-14" || value[0].Years[0].Confirmed != 30000 {
		t.Errorf("value = %+v", value)
	}

	// An open date the owner enters outranks the fee's day, and what was
	// used stays used in the window that now holds it.
	r.do("PATCH", "/cards/"+cardID, obj{"opened_on": "2024-08-01"}, 200, &c)
	if c["fee_first_on"] != "2026-08-14" {
		t.Errorf("card after an edit = %v", c)
	}
	r.do("GET", "/years", nil, 200, &years)
	if y := years[0]; y.Basis != "opened" || y.Start != "2026-08-01" || y.Credits[0].Renews != "2027-08-01" || y.Fee.Due != "2027-08-14" ||
		y.Credits[0].Current == nil || y.Credits[0].Current.State != "used" {
		t.Errorf("year from the open date = %+v", y)
	}

	// Sixty days before the fee is due, its review is in the queue.
	r.clock.Set(time.Date(2027, 6, 20, 9, 0, 0, 0, time.UTC))
	r.do("GET", "/queue", nil, 200, &queue)
	found := false
	for _, it := range queue {
		if it["kind"] == "fee_renewal" {
			found = it["deadline"] == "2027-08-14"
		}
	}
	if !found {
		t.Errorf("no fee review for 14 August in %v", queue)
	}

	// The fee texts are a setting.
	var cfg struct {
		FeeTexts []string `json:"fee_texts"`
	}
	r.do("GET", "/settings", nil, 200, &cfg)
	if len(cfg.FeeTexts) != 3 {
		t.Errorf("fee texts = %v", cfg.FeeTexts)
	}
}
