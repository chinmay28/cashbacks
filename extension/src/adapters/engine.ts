// The shared engine every issuer adapter is built on. An adapter is a
// declarative IssuerSpec: URL patterns plus lists of candidate selectors that
// are tried in order. The engine does the reading, the expanding of lazy
// lists, and the single click of an add.
//
// Safety rules this file keeps:
//   - It looks only at the Document it is given: no cookies, no
//     localStorage/sessionStorage, no form values, no password fields.
//   - `read` clicks only "load more" and list-tab controls, and never a
//     control that matches an add selector or sits inside an offer card.
//   - `add` clicks exactly one add control, once, then re-reads the offer.
//   - A page it cannot read is reported as not recognised; it never returns
//     an empty capture.

import { CardUnknownError, PageNotRecognisedError, type IssuerAdapter, type ReadOptions } from "../adapter";
import { outline } from "../outline";
import { parseExpiry } from "../parse/dates";
import { identify, type CardIdentity } from "../parse/last4";
import { parseReward } from "../parse/reward";
import { NO_EXPIRY, type AddReport, type Capture, type IssuerId, type PlannedAdd, type Reward, type Sighting, type SightingState } from "../wire";

/**
 * A field selector is a CSS selector, optionally followed by "@attr" to read
 * an attribute instead of the text. "@attr" alone reads the attribute of the
 * offer card element itself.
 */
export type FieldSelector = string;

export interface IssuerSpec {
  issuer: IssuerId;
  /** Raised whenever the spec changes what it reads. */
  version: number;
  /** False until the selectors have been checked against the live page. */
  verified: boolean;
  /** Exact hostnames of the issuer's signed-in site. */
  hosts: string[];
  /** Exact hostnames that serve nothing but the offers, so that every page
   *  on them matches whatever its path. */
  offersHosts?: string[];
  /** Tested against pathname + search + hash. */
  path: RegExp;
  /** Points currency when an offer says only "points". */
  pointsProgram: string;
  selectors: {
    /** One element per offer. The first selector with any visible hit wins. */
    offerCard: string[];
    merchant: FieldSelector[];
    title: FieldSelector[];
    terms?: FieldSelector[];
    category?: FieldSelector[];
    expiry: FieldSelector[];
    /** The issuer's own offer id, when the page exposes one. */
    issuerRef?: FieldSelector[];
    /** Inside (or matching) an offer card when the offer is on the card. */
    addedMarker: string[];
    /** The control that adds the offer, inside the offer card. */
    addButton: string[];
    /** Where the page names the card in view, with its last digits. */
    cardLabel: FieldSelector[];
    /** "Show more" controls outside the offer cards. */
    loadMore?: string[];
  };
  /** "optional" for a page whose offers carry no end date: such an offer is
   *  read with NO_EXPIRY in place of being dropped. Left out, an offer with
   *  no readable date is dropped, which is what shows a selector is wrong. */
  expiry?: "required" | "optional";
  /** True when the page is one card's and names it somewhere the selectors
   *  may miss: the only masked four digits outside the offers are then the
   *  card. False for a page that lists several accounts in its menus. */
  cardAnywhere?: boolean;
  /** What adding does on this page besides adding. Left out: it stays put.
   *   - `opensDetail`: the press adds the offer and opens the offer's own
   *     page. The engine then goes back to the list, so that the next offer
   *     can be added, as a person would with the back button.
   *   - `addedText`: words on that page that say the offer is now on the
   *     card.
   *   - `offeredLabel`: what an offer's aria-label holds while it can still
   *     be added. An offer that had it before the press and has lost it
   *     after is taken as added. */
  adding?: { opensDetail?: boolean; addedText?: RegExp; offeredLabel?: RegExp };
  /** True when the page lists one offer in more than one place (a carousel
   *  and the full list). Two elements that match a planned offer are then
   *  the same offer, and the first is pressed; elsewhere two matches are a
   *  reason to press nothing. */
  repeats?: boolean;
  /** True while it is not known that one reading shows every offer of the
   *  card (a second view may hold the added ones). Every capture is then
   *  sent as incomplete, so that the server marks nothing gone. */
  partial?: boolean;
  /** Optional: text of a status element or button inside the card that means
   *  "already added", for pages with no better marker. */
  addedText?: RegExp;
  /** How the page shows available and added offers. */
  lists:
    | { mode: "single" }
    | { mode: "tabs"; available: string[]; added: string[] };
}

