# Requirements

Agreed 31 December 2026. The design that answers them is in [design.md](design.md).

## Goals

The app shows every dollar of card value about to expire across all of your cards, says how to capture it, and confirms it posted.

Four leaks are in scope:

- Limited-time offers that are never added, or expire before the spend happens
- Recurring statement credits that lapse unused
- Purchases paid with the wrong card, or without a portal or gift card discount that stacks
- No record of which credits posted, or whether a card earned its annual fee

Measures of success:

- No offer or credit worth $10 or more expires without reaching you first.
- Weekly upkeep stays under 15 minutes.
- Every card shows value captured against its annual fee.

## Phases

Missed offers ship first; each later phase adds one new kind of data.

1. **Offers.** Capture offers from issuer sites, add them in your session, and alert before they expire. Needs a browser extension for Chrome, Edge and Brave on a computer.
2. **Credits.** Track each card's recurring credits with reset dates and alerts. Needs a benefits catalog, entered by hand or in bulk.
3. **Card advice and stacking.** Lookup at checkout first, then online shopping, weekly plan and location. Needs earn rates for every card and a list of stacking deals.
4. **Proof of payoff.** Match expected credits to statements and total each card's value against its fee. Needs transaction import.

Phase 1 is the least predictable piece, because it reads issuer pages that can change without notice. Phase 2 needs no outside data and can be built alongside it.

## Functional requirements

Each row is one testable requirement.

### Offers (phase 1)

| ID | Requirement |
| --- | --- |
| O1 | Capture every available and added offer per card from the offer pages of Amex, Chase, Bank of America, US Bank, Bilt, PayPal and Banana Republic while you are signed in. |
| O2 | Store each offer's merchant, reward, minimum spend, reward cap, expiry date, card and status (available, added, used, expired). |
| O3 | Add every new offer automatically whenever an offers page is open in your signed-in browser session. |
| O4 | Where an issuer allows an offer on only one card, hold it for your choice instead of auto-adding, and recommend a card. |
| O5 | Accept offers typed in by hand for issuers without capture. |
| O6 | Rank offers by dollars at risk and days left, with filters for merchant, card, category and expiry. |
| O7 | Mark offers at merchants on a watchlist you keep, so relevant ones stand out from the rest. |
| O8 | Record an offer as used, by hand in phase 1 and from transactions in phase 4. |
| O9 | Alert before an added offer expires with its spend still unmet. |
| O10 | Show when each card's offers were last captured, and remind you to reopen the offers pages on a computer when a capture goes stale. |
| O11 | Log every add with its time, card and offer. |

### Credits (phase 2)

| ID | Requirement |
| --- | --- |
| C1 | Hold each card's recurring credits: amount, cycle, reset basis (calendar year or card anniversary), qualifying purchase and any enrollment needed. |
| C2 | Enter cards and credits fresh, from a starter catalog where one exists; CSV import covers bulk entry. |
| C3 | Generate each credit's current and upcoming windows from its rule and the card's open date. |
| C4 | Set each deadline a configurable number of days early, to allow for slow-posting charges. |
| C5 | Track each window as unused, partly used, used or expired, with check-off by hand and partial amounts. |
| C6 | Alert before a window closes with value still unused. |
| C7 | Put sign-up bonus spend deadlines, rotating categories and free-night certificates in the same queue. |

### Card advice (phase 3)

| ID | Requirement |
| --- | --- |
| A1 | Hold each card's earn rates by category, with caps, rotating categories and activation state. |
| A2 | Lookup at checkout: given a merchant or category and an amount, name the best card. |
| A3 | Count added offers, open credits, caps and stacking deals in every recommendation, and show the reason. |
| A4 | Online: show the best card and any matching offer while you browse a merchant site. |
| A5 | Weekly plan: assign a list of planned purchases to cards so expiring value is captured first. |
| A6 | Location: notify you of the best card when you arrive at a known merchant. |
| A7 | Compare cash back and points using a cents-per-point table you set. |

### Stacking (phase 3)

| ID | Requirement |
| --- | --- |
| K1 | Hold stacking deals per merchant: cashback portals such as Rakuten, points and miles portals, and discounted gift cards such as those sold at Costco and through DoorDash, plus promo codes and coupons. |
| K2 | Store each deal's merchant, source, rate or price against face value, limits and end date. |
| K3 | For any merchant, show every layer together: portal, card offer, gift card discount and best card, with the combined return. |
| K4 | Record which layers combine for a merchant and which cancel each other; show an unconfirmed stack as unconfirmed. |
| K5 | Link each offer and each card recommendation to the stacking deals for the same merchant. |
| K6 | Put any stacking deal that has an end date into the same expiry queue and alerts. |

Portal rates change too often to type in within a 15-minute weekly budget, so they are looked up on demand or by link. Only deals you save are stored.

### Proof of payoff (phase 4)

| ID | Requirement |
| --- | --- |
| P1 | Import transactions from CSV exports and from a read-only feed. |
| P2 | Match posted statement credits and offer credits to the ones expected. |
| P3 | Flag an expected credit that has not posted within a set number of days. |
| P4 | Total the value captured per card per membership year against its annual fee. |
| P5 | Before each annual fee date, show that card's captured value and the downgrade options you recorded. |

