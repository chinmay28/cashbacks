package notify

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/queue"
	"github.com/chinmay28/cashbacks/internal/testdb"
)

var (
	today  = date.New(2027, 1, 10) // a Sunday
	policy = Policy{Floor: money.Dollars(10), LeadDays: []int{7, 2}, DigestDay: time.Sunday, DigestHour: 9}
)

func item(ref string, atRisk money.Cents, safeByIn int) queue.Item {
	return queue.Item{Ref: ref, Kind: queue.KindOffer, Title: "Store " + ref, Action: "Use it", AtRisk: atRisk,
		Valued: true, SafeBy: today.AddDays(safeByIn), Deadline: today.AddDays(safeByIn + 2)}
}

func TestDue(t *testing.T) {
	unvalued := item("unvalued", 0, 0)
	unvalued.Valued = false
	ranked := queue.Rank([]queue.Item{
		item("far", 5000, 10),  // 11 days left: no lead reached
		item("week", 5000, 6),  // 7 days left: the 7-day lead
		item("soon", 5000, 1),  // 2 days left: the 2-day lead
		item("now", 5000, 0),   // 1 day left: the 2-day lead, once
		item("cheap", 999, 0),  // under the floor
		item("floor", 1000, 0), // exactly the floor alerts
		item("told", 5000, 1),  // already alerted at this lead
		item("told7", 5000, 1), // alerted at 7, not yet at 2
		unvalued,
	}, today)
	sent := map[string]bool{"told/2": true, "told7/7": true}
	got := map[string]int{}
	for _, a := range Due(ranked, policy, func(ref string, lead int) bool {
		return sent[ref+"/"+string(rune('0'+lead))]
	}) {
		if _, dup := got[a.Item.Ref]; dup {
			t.Errorf("%s alerts twice in one run", a.Item.Ref)
		}
		got[a.Item.Ref] = a.Lead
	}
	want := map[string]int{"week": 7, "soon": 2, "now": 2, "floor": 2, "told7": 2}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Due = %v, want %v", got, want)
	}
	if got := Covered(policy, 2); !reflect.DeepEqual(got, []int{7, 2}) {
		t.Errorf("Covered(2) = %v", got)
	}
	if got := Covered(policy, 7); !reflect.DeepEqual(got, []int{7}) {
		t.Errorf("Covered(7) = %v", got)
	}
}

func TestMessages(t *testing.T) {
	r := queue.Rank([]queue.Item{item("a", 1500, 2)}, today)[0]
	m := AlertMessage(Alert{Item: r, Lead: 7}, "http://dash")
	if m.Title != "$15.00 at risk: Store a" || m.Body != "Use it by 12 Jan (3 days). Ends 14 Jan." ||
		m.Priority != PriorityAlert || m.Link != "http://dash" {
		t.Errorf("alert = %+v", m)
	}
	r = queue.Rank([]queue.Item{item("a", 1500, 0)}, today)[0]
	if m := AlertMessage(Alert{Item: r}, ""); m.Body != "Use it today. Ends 12 Jan." {
		t.Errorf("alert due today = %q", m.Body)
	}

	stale := queue.Item{Ref: "capture_stale:c", Kind: queue.KindCaptureStale, Title: "stale"}
	ranked := queue.Rank([]queue.Item{item("a", 1500, 1), item("b", 2500, 3), item("later", 9900, 30), stale}, today)
	d := DigestMessage(DigestInput{Ranked: ranked, Top: 5, Stale: 1, OutsideCount: 3, OutsideTotal: 4500}, "")
	if d.Title != "$40.00 at risk this week in 2 items" || d.Priority != PriorityDigest {
		t.Errorf("digest title = %q", d.Title)
	}
	for _, want := range []string{"• $15.00 · 2 days · Store a", "• $99.00 · 31 days · Store later",
		"1 card to reopen", "3 other added offers expire this week, worth $45.00."} {
		if !strings.Contains(d.Body, want) {
			t.Errorf("digest body lacks %q:\n%s", want, d.Body)
		}
	}
	if strings.Contains(d.Body, "stale") {
		t.Errorf("the digest lists a stale card as an item:\n%s", d.Body)
	}
	if d := DigestMessage(DigestInput{Top: 5}, ""); d.Title != "Nothing at risk this week" || d.Body != "The queue is empty." {
		t.Errorf("empty digest = %+v", d)
	}
}