export interface EngineEnv {
  now(): Date;
  sleep(ms: number): Promise<void>;
  uuid(): string;
  /** How long to wait for the first offer to appear. */
  appearTimeoutMs: number;
  /** Pause after a scroll, a "load more" or a tab switch. */
  settleMs: number;
  /** Upper bound on expand rounds per list. */
  maxRounds: number;
  /** How long `add` waits for the page to show the offer as added. */
  confirmTimeoutMs: number;
  pollMs: number;
  /** The page's address, to notice that a press led somewhere else. */
  href(doc: Document): string;
  /** Goes back one page, as the browser's back button does. */
  back(doc: Document): void;
}

export const defaultEnv: EngineEnv = {
  now: () => new Date(),
  sleep: (ms) => new Promise((r) => setTimeout(r, ms)),
  uuid: () => crypto.randomUUID(),
  appearTimeoutMs: 15_000,
  settleMs: 700,
  maxRounds: 80,
  confirmTimeoutMs: 10_000,
  pollMs: 250,
  href: (doc) => doc.defaultView?.location.href ?? doc.URL,
  back: (doc) => doc.defaultView?.history.back(),
};

// ---------- small DOM helpers ----------

/** An element's text as it is seen: words kept for screen readers only
 *  (".sr-only") inside it are left out, since they repeat or join what is
 *  shown ("Tory Burch" + "with"). */
function textOf(el: Element): string {
  let from = el;
  if (el.querySelector(".sr-only")) {
    from = el.cloneNode(true) as Element;
    for (const hidden of Array.from(from.querySelectorAll(".sr-only"))) hidden.remove();
  }
  return (from.textContent ?? "").replace(/\s+/g, " ").trim();
}

/** True when el or an ancestor is hidden by attribute or inline style. Layout
 *  is not consulted, so this works the same in tests and in the browser. */
export function isHidden(el: Element): boolean {
  for (let e: Element | null = el; e; e = e.parentElement) {
    if (e.hasAttribute("hidden") || e.getAttribute("aria-hidden") === "true") return true;
    const style = (e as HTMLElement).style;
    if (style && (style.display === "none" || style.visibility === "hidden")) return true;
  }
  return false;
}

/** True when el is not drawn. Unlike isHidden, an element that is only
 *  hidden from assistive technology counts as in view: issuers mark the icon
 *  that adds an offer that way, and it is the thing a person presses. */
function isOutOfView(el: Element): boolean {
  for (let e: Element | null = el; e; e = e.parentElement) {
    if (e.hasAttribute("hidden")) return true;
    const style = (e as HTMLElement).style;
    if (style && (style.display === "none" || style.visibility === "hidden")) return true;
  }
  return false;
}

function queryAll(root: ParentNode, selector: string): Element[] {
  try {
    return Array.from(root.querySelectorAll(selector));
  } catch {
    return []; // a bad selector in a spec must not break the adapter
  }
}

function matchesSel(el: Element, selector: string): boolean {
  try {
    return el.matches(selector);
  } catch {
    return false;
  }
}

function firstVisible(root: ParentNode, selectors: readonly string[] | undefined): Element | null {
  for (const sel of selectors ?? []) {
    const hit = queryAll(root, sel).find((el) => !isHidden(el));
    if (hit) return hit;
  }
  return null;
}

/** Reads the first non-empty value among the field selectors. */
function field(card: Element, selectors: readonly FieldSelector[] | undefined): string {
  for (const fs of selectors ?? []) {
    const at = fs.lastIndexOf("@");
    const sel = at >= 0 ? fs.slice(0, at).trim() : fs;
    const attr = at >= 0 ? fs.slice(at + 1).trim() : "";
    const targets = sel === "" ? [card] : queryAll(card, sel);
    for (const el of targets) {
      const v = attr ? (el.getAttribute(attr) ?? "").replace(/\s+/g, " ").trim() : textOf(el);
      if (v !== "") return v;
    }
  }
  return "";
}

