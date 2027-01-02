# Design

This document answers [requirements.md](requirements.md). Ids such as O3 refer to rows there.

Phase 1 (offers) is designed in detail and its contracts are in code under `internal/`. Phases 2 to 4 are sketched, far enough to show that phase 1 leaves room for them.

## Shape of the system

```mermaid
flowchart LR
    subgraph browser["Chrome, Edge or Brave on a computer"]
        page["Issuer offers page"]
        ext["Extension: one adapter per issuer"]
    end
    subgraph server["cashbacksd: one Go program"]
        api["HTTP API"]
        offers["offer: ingest and add planner"]
        queue["queue: ranker"]
        notify["notify: alert policy"]
        db[("SQLite file")]
    end
    ext -- "reads, and adds when planned" --> page
    ext -- "capture" --> api
    api -- "add plan" --> ext
    api --> offers
    offers --> db
    db --> queue
    queue --> notify
    notify --> push["Push to the phone"]
    api --> dash["Dashboard"]
    api --> widget["Phone app: dashboard, widget, arrival alerts"]
```

- The **extension** runs where the owner is already signed in. It reads the offers page and, when the server plans it, presses the add control of one offer at a time. It holds no rules and keeps no data.
- The **server** owns every rule: what an offer is, what may be added, what ranks first, what is worth an alert. It never contacts an issuer. Everything it knows about an issuer's offers arrives in a capture from the extension.
- The **dashboard**, the **push alerts** and the **widget** all read one ranked queue.
- The **Android app** shows the same dashboard. It reads from a server, or runs the server itself on the phone as a child process (`cmd/cashbacks-engine`); the page, the widget and the arrival alerts cannot tell which.
- Nothing personal lives in this repository. The database, the config and anything captured from an issuer page stay on the machine that runs the server.

## Decisions

