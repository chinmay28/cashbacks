package api

import (
	"github.com/chinmay28/cashbacks/internal/product"
	"net/http"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/catalog"
	"github.com/chinmay28/cashbacks/internal/credit"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/dated"
	"github.com/chinmay28/cashbacks/internal/merchant"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/settings"
)

// ownerRoutes are what the owner keeps by hand: cards, issuers, merchants,
// credits, dated items, settings and the catalog.
func (a *api) ownerRoutes() {
	a.handle("GET /cards", func(*http.Request) (any, error) { return listOf(a.Cards.Cards()) })
	a.handle("POST /cards", func(r *http.Request) (any, error) {
		c, err := decode[card.Card](r)
		if err != nil {
			return nil, err
		}
		return a.Cards.Create(c)
	})
	a.handle("PATCH /cards/{id}", func(r *http.Request) (any, error) {
		p, err := decode[card.Patch](r)
		if err != nil {
			return nil, err
		}
		return a.Cards.Update(card.ID(r.PathValue("id")), p)
	})

	a.handle("GET /issuers", func(*http.Request) (any, error) { return listOf(a.Cards.Issuers()) })
	a.handle("POST /issuers", func(r *http.Request) (any, error) {
		body, err := decode[struct {
			ID   card.IssuerID `json:"id"`
			Name string        `json:"name"`
		}](r)
		if err != nil {
			return nil, err
		}
		return a.Cards.CreateIssuer(body.ID, body.Name)
	})
	a.handle("PATCH /issuers/{id}", func(r *http.Request) (any, error) {
		p, err := decode[card.IssuerPatch](r)
		if err != nil {
			return nil, err
		}
		return a.Cards.UpdateIssuer(card.IssuerID(r.PathValue("id")), p)
	})

	a.handle("GET /merchants", func(*http.Request) (any, error) { return listOf(a.Merchants.List()) })
	a.handle("PATCH /merchants/{id}", func(r *http.Request) (any, error) {
		p, err := decode[merchant.Patch](r)
		if err != nil {
			return nil, err
		}
		return a.Merchants.Update(merchant.ID(r.PathValue("id")), p)
	})
	a.handle("POST /merchants/{id}/merge", func(r *http.Request) (any, error) {
		body, err := decode[struct {
			Into merchant.ID `json:"into"`
		}](r)
		if err != nil {
			return nil, err
		}
		return nil, a.Merchants.Merge(r.Context(), merchant.ID(r.PathValue("id")), body.Into)
	})

	// Credits: the status of every window that holds today, or of the
	// windows between two days.
	a.handle("GET /credits", func(r *http.Request) (any, error) {
		from, err := queryDate(r, "from")
		if err != nil {
			return nil, err
		}
		to, err := queryDate(r, "to")
		if err != nil {
			return nil, err
		}
		if from.IsZero() || to.IsZero() {
			return listOf(credit.Current(a.DB, a.today()))
		}
		return listOf(a.Credits.Statuses(from, to))
	})
	a.handle("GET /credit-rules", func(*http.Request) (any, error) { return listOf(a.Credits.Rules()) })
	a.handle("POST /credit-rules", func(r *http.Request) (any, error) {
		rule, err := decode[credit.Rule](r)
		if err != nil {
			return nil, err
		}
		return a.Credits.SaveRule(rule)
	})
	a.handle("POST /credit-rules/import", func(r *http.Request) (any, error) {
		n, err := a.Credits.ImportCSV(r.Body)
		return map[string]int{"imported": n}, err
	})
	a.handle("DELETE /credit-rules/{id}", func(r *http.Request) (any, error) {
		return nil, a.Credits.DeleteRule(r.PathValue("id"))
	})
	a.handle("POST /credits/uses", func(r *http.Request) (any, error) {
		body, err := decode[struct {
			Rule   string      `json:"rule"`
			Card   card.ID     `json:"card"`
			UsedOn date.Date   `json:"used_on"`
			Amount money.Cents `json:"amount_cents"`
			Note   string      `json:"note"`
		}](r)
		if err != nil {
			return nil, err
		}
		if body.UsedOn.IsZero() {
			body.UsedOn = a.today()
		}
		return a.Credits.Record(body.Rule, body.Card, body.UsedOn, body.Amount, body.Note)
	})
	a.handle("DELETE /credits/uses/{id}", func(r *http.Request) (any, error) {
		return nil, a.Credits.DeleteUse(r.PathValue("id"))
	})
	a.handle("PUT /credits/enrollment", func(r *http.Request) (any, error) {
		body, err := decode[struct {
			Rule     string  `json:"rule"`
			Card     card.ID `json:"card"`
			Enrolled bool    `json:"enrolled"`
		}](r)
		if err != nil {
			return nil, err
		}
		return nil, a.Credits.SetEnrolled(body.Rule, body.Card, body.Enrolled)
	})

	a.handle("GET /dated", func(*http.Request) (any, error) { return listOf(a.Dated.List()) })
	a.handle("POST /dated", func(r *http.Request) (any, error) {
		it, err := decode[dated.Item](r)
		if err != nil {
			return nil, err
		}
		return a.Dated.Save(it)
	})
	a.handle("PUT /dated/{id}/done", func(r *http.Request) (any, error) {
		return nil, a.Dated.SetDone(r.PathValue("id"), true)
	})
	a.handle("DELETE /dated/{id}/done", func(r *http.Request) (any, error) {
		return nil, a.Dated.SetDone(r.PathValue("id"), false)
	})
	a.handle("DELETE /dated/{id}", func(r *http.Request) (any, error) {
		return nil, a.Dated.Delete(r.PathValue("id"))
	})

	a.handle("GET /settings", func(*http.Request) (any, error) { return settings.Load(a.DB) })
	// PUT /settings changes the fields it names and leaves the rest.
	a.handle("PUT /settings", func(r *http.Request) (any, error) {
		s, err := settings.Load(a.DB)
		if err != nil {
			return nil, err
		}
		if err := decodeInto(r, &s); err != nil {
			return nil, err
		}
		return s, settings.Save(a.DB, s)
	})

	// The standard products, for the card form: a product is picked from
	// them and from whatever else the catalog names.
	a.handle("GET /products", func(*http.Request) (any, error) {
		std := product.Standard()
		return map[string]any{"as_of": std.AsOf, "products": std.Products}, nil
	})
	a.handle("GET /catalog", func(*http.Request) (any, error) { return catalog.Export(a.DB, a.Clock) })
	a.handle("POST /catalog", func(r *http.Request) (any, error) {
		f, err := decode[catalog.File](r)
		if err != nil {
			return nil, err
		}
		return catalog.Import(a.DB, a.Clock, f)
	})
}