function isDisabled(el: Element): boolean {
  return el.hasAttribute("disabled") || el.getAttribute("aria-disabled") === "true";
}

/** Clicks el unless it is something the extension must never touch. */
function safeClick(doc: Document, el: Element): boolean {
  const tag = el.tagName.toLowerCase();
  const type = (el.getAttribute("type") ?? "").toLowerCase();
  if (tag === "input" && (type === "password" || type === "submit")) return false;
  const form = el.closest("form");
  if (form && form.querySelector('input[type="password"]')) return false;
  if (tag === "a") {
    const href = el.getAttribute("href");
    if (href && /^[a-z][a-z0-9+.-]*:/i.test(href)) {
      try {
        if (new URL(href).origin !== new URL(doc.URL).origin) return false;
      } catch {
        return false;
      }
    }
  }
  // An icon drawn as an svg is a control too, and has no click() of its own.
  if (typeof (el as HTMLElement).click === "function") (el as HTMLElement).click();
  else el.dispatchEvent(new (doc.defaultView ?? window).MouseEvent("click", { bubbles: true, cancelable: true }));
  return true;
}

// ---------- reading ----------

export function specMatches(spec: IssuerSpec, url: URL): boolean {
  if (url.protocol !== "https:") return false;
  if (spec.offersHosts?.includes(url.hostname)) return true;
  if (!spec.hosts.includes(url.hostname)) return false;
  return spec.path.test(url.pathname + url.search + url.hash);
}

let lastPartialReason = "";

/** Why the most recent reading was partial, in words for the panel, or "". */
export function partialReason(): string {
  return lastPartialReason;
}

/** The card the page says it is showing, or null. */
export function cardIdentity(spec: IssuerSpec, doc: Document): CardIdentity | null {
  for (const fs of spec.selectors.cardLabel) {
    const at = fs.lastIndexOf("@");
    const sel = at >= 0 ? fs.slice(0, at).trim() : fs;
    const attr = at >= 0 ? fs.slice(at + 1).trim() : "";
    for (const el of queryAll(doc, sel)) {
      if (isHidden(el)) continue;
      const id = identify(attr ? (el.getAttribute(attr) ?? "") : textOf(el));
      if (id) return id;
    }
  }
  return spec.cardAnywhere ? soleCardOnPage(spec, doc) : null;
}

// "...0806", "…0806", "••••0806": digits behind a mask, which is how a page
// writes a card and not a price, a date or a count.
const MASKED_CARD = /(?:\.{3}|\u2026|[\u2022\u25cf*]{2,})\s?\d{4}(?!\d)/;

/** The card the page names outside its offers, when no selector found one:
 *  the only four digits shown behind a mask anywhere on the page. Two
 *  different cards on the page are a reason to say nothing, since offers put
 *  on the wrong card are worse than offers not read. */
export function soleCardOnPage(spec: IssuerSpec, doc: Document): CardIdentity | null {
  return soleMaskedCard(doc, spec.selectors.offerCard);
}

/** The only masked four digits on the page, outside the elements that
 *  `within` selects (offers, or transactions), or null. */
export function soleMaskedCard(doc: Document, within: readonly string[]): CardIdentity | null {
  const all = maskedCards(doc, within, 2);
  return all.length === 1 ? all[0]! : null;
}

// Accounts that are never a card: a bank's menu lists them beside the cards.
const NOT_A_CARD = /\b(?:checking|savings|deposit|money market|loan|mortgage|certificate|brokerage|investment)\b/i;

/** The cards the page mentions outside the elements `within` selects, for
 *  the owner to pick from when the page does not say which one it is for.
 *  Accounts named as anything but a card are left out. */
export function cardChoices(doc: Document, within: readonly string[]): CardIdentity[] {
  return maskedCards(doc, within, 12).filter((c) => !NOT_A_CARD.test(c.label));
}

/** Every distinct masked four digits on the page, in page order, up to
 *  `limit`. */
