// Reads posted transactions from an issuer's activity page, the way the
// offers engine reads offers: an issuer is a declarative ActivitySpec, and
// this file does the reading. Nothing on the page is pressed.
//
// Contract of readActivity:
//   - it returns only posted transactions. A pending row, or one with no
//     date that carries its year, is left out: its amount or its date can
//     still change;
//   - amounts are integer cents, positive for a charge and negative for a
//     credit, whatever sign the page writes;
//   - it throws PageNotRecognisedError instead of returning a reading it is
//     not sure of: no row matched, no row could be read, or the page does
//     not say which card it is.

import { CardUnknownError, PageNotRecognisedError, type CardHint } from "../adapter";
import { cardChoices, isHidden, soleMaskedCard } from "../adapters/engine";
import { identify, type CardIdentity } from "../parse/last4";
import type { IssuerId, ReadTxn, Reading } from "../wire";

export interface ActivitySpec {
  issuer: IssuerId;
  /** Raised whenever the spec changes what it reads. */
  version: number;
  /** False until the selectors have been checked against the live page. */
  verified: boolean;
  /** Exact hostnames of the issuer's signed-in site. */
  hosts: string[];
  /** Tested against pathname + search + hash. */
  path: RegExp;
  /** How the page signs a purchase. A card's page usually shows a purchase
   *  as a plain amount and a payment or credit with a minus. */
  purchases: "positive" | "negative";
  /** True when the page's title names the card ("Sapphire Reserve
   *  (...0806) - chase.com"). It is tried before anything else. */
  cardInTitle?: boolean;
  /** True when the page never says which account it shows and the site
   *  keeps one address for all of them (U.S. Bank's dashboard). The owner
   *  then picks the card at every reading; a remembered card is not used,
   *  since it would file another account's transactions under it. */
  askCard?: boolean;
  /** True when the page is one card's and names it somewhere the selectors
   *  may miss: the only masked four digits on it are then the card. */
  cardAnywhere?: boolean;
  selectors: {
    /** One element per transaction. The first selector with a hit wins. */
    row: string[];
    /** Inside a row. "sel@attr" reads an attribute. */
    date: string[];
    description: string[];
    amount: string[];
    /** Inside (or matching) a row that has not posted yet. */
    pending?: string[];
    /** The page's own id for the row: "@attr" reads it off the row. */
    extId?: string[];
    /** Where the page names the card in view, with its last digits. */
    cardLabel: string[];
  };
}

function textOf(el: Element): string {
  return (el.textContent ?? "").replace(/\s+/g, " ").trim();
}

function all(root: ParentNode, selector: string): Element[] {
  try {
    return Array.from(root.querySelectorAll(selector));
  } catch {
    return []; // a bad selector in a spec must not break the reader
  }
}

function field(row: Element, selectors: readonly string[] | undefined): string {
  for (const fs of selectors ?? []) {
    const at = fs.lastIndexOf("@");
    const sel = at >= 0 ? fs.slice(0, at).trim() : fs;
    const attr = at >= 0 ? fs.slice(at + 1).trim() : "";
    for (const el of sel === "" ? [row] : all(row, sel)) {
      const v = attr ? (el.getAttribute(attr) ?? "").replace(/\s+/g, " ").trim() : textOf(el);
      if (v !== "") return v;
    }
  }
  return "";
}

const MONTHS = ["jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"];

function ymd(y: number, m: number, d: number): string | null {
  if (m < 1 || m > 12 || d < 1 || d > 31 || y < 2000 || y > 2100) return null;
  const made = new Date(y, m - 1, d);
  if (made.getMonth() !== m - 1) return null; // 31 February
  return `${y}-${String(m).padStart(2, "0")}-${String(d).padStart(2, "0")}`;
}

/** The posted date in text such as "Jan 5, 2027", "01/05/2027", "1/5/27" or
 *  "2027-01-05". A date with no year is refused: for a past transaction the
 *  year cannot be guessed safely. */
export function parsePosted(raw: string): string | null {
  const text = raw.replace(/\s+/g, " ").trim();
  let m: RegExpExecArray | null;
  if ((m = /(?<!\d)(\d{4})-(\d{2})-(\d{2})(?!\d)/.exec(text))) return ymd(Number(m[1]), Number(m[2]), Number(m[3]));
  if ((m = /(?<![\d/])(\d{1,2})\/(\d{1,2})\/(\d{4}|\d{2})(?![\d/])/.exec(text))) {
    const y = m[3]!.length === 2 ? 2000 + Number(m[3]) : Number(m[3]);
    return ymd(y, Number(m[1]), Number(m[2]));
  }
  if ((m = /\b([A-Za-z]{3})[a-z]*\.? (\d{1,2}),? (\d{4})\b/.exec(text))) {
    const mo = MONTHS.indexOf(m[1]!.toLowerCase()) + 1;
    return mo > 0 ? ymd(Number(m[3]), mo, Number(m[2])) : null;
  }
  return null;
}

