# Cashbacks browser extension

A Manifest V3 extension for Chrome, Edge and Brave. While you are signed in to a card issuer and have its offers page open, it reads the offers on the page, sends them to your own cashbacks server, and adds the offers the server's plan lists, one at a time. Its popup shows which card to use on the shop in the active tab.

## Status: selectors are unverified

**Five adapters follow the live page; none is fully checked.** Amex, Bank of America, Chase, PayPal and U.S. Bank take their offers, merchants and headlines from outlines of the live pages (January 2027). What an added offer looks like there, and adding one, are still guesses: on Chase the add control is an icon, which is pressed as a person would press it. On Amex it is not known where offers already on the card are listed, so its captures are sent as partial and nothing is marked gone. PayPal is the same: its cards show no end date and no card, so set the card's digits for PayPal on the options page. Bank of America's deals open on `deals.merchant-rewards.com`: no end date, no card (set its digits on the options page), partial captures, and no add control on a tile, so nothing is added from the list. The other two adapters are best guesses written without sight of the real pages. Every adapter is marked `verified: false`, and the on-page panel says so.

Chase and U.S. Bank show no end date on their tiles, so their offers are recorded with none ("no end date shown") and leave when the page stops listing them. U.S. Bank's deals belong to the customer and not to one card, and its page lists every account: the panel asks which card and lists the credit cards the page mentions; press one and the deals are filed under it from then on (it is the card on the options page, which can also be typed there). U.S. Bank's account dashboard is read for transactions the same way as Chase's, except that the panel asks which card at every reading, since the dashboard has one address for every account.