function maskedCards(doc: Document, within: readonly string[], limit: number): CardIdentity[] {
  if (!doc.body) return [];
  const found = new Map<string, CardIdentity>();
  const texts = doc.createTreeWalker(doc.body, 4 /* NodeFilter.SHOW_TEXT */);
  for (let n = texts.nextNode(); n; n = texts.nextNode()) {
    const own = (n.textContent ?? "").replace(/\s+/g, " ").trim();
    if (own.length > 80 || !MASKED_CARD.test(own)) continue;
    const el = n.parentElement;
    if (!el || isHidden(el) || el.closest("script, style, noscript, template, [data-cashbacks-panel]")) continue;
    if (within.some((sel) => closestSel(el, sel))) continue;
    const id = identify(own);
    if (!id) continue;
    // "Sapphire Reserve" and "...0806" are often two elements side by side.
    const around = el.parentElement ? textOf(el.parentElement) : "";
    const wider = around.length <= 80 ? identify(around) : null;
    if (!found.has(id.last4)) found.set(id.last4, wider?.last4 === id.last4 && wider.label ? wider : id);
    if (found.size >= limit) break;
  }
  return [...found.values()];
}

function closestSel(el: Element, selector: string): boolean {
  try {
    return el.closest(selector) !== null;
  } catch {
    return false;
  }
}

function offerCards(spec: IssuerSpec, doc: Document): Element[] {
  for (const sel of spec.selectors.offerCard) {
    const hits = queryAll(doc, sel).filter((el) => !isHidden(el));
    if (hits.length > 0) return hits;
  }
  return [];
}

function isAdded(spec: IssuerSpec, card: Element): boolean {
  for (const sel of spec.selectors.addedMarker) {
    if (matchesSel(card, sel)) return true;
    if (queryAll(card, sel).some((el) => !isOutOfView(el))) return true;
  }
  if (spec.addedText) {
    const re = spec.addedText;
    const status = queryAll(card, 'button, [role="button"], [role="status"]');
    if (status.some((el) => !isHidden(el) && re.test(textOf(el)))) return true;
  }
  return false;
}

// Fallback when no expiry selector hits: phrases in the card's text that
// usually carry the date.
const EXPIRY_HINT = /\b(?:expir\w*|exp\b\.?|ends?\b|valid\s+(?:through|thru|until)|\d+\s+days?\s+(?:left|remaining))[^|]{0,40}/gi;

function expiryFromText(text: string, ref: Date): string | null {
  for (const m of text.matchAll(EXPIRY_HINT)) {
    const d = parseExpiry(m[0], ref);
    if (d !== null) return d;
  }
  return null;
}

/** Fills what the headline left out (a cap, a minimum spend) from the terms,
 *  when both describe the same kind of reward. */
function mergeReward(head: Reward, terms: Reward): Reward {
  if (head.kind !== terms.kind) return head;
  const out: Reward = { ...head };
  if (out.min_spend_cents === undefined && terms.min_spend_cents !== undefined) out.min_spend_cents = terms.min_spend_cents;
  if (out.max_reward_cents === undefined && terms.max_reward_cents !== undefined) out.max_reward_cents = terms.max_reward_cents;
  if (out.max_points === undefined && terms.max_points !== undefined) out.max_points = terms.max_points;
  return out;
}

type Dropped = "merchant" | "expiry";

function readOffer(
  spec: IssuerSpec,
  card: Element,
  forced: SightingState | undefined,
  ref: Date,
): Sighting | Dropped {
  const s = spec.selectors;
  const merchant = field(card, s.merchant);
  if (merchant === "") return "merchant";

  let expires = parseExpiry(field(card, s.expiry), ref);
  if (expires === null) expires = expiryFromText(textOf(card), ref);
  if (expires === null && spec.expiry === "optional") expires = NO_EXPIRY;
  if (expires === null) return "expiry";

  const title = field(card, s.title) || textOf(card).slice(0, 200);
  const terms = field(card, s.terms).slice(0, 2000);
  const category = field(card, s.category).slice(0, 80);
  const issuerRef = field(card, s.issuerRef).slice(0, 120);

  let parsed = parseReward(title, spec.pointsProgram);
  if (terms !== "") {
    if (!parsed.known) {
      parsed = parseReward(terms, spec.pointsProgram);
    } else {
      // Read the terms after the headline, so that "Maximum cash back of
      // $15" is understood as the cap of the headline's percentage.
      const both = parseReward(`${title}. ${terms}`, spec.pointsProgram);
      if (both.known) parsed = { known: true, reward: mergeReward(parsed.reward, both.reward) };
    }
  }

  return {
    ...(issuerRef ? { issuer_ref: issuerRef } : {}),
    merchant_name: merchant.slice(0, 200),
    title: title.slice(0, 300),
    ...(terms ? { terms } : {}),
    ...(category ? { category } : {}),
    reward: parsed.reward,
    expires,
    state: forced ?? (isAdded(spec, card) ? "added" : "available"),
  };
}

