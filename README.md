# cashbacks

A self-hosted tool that tracks card-linked offers, recurring credits and stacking deals across many credit cards, says what to use before it expires, which card to use where, and whether the credit actually posted.

**Status: all four phases are built and tested.** The browser extension's issuer adapters have only been run on synthetic pages, and the Android app has not been run on a phone. See [what is not checked yet](docs/design.md#decisions-taken-while-building).

- [Requirements](docs/requirements.md)
- [Design](docs/design.md)

## What is here

| Piece | Where | What it does |
| --- | --- | --- |
| Server | `cmd/cashbacksd`, `internal/` | One Go binary: database, API, dashboard, alerts, scheduled jobs |
| Dashboard | `internal/web` | Queue, offers, credits, card advice, cards, catalog, statements. Embedded in the binary |
| Browser extension | [`extension/`](extension/README.md) | Reads the offers pages you open, adds offers when you switch that on, shows the best card on a store's site |
| Android app | [`android/`](android/README.md) | The dashboard on the phone, running there or connected to a server; a home-screen widget; alerts naming the card to use on reaching a saved store |

## Install it

On a Linux machine with systemd (a Raspberry Pi will do), one command installs the server as a service, makes the API token and prints it once:

```sh
curl -fsSL https://raw.githubusercontent.com/chinmay28/cashbacks/main/scripts/quickstart.sh | sudo bash
```

Run it again to upgrade: it builds the new version while the old one serves, backs the database up, swaps, checks `/api/v1/health`, and puts the old version and database back if the check fails. `CASHBACKS_INSTALL=release` downloads a prebuilt binary instead of building; `--uninstall` removes the service and keeps the data. The settings are at the top of [`scripts/quickstart.sh`](scripts/quickstart.sh).

The dashboard is installable as an app from a browser when it is served over https (Tailscale Serve or a reverse proxy in front of it). The [Android app](android/README.md) needs neither, and can also run with no server at all.

## Run it by hand

```sh
go build -ldflags "$(scripts/version.sh --ldflags)" -o cashbacksd ./cmd/cashbacksd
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

The two secrets are read from the environment or a file only, so they never show in a process list. [`deploy/`](deploy/) has a reference systemd unit; the quickstart writes its own.

### Versions

A version is `vYEAR.MONTH.PATCH`, taken from the commit and never from the build clock: the month it was committed (UTC) and the repository's commit count. [`scripts/version.sh`](scripts/version.sh) assembles it, `cashbacksd version` and `/api/v1/health` report it, and the dashboard shows it under its name in the header. A build without the stamp reports patch 0. Releases are cut from [`CHANGELOG.md`](CHANGELOG.md): a commit on `main` whose version has a section there is published with the server binaries and the Android APK.

### First steps

1. Install the extension: download `cashbacks-extension.zip` from the [latest release](https://github.com/chinmay28/cashbacks/releases/latest), unzip it, and in `chrome://extensions` switch on Developer mode and **Load unpacked** the folder. Give it the server address and token, and open a card's offers page. The card and its offers appear in the dashboard.
2. Under **Cards**, check what the server picked. A card whose name on the bank's page is a product the server knows (about forty ship with it, across Chase, American Express, Capital One, Citi, Bank of America, U.S. Bank, Wells Fargo, Bilt and PayPal) gets that product, its annual fee, its credits and its earn rates with nothing typed. Pick another product if it is wrong; your choice is kept. Set the open date.
3. The shipped figures were written by hand and are right as of the date `GET /api/v1/products` reports; banks change them. Correct a credit or a rate under **More → Catalog**: what you change or delete stays that way. A product that is not in the list is added there, or by importing a file shaped like [`examples/catalog.example.json`](examples/catalog.example.json).
4. Star the offers you mean to use. The queue, the alerts and the widget follow from there.
5. Under **More → Places**, save the stores you visit, and switch on arrival alerts in the Android app: on reaching one, the phone names the card to use.
6. Under **More → Statements**, import a card's CSV export now and then. Used offers and credits are matched to the credits that posted, and the ones that did not are flagged.
7. Look at **Cards**. Each card shows its member year, the annual fee as it last posted and when it is due again, and for each credit what is used and the day it renews. A statement that holds the annual fee is enough to date the year; the open date makes it exact. Give a credit the words its statement line holds (**More → Catalog**, "How it reads on a statement", such as `travel credit`) and a posted credit checks itself off.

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
| `internal/year` | Where each card's membership year stands: its dates, the fee, each credit's use and renewal |
| `internal/stack`, `advise` | Phase 3: deals and stacking rules; which card, the weekly plan, places |
| `internal/reconcile` | Phase 4: transaction import, matching, value against the fee |
| `internal/catalog` | Reference data in and out as one file; offers the standard products to the catalog once |
| `internal/product` | The standard card products and the matching of a card's name to one |
| `internal/api`, `server`, `web` | HTTP API; composition root and scheduled jobs; the dashboard, installable as a PWA |
| `internal/version` | The calendar version, stamped at link time |
| `cmd/cashbacksd`, `cmd/cashbacks-engine` | The server; the same server as the Android app launches it on the phone |
| `scripts/` | `quickstart.sh` (install and upgrade), `version.sh`, `build-android.sh` |
| `extension/`, `android/` | The browser extension and the Android app |

## Develop

```sh
go vet ./... && go test ./...                                   # server, Go 1.26 or later
(cd extension && npm ci && npm run typecheck && npm test && npm run build)
scripts/build-android.sh :core:test :app:testDebugUnitTest :app:assembleDebug :app:lintDebug
```

The server's one dependency beyond the standard library is `modernc.org/sqlite`, a pure Go SQLite, so the binary builds without a C compiler.

## Ground rules

- No bank passwords, full card numbers or cookies, anywhere.
- No personal data in this repository. The database, the config and anything captured from an issuer page stay on the machine that runs the server.
- Adding an offer is the only action the system takes on a card account, and it can be switched off per issuer under Cards. It starts on for Amex, Chase, PayPal and U.S. Bank.
