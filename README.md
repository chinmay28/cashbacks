# cashbacks

A self-hosted tool that tracks card-linked offers, recurring credits and stacking deals across many credit cards, says what to use before it expires, which card to use where, and whether the credit actually posted.

**Status: all four phases are built and tested.** The browser extension's issuer adapters have only been run on synthetic pages, and the Android widget has not been run on a phone. See [what is not checked yet](docs/design.md#decisions-taken-while-building).

- [Requirements](docs/requirements.md)
- [Design](docs/design.md)

## What is here

| Piece | Where | What it does |
| --- | --- | --- |
| Server | `cmd/cashbacksd`, `internal/` | One Go binary: database, API, dashboard, alerts, scheduled jobs |
| Dashboard | `internal/web` | Queue, offers, credits, card advice, cards, catalog, statements. Embedded in the binary |
| Browser extension | [`extension/`](extension/README.md) | Reads the offers pages you open, adds offers when you switch that on, shows the best card on a store's site |
| Android widget | [`android/`](android/README.md) | Dollars at risk this week and the next deadline, on the home screen |

## Run it

```sh
go build -o cashbacksd ./cmd/cashbacksd
export CASHBACKS_TOKEN="$(openssl rand -hex 24)"   # the extension, dashboard and widget all use it
./cashbacksd serve --db ./cashbacks.db --zone America/Los_Angeles
```

Open <http://127.0.0.1:8484> and paste the token. The server listens on loopback unless told otherwise; to reach it from a phone, put it on a private network (a VPN address, for example) with `--listen`, never on the open internet.

| Flag | Environment | Default | |
| --- | --- | --- | --- |
| `--listen` | `CASHBACKS_LISTEN` | `127.0.0.1:8484` | Address to listen on |
| `--db` | `CASHBACKS_DB` | `cashbacks.db` | The SQLite database file |
| `--zone` | `CASHBACKS_ZONE` | `Local` | Your time zone; deadlines are dates in it |
| `--token-file` | `CASHBACKS_TOKEN_FILE` | | A file holding the API token, instead of `CASHBACKS_TOKEN` |
| `--public-url` | `CASHBACKS_PUBLIC_URL` | | The dashboard's address as your phone reaches it, for links in pushes |
| `--backup-dir` | `CASHBACKS_BACKUP_DIR` | | Where the nightly database copy goes, one file per weekday |
| `--ntfy-url` | `CASHBACKS_NTFY_URL` | | An ntfy topic address for pushes. Without one, pushes go to the log |
| | `CASHBACKS_NTFY_TOKEN` | | Access token for that topic, if it needs one |
| | `CASHBACKS_TOKEN` | | The API token, at least 16 characters. Required |
| | `CASHBACKS_SIMPLEFIN_URL` | | A SimpleFIN access address for a read-only transaction feed. Optional; CSV import works without it |

The two secrets are read from the environment or a file only, so they never show in a process list. [`deploy/`](deploy/) has a systemd unit.

### First steps

1. Install the extension, give it the server address and token, and open a card's offers page. The card and its offers appear in the dashboard.
2. Under **Cards**, set each card's product name, open date and fee.
3. Under **More → Catalog**, enter that product's credits and earn rates, or import a file shaped like [`examples/catalog.example.json`](examples/catalog.example.json). No catalog ships with the app.
4. Star the offers you mean to use. The queue, the alerts and the widget follow from there.
5. Under **More → Statements**, import a card's CSV export now and then. Used offers and credits are matched to the credits that posted, and the ones that did not are flagged.

## Layout

| Path | What it holds |
| --- | --- |
| `docs/` | Requirements and design |
| `migrations/` | SQLite schema, numbered; an applied migration is never edited |
| `internal/date`, `money`, `clock`, `ids` | Calendar dates; cents and basis points; the injected clock; ids |
| `internal/sqlite`, `migrate`, `settings` | The four-method storage every store sits on; the migration runner; owner settings |
| `internal/card`, `merchant` | Issuers, cards and store identity |
| `internal/offer` | Phase 1: captures, offer states, the add planner, the one-card rule |
| `internal/queue`, `notify` | The ranked queue every surface reads; alerts and the weekly digest |
| `internal/credit`, `dated` | Phase 2: credit windows; bonus goals, rotations, certificates, fee reviews |
| `internal/stack`, `advise` | Phase 3: deals and stacking rules; which card, the weekly plan, places |
| `internal/reconcile` | Phase 4: transaction import, matching, value against the fee |
| `internal/catalog` | Reference data in and out as one file |
| `internal/api`, `server`, `web` | HTTP API; composition root and scheduled jobs; the dashboard |
| `extension/`, `android/` | The browser extension and the widget app |

## Develop

```sh
go vet ./... && go test ./...                                   # server, Go 1.26 or later
(cd extension && npm ci && npm run typecheck && npm test && npm run build)
(cd android && ./gradlew :core:test :app:testDebugUnitTest :app:assembleDebug :app:lintDebug)
```

The server's one dependency beyond the standard library is `modernc.org/sqlite`, a pure Go SQLite, so the binary builds without a C compiler.

## Ground rules

- No bank passwords, full card numbers or cookies, anywhere.
- No personal data in this repository. The database, the config and anything captured from an issuer page stay on the machine that runs the server.
- Adding an offer is the only action the system takes on a card account, and it is off until switched on per issuer.
