// Package server is the composition root: it builds every store over one
// database, wires the phases to each other, and runs the jobs that happen
// without anyone asking. Nothing else in the program knows how the pieces
// fit.
package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/chinmay28/cashbacks/internal/advise"
	"github.com/chinmay28/cashbacks/internal/api"
	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/catalog"
	"github.com/chinmay28/cashbacks/internal/clock"
	"github.com/chinmay28/cashbacks/internal/credit"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/dated"
	"github.com/chinmay28/cashbacks/internal/merchant"
	"github.com/chinmay28/cashbacks/internal/migrate"
	"github.com/chinmay28/cashbacks/internal/notify"
	"github.com/chinmay28/cashbacks/internal/offer"
	"github.com/chinmay28/cashbacks/internal/product"
	"github.com/chinmay28/cashbacks/internal/queue"
	"github.com/chinmay28/cashbacks/internal/reconcile"
	"github.com/chinmay28/cashbacks/internal/settings"
	"github.com/chinmay28/cashbacks/internal/sqlite"
	"github.com/chinmay28/cashbacks/internal/stack"
	"github.com/chinmay28/cashbacks/internal/web"
	"github.com/chinmay28/cashbacks/migrations"
)

// Options is what the command line decides.
type Options struct {
	// Token is the bearer token of the API. It is required.
	Token   string
	Version string
	// PublicURL is the dashboard's address as the owner's phone reaches
	// it, for links in notifications. It may be empty.
	PublicURL string
	// Notifier delivers pushes. Nil writes them to the log.
	Notifier notify.Notifier
	// Feed is the read-only transaction feed. Nil means CSV imports only.
	Feed reconcile.Feed
	// Backup, when set, writes the nightly copy of the database.
	Backup func() error
	// EmptyCatalog leaves the standard products out of the catalog, which
	// then holds only what the owner writes. Tests of the catalog set it.
	EmptyCatalog bool
	Logger       *slog.Logger
}

// App is the running program.
type App struct {
	// Handler serves the API and the dashboard.
	Handler http.Handler

	db        sqlite.Storage
	clock     clock.Clock
	opts      Options
	log       *slog.Logger
	offers    *offer.Store
	reconcile *reconcile.Store
	alerts    *notify.Dispatcher

	mu        sync.Mutex
	lastDaily date.Date
	lastFeed  time.Time
}

// feedEvery is how often the transaction feed is read.
const feedEvery = 6 * time.Hour

