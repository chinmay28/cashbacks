# Changelog

Releases are `vYEAR.MONTH.PATCH`, a calendar version taken from the commit:
YEAR.MONTH is the month it was committed (UTC) and PATCH is the repository's
commit count, so `v2027.1.42` is commit 42, made in January 2027. See
[`internal/version/version.go`](./internal/version/version.go) and
[`scripts/version.sh`](./scripts/version.sh).

Each section below is the body of the corresponding GitHub release;
[`.github/workflows/release.yml`](./.github/workflows/release.yml) reads it
straight out of this file. The heading is also the gate: a commit on `main`
whose version has a section here is released as that version, and any other
push to `main` is not a release. A `v*` tag (or a `release/v*` branch) works
too. A heading must name the tag exactly: the workflow refuses to publish a
tag that is not the version its commit builds, or one this file does not name.

To cut a release, rename the section below to the version the release commit
will build (`scripts/version.sh` prints the current one; the commit that
renames the heading is one more).

## v2027.1.36

- **The version is under the app's name in the header**, as a two-line
  lockup, in place of the line at the foot of the page. It is the same
  `vYEAR.MONTH.PATCH` the server and the release carry.
- **The extension's popup says what it makes of the page**: which reader
  the page gets (offers or transactions, and its version), or that nothing
  reads it, or that the page needs a reload, with the extension's own
  version. For when a page shows no panel.
- Chase pages of transactions other than a card's summary page now get a
  panel too, which says the page was not recognised and offers Copy page
  details.
- **U.S. Bank: the panel asks which card.** Its deals page and its account
  dashboard never say which card they are for, which is why the page was
  "not recognised". The panel now lists the credit cards the page
  mentions; press one. For deals the choice is remembered (it is the card
  on the options page). Checking and savings accounts are never offered.
- **U.S. Bank transactions are read** from the account dashboard, the same
  way as Chase's. The dashboard has one address for every account, so the
  panel asks which card at every reading and remembers nothing: press the
  card whose transactions are on screen. Unverified: pending rows.
- **Each credit says when it was last used**, on the Queue and on Credits:
  the day, the amount and, when it was read from a statement, the
  statement's words; or "No use on record". A use is read from your
  transactions when the credit has statement text (Credits, edit the
  credit); the Sapphire Reserve travel credit ships with it, the others
  ship without, since the banks' wording is not known here.
- **Transactions can be pulled by another program**:
  `GET /api/v1/transactions/export?from=YYYY-MM-DD&to=YYYY-MM-DD` returns
  the transactions that posted in those days, each one an item of
  CountRoster's transaction import (`date`, `description`, `amount`,
  `account`). Cashbacks sends nothing anywhere by itself; CountRoster asks,
  when you tell it to, for the days you name.
- **The dashboard and the Android app work while the server is
  unreachable.** They show the data saved at the last read, under a bar
  that says so and from when, and update when the server is back. The
  server is looked for five minutes after it was found missing, then after
  10, 20 and 40 minutes, then every hour; **Try now** looks at once.
  Nothing can be changed meanwhile. The saved data is in the app's own
  storage on the device, and is dropped when the token is refused.

## v2027.1.35

- **Archive an offer you do not want to see.** Each offer has an Archive
  button. An archived offer leaves the offers list, the queue and the
  alerts; the same offer on your other cards goes with it, and it stays
  archived when the page is read again. Tick **Archived** above the list
  to see what you put away, and **Bring back** to return it.
- Archiving changes nothing else: the offer is still read, still added
  where adding is on, and still counts in card advice.

## v2027.1.34

- **Chase transactions are read from the card's page.** The reader is
  rewritten from an outline of the live page: open a Chase card's summary
  page and the extension reads the transactions table and sends it. The
  card comes from the page's title. Not yet confirmed in use: how a credit
  or a payment is signed, and whether the date shown is the day of the
  purchase or the day it posted.
- The page outline leaves out the options of closed drop-downs.

## v2027.1.33