| # | Decision | Why |
| --- | --- | --- |
| D1 | The server decides; the extension executes. | Rules live in one tested place, and the only code that presses anything on an issuer's page stays small enough to read in full. |
| D2 | One queue contract: `queue.Item` and `queue.Source`. | Offers, credits, bonus deadlines, certificates and deals rank, alert and display the same way. A new kind of dated value is a new `Source` and nothing else. |
| D3 | A capture is idempotent and says whether it is complete. | A capture sent twice is applied once. Only a complete capture may conclude that an offer is gone. |
| D4 | Adding is on where it is known to work, and the owner can switch it off. | It started off everywhere, and in use that read as "offers are captured and never added". Since migration 0006 it is on for Amex, Chase, PayPal and U.S. Bank, with each issuer's one-card rule set. An issuer whose rule is unknown is still treated as one-card. |
| D5 | Money is integer cents and rates are basis points. | No float carries money. |
| D6 | A calendar date is its own type, apart from an instant. | Offers end on a day and issuers do not say in which zone. A `date.Date` cannot drift with the server's zone. |
| D7 | SQLite through a pure-Go driver, with no cgo. | One static binary that cross-compiles for a small ARM machine. The driver is chosen at the first store commit. |
| D8 | Standard library first: `net/http` routing, `log/slog`, `embed` for migrations. | Few dependencies to track in a tool meant to run for years with little upkeep. |
| D9 | Contracts for later phases stay in this document until their phase starts. | An interface written before its first implementation is usually wrong. |
| D10 | Only wanted offers enter the queue. | With automatic adding a card can carry a hundred offers. A queue that lists them all is a queue nobody reads. See [Offers in the queue](#offers-in-the-queue). |

## Components

| Component | Where | Responsibility | Contract | State |
| --- | --- | --- | --- | --- |
| date | `internal/date` | Calendar dates | `Date`, `Parse`, `AddDays`, `AddMonths` | Built, tested |
| money | `internal/money` | Cents and basis points | `Cents`, `BasisPoints.Of`, `Parse` | Built, tested |
| clock, ids | `internal/clock`, `internal/ids` | The injected clock; UUIDv7 ids | `Clock`, `ids.New` | Built |
| sqlite, migrate | `internal/sqlite`, `internal/migrate` | Storage behind every store; the migration runner | `Storage` (Exec, Query, Transaction, Close) | Built, tested |
| settings | `internal/settings` | Owner settings | `Settings`, `Load`, `Save` | Built, tested |
| card | `internal/card` | Issuers and cards | `Store`, `MembershipYear`, `Card.YearAnchor` | Built, tested |
| merchant | `internal/merchant` | One identity per store | `Resolver`, `Store` | Built, tested |
| offer | `internal/offer` | Offers, captures, adding | `Ingestor`, `Planner`, `Service`, `Transition`, `Reward.AtRisk` | Built, tested with golden captures |
| queue | `internal/queue` | The ranked list | `Item`, `Source`, `Rank` | Built, tested |
| notify | `internal/notify` | Alert policy, push transport | `Notifier`, `Policy`, `Sent`, `Dispatcher` | Built, tested |
| credit, dated | `internal/credit`, `internal/dated` | Credits and other dated value | [Phase 2](#phase-2-credits-and-other-dated-value) | Built, tested |
| stack, advise | `internal/stack`, `internal/advise` | Stacking, card advice, weekly plan, places | [Phase 3](#phase-3-card-advice-and-stacking) | Built, tested |
| reconcile | `internal/reconcile` | Transactions against expectations; annual fees and credits read from statements | [Phase 4](#phase-4-proof-of-payoff), [The card's year](#the-cards-year) | Built, tested |
| year | `internal/year` | Where each card's membership year stands | `Of`, `All`; [The card's year](#the-cards-year) | Built, tested |
| catalog | `internal/catalog` | Reference data in and out as one file | `File`, `Import`, `Export` | Built, tested |
| api | `internal/api` | HTTP for extension, dashboard, widget | [HTTP API](#http-api) | Built, tested end to end |
| server | `internal/server`, `cmd/cashbacksd` | Composition root, scheduled jobs, the command | `New`, `Tick` | Built, tested |
| web | `internal/web` | The dashboard, embedded in the binary; a web manifest and a service worker make it installable | none | Built, checked in a browser |
| version | `internal/version`, `scripts/version.sh` | `vYEAR.MONTH.PATCH` from the commit: its month and the commit count | `String` | Built, tested |
| engine | `cmd/cashbacks-engine` | The server as the phone app launches it: loopback, a per-launch secret as the token, a ready line, exit when stdin closes | The launcher contract in its package comment | Built, tested |
| quickstart | `scripts/quickstart.sh` | Install and upgrade as a systemd service, with backup and rollback | Environment variables at its head | Built, run against a stand-in for systemd |
| extension | `extension/` | Issuer adapters | [Extension](#extension) | Built, tested on synthetic pages only |
| android | `android/` | The dashboard in a web view, on the phone or from a server; the widget; arrival alerts | `GET /summary`, `GET /places`, `GET /places/{id}/advice`, the engine's launcher contract | Built, never run on a device |

Packages depend downward only: `offer`, `queue` and `notify` use `card`, `merchant`, `money` and `date`, and none of those knows about storage or HTTP.

## Offers

### Identity

An offer needs two identities.

- **On one card**: `fingerprint`. When the issuer's page exposes an id for the offer, the fingerprint is `ref:<id>`. Otherwise it is `fp:` followed by a SHA-256 of the normalised merchant name, the reward terms and the expiry date. `(card_id, fingerprint)` is unique.
- **Across cards**: `group_key`, a hash of the issuer, the normalised merchant name, the reward terms and the expiry date. Two rows with one group key on different cards of one issuer are the same offer. The one-card rule works on group keys.

At an issuer that gives no ids, an offer whose terms or expiry change becomes a new row and the old row goes `gone`. That loses nothing the owner acts on.

Normalising a merchant name means: lower case, apostrophes dropped, every other run of characters that are not letters or digits turned into one space, ends trimmed. "Macy's" and "MACYS" both give `macys`. Anything finer is an alias in `merchant_aliases`, and two merchants that turn out to be one are merged (`merchant.Resolver.Merge`).

### States

```mermaid
stateDiagram-v2
    [*] --> available: seen_available
    [*] --> added: seen_added
    available --> added: add_succeeded, seen_added
    available --> used: marked_used
    available --> gone: missing
    available --> expired: expired
    added --> available: seen_available
    added --> used: marked_used
    added --> gone: missing
    added --> expired: expired
    used --> added: unmarked_used
    gone --> available: seen_available
    gone --> added: seen_added, add_succeeded
    gone --> used: marked_used
    gone --> expired: expired
    expired --> available: seen_available
    expired --> added: seen_added
    expired --> used: marked_used
```

The rules in words:

- What a capture sees replaces what was known, except that a used offer stays used. The owner's word outranks the page.
- Only a complete capture can find an offer missing, which turns a live offer to gone.
- A used mark can be taken back.
- An offer that lapsed or vanished can still be marked used, for a spend that happened in time.
- An offer seen again after it lapsed or vanished is live again. This covers an issuer extending an expiry date.
- A failed add changes nothing. It is written to the add log.

The whole table is `offer.Transition`, and `status_test.go` states it as a matrix of every status against every event. Every change writes an `offer_events` row.

A hold is not a status. An available offer can carry `hold = one_card` while it waits for the owner to pick a card.

### Capture

A capture is one reading of one card's offers page. The Go type is `offer.Capture`, and this is the same thing on the wire:

```json
{
  "id": "0194c3f2-7b1e-7c3a-9f41-2d6a8e5b1c90",
  "issuer": "amex",
  "card_last4": "1234",
  "card_label": "Example Gold Card",
  "taken_at": "2027-01-10T18:04:11Z",
  "complete": true,
  "adapter": "amex/1",
  "offers": [
    {
      "issuer_ref": "A1B2C3",
      "merchant_name": "Example Store",
      "title": "Spend $75 or more, get $15 back",
      "reward": { "kind": "fixed_back", "amount_cents": 1500, "min_spend_cents": 7500 },
      "expires": "2027-01-31",
      "state": "available"
    }
  ]
}
```

The server refuses a capture whole, with nothing applied, when:

- `id`, `issuer` or `adapter` is empty, or the issuer is not known;
- `card_last4` is not exactly four digits;
- `taken_at` is missing or more than a day in the future;
- any offer lacks a merchant name, an expiry date, a known `state` or a known reward `kind`.

Some issuers list an offer with its merchant and its reward and no end date (Chase and U.S. Bank, as of January 2027). Such an offer is sent with `"expires": "9999-12-31"`, which is `offer.NoExpiry`: the last date there is. It is a real date on purpose, so that every comparison and query treats the offer as not lapsed with no special case. The offer is live until a capture stops showing it, when it goes `gone`. It has no deadline in the queue, and wherever a date would be shown the words are "no end date shown". An adapter sends it only when its spec says the page carries no dates; elsewhere an offer with no readable date is still dropped.

### Ingest

`offer.Ingestor.Ingest` runs these steps in one transaction:

1. If the capture id is already in `captures`, return the stored result with `duplicate` set. Stop.
2. Find the card by issuer, last four digits and owner. If there is none, create it with `card_label` as its nickname.
3. For each offer in the capture, resolve the merchant and look the offer up by `(card, fingerprint)`. A new offer is inserted with the status its state implies. A known offer gets `seen_available` or `seen_added` through `Transition`, and its `last_seen_at`, title and terms are refreshed.
4. If the capture is complete, every `available` or `added` offer of the card that the capture did not list gets `missing`.
5. Every offer of the card whose expiry date is before today gets `expired`.
6. Holds are recomputed for the issuer.
7. The add plan is built, one `add_attempts` row is written per planned add, and the capture is stored with its result.

A nightly job applies step 5 to every card.

### Adding

Adding is the only thing the system does on a card account. Three settings govern it, and each starts at its most cautious value.

| Setting | Default | Effect |
| --- | --- | --- |
| `issuers.auto_add` | on for Amex, Chase, PayPal, U.S. Bank | While off, the plan is always empty. The owner adds offers by hand and the next capture records them. |
| `issuers.offer_scope` | `unknown` | `per_card`: an offer is added on every card that shows it. `one_card` or `unknown`: the one-card rule below applies. |
| sweep window | 24 hours | How recent the captures of the issuer's other cards must be for the one-card rule. |

`offer.Planner` plans an add only when all of these hold:

- the issuer's `auto_add` is on;
- the offer is available, is not held and has not passed its expiry date;
- at a one-card issuer, the sweep is complete and no other card shows the offer.

**The one-card rule.** At a one-card issuer the server cannot know that an offer is on one card only until it has read all of that issuer's cards. So:

1. While any open card of the issuer, for the same owner, has no capture inside the sweep window, nothing is planned. A partial capture counts: some issuers' pages are never read whole, and waiting for a complete one would hold their offers for ever. The plan's `sweep` lists the cards still to open, and the extension shows that list.
2. Once the sweep is complete, an offer on exactly one card is planned on that card.
3. An offer on several cards gets `hold = one_card` on each of them and is not planned (O4).
4. The owner picks a card (`offer.Service.Pick`). The hold on that card's copy is cleared, and it is planned the next time that card's offers page is open. The copies on the other cards stay held until a capture shows them gone.

`HeldOffer.Recommended` names the card the advice engine prefers. It stays empty until phase 3 gives the engine earn rates to reason with.

The extension executes the plan: one add at a time, in order, each outcome reported. It stops at the first failure or unexpected page and reports the rest as skipped. Every planned add is a row in `add_attempts` from the moment it is planned, with its time, card and offer (O11).

### Offers in the queue

The queue has to stay short enough to read. With automatic adding, a card can carry a hundred added offers, most of them at stores the owner never visits. So an offer becomes a queue item only when it is **wanted**: its merchant is on the watchlist (O7) or the owner starred the offer.

| Offer | Queue item | Dollars at risk | Dates |
| --- | --- | --- | --- |
| Added, wanted, not used | `offer:<id>`: use it | `Reward.AtRisk` | Deadline is the expiry date; safe-by is the expiry date less the offer margin |
| Available, wanted, adding off at the issuer | `offer:<id>`: add it, then use it | `Reward.AtRisk` | As above |
| Held, wanted | `offer_pick:<group key>`: pick a card | `Reward.AtRisk` | As above |
| A card with no capture in `stale_after_days` | `capture_stale:<card>`: open its offers page on a computer | None | None |

Everything else stays in the offers list, which filters by merchant, card, category and expiry (O6). The weekly digest carries one line for it: how many other added offers expire in the coming week and what they total.

`Reward.AtRisk` is the most the offer can pay where its terms say so, and otherwise the least it pays when used at all. Its table is in the doc comment, and `reward_test.go` covers every row. A points offer has no dollar figure until the points value table arrives in phase 3.

The offer margin defaults to 2 days and is a setting. A setting also widens the queue to every added offer, for an owner who wants O9 read to the letter.

### Freshness

The server only knows what the extension has shown it. Each card has a last capture, complete or partial; when that is older than the issuer's `stale_after_days` (default 7), the card raises a `capture_stale` item (O10). A broken adapter shows up the same way, as a card that never gets fresh.

## Queue

`queue.Rank` orders the queue:

- Days left run from today to the safe-by date, today included, and are never less than one.
- Items are ordered by days left, fewest first: what lapses soonest is at the top, whatever it is worth.
- Items past their deadline are dropped.
- Items with no date at all (an offer with no end shown, a reminder to read a card's offers) come after every dated item.
- Ties go to a known value before an unknown one, then more dollars, then the item's ref, so the order never changes between runs.

`rank_test.go` covers each rule. A `Source` returns every open item and knows nothing about ranking, floors or alerts.

## Alerts

`notify.Policy` holds the owner's settings.

- **Floor.** A valued item worth less than the floor never alerts (S4). The default is $10.
- **Lead days.** An item alerts when its days left reach each lead. The default is 7 and 2. Each item and lead alerts once, recorded in `alerts_sent`.
- **Digest.** Once a week: the top of the queue, the dollars at risk in the coming week, stale cards, and the one-line summary of offers outside the queue (S1).
- Items with no known value never alert alone. They appear in the digest.

The transport sits behind `notify.Notifier`. Which push service carries it is an [open decision](#open-decisions).

## HTTP API

Everything is JSON under `/api/v1`, with a bearer token on every request. The server listens only on its private network address.

| Method and path | Caller | Does |
| --- | --- | --- |
| `POST /captures` | Extension | Ingests a capture; answers with `offer.Result`, which carries the add plan |
| `POST /adds/reports` | Extension | Records the outcomes of planned adds |
| `GET /queue` | Dashboard | The ranked queue; `?days=` limits the horizon |
| `GET /summary` | Widget | Dollars at risk in the next 7 days, the next deadline, the number of stale cards |
| `GET /offers` | Dashboard | Offers matching `offer.Filter` |
| `POST /offers` | Dashboard | A manual offer (O5) |
| `POST /offers/{id}/used`, `DELETE /offers/{id}/used` | Dashboard | Mark used, and take the mark back (O8) |
| `PUT /offers/{id}/star`, `DELETE /offers/{id}/star` | Dashboard | Star an offer, and clear the star |
| `PUT /offers/{id}/archive`, `DELETE /offers/{id}/archive` | Dashboard | Put an offer away, with its copies on other cards, and bring it back. `GET /offers?archived=1` lists what was put away |
| `POST /offers/{id}/pick` | Dashboard | Pick the card for a held offer (O4) |
| `GET /cards`, `PATCH /cards/{id}` | Dashboard | List cards; rename; set product, open date, fee and owner |
| `GET /products` | Dashboard | The standard products and the day they were last checked |
| `GET /issuers`, `PATCH /issuers/{id}` | Dashboard | Read and set `auto_add`, `offer_scope`, `stale_after_days` |
| `GET /merchants`, `PATCH /merchants/{id}`, `POST /merchants/{id}/merge` | Dashboard | Watchlist, rename, merge |

An error is `{"error": {"code": "...", "message": "..."}}` with a matching HTTP status. Codes are stable; messages are for people.

The later phases added routes on the same rules. A list is always a JSON array, never `null`.

| Area | Routes |
| --- | --- |
| Health | `GET /health` (the one route with no token) |
| Offers | `GET /offers/{id}/history`, `GET /add-log` |
| Cards | `POST /cards`, `POST /issuers` |
| Credits | `GET /credits`, `GET POST /credit-rules`, `DELETE /credit-rules/{id}`, `POST /credit-rules/import`, `POST /credits/uses`, `DELETE /credits/uses/{id}`, `PUT /credits/enrollment` |
| Dated items | `GET POST /dated`, `PUT DELETE /dated/{id}/done`, `DELETE /dated/{id}` |
| Advice | `GET /advice`, `GET /plan`, `POST /purchases`, `DELETE /purchases/{id}`, `GET POST /places`, `DELETE /places/{id}`, `GET /places/{id}/advice` (what the phone app asks on reaching a saved place; it pushes nothing), `POST /location` |
| Reference data | `GET POST /earn-rates`, `DELETE /earn-rates/{id}`, `PUT /earn-rates/{id}/state`, `GET /earn-states`, `GET PUT /point-values`, `DELETE /point-values/{program}`, `GET POST /deals`, `DELETE /deals/{id}`, `GET POST /layer-rules`, `DELETE /layer-rules/{id}`, `GET POST /catalog` |
| Proof | `POST /transactions/import`, `POST /transactions/readings`, `GET /transactions`, `GET /transactions/export`, `GET /feed`, `POST /feed/sync`, `PUT /feed/accounts/{id}`, `POST /reconcile`, `GET /expectations`, `POST /expectations/{id}/resolve`, `GET /value`, `GET /years` |
| Settings | `GET PUT /settings` |

## Extension

Manifest V3, TypeScript, for Chrome, Edge and Brave. Its host permissions are the issuers' sites and the server's address and nothing else. Advice while shopping online (A4) will need more, asked for site by site, in phase 3.

Each issuer is one adapter:

```ts
interface IssuerAdapter {
  readonly issuer: string;   // "amex"
  readonly version: number;  // raised whenever the page logic changes

  /** True when the page is this issuer's offers page for one card. */
  matches(url: URL, doc: Document): boolean;

  /** Reads every offer on the page. Never presses anything that changes the account. */
  read(doc: Document): Promise<Capture>;

  /** Presses the add control of one offer and waits for the page to confirm.
   *  An adapter that can only capture leaves this out. */
  add?(doc: Document, planned: PlannedAdd): Promise<AddReport>;
}
```

Rules every adapter keeps:

- `read` may scroll and expand lists. It changes nothing on the account.
- `complete` is true only when the adapter is sure it has every offer of the card, available and added alike. An issuer that splits them across tabs needs both tabs read.
- `add` touches one control, then reads the offer again to confirm.
- On any page it does not recognise, the adapter stops and says so.
- It reads no cookies, no storage, no credentials and no page other than an offers page.
- It sends data to the configured server and nowhere else.
- Adapters are independent. One that fails leaves the others working.
- Adapter tests run against synthetic HTML fixtures, never against saved copies of real pages.

## Data model

```mermaid
erDiagram
    ISSUERS ||--o{ CARDS : "has"
    CARDS ||--o{ OFFERS : "carries"
    CARDS ||--o{ CAPTURES : "is read by"
    MERCHANTS ||--o{ OFFERS : "is offered at"
    MERCHANTS ||--o{ MERCHANT_ALIASES : "is spelled"
    MERCHANTS ||--o{ MERCHANT_DOMAINS : "is hosted at"
    OFFERS ||--o{ OFFER_EVENTS : "changes through"
    OFFERS ||--o{ ADD_ATTEMPTS : "is added by"
    CAPTURES ||--o{ OFFER_EVENTS : "causes"
```

The schema is [`migrations/0001_init.sql`](../migrations/0001_init.sql).

| Table | Holds | Notes |
| --- | --- | --- |
| `issuers` | One row per issuer with its switches | Seeded with the seven issuers of O1; `auto_add` and `offer_scope` as migration 0006 sets them |
| `cards` | Nickname, issuer, product, last four digits, owner, open date, fee, and the day the first annual fee posted | Unique on issuer, last four and owner, which is how a capture finds its card. `fee_first_on` is read from statements, never typed |
| `merchants` | One row per store, with the watchlist flag | `confirmed = 0` for a merchant made from an unmatched name |
| `merchant_aliases`, `merchant_domains` | Spellings and site hosts | Both resolve to one merchant |
| `captures` | One row per reading, with the result that was returned | The id is the idempotency key |
| `offers` | One row per offer per card | Unique on card and fingerprint; partial index on live offers by expiry |
| `offer_events` | Every status change | Insert only |
| `add_attempts` | Every planned add and its outcome | The add log of O11 |
| `alerts_sent` | Item ref and lead day of every alert | Stops repeats |
| `settings` | Owner settings as JSON values | Floor, lead days, digest time, zone, margins |

Conventions: ids are text made by the server; instants are RFC 3339 in UTC in columns ending `_at`; dates are `YYYY-MM-DD` in columns ending `_on`; money is integer cents in columns ending `_cents`; every table is `STRICT`.

Migrations are numbered SQL files, embedded in the binary and applied in order at startup, each in one transaction. An applied migration is never edited.

## Later phases

These sections are the sketches each phase started from. All three phases are now built; where the code differs from a sketch, [Decisions taken while building](#decisions-taken-while-building) says how, and the package documentation is the contract.

### Phase 2: credits and other dated value

```go
// package credit
type Cycle string // monthly, quarterly, semiannual, annual, every_n_years
type Basis string // calendar, anniversary

type Rule struct {
    Product    string      // the card product the credit belongs to
    Name       string
    Amount     money.Cents
    Cycle      Cycle
    Basis      Basis
    Enrollment bool        // must be switched on at the issuer first
    Qualifies  string      // what purchase earns it, in words
    SafeDays   int         // days taken off the deadline (C4)
}

type Window struct {
    Start, End, SafeBy date.Date
}

// Windows is pure: the windows of a rule, for a card opened on a date,
// that overlap a span of dates.
func Windows(r Rule, opened, from, to date.Date) []Window
```

- Tables: `credit_rules`, `credit_enrollments`, `credit_uses` (an amount used against one window, by hand or matched). There is no `card_products` table: a rule names its product, and applies to every card whose `product` is that name.
- Bonus goals, rotating categories and certificates each get a small table. Fee renewals derive from `cards.opened_on` and `annual_fee_cents`.
- Each is a `queue.Source`. Nothing in the queue, the alerts, the dashboard or the widget changes.
- Rules are the owner's own data. The standard products (below) start them off; nothing is copied from a catalog under a license this repository does not carry.

### Phase 3: card advice and stacking

```go
// package stack
type LayerKind string // earn, card_offer, portal_cash, portal_points, gift_card, promo_code, coupon

type Deal struct {
    Merchant    merchant.ID
    Kind        LayerKind
    Source      string            // "Rakuten", "Costco"
    Rate        money.BasisPoints // portals
    Price, Face money.Cents       // gift cards
    Limit       string
    Ends        date.Date         // zero when the deal has no end date
    URL         string
}

// package advise
type Query struct {
    Merchant merchant.ID
    Category string
    Amount   money.Cents
    On       date.Date
}

type Layer struct {
    Kind  stack.LayerKind
    Value money.Cents
    Note  string
}

type Option struct {
    Card        card.ID
    Return      money.Cents
    Layers      []Layer
    Unconfirmed bool     // a layer pair whose combination nobody has confirmed (K4)
    Reasons     []string // A3: the recommendation always says why
}

type Advisor interface {
    Recommend(ctx context.Context, q Query) ([]Option, error)
}
```

- One evaluator serves every surface: lookup at checkout (A2), the extension on a merchant's site (A4), the weekly plan (A5) and location (A6).
- The weekly plan is an assignment of planned purchases to `Option`s that captures expiring value first. It starts greedy.
- Tables: `earn_rates`, `deals`, `layer_rules` (which layers combine at a merchant), `point_values`.
- `point_values` gives the `offer.PointValuer` that turns points offers into dollars (A7).
- Portal rates are looked up on demand or by link, behind one interface, and are not stored.
- A dated deal is a `queue.Source` (K6).

### Phase 4: proof of payoff

```go
// package reconcile
type Txn struct {
    Card        card.ID
    PostedOn    date.Date
    Amount      money.Cents // negative for a credit
    Description string
}

type Expectation struct {
    Ref         string      // the queue item that raised it
    Card        card.ID
    Amount      money.Cents
    From, Until date.Date
}
```

- Marking an offer or a credit used raises an `Expectation`. Imported transactions are matched against open expectations (P2), and one that stays open past its window is flagged (P3).
- Tables: `transactions`, `expectations`, `matches`. Importers: CSV, then a read-only feed.
- Value captured per card per membership year against its fee is a query over matches (P4, P5).

### Transactions read from a page

The extension can read a card's posted transactions from the issuer's activity page and send them as a reading (`POST /transactions/readings`): the issuer, the card's last four digits, and each transaction's posted date, signed amount and description. It is a third way in, beside the CSV import and the read-only feed, and needs neither.

- **Posted only.** A pending row can change or vanish, so the extension leaves it out, and a row whose date has no year with it.
- **Recognised by day and amount, not by text.** A page is read again and again, it overlaps a CSV export of the same card, and the two may word a description differently. For each day and amount the server counts what the card already holds, from any source, and stores only the reading's rows beyond that count. Reading a page twice adds nothing; two equal purchases on one day stay two.
- **A page shows a few months.** Older statements still come from a CSV export.
- **A page that names no card asks.** U.S. Bank's account dashboard has one address for every account and says nowhere which is in view. The panel lists the cards the page mentions (an account named checking, savings or the like is never offered) and the owner presses one, at every reading; nothing is remembered, since a remembered card would file another account's transactions under it.

### Transactions taken by another program

`GET /transactions/export?from=&to=` returns the transactions that posted from the first day to the last, both included, oldest first: at most 5,000, and a range that holds more is refused whole. Each item carries `date`, `description`, `amount` (dollars, a purchase negative) and `account` ("Chase 0806"), which is an item of CountRoster's `POST /api/transactions/import` as it stands, plus this server's `id`, the issuer and the card's last four.

- **Pull, on demand, for named days.** This server sends nothing to another program, keeps no address for one and no record of what was taken. The other program asks when its owner tells it to.
- **Asking twice is safe on CountRoster's side** when a whole range is sent in one import: its duplicate key counts equal rows within a batch, and the export returns the same rows in the same order every time.

### Without the server

The page keeps the last answer to every read in the browser's `localStorage`. When a read fails because the server could not be reached (the request failed or timed out after ten seconds, or a gateway answered 502, 503 or 504), the page answers from what it kept, shows a bar that says so and from when, and stops asking the network. It looks for the server (`GET /health`) after five minutes, then after twice as long each time up to an hour, and at once when **Try now** is pressed; when the server answers, the bar goes and the page is read again. Changes are refused meanwhile. A page never opened before has nothing saved and says so. What is kept is dropped when the server refuses the token.

In the Android app the page itself comes from the web view's cache when the server does not answer (`LOAD_CACHE_ELSE_NETWORK`, once per failed load); the API's answers are sent `no-store` and are never in that cache. In a browser the service worker keeps the shell, on https and localhost.
- A reading is stored with the source `feed`: it is a feed the owner's browser carries.
- If a page shows the day of the purchase where the file has the day it posted, a transaction read from both is stored twice. Where that is seen, the page's reader takes the posted date.

### Standard products

The server ships a list of card products (`internal/product/standard.json`): for each, its issuer, its name, other ways a bank writes it, its annual fee, and a catalog of its credits and earn rates. It exists so that a card needs nothing typed.

- **Matching.** When a card is read from a page, added by hand, or found at start-up with no product chosen, its name is compared with the issuer's products: the label the page gives, then the nickname, then whatever is in the product field. The bank's name and filler ("card", "Visa", "Signature", "Rewards") are dropped, and what is left must be exactly one product's words. "Sapphire Reserve" is the Chase Sapphire Reserve; "Delta SkyMiles Platinum Card" is not the Platinum Card. A wrong product brings a wrong fee and wrong credits, so a near miss is no match.
- **What a match sets.** The product, and the annual fee while the card's own is zero. A fee the owner typed or a statement showed is kept.
- **The owner's choice wins.** `cards.product_by` records who chose: nobody, `match`, or `owner`. A product the owner picked is never changed, whatever a page says later.
- **The catalog.** At start-up each standard product's credits and earn rates are offered to the catalog once. A product the catalog already has a rule or a rate for is left as it is, and what the owner changes or deletes afterwards is not put back. A point value is stored only for a program that has none, at one cent.
- **It goes stale.** The list is written by hand and carries the day it was last checked. A later release can add products; it does not rewrite ones already offered.
- A bank whose page does not name the card (U.S. Bank, PayPal and Bank of America today) gives nothing to match, so the product comes from the nickname or from the owner.

### The card's year

Added after phase 4. The owner should not have to type what a statement already says: when the annual fee hit, and that a credit was used.

A reconcile run reads two more things from the transactions it already has.

- **Annual fees.** A charge whose description holds one of the `fee_texts` setting's entries, as whole words, is the card's annual fee (`reconcile.IsFee`). The earliest one is stored as `cards.fee_first_on`, and the latest one's amount becomes the card's fee when the owner entered none. Both are recomputed from the transactions on every run, so a run changes nothing the second time.
- **Credits.** A credit rule can carry a `statement_text`: words the posted credit's description holds. A posted credit on a card of the rule's product that holds them, and that no expectation has claimed, is recorded as a use of the credit in the window that holds the day it posted, cut down to what is left there (`credit.Store.RecordPostedIn`). The use is matched to that transaction at once, so it counts as confirmed value. A credit paid back purchase by purchase becomes several uses of one window.

The membership year is counted from `card.Card.YearAnchor`: the open date when the owner entered one, and otherwise `fee_first_on`. Anniversary credit windows, the fee review and value per year all follow it.

| Question | Answer | Where |
| --- | --- | --- |
| When does the membership year begin and end? | The anniversaries of the year anchor either side of today. With neither date known, the calendar year, and said to be so | `card.MembershipYear`, `year.Basis` |
| When is the next fee? | A year after the fee last posted; with no fee on a statement, the next anniversary. A fee due in the last 45 days that no statement shows is reported as overdue, not silently moved a year on | `reconcile.FeeDue` |
| Was a credit used this year? | The window open today, with its uses | `credit.Status` |
| When does it renew? | The first day of the next window | `credit.Next` |

`year.Of` is pure and puts those together for one card, with the list of what is ahead (each credit's lapse and renewal, the fee, the next year), soonest first. `GET /years` returns it for every open card, and the dashboard's Cards page shows it.

What this does not do:

- A credit the issuer applies at checkout never shows as a statement line, so it is still checked off by hand.
- A use read from a statement and then taken back by hand returns on the next run, while the rule keeps its `statement_text`: the statement still says the credit posted.
- Nothing is read from an issuer's account pages. The extension still opens offers pages only.

## Cross-cutting

- **Config.** Flags and environment: listen address, database path, token, zone, push settings. Everything the owner tunes day to day lives in `settings` and is changed from the dashboard.
- **Time.** Instants are stored in UTC. "Today" is the date in the owner's configured zone.
- **Errors.** Each package exports sentinel errors (`offer.ErrInvalidTransition`). The API maps them to codes.
- **Security.** No password, cookie or full card number is stored or sent. The token is compared in constant time. Cross-origin requests are accepted from the extension's origin only. `offer_events` and `add_attempts` are insert only.
- **Testing.** Table tests for pure code. Storage tests against a real SQLite file in a temporary directory. API tests end to end with `httptest` and golden captures. Fixtures are synthetic.
- **Operations.** One binary and one SQLite file in WAL mode. A nightly `VACUUM INTO` writes the backup. Restoring is copying a file.

## Requirement coverage, phase 1

| Requirement | Answered by |
| --- | --- |
| O1 capture | Extension adapters, `offer.Capture`, `Ingestor.Ingest` |
| O2 store | `offer.Offer`, `offers` |
| O3 automatic adding | `offer.Planner`, `AddPlan`, the extension's add loop |
| O4 one-card hold | `card.OfferScope`, `offer.HoldOneCard`, the sweep, `Service.Pick` |
| O5 manual entry | `Service.AddManual` |
| O6 rank and filter | `queue.Rank`, `offer.Filter` |
| O7 watchlist | `merchants.watch`, `offers.starred`, the wanted rule |
| O8 used | `Service.MarkUsed`, `Service.UnmarkUsed` |
| O9 expiry alerts | Offers as a `queue.Source`, `notify.Policy` |
| O10 freshness | `captures`, `issuers.stale_after_days`, `capture_stale` items |
| O11 add log | `add_attempts`, `offer_events` |
| S1 push, S4 floor | `notify.Policy`, `notify.Notifier`, `alerts_sent` |
| S2 dashboard | `GET /queue`, `GET /offers` and the owner actions |
| S3 widget | `GET /summary` |

## Build order, phase 1

1. `internal/sqlite`: the migration runner and storage for cards, merchants, offers and captures.
2. Ingest and the add planner, tested with golden captures.
3. The API: captures, add reports, queue, offers; token auth.
4. The extension shell and a first adapter that only captures.
5. The offers `Source`, alert policy and a first push transport.
6. The dashboard: queue, offers list with filters, held picks, manual entry.
7. Adding, for the first adapter. Then the remaining adapters, one at a time.

Capture comes before adding on purpose. Reading is harmless when it breaks; adding is the part that touches an account.

## Decisions taken while building

| Decision | Taken | Why |
| --- | --- | --- |
| Which offers enter the queue | Wanted only; the `queue_all_added` setting switches to every added offer | The design's default, left for the owner to change |
| Picks at a one-card issuer | Every shared offer is held for a pick. Card advice recommends the card that earns most at the store, and says nothing when no card earns more | As O4 asks; a recommendation with no basis would be a guess |
| The one-card rule of each issuer | Set by the owner per issuer; `unknown` behaves as one card | Issuers do not document it |
| Push transport | ntfy, self-hosted or not, by topic address. With none set up, pushes go to the server log | One HTTP request, no vendor account, an Android app exists |
| Widget | A native Android app in `android/` that reads `GET /summary` | A web page cannot be a home screen widget |
| Location trigger | The Android app hands the saved places to Android's geofencing (Google Play services). On entering one it asks `GET /places/{id}/advice` and shows the notification itself, once a day per place. `POST /location` stays for phone automation without the app | The position never leaves the phone: only the id of the saved place reached is sent. The framework's own proximity alerts are too slow in the background to catch a store visit |
| Phone app | The dashboard in a web view that stays on one origin, with the token handed to the page by the app. Two modes: the engine on the phone, or a server | One client to maintain. The bridge is only ever offered to the dashboard's own page |
| The engine on the phone | The server, built as a static `linux/arm64` binary and started as a child process from the app's native library directory. The launch's secret is the API token. arm64 only | The build stays `go build`, with no NDK; the contract is small and tested on a laptop; the engine cannot outlive the app. x86_64 would need the SQLite runtime's legacy system calls patched, which is not done |
| What the engine leaves out | Pushes through ntfy, the SimpleFIN feed and the nightly copy | A static Go binary on Android has no DNS resolver set up, and the extension cannot reach a phone. A server does all three |
| Installable dashboard | A manifest, raster icons and a service worker that fetches the shell from the server first and keeps it for offline. It never handles `/api/`; the page keeps the last answer to each read itself, to show when the server cannot be reached | Installable without a build step, and a reply with the owner's data is never cached |
| Versions | `vYEAR.MONTH.PATCH`: the commit's month in UTC and the commit count, stamped at link time. A release is a commit whose version `CHANGELOG.md` names | The same commit always builds the same version, and nothing needs bumping |
| Install | `scripts/quickstart.sh`: build or download, back up, swap, health-check, roll back. It makes the API token on a first install | One command on a Raspberry Pi, safe to run again |
| Transaction feed | A SimpleFIN bridge, read-only, with CSV import always available. The access address comes from the server's environment and is never stored in the database | It is a feed that cannot move money, and it needs no bank password here |
| Portal rates | Entered by hand as deals, with a link out to a comparison page per store (`portal_link_template`) | No portal publishes its rates for programs to read |
| Catalog of card products | None ships. The owner enters credits and earn rates, or imports a file in the format of `examples/catalog.example.json` | Nothing is copied from another product's catalog, and the terms change too often to ship |
| Dashboard | Plain HTML, CSS and JavaScript embedded in the binary; no build step and no third-party code | One binary to deploy, and a page that loads nothing from elsewhere |
| Composition root | `internal/server`, since `internal/stack` is the stacking package | |
| Dated items | One `dated_items` table for bonus goals, rotations and certificates | They differ by two fields |
| Statement matching | A known amount matches a credit of exactly that amount on the same card; an unknown amount matches a credit that names the merchant. Anything else waits for the owner | A wrong match would hide a missing credit |
| Where the membership year comes from | The open date the owner entered, else the day the first annual fee posted, else the calendar year. The dashboard says which | The owner's word outranks a statement, and a fee posts up to a statement after the anniversary, so the fee's day is an estimate |
| When the next fee is due | A year after it last posted, whatever the open date | Issuers repeat the posting day, which is not the anniversary |
| What an annual fee looks like | The `fee_texts` setting: "annual membership fee", "annual fee", "member fee" to start with | Issuers word it differently, and none of the wordings has been checked against a real statement |
| Which window a credit use counts in | The one that holds the day it was used, not the one it was recorded against | A card's windows move when its open date is entered later; what was used must stay used |

Still not checked against the real thing:

- Every adapter's selectors and hosts are written from public descriptions of the issuer pages and marked `verified: false`. None has been run on a live page. Each needs its selectors confirmed in a browser before capture is trusted, and again before `auto_add` goes on.
- The SimpleFIN client follows the published protocol and is tested against a fake bridge only.
- The default `fee_texts` and any `statement_text` are guesses at how issuers word a statement until one is imported. A fee or credit that is not picked up needs its wording added.
- The default portal comparison link is a guess at that site's address format.
- The Android app builds, passes its unit tests and lint, and has not been run on a phone or an emulator. The web view, the engine starting under Android, geofencing and the permission prompts are all unchecked. The unit tests do start the real engine through the real launcher, on the build machine.
- The quickstart was run end to end (install, upgrade, a failed upgrade rolled back, uninstall) with a stand-in for `systemctl`, not under systemd. Release mode has nothing to download until a release exists.
- The release workflow has never run.

## Risks

- **Issuer pages change without notice.** Adapters are versioned and independent, every capture names the adapter that made it, and a broken adapter surfaces as a stale card.
- **The one-card rule is not documented by issuers.** The default treats every issuer as one-card until the owner says otherwise.
- **Holding every shared offer may mean many picks.** Where most offers show on every card, a sweep can leave dozens held. Bulk pick keeps that to a few presses; the default-card option above removes it.
- **Merchant names are messy.** Aliases and merge absorb it, and unmatched names are flagged rather than guessed.
- **Automated adding may be against an issuer's terms.** It is off per issuer until the owner has checked and switched it on.
- **Bilt, PayPal and Banana Republic have no precedent for automated capture.** Their adapters come last and may end as capture only, or as manual entry.
