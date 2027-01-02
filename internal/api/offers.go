package api

import (
	"net/http"
	"strings"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/merchant"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/offer"
	"github.com/chinmay28/cashbacks/internal/queue"
)

// queueItem is a ranked queue item on the wire.
type queueItem struct {
	Ref      string      `json:"ref"`
	Kind     queue.Kind  `json:"kind"`
	Title    string      `json:"title"`
	Action   string      `json:"action"`
	Note     string      `json:"note,omitempty"`
	Card     card.ID     `json:"card,omitempty"`
	Merchant merchant.ID `json:"merchant,omitempty"`
	AtRisk   money.Cents `json:"at_risk_cents"`
	Valued   bool        `json:"valued"`
	Deadline date.Date   `json:"deadline,omitzero"`
	SafeBy   date.Date   `json:"safe_by,omitzero"`
	DaysLeft int         `json:"days_left"`
}

func toQueueItem(r queue.Ranked) queueItem {
	return queueItem{Ref: r.Ref, Kind: r.Kind, Title: r.Title, Action: r.Action, Note: r.Note, Card: r.Card, Merchant: r.Merchant,
		AtRisk: r.AtRisk, Valued: r.Valued, Deadline: r.Deadline, SafeBy: r.SafeBy, DaysLeft: r.DaysLeft}
}

func (a *api) ranked(r *http.Request) ([]queue.Ranked, error) {
	today := a.today()
	items, err := a.Queue.Items(r.Context(), today)
	if err != nil {
		return nil, err
	}
	return queue.Rank(items, today), nil
}

// manualOffer is the body of POST /offers.
type manualOffer struct {
	Card         card.ID      `json:"card"`
	MerchantName string       `json:"merchant_name"`
	Title        string       `json:"title"`
	Terms        string       `json:"terms"`
	Reward       offer.Reward `json:"reward"`
	Expires      date.Date    `json:"expires"`
	Added        bool         `json:"added"`
}

func (a *api) offerRoutes() {
	a.handle("POST /captures", func(r *http.Request) (any, error) {
		c, err := decode[offer.Capture](r)
		if err != nil {
			return nil, err
		}
		return a.Offers.Ingest(r.Context(), c)
	})
	a.handle("POST /adds/reports", func(r *http.Request) (any, error) {
		body, err := decode[struct {
			Reports []offer.AddReport `json:"reports"`
		}](r)
		if err != nil {
			return nil, err
		}
		return nil, a.Offers.Report(r.Context(), body.Reports)
	})
	a.handle("GET /add-log", func(r *http.Request) (any, error) {
		limit, err := queryInt(r, "limit", 200)
		if err != nil {
			return nil, err
		}
		return listOf(a.Offers.AddLog(limit))
	})

	a.handle("GET /queue", func(r *http.Request) (any, error) {
		ranked, err := a.ranked(r)
		if err != nil {
			return nil, err
		}
		if days, err := queryInt(r, "days", 0); err != nil {
			return nil, err
		} else if days > 0 {
			ranked = queue.Horizon(ranked, days)
		}
		out := make([]queueItem, len(ranked))
		for i, it := range ranked {
			out[i] = toQueueItem(it)
		}
		return out, nil
	})
	a.handle("GET /summary", func(r *http.Request) (any, error) {
		ranked, err := a.ranked(r)
		if err != nil {
			return nil, err
		}
		week := queue.Horizon(ranked, 7)
		var atRisk money.Cents
		for _, it := range week {
			if it.Valued {
				atRisk += it.AtRisk
			}
		}
		stale := 0
		var next *queueItem
		for _, it := range ranked {
			if it.Kind == queue.KindCaptureStale {
				stale++
			} else if next == nil {
				v := toQueueItem(it)
				next = &v
			}
		}
		return map[string]any{"today": a.today(), "at_risk_week_cents": atRisk, "items_week": len(week),
			"queue_size": len(ranked), "stale_cards": stale, "next": next}, nil
	})

	a.handle("GET /offers", func(r *http.Request) (any, error) {
		q := r.URL.Query()
		f := offer.Filter{Card: card.ID(q.Get("card")), Merchant: merchant.ID(q.Get("merchant")),
			Category: q.Get("category"), Wanted: q.Get("wanted") == "1", Held: q.Get("held") == "1", Text: q.Get("q")}
		switch q.Get("archived") {
		case "1", "only":
			f.Archived = offer.ArchivedOnly
		case "any":
			f.Archived = offer.ArchivedAny
		}
		for _, s := range strings.Split(q.Get("status"), ",") {
			if s = strings.TrimSpace(s); s != "" {
				f.Statuses = append(f.Statuses, offer.Status(s))
			}
		}
		var err error
		if f.ExpiresBy, err = queryDate(r, "expires_by"); err != nil {
			return nil, err
		}
		return listOf(a.Offers.List(r.Context(), f))
	})
	a.handle("POST /offers", func(r *http.Request) (any, error) {
		m, err := decode[manualOffer](r)
		if err != nil {
			return nil, err
		}
		return a.Offers.AddManual(r.Context(), offer.Manual{Card: m.Card, MerchantName: m.MerchantName, Title: m.Title,
			Terms: m.Terms, Reward: m.Reward, Expires: m.Expires, Added: m.Added})
	})
	id := func(r *http.Request) offer.ID { return offer.ID(r.PathValue("id")) }
	a.handle("GET /offers/{id}/history", func(r *http.Request) (any, error) {
		if _, err := a.Offers.Get(id(r)); err != nil {
			return nil, err
		}
		return listOf(a.Offers.History(id(r)))
	})
	a.handle("POST /offers/{id}/used", func(r *http.Request) (any, error) {
		return nil, a.Offers.MarkUsed(r.Context(), id(r), a.Clock.Now())
	})
	a.handle("DELETE /offers/{id}/used", func(r *http.Request) (any, error) {
		return nil, a.Offers.UnmarkUsed(r.Context(), id(r))
	})
	a.handle("PUT /offers/{id}/star", func(r *http.Request) (any, error) {
		return nil, a.Offers.Star(r.Context(), id(r), true)
	})
	a.handle("DELETE /offers/{id}/star", func(r *http.Request) (any, error) {
		return nil, a.Offers.Star(r.Context(), id(r), false)
	})
	a.handle("PUT /offers/{id}/archive", func(r *http.Request) (any, error) {
		return nil, a.Offers.Archive(r.Context(), id(r), true)
	})
	a.handle("DELETE /offers/{id}/archive", func(r *http.Request) (any, error) {
		return nil, a.Offers.Archive(r.Context(), id(r), false)
	})
	a.handle("POST /offers/{id}/pick", func(r *http.Request) (any, error) {
		return nil, a.Offers.Pick(r.Context(), id(r))
	})
}