function norm(s: string): string {
  return s.replace(/\s+/g, " ").trim().toLowerCase();
}

function keyOf(s: Sighting): string {
  return s.issuer_ref ? `ref:${s.issuer_ref}` : `txt:${norm(s.merchant_name)}|${norm(s.title)}|${s.expires}`;
}

class Collector {
  readonly offers = new Map<string, Sighting>();
  private readonly seen = new WeakSet<Element>();
  dropped = 0;
  conflicts = 0;
  cards = 0;

  constructor(
    private readonly spec: IssuerSpec,
    private readonly ref: Date,
  ) {}

  /** Reads the offer cards now in the document. Offers are merged by key, so
   *  a list that recycles its elements while scrolling is still read whole. */
  collect(doc: Document, forced?: SightingState): void {
    for (const card of offerCards(this.spec, doc)) {
      if (this.seen.has(card)) continue;
      this.seen.add(card);
      this.cards++;
      const got = readOffer(this.spec, card, forced, this.ref);
      if (typeof got === "string") {
        this.dropped++;
        continue;
      }
      const key = keyOf(got);
      const prior = this.offers.get(key);
      if (!prior) {
        this.offers.set(key, got);
      } else if (prior.state !== got.state) {
        // Seen as available in one list and added in another: the page was
        // probably still switching lists. Never claim it is added.
        this.conflicts++;
        prior.state = "available";
      }
    }
  }
}

function scrollToEnd(doc: Document): void {
  const el = doc.scrollingElement;
  if (el) el.scrollTop = el.scrollHeight;
}

function loadMoreControl(spec: IssuerSpec, doc: Document): Element | null {
  for (const sel of spec.selectors.loadMore ?? []) {
    for (const el of queryAll(doc, sel)) {
      if (isHidden(el) || isDisabled(el)) continue;
      // Never a control of an offer, and never an add control.
      if (spec.selectors.offerCard.some((c) => el.closest(c) !== null)) continue;
      if (spec.selectors.addButton.some((a) => matchesSel(el, a))) continue;
      return el;
    }
  }
  return null;
}

/** Expands the list in view until nothing more appears. Returns false when
 *  it gave up before the list stopped growing. */
async function expandAndCollect(
  spec: IssuerSpec,
  doc: Document,
  env: EngineEnv,
  col: Collector,
  forced?: SightingState,
): Promise<boolean> {
  let stable = 0;
  let last = -1;
  for (let round = 0; round < env.maxRounds; round++) {
    col.collect(doc, forced);
    const more = loadMoreControl(spec, doc);
    if (more) {
      if (!safeClick(doc, more)) return false;
      stable = 0;
      await env.sleep(env.settleMs);
      continue;
    }
    scrollToEnd(doc);
    await env.sleep(env.settleMs);
    col.collect(doc, forced);
    if (col.cards === last) {
      if (++stable >= 2) return true;
    } else {
      stable = 0;
      last = col.cards;
    }
  }
  return false;
}

function tabIsActive(el: Element): boolean {
  const cur = el.getAttribute("aria-current");
  return el.getAttribute("aria-selected") === "true" || (cur !== null && cur !== "false");
}

/** Brings a list tab into view. Returns false when the tab is not there. */
async function activateTab(doc: Document, selectors: string[], env: EngineEnv): Promise<boolean> {
  const tab = firstVisible(doc, selectors);
  if (!tab) return false;
  if (tabIsActive(tab)) return true;
  if (!safeClick(doc, tab)) return false;
  await env.sleep(env.settleMs);
  return true;
}