- **The queue is soonest first.** It was ordered by dollars at risk per day
  left, which put a large offer due in two weeks above a small one due
  tomorrow, and treated anything with no end date as due today. What
  lapses first is now at the top; items due the same day go by value; and
  items with no date (an offer with no end shown, a reminder to read a
  card's offers) come last.

## v2027.1.32

- **Cards set themselves up.** The server ships about forty standard card
  products across Chase, American Express, Capital One, Citi, Bank of
  America, U.S. Bank, Wells Fargo, Bilt and PayPal. A card whose name
  matches one gets the product, its annual fee, its credits and its earn
  rates with nothing typed: when the extension reads it, when it is added
  by hand, and for cards already there when the server starts.
- **Your choice is kept.** Pick another product on the card and it is never
  changed back. A fee you typed, or one read from a statement, is kept too.
- The product list on a card shows the standard products, the card's own
  bank first. A standard card with no fee says "No annual fee".
- Capital One, Citi and Wells Fargo are issuers from the start.
- The shipped fees, credits and rates were written by hand as of June 2026
  and are yours to correct under More → Catalog; what you change or delete
  is not put back.

## v2027.1.31

- **Adding on Chase carries on after the first offer.** Pressing a tile's
  add icon adds the offer and opens the offer's own page, where the
  extension stopped. It now goes back to the hub after each one. An offer
  the hub lists twice (carousel and full list) is no longer skipped.
- **A start on reading transactions with the extension.** The server takes
  a reading of a card's activity page (`POST /transactions/readings`):
  posted transactions only, recognised by day and amount so that a page
  read twice, or a page and a CSV export, add nothing twice. The Chase
  reader's selectors are guesses until its live page has been outlined.
- **Copy page details in the extension's popup**, on any issuer page, for
  a page no reader matches yet.

## v2027.1.30

- **Offers are added, not only captured.** Adding was off for every issuer
  until switched on, and every issuer's one-card rule was unknown, which
  held offers back. It now starts on for Amex, Chase, PayPal and U.S. Bank
  (Amex: one card only; the others: every card). Switch it off per issuer
  under Cards. Bank of America stays off: its list has no add control.
- **Chase's add control is pressed.** It is an icon the extension used to
  leave alone. Whether Chase then shows the offer as added is still
  unseen, so a first run may report adds as failed.
- **A partial reading counts as a reading.** The queue no longer says a
  card's offers were "never read in full" when its page is one that is
  never read whole, and such a card no longer holds back the others.
- The extension's panel says why a reading was partial.
- **Cards:** the product is picked from the catalog's products instead of
  typed, and a card whose fee is not known says "Fee not set", not "No
  fee". The offers page does not show the fee: it is typed, or read from
  the fee on an imported statement.

## v2027.1.28

- **The extension reads the Amex, Bank of America, Chase, PayPal and U.S.
  Bank offers pages.** The five adapters now follow the live pages. Only
  Amex shows an end date; the others' offers are kept as "no end date
  shown": they have no deadline and leave when the page stops listing
  them. Amex, Bank of America and PayPal captures are partial for now:
  offers are added and updated, none is marked gone.
- **Bank of America's deals are read on `deals.merchant-rewards.com`**,
  where they open.
- **Bank of America and PayPal need the card's last four digits** on the
  options page too.
- **U.S. Bank needs the card's last four digits** on the extension's
  options page: its deals are not one card's, and the page lists every
  account.
- **Copy page details** in the extension's panel puts an outline of a page
  on the clipboard, for fixing an adapter. It reads no form value, link,
  cookie or storage, masks any run of five or more digits, and sends
  nothing.
- Not yet: adding an offer on Chase or U.S. Bank, and recognising one that
  is already added at any of the five. Bank of America's list has no add
  control at all. These are guesses until seen on
  the live page.

## v2027.1.21

- **Android: no empty band above the header or below the tabs.** The app
  and the page inside it each left room for the status bar and the
  navigation bar. The app now leaves it once.
- **The browser extension is attached, built** (`cashbacks-extension.zip`,
  with its `.sha256`). Unzip it, open `chrome://extensions`, switch on
  Developer mode and **Load unpacked** the folder; no Node is needed. The
  quickstart ends by saying so.
- The server binaries are the same as v2027.1.20's apart from the version
  and the dashboard's styles.

## v2027.1.20

- **The card's year, read from your statements.** Import a statement (CSV or
  the feed) and each card on the Cards page shows its member year, the
  annual fee as it last posted and when it is due again, and for each credit
  what is used and the day it renews, with a list of what is coming up.
- **Credits check themselves off.** Give a credit the words its statement
  line holds (More → Catalog, "How it reads on a statement", such as
  `travel credit`), and a posted credit is recorded as used and counted as
  confirmed value. A credit paid back purchase by purchase adds up.
- **Annual fees are read.** A fee on a statement dates the member year of a
  card with no open date and fills in a fee you did not enter. The fee
  review in the queue now expects the fee a year after it last posted. The
  wordings looked for are a setting ("How an annual fee reads on a
  statement").
- A credit use counts in the window that holds its date, so entering a
  card's open date later loses nothing already used.
- The database gains migration 0005 on first start; the quickstart backs the
  database up before it upgrades.

## v2027.1.19

- **The Android app is attached** (`cashbacks-android.apk`, with its
  `.sha256`). v2027.1.18 was published without it: the check that vouches
  for an APK could not read the signing certificate from the build tools on
  the release runner and refused it. The check now reads either form the
  tools print, and says so when it cannot read one.
- The server binaries are the same as v2027.1.18's apart from the version.

## v2027.1.18

The first release.

- **The server** (`cashbacksd-linux-arm64`, `cashbacksd-linux-amd64`, a
  `.sha256` beside each): offers, credits, card advice with stacking, and
  proof of payoff, with the dashboard embedded. Install or upgrade it with
  `scripts/quickstart.sh`.
- **The dashboard as an app**: installable from a browser over https, with a
  shell that opens offline. The API is never cached.
- **The Android app** (`cashbacks-android.apk`): the same dashboard, running
  on the phone itself or connected to a server, with the home-screen widget
  and arrival alerts that name the card to use at a saved store. Later
  releases install over it and keep its data; the release workflow checks
  each APK against the one before it and publishes none it cannot vouch for.
- **The browser extension** is built from source (`extension/`).