/** The signed amount in text such as "$12.34", "-$1,300.00", "−$5", "($5.00)"
 *  or "$5.00 CR", in cents as the page signs it. Null when there is none. */
export function parseAmount(raw: string): number | null {
  const text = raw.replace(/\s+/g, " ").trim();
  const sign = String.raw`([-\u2212\u2013]?)`;
  const m = new RegExp(
    String.raw`${sign}\s*(\()?\s*${sign}\s*\$\s*${sign}\s*(\d{1,3}(?:,\d{3})+|\d+)(?:\.(\d{2}))?(?!\d)\s*(\))?\s*(CR\b)?`,
    "i",
  ).exec(text);
  if (!m) return null;
  const cents = Number(m[5]!.replace(/,/g, "")) * 100 + (m[6] ? Number(m[6]) : 0);
  const negative = m[1] !== "" || m[3] !== "" || m[4] !== "" || (m[2] !== undefined && m[7] !== undefined) || m[8] !== undefined;
  return negative ? -cents : cents;
}

export function activityMatches(spec: ActivitySpec, url: URL): boolean {
  if (url.protocol !== "https:" || !spec.hosts.includes(url.hostname)) return false;
  return spec.path.test(url.pathname + url.search + url.hash);
}

/** The card the page says it is showing, or null. */
export function activityCard(spec: ActivitySpec, doc: Document): CardIdentity | null {
  if (spec.cardInTitle) {
    // The site's own name follows the card's: "... - chase.com".
    const id = identify(doc.title.replace(/\s[-|\u2013]\s[^-|\u2013]*$/, ""));
    if (id) return id;
  }
  for (const fs of spec.selectors.cardLabel) {
    const at = fs.lastIndexOf("@");
    const sel = at >= 0 ? fs.slice(0, at).trim() : fs;
    const attr = at >= 0 ? fs.slice(at + 1).trim() : "";
    for (const el of all(doc, sel)) {
      if (isHidden(el)) continue;
      const id = identify(attr ? (el.getAttribute(attr) ?? "") : textOf(el));
      if (id) return id;
    }
  }
  return spec.cardAnywhere ? soleMaskedCard(doc, spec.selectors.row) : null;
}

function rows(spec: ActivitySpec, doc: Document): Element[] {
  for (const sel of spec.selectors.row) {
    const hits = all(doc, sel).filter((el) => !isHidden(el));
    if (hits.length > 0) return hits;
  }
  return [];
}

function isPending(spec: ActivitySpec, row: Element, dateText: string): boolean {
  if (/\bpending\b/i.test(dateText)) return true;
  for (const sel of spec.selectors.pending ?? []) {
    try {
      if (row.matches(sel)) return true;
    } catch {
      // a bad selector is no marker
    }
    if (all(row, sel).length > 0) return true;
  }
  return false;
}

export interface ActivityRead {
  reading: Reading;
  /** Rows left out because they have not posted. */
  pending: number;
  /** Rows left out because a date, an amount or a description was not read. */
  unread: number;
}

export interface ActivityEnv {
  now(): Date;
}

/** Reads the transactions now on the page. See the contract at the top. */
export function readActivity(spec: ActivitySpec, doc: Document, env: ActivityEnv, hint?: CardHint): ActivityRead {
  const found = rows(spec, doc);
  if (found.length === 0) throw new PageNotRecognisedError("no transactions were found by any selector");

  const txns: ReadTxn[] = [];
  let pending = 0;
  let unread = 0;
  for (const row of found) {
    const dateText = field(row, spec.selectors.date);
    if (isPending(spec, row, dateText)) {
      pending++;
      continue;
    }
    const posted = parsePosted(dateText);
    const amount = parseAmount(field(row, spec.selectors.amount));
    const description = field(row, spec.selectors.description).slice(0, 200);
    if (posted === null || amount === null || amount === 0 || description === "") {
      unread++;
      continue;
    }
    const extId = field(row, spec.selectors.extId).slice(0, 80);
    txns.push({
      posted,
      amount_cents: spec.purchases === "positive" ? amount : -amount,
      description,
      ...(extId ? { ext_id: extId } : {}),
    });
  }
  if (txns.length === 0) {
    throw new PageNotRecognisedError(
      pending > 0 && unread === 0 ? "the page shows only pending transactions" : "no transaction on the page could be read",
    );
  }

  const fromPage = activityCard(spec, doc);
  const given = hint && /^\d{4}$/.test(hint.last4) ? hint : undefined;
  const last4 = fromPage?.last4 ?? given?.last4;
  if (!last4) {
    throw new CardUnknownError("the page does not show which card these transactions belong to", cardChoices(doc, spec.selectors.row));
  }
  const label = fromPage?.label || given?.label || "";

  return {
    reading: {
      issuer: spec.issuer,
      card_last4: last4,
      ...(label ? { card_label: label } : {}),
      adapter: `${spec.issuer}-activity/${spec.version}`,
      taken_at: env.now().toISOString(),
      transactions: txns,
    },
    pending,
    unread,
  };
}