async function waitForOffers(spec: IssuerSpec, doc: Document, env: EngineEnv): Promise<boolean> {
  const deadline = env.now().getTime() + env.appearTimeoutMs;
  for (;;) {
    if (offerCards(spec, doc).length > 0) return true;
    if (env.now().getTime() >= deadline) return false;
    await env.sleep(env.pollMs);
  }
}

export async function readWithSpec(
  spec: IssuerSpec,
  doc: Document,
  env: EngineEnv = defaultEnv,
  opts: ReadOptions = {},
): Promise<Capture> {
  const col = new Collector(spec, env.now());
  let complete = true;

  if (spec.lists.mode === "tabs") {
    if (!(await activateTab(doc, spec.lists.available, env))) {
      throw new PageNotRecognisedError("the available-offers tab was not found");
    }
    const anyAvailable = await waitForOffers(spec, doc, env);
    if (anyAvailable) complete = (await expandAndCollect(spec, doc, env, col)) && complete;
    if (!(await activateTab(doc, spec.lists.added, env))) {
      throw new PageNotRecognisedError("the added-offers tab was not found");
    }
    complete = (await expandAndCollect(spec, doc, env, col, "added")) && complete;
    // Back to where adds happen.
    await activateTab(doc, spec.lists.available, env);
  } else {
    if (!(await waitForOffers(spec, doc, env))) {
      throw new PageNotRecognisedError("no offers were found by any selector");
    }
    complete = await expandAndCollect(spec, doc, env, col);
  }

  if (col.cards === 0) {
    // Never an empty capture: it would mark every offer of the card gone.
    throw new PageNotRecognisedError("no offers were found by any selector");
  }

  const fromPage = cardIdentity(spec, doc);
  const hint = opts.cardHint && /^\d{4}$/.test(opts.cardHint.last4) ? opts.cardHint : undefined;
  const last4 = fromPage?.last4 ?? hint?.last4;
  if (!last4) {
    throw new CardUnknownError("the page does not show which card these offers belong to", cardChoices(doc, spec.selectors.offerCard));
  }
  const label = fromPage?.label || hint?.label || "";

  if (col.dropped > 0 || col.conflicts > 0 || spec.partial) complete = false;
  const why: string[] = [];
  if (col.dropped > 0) why.push(`${col.dropped} offer${col.dropped === 1 ? "" : "s"} could not be read`);
  if (col.conflicts > 0) why.push(`${col.conflicts} shown both as added and as not added`);
  if (spec.partial) why.push("this page is not known to list every offer");
  lastPartialReason = why.join("; ");

  return {
    id: env.uuid(),
    issuer: spec.issuer,
    card_last4: last4,
    ...(label ? { card_label: label } : {}),
    taken_at: env.now().toISOString(),
    complete,
    adapter: `${spec.issuer}/${spec.version}`,
    offers: Array.from(col.offers.values()),
  };
}

// ---------- adding ----------

function matchesPlanned(s: Sighting, p: PlannedAdd): boolean {
  if (p.issuer_ref) return s.issuer_ref === p.issuer_ref;
  if (norm(s.title) !== norm(p.title)) return false;
  if (p.merchant_name && norm(s.merchant_name) !== norm(p.merchant_name)) return false;
  if (p.expires && s.expires !== p.expires) return false;
  return true;
}

/** The offer cards now in view that are the planned offer. */
function locate(spec: IssuerSpec, doc: Document, p: PlannedAdd, ref: Date): Element[] {
  return offerCards(spec, doc).filter((card) => {
    const s = readOffer(spec, card, undefined, ref);
    return typeof s !== "string" && matchesPlanned(s, p);
  });
}