func TestDigestSlot(t *testing.T) {
	at := func(day, hour int) time.Time { return time.Date(2027, 1, day, hour, 30, 0, 0, time.UTC) }
	for _, c := range []struct {
		now  time.Time
		want int // day of January
	}{
		{at(10, 9), 10},  // Sunday, at the hour
		{at(10, 8), 3},   // Sunday, before the hour: last week's
		{at(13, 0), 10},  // Wednesday
		{at(16, 23), 10}, // Saturday night
		{at(17, 10), 17}, // next Sunday
	} {
		got := DigestSlot(policy, c.now)
		if got.Day() != c.want || got.Hour() != 9 || got.Weekday() != time.Sunday {
			t.Errorf("DigestSlot(%v) = %v, want January %d at 9", c.now, got, c.want)
		}
	}
}

type recorder struct {
	msgs []Message
	fail bool
}

func (r *recorder) Send(_ context.Context, m Message) error {
	if r.fail {
		return errors.New("push service down")
	}
	r.msgs = append(r.msgs, m)
	return nil
}

type items []queue.Item

func (i items) Items(context.Context, date.Date) ([]queue.Item, error) { return i, nil }

func TestDispatcher(t *testing.T) {
	rec := &recorder{}
	d := &Dispatcher{
		Queue:    items{item("a", 5000, 1), item("cheap", 500, 1)},
		Sent:     SentStore{DB: testdb.New(t)},
		Notifier: rec,
		Policy:   func() (Policy, error) { return policy, nil },
		Outside:  func(date.Date, int) (int, money.Cents, error) { return 2, 700, nil },
		Link:     "http://dash",
	}
	ctx := context.Background()
	now := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)

	// A push service that is down loses nothing: the alert goes out next run.
	rec.fail = true
	if n, err := d.Run(ctx, now); err == nil || n != 0 {
		t.Fatalf("Run with the transport down = %d, %v", n, err)
	}
	rec.fail = false
	n, err := d.Run(ctx, now)
	if err != nil || n != 2 {
		t.Fatalf("Run = %d, %v; want the alert and the digest", n, err)
	}
	if rec.msgs[0].Priority != PriorityAlert || !strings.Contains(rec.msgs[0].Title, "Store a") {
		t.Errorf("first push = %+v", rec.msgs[0])
	}
	if rec.msgs[1].Priority != PriorityDigest || !strings.Contains(rec.msgs[1].Body, "2 other added offers") {
		t.Errorf("second push = %+v", rec.msgs[1])
	}
	// Nothing repeats, that day or later in the week.
	for _, later := range []time.Duration{time.Minute, 24 * time.Hour, 6 * 24 * time.Hour} {
		if n, err := d.Run(ctx, now.Add(later)); n != 0 || err != nil {
			t.Errorf("Run %v later = %d, %v", later, n, err)
		}
	}
	// The next digest slot sends the next digest.
	if n, _ := d.Run(ctx, now.Add(7*24*time.Hour)); n != 1 {
		t.Errorf("Run a week later sent %d, want the digest", n)
	}
}

func TestNtfy(t *testing.T) {
	var got map[string]any
	var auth string
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		body, _ := io.ReadAll(r.Body)
		json.Unmarshal(body, &got)
		w.WriteHeader(status)
	}))
	defer srv.Close()

	n, err := ParseNtfy(srv.URL+"/cashbacks", "tk_example")
	if err != nil {
		t.Fatal(err)
	}
	m := Message{Title: "$15.00 at risk: Café", Body: "Use it today.", Priority: PriorityAlert, Link: "http://dash"}
	if err := n.Send(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if got["topic"] != "cashbacks" || got["title"] != m.Title || got["message"] != m.Body ||
		got["priority"] != float64(4) || got["click"] != "http://dash" || auth != "Bearer tk_example" {
		t.Errorf("published %v with auth %q", got, auth)
	}
	status = http.StatusForbidden
	if err := n.Send(context.Background(), m); err == nil {
		t.Error("a refused publish returned no error")
	}
	for _, bad := range []string{"", "ntfy.example.net/topic", "https://ntfy.example.net", "https://ntfy.example.net/a/b"} {
		if _, err := ParseNtfy(bad, ""); err == nil {
			t.Errorf("ParseNtfy(%q) succeeded", bad)
		}
	}
}
