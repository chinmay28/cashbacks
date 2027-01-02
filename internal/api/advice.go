package api

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/chinmay28/cashbacks/internal/advise"
	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/merchant"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/notify"
	"github.com/chinmay28/cashbacks/internal/offer"
	"github.com/chinmay28/cashbacks/internal/settings"
	"github.com/chinmay28/cashbacks/internal/stack"
)

type cardView struct {
	ID       card.ID       `json:"id"`
	Nickname string        `json:"nickname"`
	Last4    string        `json:"last4"`
	Issuer   card.IssuerID `json:"issuer"`
}

type optionView struct {
	Card            cardView       `json:"card"`
	Return          money.Cents    `json:"return_cents"`
	ConfirmedReturn money.Cents    `json:"confirmed_return_cents"`
	Unconfirmed     bool           `json:"unconfirmed"`
	Layers          []advise.Layer `json:"layers"`
	Reasons         []string       `json:"reasons"`
}

type adviceOffer struct {
	ID           offer.ID     `json:"id"`
	Title        string       `json:"title"`
	CardNickname string       `json:"card_nickname"`
	CardLast4    string       `json:"card_last4"`
	Status       offer.Status `json:"status"`
	Expires      date.Date    `json:"expires"`
}

type adviceDeal struct {
	ID     string          `json:"id"`
	Kind   stack.LayerKind `json:"kind"`
	Source string          `json:"source"`
	Note   string          `json:"note"`
	Ends   date.Date       `json:"ends,omitzero"`
	URL    string          `json:"url"`
}

type advice struct {
	Merchant   *merchant.Merchant `json:"merchant"`
	Options    []optionView       `json:"options"`
	Offers     []adviceOffer      `json:"offers"`
	Deals      []adviceDeal       `json:"deals"`
	PortalLink string             `json:"portal_link"`
}

func (a *api) cardViews() (map[card.ID]cardView, error) {
	cards, err := a.Cards.Cards()
	out := make(map[card.ID]cardView, len(cards))
	for _, c := range cards {
		out[c.ID] = cardView{ID: c.ID, Nickname: c.Nickname, Last4: c.Last4, Issuer: c.Issuer}
	}
	return out, err
}

func optionViews(opts []advise.Option, cards map[card.ID]cardView) []optionView {
	out := make([]optionView, len(opts))
	for i, o := range opts {
		out[i] = optionView{Card: cards[o.Card], Return: o.Return, ConfirmedReturn: o.ConfirmedReturn,
			Unconfirmed: o.Unconfirmed, Layers: list(o.Layers), Reasons: list(o.Reasons)}
	}
	return out
}

// advise answers "which card here": for a merchant or a bare category, the
// cards ranked by what the purchase returns, with the offers and deals that
// apply.
func (a *api) advise(r *http.Request, m *merchant.Merchant, category string, amount money.Cents) (advice, error) {
	out := advice{Merchant: m, Offers: []adviceOffer{}, Deals: []adviceDeal{}}
	q := advise.Query{Category: category, Amount: amount}
	if m != nil {
		q.Merchant = m.ID
	}
	opts, err := a.Engine.Recommend(r.Context(), q)
	if err != nil {
		return out, err
	}
	cards, err := a.cardViews()
	if err != nil {
		return out, err
	}
	out.Options = optionViews(opts, cards)
	if m == nil {
		return out, nil
	}
	offers, err := a.Offers.List(r.Context(), offer.Filter{Merchant: m.ID, Archived: offer.ArchivedAny,
		Statuses: []offer.Status{offer.StatusAvailable, offer.StatusAdded}})
	if err != nil {
		return out, err
	}
	for _, o := range offers {
		c := cards[o.Card]
		out.Offers = append(out.Offers, adviceOffer{ID: o.ID, Title: o.Title, CardNickname: c.Nickname, CardLast4: c.Last4,
			Status: o.Status, Expires: o.Expires})
	}
	deals, err := a.Deals.Deals(m.ID)
	if err != nil {
		return out, err
	}
	today := a.today()
	for _, d := range deals {
		if !d.Ends.IsZero() && d.Ends.Before(today) {
			continue
		}
		out.Deals = append(out.Deals, adviceDeal{ID: d.ID, Kind: d.Kind, Source: d.Source, Note: d.Describe(), Ends: d.Ends, URL: d.URL})
	}
	cfg, err := settings.Load(a.DB)
	if err != nil {
		return out, err
	}
	if slug := merchant.Slug(m.Name); slug != "" && cfg.PortalLinkTemplate != "" {
		out.PortalLink = strings.ReplaceAll(cfg.PortalLinkTemplate, "{slug}", slug)
	}
	return out, nil
}