// New migrates the database and builds the App over it.
func New(db sqlite.Storage, c clock.Clock, opts Options) (*App, error) {
	if opts.Token == "" {
		return nil, errors.New("server: an API token is required")
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Notifier == nil {
		opts.Notifier = notify.Log{Logger: opts.Logger}
	}
	all, err := migrate.Load(migrations.FS)
	if err != nil {
		return nil, err
	}
	if n, err := migrate.Run(db, all, c.Now()); err != nil {
		return nil, err
	} else if n > 0 {
		opts.Logger.Info("applied migrations", "count", n)
	}

	// The standard products: their credits and earn rates are offered to
	// the catalog once, and each card is matched to its product by name.
	if opts.EmptyCatalog {
		// nothing to offer
	} else if n, err := catalog.SeedStandard(db, c, product.Standard()); err != nil {
		return nil, err
	} else if n.CreditRules+n.EarnRates > 0 {
		opts.Logger.Info("added standard products to the catalog", "credit_rules", n.CreditRules, "earn_rates", n.EarnRates)
	}
	if n, err := card.NewStore(db, c.Now).MatchAll(); err != nil {
		return nil, err
	} else if n > 0 {
		opts.Logger.Info("matched cards to standard products", "count", n)
	}

	offers := offer.NewStore(db, c)
	credits := credit.NewStore(db, c)
	proof := reconcile.NewStore(db, c)
	proof.Offers, proof.Credits = offers, credits

	// Phase 3 tells phase 1 which card a held offer belongs on. Phase 4
	// hears about every use, to expect its credit.
	offers.Hooks = offer.Hooks{Used: proof.ExpectOffer, Unused: proof.UnexpectOffer, Recommend: advise.Prefer}
	credits.Hooks = credit.Hooks{Used: proof.ExpectCredit, Unused: proof.UnexpectCredit}

	points := func(st sqlite.Storage) (offer.PointValuer, error) { return advise.LoadValuer(st) }
	offerQueue := offer.QueueSource{DB: db, Points: points}
	sources := queue.Sources{
		offerQueue,
		offer.StaleSource{DB: db},
		credit.Source{DB: db},
		dated.Source{DB: db},
		dated.FeeSource{DB: db, Captured: proof.Captured, Due: proof.FeeDue},
		stack.Source{DB: db},
		reconcile.Source{DB: db},
	}
	sent := notify.SentStore{DB: db}
	a := &App{db: db, clock: c, opts: opts, log: opts.Logger, offers: offers, reconcile: proof}
	a.alerts = &notify.Dispatcher{
		Queue: sources, Sent: sent, Notifier: opts.Notifier, Outside: offerQueue.Outside, Link: opts.PublicURL,
		Policy: func() (notify.Policy, error) {
			s, err := settings.Load(db)
			return notify.Policy{Floor: s.FloorCents, LeadDays: s.LeadDays, DigestDay: s.DigestDay, DigestHour: s.DigestHour}, err
		},
	}

	mux := http.NewServeMux()
	mux.Handle(api.Prefix+"/", api.New(api.Deps{
		DB: db, Clock: c, Token: opts.Token, Version: opts.Version, Logger: opts.Logger,
		Offers: offers, Cards: card.NewStore(db, c.Now), Merchants: merchant.NewStore(db, c.Now), Credits: credits,
		Dated: dated.NewStore(db, c), Deals: stack.NewStore(db, c), Advice: advise.NewStore(db, c),
		Engine: &advise.Engine{DB: db, Clock: c}, Reconcile: proof,
		Queue: sources, Feed: opts.Feed, Notifier: opts.Notifier, Sent: sent, Link: opts.PublicURL,
	}))
	mux.Handle("/", web.Handler())
	a.Handler = mux
	return a, nil
}

// Tick does whatever is due at the clock's time. It is safe to call as
// often as wanted: each job decides for itself whether it has anything to
// do. A job that fails is logged and does not stop the others.
//
//   - Once a day, and on the first call: expire offers past their date,
//     flag credits that did not post, and write the backup.
//   - Every six hours, when a feed is set up: read new transactions,
//     match them, and read the annual fees and credits they show.
//   - Every call: send the alerts and the digest that are due.
func (a *App) Tick(ctx context.Context) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.clock.Now()
	today := date.Of(now)

	if a.opts.Feed != nil && (a.lastFeed.IsZero() || now.Sub(a.lastFeed) >= feedEvery) {
		a.lastFeed = now
		if res, err := a.reconcile.Sync(ctx, a.opts.Feed, today.AddDays(-45)); err != nil {
			a.log.Error("feed sync failed", "error", err)
		} else if res.Inserted > 0 || res.Unmapped > 0 {
			a.log.Info("feed synced", "inserted", res.Inserted, "unmapped_accounts", res.Unmapped)
		}
		a.runReconcile()
	}
	if a.lastDaily != today {
		a.lastDaily = today
		if n, err := a.offers.ExpireAll(); err != nil {
			a.log.Error("expiring offers failed", "error", err)
		} else if n > 0 {
			a.log.Info("expired offers", "count", n)
		}
		a.runReconcile()
		if a.opts.Backup != nil {
			if err := a.opts.Backup(); err != nil {
				a.log.Error("backup failed", "error", err)
			}
		}
	}
	if n, err := a.alerts.Run(ctx, now); err != nil {
		a.log.Error("alerts failed", "error", err)
	} else if n > 0 {
		a.log.Info("sent notifications", "count", n)
	}
}

func (a *App) runReconcile() {
	if rep, err := a.reconcile.Reconcile(); err != nil {
		a.log.Error("reconcile failed", "error", err)
	} else if rep != (reconcile.Report{}) {
		a.log.Info("reconciled", "marked_used", rep.MarkedUsed, "matched", rep.Matched, "flagged", rep.Flagged,
			"fees_read", rep.FeesRead, "credits_read", rep.CreditsRead)
	}
}

// Run calls Tick now and then once every interval until ctx is done.
func (a *App) Run(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		a.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
