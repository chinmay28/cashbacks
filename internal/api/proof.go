package api

import (
	"net/http"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/reconcile"
	"github.com/chinmay28/cashbacks/internal/year"
)

// feedDays is how far back a feed sync asks. Imports are idempotent, so
// overlap costs nothing and covers a missed night.
const feedDays = 45

// proofRoutes are phase 4: transactions in, expectations matched, and what
// each card returned against its fee.
func (a *api) proofRoutes() {
	// POST /transactions/import?card=<id>[&sign=charges_positive|
	// charges_negative] takes the issuer's CSV export as the body.
	a.handle("POST /transactions/import", func(r *http.Request) (any, error) {
		q := r.URL.Query()
		rows, err := reconcile.ParseCSV(r.Body, reconcile.Sign(q.Get("sign")))
		if err != nil {
			return nil, err
		}
		res, err := a.Reconcile.Import(card.ID(q.Get("card")), rows, "csv")
		if err != nil {
			return nil, err
		}
		rep, err := a.Reconcile.Reconcile()
		return map[string]any{"imported": res, "reconciled": rep}, err
	})
	// POST /transactions/readings takes the posted transactions the
	// extension read from one card's activity page.
	a.handle("POST /transactions/readings", func(r *http.Request) (any, error) {
		rd, err := decode[reconcile.Reading](r)
		if err != nil {
			return nil, err
		}
		res, err := a.Reconcile.ImportReading(rd)
		if err != nil {
			return nil, err
		}
		rep, err := a.Reconcile.Reconcile()
		return map[string]any{"imported": res, "reconciled": rep}, err
	})
	// GET /transactions/export?from=YYYY-MM-DD&to=YYYY-MM-DD returns the
	// transactions that posted in those days, for another program to take:
	// CountRoster pulls from here when its owner asks. Each item is an item
	// of CountRoster's own import. Nothing is ever sent from this side.
	a.handle("GET /transactions/export", func(r *http.Request) (any, error) {
		from, err := queryDate(r, "from")
		if err != nil {
			return nil, err
		}
		to, err := queryDate(r, "to")
		if err != nil {
			return nil, err
		}
		txns, err := a.Reconcile.Export(from, to)
		if err != nil {
			return nil, err
		}
		return map[string]any{"from": from, "to": to, "transactions": txns}, nil
	})
	a.handle("GET /transactions", func(r *http.Request) (any, error) {
		limit, err := queryInt(r, "limit", 200)
		if err != nil {
			return nil, err
		}
		return listOf(a.Reconcile.Transactions(card.ID(r.URL.Query().Get("card")), limit))
	})

	a.handle("GET /feed", func(*http.Request) (any, error) {
		accounts, err := a.Reconcile.FeedAccounts()
		return map[string]any{"configured": a.Feed != nil, "accounts": list(accounts)}, err
	})
	a.handle("POST /feed/sync", func(r *http.Request) (any, error) {
		if a.Feed == nil {
			return nil, &apiError{http.StatusConflict, "no_feed", "no transaction feed is set up on the server"}
		}
		res, err := a.Reconcile.Sync(r.Context(), a.Feed, a.today().AddDays(-feedDays))
		if err != nil {
			a.Logger.Error("feed sync failed", "error", err)
			return nil, &apiError{http.StatusBadGateway, "feed_failed", "the transaction feed could not be read; see the server log"}
		}
		rep, err := a.Reconcile.Reconcile()
		return map[string]any{"synced": res, "reconciled": rep}, err
	})
	a.handle("PUT /feed/accounts/{id}", func(r *http.Request) (any, error) {
		body, err := decode[struct {
			Card card.ID `json:"card"`
		}](r)
		if err != nil {
			return nil, err
		}
		return nil, a.Reconcile.MapAccount(r.PathValue("id"), body.Card)
	})

	a.handle("POST /reconcile", func(*http.Request) (any, error) { return a.Reconcile.Reconcile() })
	a.handle("GET /expectations", func(r *http.Request) (any, error) {
		return listOf(a.Reconcile.Expectations(reconcile.Status(r.URL.Query().Get("status"))))
	})
	// POST /expectations/{id}/resolve settles one by hand: status
	// "matched" with a txn, "dismissed", or "open" to undo.
	a.handle("POST /expectations/{id}/resolve", func(r *http.Request) (any, error) {
		body, err := decode[struct {
			Status reconcile.Status `json:"status"`
			Txn    string           `json:"txn"`
		}](r)
		if err != nil {
			return nil, err
		}
		return nil, a.Reconcile.Resolve(r.PathValue("id"), body.Status, body.Txn)
	})

	// GET /years is where each open card's membership year stands: its
	// first and last day, the annual fee as it last posted and when it is
	// next due, and for each credit what is used and the day it renews.
	a.handle("GET /years", func(*http.Request) (any, error) { return listOf(year.All(a.DB, a.today())) })

	// GET /value is each card's captured value per membership year.
	a.handle("GET /value", func(*http.Request) (any, error) {
		cards, err := a.Cards.Cards()
		if err != nil {
			return nil, err
		}
		type row struct {
			Card  card.Card             `json:"card"`
			Years []reconcile.YearValue `json:"years"`
		}
		out := make([]row, len(cards))
		for i, c := range cards {
			years, err := a.Reconcile.Value(c)
			if err != nil {
				return nil, err
			}
			out[i] = row{Card: c, Years: list(years)}
		}
		return out, nil
	})
}