### Alerts and surfaces (all phases)

| ID | Requirement |
| --- | --- |
| S1 | Push: a weekly digest, plus an alert when an item crosses its lead time, each naming the dollar value and deadline. |
| S2 | Dashboard: a web page for phone and laptop with the ranked queue, filters, check-off and manual entry. |
| S3 | Widget: a phone home-screen widget showing dollars at risk this week and the next deadline. |
| S4 | Stay silent for items worth less than $10. |

## Data sources by issuer

Seven issuers get automatic offer capture in Chrome, Edge or Brave on a computer; the rest use manual entry.

| Issuers | How offers arrive |
| --- | --- |
| Amex, Chase, Bank of America, US Bank | Browser extension: capture and automatic add |
| Bilt, PayPal, Banana Republic | Browser extension: capture and automatic add, once each site's offer pages prove readable |
| All others | Manual entry |

Automating the first four is known to be workable: the [CardPointers extension](https://addons.mozilla.org/en-GB/firefox/addon/cardpointers-x) adds offers for Amex, Chase, Bank of America, US Bank, Citi and Wells Fargo without bank logins being shared.

Bilt, PayPal and Banana Republic have no such precedent in the research behind this document, so their adapters carry the most risk. Offers viewed in a phone browser or an issuer app are not captured.

Transactions for every issuer come from a read-only feed where the issuer is supported, and from CSV exports otherwise. Credits come from the catalog, not from any issuer.

Portal rates are looked up on demand or by link. Gift card deals, promo codes and coupons are saved by hand when you find one.

## Safety rules

Adding offers is the only action the app ever takes on a card account.

- It never stores or types a bank password, and never signs in by itself.
- It adds offers only inside a browser session you opened and signed in to.
- It changes nothing else on an issuer site: no payments, settings or enrollments.
- Adds run one at a time and stop at the first error or unexpected page.
- Automated adding is switched on per issuer, after you have checked that issuer's terms.
- It keeps no full card numbers; a card is a nickname, issuer, product and last four digits.
- The extension sends data only to your own server.
- It buys nothing: portal links and gift card deals are shown, never purchased for you.

## Engineering constraints

The server is one self-hosted Go program with an embedded database, reachable only over your private network.

- Small components with explicit contracts: catalog, schedule, ledger, ingest adapters, ranker, router, reconciler, notifier.
- Scheduling and ranking are pure functions covered by table tests; the HTTP API has end-to-end tests.
- Ingestion is idempotent: sending the same capture twice changes nothing.
- State writes are atomic, and an import interrupted by a crash resumes cleanly.
- Card rules, credits, earn rates and stacking deals live in data the app can import and export, not in code.
- Each issuer's page logic is a separate adapter, so one broken page cannot stop the others.
- The browser extension is TypeScript for Chrome, Edge and Brave, because the platform requires it.
- Every card carries an owner, so a second person's cards can be added later.

## Platform targets

- The capture extension runs in Chrome, Edge and Brave on a computer.
- Push alerts and the home-screen widget target Android.
- One person uses one installation, on hardware they own.
- Values are in dollars; points convert through a table you set.

## Build or buy

Offer capture is worth building, because the single ranked queue needs offer data in your own store. The rest can lean on existing tools.

| Capability | Existing option | Proposed |
| --- | --- | --- |
| Offer capture | [CardPointers](https://help.cardpointers.com/article/78-add-cardpointers-to-chatgpt) serves cards and offers over an MCP server, [reported](https://9to5mac.com/2026/03/27/cardpointers-app-can-now-integrate-with-chatgpt-and-more-save-50/) as paid-tier only | Build a read-only capture extension |
| Adding offers | The [CardPointers extension](https://addons.mozilla.org/en-GB/firefox/addon/cardpointers-x) adds offers for Amex, Chase, Bank of America and US Bank | Build it into the extension once capture works; keep CardPointers as the fallback |
| Credits catalog | [Perks Reminder](https://github.com/lifan-builds/perks-reminder): open source with an AGPL core, a benefits catalog and reset-cycle rules | Your own data, entered by hand or by CSV; study its cycle rules, and copy none of its catalog into this repository |
| Transactions | [SimpleFIN Bridge](https://beta-bridge.simplefin.org/): $15 a year, up to 25 institutions | Use it where your issuers are supported, CSV otherwise |
| Portal rates | [Cashback Monitor](https://onemileatatime.com/cashback-monitor/) compares portal rates per store and emails alerts at a threshold you set | Link out to it per merchant; store only the deals you act on |

Two things are unverified: whether a self-written program can sign in to the CardPointers MCP server, and which issuers SimpleFIN supports.

## Out of scope

Nothing below is built unless it is moved into a phase.

- Calendar entries for deadlines
- Signing in to issuers unattended, or storing bank credentials
- Any action on an issuer site other than adding offers
- Buying gift cards or clicking through portals on your behalf
- New card applications and bonus eligibility rules
- Points transfers and award redemptions
- Accounts for other users
