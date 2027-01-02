// Describes an offers page that an adapter could not read, so that its
// selectors can be fixed without anyone sending a copy of the page.
//
// The outline is text: what each of the adapter's selectors matched, the
// structure of the first two things that look like offers, and the elements
// that look like the card's name. It is made only when the owner presses the
// button in the panel, it goes to the clipboard and nowhere else, and it is
// the owner who decides where to paste it.
//
// What it leaves out: form values, links, cookies and storage (never read),
// and any run of five or more digits, which is masked, so that an account
// number in an address or a label cannot get into it. A card's last four
// digits stay: they are what the adapter has to find.

const REWARD = /(\d+(\.\d+)?\s*%|\$\s?\d)[^.]{0,40}\b(back|points?|miles|off|cash|statement credit)\b/i;
const CARD = /((\.{2,}|…|[•●∙*]{2,}|\bx)\s?\d{4}\b)|\bending (in|with)\b/i;
const MORE = /\b(see|show|view|load)\s+(more|all)\b/i;

const MAX_TEXT = 80;
const MAX_NODES = 70;
const MAX_DEPTH = 9;

/** Masks what must not leave the page and trims the rest. */
export function scrub(s: string, max = MAX_TEXT): string {
  const t = s
    .replace(/\s+/g, " ")
    .trim()
    .replace(/[\w.+-]+@[\w-]+(\.[\w-]+)+/g, "<email>")
    .replace(/\d{5,}/g, (m) => "#".repeat(Math.min(m.length, 6)));
  return t.length > max ? t.slice(0, max) + "…" : t;
}

/** An element's children, with those of an open shadow root first. */
function kids(el: Element): Element[] {
  const shadow = el.shadowRoot ? Array.from(el.shadowRoot.children) : [];
  return [...shadow, ...Array.from(el.children)];
}

/** The text an element holds itself, not through its children. */
function ownText(el: Element): string {
  let out = "";
  for (const n of Array.from(el.childNodes)) if (n.nodeType === 3) out += n.textContent ?? "";
  return out.replace(/\s+/g, " ").trim();
}

/** All text under an element, shadow roots included. */
function deepText(el: Element, budget = { left: 600 }): string {
  if (budget.left <= 0 || skip(el)) return "";
  let out = ownText(el);
  budget.left -= out.length;
  for (const k of kids(el)) out += " " + deepText(k, budget);
  return out.replace(/\s+/g, " ").trim();
}

function skip(el: Element): boolean {
  const tag = el.tagName.toLowerCase();
  // The options of a closed drop-down say nothing about the page and fill
  // the outline (Chase repeats sixteen categories in every row).
  if (el.getAttribute("role") === "option" && el.getAttribute("data-visible") === "false") return true;
  return tag === "script" || tag === "style" || tag === "noscript" || tag === "template" || el.hasAttribute("data-cashbacks-panel");
}

/** Every element of the page, shadow roots included, in page order. */
function* walk(root: Element): Generator<Element> {
  if (skip(root)) return;
  yield root;
  for (const k of kids(root)) yield* walk(k);
}

const KEPT = ["id", "role", "type", "alt", "title", "name", "aria-label", "aria-pressed", "aria-selected", "aria-hidden", "aria-expanded"];

/** One line for an element: its tag, the attributes a selector could use,
 *  and its own text. */
export function line(el: Element): string {
  const parts = [el.tagName.toLowerCase()];
  for (const a of Array.from(el.attributes)) {
    const name = a.name.toLowerCase();
    const held = el.getAttribute(a.name) ?? "";
    if (name === "class") {
      const cls = held.split(/\s+/).filter(Boolean).slice(0, 5);
      if (cls.length) parts.push("." + cls.map((c) => scrub(c, 40)).join("."));
    } else if (KEPT.includes(name) || name.startsWith("data-")) {
      parts.push(held === "" ? `[${name}]` : `[${name}="${scrub(held, 60)}"]`);
    }
  }
  const text = ownText(el);
  return parts.join(" ") + (text ? `  "${scrub(text)}"` : "") + (el.shadowRoot ? "  (shadow root)" : "");
}

function tree(el: Element, depth: number, budget: { left: number }, out: string[]): void {
  if (skip(el) || budget.left <= 0) return;
  budget.left--;
  out.push("  ".repeat(depth) + line(el));
  if (depth >= MAX_DEPTH) return;
  for (const k of kids(el)) tree(k, depth + 1, budget, out);
}

function parentOf(el: Element): Element | null {
  if (el.parentElement) return el.parentElement;
  const root = el.getRootNode();
  return root instanceof ShadowRoot ? root.host : null;
}

/** The elements that repeat: starting from a piece of text that `seed`
 *  matches, the ancestor at least three of whose siblings `whole` accepts. */
function repeated(doc: Document, seed: RegExp, whole: (text: string) => boolean): Element[] {
  const body = doc.body;
  if (!body) return [];
  const hits: Element[] = [];
  for (const el of walk(body)) {
    if (seed.test(ownText(el))) hits.push(el);
    if (hits.length >= 400) break;
  }
  for (const hit of hits) {
    let el: Element = hit;
    for (let up = 0; up < 8; up++) {
      const parent = parentOf(el);
      if (!parent || parent === body) break;
      const alike = kids(parent).filter((k) => !skip(k) && whole(deepText(k)));
      if (alike.length >= 3) return alike;
      el = parent;
    }
  }
  return [];
}