Expect each adapter to show "Page not recognised" until you have tuned it (see [Tuning an adapter](#tuning-an-adapter)). That is the safe failure: a page the adapter cannot read sends nothing to the server.

When that happens, press **Copy page details** in the panel. It puts an outline of the page on the clipboard: what each of the adapter's selectors matched, the structure of the first two things that look like offers, and the elements that look like the card's name. That text is what a selector fix needs. It is made only when you press the button and it goes only to the clipboard. Form values, links, cookies and storage are not read, and any run of five or more digits is masked; a card's last four digits stay. Read it before you paste it anywhere.

On a page that belongs to one card (Chase), when no selector finds the card's name the page's only masked four digits outside the offers ("...0806") are taken as the card. Two different ones on the page and nothing is read. While an adapter is unverified the button stays in the panel after a reading too, so a page that reads can still be described.

The built extension loads in Chrome and Brave and its panel works on a stand-in page. No live issuer page is read yet.

## Get it

Each [release](https://github.com/chinmay28/cashbacks/releases/latest) carries the built extension as `cashbacks-extension.zip`. Download it, unzip it, and go to [Load it](#load-it) with the unzipped `cashbacks-extension` folder. No Node is needed.

The last step stays by hand. A browser takes an unpacked extension only from its owner, through **Load unpacked**; no installer may do it, and the one-click alternative is the Chrome Web Store, where this extension is not published.

## Build

Only to change it. Needs Node 22.

```sh
cd extension
npm install
npm run typecheck
npm test
npm run build      # writes dist/
```

## Load it

1. Open `chrome://extensions` (`edge://extensions`, `brave://extensions`).
2. Turn on **Developer mode**.
3. **Load unpacked** and pick the unzipped `cashbacks-extension` folder, or `extension/dist` if you built it.

After a rebuild, press the reload arrow on the extension's card and reload the issuer tab.

## Configure

The options page opens on install (later: the extension's **Details → Extension options**, or **Options** in the popup).

1. **Server address**: where your cashbacks server listens, for example `https://cashbacks.example.net`. A path prefix is kept; a trailing `/api/v1` is optional.
2. **Access token**: the server's bearer token.
3. **Save.** The browser asks whether the extension may reach that one origin. Say yes; nothing is saved if you decline.
4. **Test connection** calls `GET /api/v1/summary` and shows the answer.

**Cards the page does not name.** The server needs the card's last four digits with every capture. If an issuer's offers page does not show them (PayPal and Bilt are the likely ones), enter them in the table on the options page. Digits shown on the page always win over the ones you enter.

Automatic adding is off on the server for every issuer until you turn it on there. Until then the plan is empty and the extension only captures.

## What it does on an offers page

1. The content script is injected on the issuers' signed-in sites. It looks at the address only, until the address is an offers page an adapter matches.
2. The adapter reads the page: it scrolls, presses "show more", and switches between the "available" and "added" lists where an issuer splits them.
3. The capture goes to the background worker, which posts it to `POST /captures`. On a network failure or a 5xx answer the same capture, with the same id, is sent again (three tries). **Send again** in the panel also reuses the id.
4. If the answer carries a plan, the adds run in order. Each one presses one add control, waits for the page to show the offer as added, and is reported to `POST /adds/reports` before the next starts. The first add that does not end as `added` stops the run, and the rest are reported `skipped`.
5. A panel in the corner of the page shows what happened: offers captured, adds done, offers held for your choice of card, and the other cards whose offers pages the server wants opened first.

A card is read once per page load, and again when the page switches to another card. **Read again** in the panel reads on demand. A tab that starts more than three automatic readings in a minute is paused until you press **Read offers**.

What is sent, and what is not:

| Case | What happens |
| --- | --- |
| No offer found by any selector | Nothing is sent. Panel: "Page not recognised". |
| The page does not show the card and no digits are set in options | Nothing is sent. |
| An offer's expiry date cannot be read | That offer is left out and the capture is sent with `complete: false`, so the server marks nothing gone. |
| An offer's merchant cannot be read | Same as above. |
| An offer's reward text cannot be parsed | The offer is sent as `fixed_back` with `amount_cents: 0` ("value unknown"), with the raw text in `title`. |
| The list would not stop growing, or a list tab was still switching | The capture is sent with `complete: false`. |

## Transactions

On a card's activity page the extension reads the posted transactions and sends them to the server, which matches them to offers and credits as it does a CSV import. Nothing is pressed. Pending rows are left out. The server recognises rows it already holds, so a page can be read any number of times, and after a CSV import of the same days.

Only Chase has a reader (`src/activity/chase.ts`), written from an outline of the live page: a card's summary page, whose table of transactions it reads. It stays marked unverified until a reading has been checked against the page. The extension's popup has **Copy page details** on any issuer page, including one no reader matches: open the card's activity page, press it, and the outline on the clipboard is what the reader is written from. It shows two transactions as the page words them.

## Safety rules the code keeps

- It reads no cookies, no `localStorage` or `sessionStorage`, no form values and no password fields. A test scans the source for these.
- It reads only pages whose address matches an adapter's offers-page pattern. On every other page of an issuer's site it does nothing.
- `read` presses only "show more" controls and list tabs. It never presses a control inside an offer or one that matches an add selector.
- `add` presses exactly one add control for one planned offer, then reads that offer again. No confirmation within 10 seconds is reported as `failed`.
- It adds only what the server's plan lists. An offer that is not on the page, or that matches more than one offer on the page, is not pressed.
- Adds run one at a time and stop at the first failure or when the page is no longer the offers page.
- Every network request is made by the background worker, to the configured server. Redirects are refused, so the token goes nowhere else.
- It never types anything and never signs in.

Permissions in `manifest.json`:

| Permission | Why |
| --- | --- |
| `storage` | The server address, token and last-capture status, in `chrome.storage.local`. |
| `activeTab` | The popup reads the active tab's hostname when you open it, for advice. |
| Content script on the seven issuers' hosts | Reading and adding offers. These hosts are the extension's only site access. |
| `optional_host_permissions`: `https://*/*`, `http://*/*` | Grants nothing by itself. It lets the options page ask for your server's single origin, which cannot be known in advance. |

There is no `<all_urls>`, `cookies`, `webRequest`, `tabs` or `scripting` permission, and no `host_permissions` entry.

## Advice popup

Click the extension's icon on a shop's site. The popup sends the tab's hostname to `GET /advice?domain=<host>` on your server and shows the best card with its reasons, the offers you hold for that merchant, and deals that stack. On an issuer's own site, or a page that is not http(s), it shows the last capture's status and sends nothing.

## Layout

| Path | What it is |
| --- | --- |
| `src/wire.ts` | The server's JSON types. The Go originals are in `internal/offer`. |
| `src/adapter.ts` | The `IssuerAdapter` interface. |
| `src/adapters/engine.ts` | The shared reader and adder that every adapter is built on. |
| `src/adapters/<issuer>.ts` | One declarative spec per issuer. |
| `src/adapters/registry.ts` | The list of adapters. |
| `src/parse/` | Reward text, expiry dates, last four digits, money. |
| `src/runner.ts` | Read, send, then carry out the plan. |
| `src/content.ts`, `src/panel.ts` | The content script and its status panel. |
| `src/client.ts`, `src/background.ts` | The server client and the service worker. |
| `src/options.*`, `src/popup.*`, `src/ui.css` | The options page and the popup. |
| `fixtures/` | Invented offers pages for tests. Never a copy of a real page. |
| `test/` | Vitest tests. |

## Tuning an adapter

An adapter is a spec: lists of candidate selectors, tried in order. To make one work on the live page:

1. Sign in, open the card's offers page, and open DevTools.
2. Check the address against `hosts` and `path` in `src/adapters/<issuer>.ts`. `path` is tested against the path, query and hash together. If the host is new, add it to `hosts` **and** to `content_scripts.matches` in `manifest.json`; a test fails if the two differ.
3. In the console, try each selector group until it returns the right elements:

   ```js
   document.querySelectorAll('[data-testid="offer-card"]').length   // offerCard: one per offer
   ```

   Put the selector that works first in its list. The groups are:

   | Key | Must match |
   | --- | --- |
   | `offerCard` | One element per offer. The first selector with any hit is used for the whole page. |
   | `merchant`, `title`, `terms`, `category`, `expiry` | Inside an offer card. `"img@alt"` reads an attribute instead of text. |
   | `issuerRef` | The issuer's own offer id. `"@data-offer-id"` reads an attribute of the card itself. Leave it out if the page has no stable id. |
   | `addedMarker` | Inside or on an offer card only when the offer is already on the card. |
   | `addButton` | The add control inside an offer card. |
   | `cardLabel` | The element that names the card in view with its last digits. |
   | `loadMore` | "Show more" controls outside the offer cards. |
   | `lists` | `single` when one list shows available and added offers; `tabs` with a selector for each tab when they are split. |

4. Prefer stable hooks (`data-*` attributes, ARIA roles and labels) over generated class names.
5. Make the fixture in `fixtures/<issuer>.html` follow the structure you found, with invented merchants and your own markup. Do not paste the issuer's HTML.
6. Raise `version` in the spec. Set `verified: true` only after a capture of the live page matched what you see on it, available and added offers alike, and one add was confirmed by the page.
7. `npm test && npm run build`, reload the extension, reload the page.

Tune with the server's `auto_add` off for that issuer, so that the first runs only capture.

Known limits of the engine:

- Whether an offer is visible is judged by the `hidden` attribute, `aria-hidden` and inline styles, not by layout. A page that hides lists with CSS classes needs selectors that match only the list in view.
- `add` looks for the offer among the cards now in the page. On a page that removes off-screen offers from the page while scrolling, an offer out of view is reported `skipped`.
- Dates are read as US dates (month first). A date with no year is taken as its next occurrence.