func (a *api) adviceRoutes() {
	// GET /advice?domain=<host> | ?merchant=<id> | ?category=<name>, with an
	// optional amount_cents.
	a.handle("GET /advice", func(r *http.Request) (any, error) {
		q := r.URL.Query()
		var amount money.Cents
		if s := q.Get("amount_cents"); s != "" {
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil || n < 0 {
				return nil, badRequest("amount_cents must be a whole number of cents")
			}
			amount = money.Cents(n)
		}
		var m *merchant.Merchant
		switch {
		case q.Get("merchant") != "":
			got, err := a.Merchants.Get(merchant.ID(q.Get("merchant")))
			if err != nil {
				return nil, err
			}
			m = &got
		case q.Get("domain") != "":
			got, ok, err := a.Merchants.ByDomain(q.Get("domain"))
			if err != nil {
				return nil, err
			}
			if ok {
				m = &got
			}
		case q.Get("category") == "":
			return nil, badRequest("give a domain, a merchant or a category")
		}
		category := q.Get("category")
		if m != nil && category == "" {
			category = m.Category
		}
		return a.advise(r, m, category, amount)
	})

	a.handle("GET /plan", func(r *http.Request) (any, error) {
		plan, err := a.Engine.Plan(r.Context(), a.today())
		if err != nil {
			return nil, err
		}
		cards, err := a.cardViews()
		if err != nil {
			return nil, err
		}
		type row struct {
			Purchase advise.Purchase `json:"purchase"`
			Best     *optionView     `json:"best"`
		}
		out := make([]row, len(plan))
		for i, p := range plan {
			out[i].Purchase = p.Purchase
			if p.Best != nil {
				out[i].Best = &optionViews([]advise.Option{*p.Best}, cards)[0]
			}
		}
		return out, nil
	})
	a.handle("POST /purchases", func(r *http.Request) (any, error) {
		p, err := decode[advise.Purchase](r)
		if err != nil {
			return nil, err
		}
		return a.Advice.AddPurchase(p)
	})
	// DELETE /purchases/{id} takes it off the plan; ?done=1 keeps it as
	// bought.
	a.handle("DELETE /purchases/{id}", func(r *http.Request) (any, error) {
		return nil, a.Advice.FinishPurchase(r.PathValue("id"), r.URL.Query().Get("done") != "1")
	})

	a.handle("GET /earn-rates", func(*http.Request) (any, error) { return listOf(a.Advice.EarnRates()) })
	a.handle("POST /earn-rates", func(r *http.Request) (any, error) {
		rate, err := decode[advise.EarnRate](r)
		if err != nil {
			return nil, err
		}
		return a.Advice.SaveEarnRate(rate)
	})
	a.handle("DELETE /earn-rates/{id}", func(r *http.Request) (any, error) {
		return nil, a.Advice.DeleteEarnRate(r.PathValue("id"))
	})
	a.handle("GET /earn-states", func(*http.Request) (any, error) { return listOf(a.Advice.EarnStates()) })
	a.handle("PUT /earn-rates/{id}/state", func(r *http.Request) (any, error) {
		body, err := decode[struct {
			Card      card.ID      `json:"card"`
			Activated *bool        `json:"activated"`
			CapSpent  *money.Cents `json:"cap_spent_cents"`
		}](r)
		if err != nil {
			return nil, err
		}
		return nil, a.Advice.SetEarnState(r.PathValue("id"), body.Card, body.Activated, body.CapSpent)
	})

	a.handle("GET /point-values", func(*http.Request) (any, error) { return listOf(a.Advice.PointValues()) })
	a.handle("PUT /point-values", func(r *http.Request) (any, error) {
		p, err := decode[advise.PointValue](r)
		if err != nil {
			return nil, err
		}
		return nil, a.Advice.SetPointValue(p)
	})
	a.handle("DELETE /point-values/{program}", func(r *http.Request) (any, error) {
		return nil, a.Advice.DeletePointValue(r.PathValue("program"))
	})

	a.handle("GET /deals", func(r *http.Request) (any, error) {
		return listOf(a.Deals.Deals(merchant.ID(r.URL.Query().Get("merchant"))))
	})
	a.handle("POST /deals", func(r *http.Request) (any, error) {
		body, err := decode[struct {
			stack.Deal
			// MerchantName may stand in for the merchant id; an unknown
			// name makes a new merchant.
			MerchantName string `json:"merchant_name"`
		}](r)
		if err != nil {
			return nil, err
		}
		if body.Merchant == "" && merchant.Normalize(body.MerchantName) != "" {
			m, err := a.Merchants.Resolve(r.Context(), merchant.Sighting{Name: body.MerchantName})
			if err != nil {
				return nil, err
			}
			body.Merchant = m.Merchant
		}
		return a.Deals.SaveDeal(body.Deal)
	})
	a.handle("DELETE /deals/{id}", func(r *http.Request) (any, error) {
		return nil, a.Deals.DeleteDeal(r.PathValue("id"))
	})
	a.handle("GET /layer-rules", func(*http.Request) (any, error) { return listOf(a.Deals.Rules()) })
	a.handle("POST /layer-rules", func(r *http.Request) (any, error) {
		rule, err := decode[stack.Rule](r)
		if err != nil {
			return nil, err
		}
		return a.Deals.SaveRule(rule)
	})
	a.handle("DELETE /layer-rules/{id}", func(r *http.Request) (any, error) {
		return nil, a.Deals.DeleteRule(r.PathValue("id"))
	})

	a.handle("GET /places", func(*http.Request) (any, error) { return listOf(a.Advice.Places()) })
	a.handle("POST /places", func(r *http.Request) (any, error) {
		p, err := decode[advise.Place](r)
		if err != nil {
			return nil, err
		}
		return a.Advice.AddPlace(p)
	})
	a.handle("DELETE /places/{id}", func(r *http.Request) (any, error) {
		return nil, a.Advice.DeletePlace(r.PathValue("id"))
	})

	// GET /places/{id}/advice is what the phone app asks when it notices,
	// on its own, that it has reached a saved place. The phone's position
	// never comes here: only which place. Nothing is pushed; the app shows
	// the answer itself.
	a.handle("GET /places/{id}/advice", func(r *http.Request) (any, error) {
		places, err := a.Advice.Places()
		if err != nil {
			return nil, err
		}
		for _, p := range places {
			if p.ID != r.PathValue("id") {
				continue
			}
			m, err := a.Merchants.Get(p.Merchant)
			if err != nil {
				return nil, err
			}
			adv, err := a.advise(r, &m, m.Category, 0)
			return map[string]any{"place": p, "advice": adv}, err
		}
		return nil, &apiError{http.StatusNotFound, "not_found", "no such place"}
	})

	// POST /location is what a phone automation calls on arriving
	// somewhere. At a saved place it answers with the best card and, once a
	// day per place, sends that as a notification. The position is used for
	// the lookup and is not stored.
	a.handle("POST /location", func(r *http.Request) (any, error) {
		body, err := decode[struct {
			Lat *float64 `json:"lat"`
			Lon *float64 `json:"lon"`
		}](r)
		if err != nil {
			return nil, err
		}
		if body.Lat == nil || body.Lon == nil || math.Abs(*body.Lat) > 90 || math.Abs(*body.Lon) > 180 {
			return nil, badRequest("lat and lon must be degrees")
		}
		place, ok, err := a.Advice.Nearest(int64(math.Round(*body.Lat*1e6)), int64(math.Round(*body.Lon*1e6)))
		if err != nil {
			return nil, err
		}
		out := map[string]any{"place": nil, "advice": nil, "notified": false}
		if !ok {
			return out, nil
		}
		m, err := a.Merchants.Get(place.Merchant)
		if err != nil {
			return nil, err
		}
		adv, err := a.advise(r, &m, m.Category, 0)
		if err != nil {
			return nil, err
		}
		out["place"], out["advice"] = place, adv
		if len(adv.Options) == 0 || a.Notifier == nil || a.Sent == nil {
			return out, nil
		}
		ref := fmt.Sprintf("arrive:%s:%s", place.ID, a.today())
		if seen, err := a.Sent.Seen(r.Context(), ref, 0); err != nil || seen {
			return out, err
		}
		best := adv.Options[0]
		msg := notify.Message{Title: m.Name + ": use " + best.Card.Nickname, Priority: notify.PriorityAlert, Link: a.Link,
			Body: strings.Join(best.Reasons, "; ")}
		if msg.Body == "" {
			msg.Body = "About " + best.Return.String() + " back per $100"
		}
		if err := a.Notifier.Send(r.Context(), msg); err != nil {
			// The answer is still good; the owner just is not told.
			a.Logger.Warn("arrival notification failed", "error", err)
			return out, nil
		}
		out["notified"] = true
		return out, a.Sent.Mark(r.Context(), ref, 0, a.Clock.Now())
	})
}