/** The elements that look like one offer each: starting from a piece of
 *  reward text ("10% cash back"), the ancestor whose siblings hold reward
 *  text too. */
export function offerLike(doc: Document): Element[] {
  return repeated(doc, REWARD, (t) => REWARD.test(t));
}

const AMOUNT = /\$\s?\d[\d,]*\.\d{2}(?!\d)/;
const DAY = /\b(?:[A-Z][a-z]{2}\.? \d{1,2}, \d{4}|\d{1,2}\/\d{1,2}\/\d{2,4}|\d{4}-\d{2}-\d{2})\b/;

/** The elements that look like one transaction each: a dollar amount, in
 *  something whose siblings each hold an amount and a date. */
export function transactionLike(doc: Document): Element[] {
  return repeated(doc, AMOUNT, (t) => AMOUNT.test(t) && DAY.test(t));
}

function count(doc: Document, selector: string): string {
  const css = selector.split("@")[0]!.trim();
  if (!css) return "attribute of the offer itself";
  try {
    return String(doc.querySelectorAll(css).length);
  } catch {
    return "not a selector";
  }
}

export interface OutlineInput {
  /** The adapter's name, or "none" for a page no adapter reads. */
  issuer: string;
  version: number;
  /** What to look for by its text. Left out: offers. */
  look?: ReadonlyArray<"offers" | "transactions">;
  /** The adapter's selector groups, by name. */
  selectors: Record<string, readonly string[] | undefined>;
}

/** The outline of an offers page. Pure: it reads the document and returns
 *  text. */
export function outline(doc: Document, input: OutlineInput): string {
  const out: string[] = [];
  let where = "";
  try {
    const u = new URL(doc.URL);
    where = u.host + scrub(u.pathname + u.hash.split("?")[0], 200);
  } catch {
    // a document with no address is still outlined
  }
  out.push(`cashbacks page outline · ${input.issuer}/${input.version}`, `page: ${where}`, `title: ${scrub(doc.title)}`);
  const frames = doc.querySelectorAll("iframe").length;
  if (frames) out.push(`iframes: ${frames} (offers inside a frame are out of this script's reach)`);

  out.push("", "== what the adapter's selectors match on the whole page ==");
  for (const [group, list] of Object.entries(input.selectors)) {
    if (!list || list.length === 0) continue;
    out.push(`${group}:`);
    for (const s of list) out.push(`  ${count(doc, s)}  ${s}`);
  }

  const look = input.look ?? ["offers"];
  if (look.includes("offers")) {
    const offers = offerLike(doc);
    out.push("", `== elements that look like offers: ${offers.length} ==`);
    offers.slice(0, 2).forEach((el, i) => {
      out.push(`-- offer ${i + 1}, inside: ${parentOf(el) ? line(parentOf(el)!) : "?"}`);
      tree(el, 0, { left: MAX_NODES }, out);
    });
    if (offers.length === 0) out.push("none found by their text either: the offers may be in a frame, or not loaded yet");
  }
  if (look.includes("transactions")) {
    // Two rows are shown as they are: what a date and an amount look like
    // on this page is the thing a reader has to learn.
    const txns = transactionLike(doc);
    out.push("", `== elements that look like transactions: ${txns.length} ==`);
    txns.slice(0, 2).forEach((el, i) => {
      out.push(`-- transaction ${i + 1}, inside: ${parentOf(el) ? line(parentOf(el)!) : "?"}`);
      tree(el, 0, { left: MAX_NODES }, out);
    });
    if (txns.length === 0) out.push("none found by their text: the list may be in a frame, or not loaded yet");
  }

  const body = doc.body;
  const cards: Element[] = [];
  const more: Element[] = [];
  if (body) {
    for (const el of walk(body)) {
      const text = ownText(el);
      const label = el.getAttribute("aria-label") ?? "";
      if (cards.length < 5 && (CARD.test(text) || CARD.test(label)) && text.length < 120) cards.push(el);
      const tag = el.tagName.toLowerCase();
      if (more.length < 4 && (tag === "button" || tag === "a" || el.getAttribute("role") === "button") && MORE.test(deepText(el))) more.push(el);
    }
  }
  out.push("", `== elements that look like the card's name: ${cards.length} ==`);
  for (const el of cards) {
    // Its parent whole, since the name and the digits are often siblings,
    // under two of the parent's own ancestors.
    const top = parentOf(el) ?? el;
    const above: Element[] = [];
    for (let p = parentOf(top), i = 0; p && p !== body && i < 2; p = parentOf(p), i++) above.unshift(p);
    above.forEach((c, i) => out.push("  ".repeat(i) + line(c)));
    const sub: string[] = [];
    tree(top, above.length, { left: 12 }, sub);
    out.push(...sub, "");
  }
  const tabs = body ? Array.from(walk(body)).filter((el) => el.getAttribute("role") === "tab").slice(0, 8) : [];
  out.push(`== tabs: ${tabs.length} ==`);
  for (const el of tabs) out.push(line(el) + (ownText(el) ? "" : `  (text: "${scrub(deepText(el))}")`));
  out.push("", `== controls that show more offers: ${more.length} ==`);
  for (const el of more) out.push(line(el) + (ownText(el) ? "" : `  (text: "${scrub(deepText(el))}")`));
  return out.join("\n") + "\n";
}