export async function addWithSpec(
  spec: IssuerSpec,
  doc: Document,
  planned: PlannedAdd,
  env: EngineEnv = defaultEnv,
): Promise<AddReport> {
  const report = (outcome: AddReport["outcome"], error?: string): AddReport => ({
    attempt: planned.attempt,
    outcome,
    ...(error ? { error } : {}),
    at: env.now().toISOString(),
  });
  const ref = env.now();

  if (spec.lists.mode === "tabs" && !(await activateTab(doc, spec.lists.available, env))) {
    return report("skipped", "the available-offers tab was not found; nothing was pressed");
  }

  const found = locate(spec, doc, planned, ref);
  if (found.length === 0) return report("skipped", "the offer was not found on the page; nothing was pressed");
  if (found.length > 1 && !spec.repeats) return report("skipped", "several offers on the page match; nothing was pressed");
  const card = found[0]!;

  if (isAdded(spec, card)) return report("added"); // already on the card; nothing to press

  let button: Element | null = null;
  for (const sel of spec.selectors.addButton) {
    button = queryAll(card, sel).find((el) => !isOutOfView(el) && !isDisabled(el)) ?? null;
    if (button) break;
  }
  if (!button) return report("skipped", "the offer has no add control; nothing was pressed");

  const offered = spec.adding?.offeredLabel;
  const label = (el: Element) => el.getAttribute("aria-label") ?? "";
  const wasOffered = offered !== undefined && offered.test(label(card));
  const listHref = env.href(doc);

  // The one click.
  if (!safeClick(doc, button)) return report("skipped", "the add control is not safe to press; nothing was pressed");

  let deadline = env.now().getTime() + env.confirmTimeoutMs;
  let absent = 0;
  let checkedAddedTab = false;
  let wentBack = false;
  let saidAdded = false;
  for (;;) {
    await env.sleep(env.pollMs);

    // The press opened the offer's own page: note what it says, then go
    // back to the list, once, and give the list time to return.
    if (spec.adding?.opensDetail && !wentBack && env.href(doc) !== listHref) {
      await env.sleep(env.settleMs);
      const said = spec.adding.addedText;
      saidAdded = said !== undefined && said.test(doc.body?.textContent ?? "");
      wentBack = true;
      env.back(doc);
      await env.sleep(env.settleMs);
      await waitForOffers(spec, doc, env);
      if (saidAdded) return report("added");
      deadline = env.now().getTime() + env.confirmTimeoutMs;
      absent = 0;
      continue;
    }

    const now = locate(spec, doc, planned, ref);
    if (now.some((el) => isAdded(spec, el))) return report("added");
    if (wasOffered && now.length > 0 && now.every((el) => label(el) !== "" && !offered.test(label(el)))) return report("added");
    absent = now.length === 0 ? absent + 1 : 0;
    const timedOut = env.now().getTime() >= deadline;
    // Where added offers live behind another tab, an offer that left the
    // available list is looked for there.
    if (spec.lists.mode === "tabs" && ((absent >= 3 && !checkedAddedTab) || timedOut)) {
      checkedAddedTab = true;
      let confirmed = false;
      if (await activateTab(doc, spec.lists.added, env)) {
        confirmed = locate(spec, doc, planned, ref).length > 0;
      }
      await activateTab(doc, spec.lists.available, env);
      if (confirmed) return report("added");
      if (timedOut) break;
      continue;
    }
    if (timedOut) break;
  }
  return report("failed", `the page did not show the offer as added within ${Math.round(env.confirmTimeoutMs / 1000)}s`);
}

// ---------- adapter from spec ----------

export function makeAdapter(spec: IssuerSpec, env: EngineEnv = defaultEnv): IssuerAdapter {
  return {
    issuer: spec.issuer,
    version: spec.version,
    verified: spec.verified,
    matches: (url) => specMatches(spec, url),
    read: (doc, opts) => readWithSpec(spec, doc, env, opts),
    add: (doc, planned) => addWithSpec(spec, doc, planned, env),
    cardKey: (doc) => cardIdentity(spec, doc)?.last4 ?? "",
    partialReason,
    outline: (doc) => {
      const { lists, selectors } = spec;
      const tabs = lists.mode === "tabs" ? { availableTab: lists.available, addedTab: lists.added } : {};
      return outline(doc, { issuer: spec.issuer, version: spec.version, selectors: { ...selectors, ...tabs } });
    },
  };
}
