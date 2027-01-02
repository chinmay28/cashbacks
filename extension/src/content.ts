// Content script. It is injected on the issuers' signed-in sites, and stays
// inert until the URL is an offers page that an adapter matches: before that
// it looks at location.href and nothing else.
//
// It never reads cookies, localStorage, sessionStorage, form values or
// password fields, and it talks only to the extension's background worker.

import type { IssuerAdapter } from "./adapter";
import { findAdapter } from "./adapters/registry";
import { CardUnknownError, PageNotRecognisedError, type CardHint } from "./adapter";
import { activityCard, readActivity, type ActivityRead, type ActivitySpec } from "./activity/engine";
import { findActivity } from "./activity/registry";
import { send, type TabReply, type TabRequest } from "./messages";
import { outline } from "./outline";
import type { IssuerId } from "./wire";
import { createPanel } from "./panel";
import { PageRunner, type PanelState, type Transport } from "./runner";

const TICK_MS = 2000;
const BETWEEN_ADDS_MS = 1500;

const panel = createPanel(document);

const transport: Transport = {
  async capture(c) {
    const r = await send({ type: "capture", capture: c });
    if (!r.ok) throw new Error(r.error);
    return r.data;
  },
  async report(reports) {
    const r = await send({ type: "report", reports });
    if (!r.ok) throw new Error(r.error);
  },
};

let busy = false;
let doneKey: string | null = null;
let runner: PageRunner | null = null;

function currentAdapter(): IssuerAdapter | null {
  try {
    return findAdapter(new URL(location.href), document);
  } catch {
    return null;
  }
}

function keyOf(a: IssuerAdapter): string {
  let card = "";
  try {
    card = a.cardKey?.(document) ?? "";
  } catch {
    // an adapter that cannot name the card is read once per page
  }
  return `${a.issuer}|${card}`;
}

function idle(a: { issuer: string; verified: boolean }, phase: PanelState["phase"], message: string): void {
  panel.show({ phase, issuer: a.issuer, verified: a.verified, message, held: [], sweep: [], canResend: false });
}

async function tick(manual: boolean): Promise<void> {
  if (busy) return;
  const adapter = currentAdapter();
  if (!adapter) {
    const activity = currentActivity();
    if (activity) return tickActivity(activity, manual);
    if (doneKey !== null) panel.hide();
    doneKey = null;
    runner = null;
    return;
  }
  if (!manual && doneKey === keyOf(adapter)) return;

  busy = true;
  try {
    const begin = await send({ type: "begin", issuer: adapter.issuer, manual });
    if (!begin.ok) {
      idle(adapter, "error", begin.error);
    } else if (!begin.data.configured) {
      idle(adapter, "setup", "Set the server address and token in the extension's options, then reload this page.");
    } else if (!begin.data.allowed) {
      idle(adapter, "paused", "This tab started several readings in a row, so reading is paused.");
    } else {
      runner = new PageRunner({
        adapter,
        doc: document,
        transport,
        ui: panel,
        stillOnPage: () => currentAdapter()?.issuer === adapter.issuer,
        now: () => new Date(),
        sleep: (ms) => new Promise((r) => setTimeout(r, ms)),
        betweenAddsMs: BETWEEN_ADDS_MS,
        cardHint: begin.data.hint,
      });
      await runner.run();
    }
  } catch (e) {
    idle(adapter, "error", e instanceof Error ? e.message : String(e));
  } finally {
    // Whatever happened, this card is not read again until it changes or the
    // owner asks.
    const now = currentAdapter();
    doneKey = now ? keyOf(now) : null;
    busy = false;
  }
}

/** An outline of the page in view: the offers adapter's, the activity
 *  reader's, or, on a page neither reads, one with no selectors at all. */
function outlineNow(): string {
  const adapter = currentAdapter();
  if (adapter?.outline) return adapter.outline(document);
  const activity = currentActivity();
  if (activity) {
    return outline(document, {
      issuer: `${activity.issuer}-activity`,
      version: activity.version,
      selectors: activity.selectors,
      look: ["transactions"],
    });
  }
  return outline(document, { issuer: "none", version: 0, selectors: {}, look: ["offers", "transactions"] });
}

/** One line on what the extension makes of the page in view. */
function statusNow(): string {
  const adapter = currentAdapter();
  if (adapter) return `This page: ${adapter.issuer} offers, reader ${adapter.version}.`;
  const activity = currentActivity();
  if (activity) return `This page: ${activity.issuer} transactions, reader ${activity.version}.`;
  return "This page: nothing here is read. If it lists offers or transactions, copy the page details and send them.";
}

// Puts the page's outline on the clipboard, and says so. The press is the
// owner's, which is what lets a page write to the clipboard.
async function copyOutline(): Promise<void> {
  const shown = currentAdapter() ?? currentActivity();
  if (!shown) return;
  let message: string;
  try {
    const text = outlineNow();
    await navigator.clipboard.writeText(text);
    message = `Page details copied (${text.split("\n").length} lines). Paste them where the adapter is being fixed. Nothing was sent.`;
  } catch (e) {
    message = `The page details could not be copied: ${e instanceof Error ? e.message : String(e)}`;
  }
  // Shown as its own state, so that a reading's result is not relabelled.
  idle(shown, "paused", message);
}

// ---- activity pages: posted transactions ----

function currentActivity(): ActivitySpec | null {
  try {
    return findActivity(new URL(location.href));
  } catch {
    return null;
  }
}

/** Changes when the page shows another card or more rows, so that a list
 *  that is still loading is read again once it has grown. */
function activityKey(spec: ActivitySpec): string {
  let card = "";
  let count = 0;
  try {
    card = activityCard(spec, document)?.last4 ?? "";
    for (const sel of spec.selectors.row) {
      count = document.querySelectorAll(sel).length;
      if (count > 0) break;
    }
  } catch {
    // a page that cannot be keyed is read once
  }
  return `activity|${spec.issuer}|${card}|${count}`;
}

const plural = (n: number, one: string) => `${n} ${one}${n === 1 ? "" : "s"}`;

async function tickActivity(spec: ActivitySpec, manual: boolean, picked?: CardHint): Promise<void> {
  if (!manual && doneKey === activityKey(spec)) return;
  busy = true;
  try {
    const begin = await send({ type: "begin", issuer: spec.issuer, manual });
    if (!begin.ok) return idle(spec, "error", begin.error);
    if (!begin.data.configured) {
      return idle(spec, "setup", "Set the server address and token in the extension's options, then reload this page.");
    }
    if (!begin.data.allowed) return idle(spec, "paused", "This tab started several readings in a row, so reading is paused.");

    idle(spec, "reading", "");
    let read: ActivityRead;
    try {
      // A page that must be asked about every time never uses the
      // remembered card: only the one just picked.
      read = readActivity(spec, document, { now: () => new Date() }, spec.askCard ? picked : (picked ?? begin.data.hint));
    } catch (e) {
      if (e instanceof CardUnknownError) {
        lastChoices = e.choices;
        panel.show({ phase: "unrecognised", issuer: spec.issuer, verified: spec.verified, message: e.message, held: [], sweep: [], canResend: false, choices: e.choices });
        return;
      }
      const known = e instanceof PageNotRecognisedError;
      return idle(spec, known ? "unrecognised" : "error", e instanceof Error ? e.message : String(e));
    }
    const sent = await send({ type: "reading", reading: read.reading });
    if (!sent.ok) return idle(spec, "error", sent.error);

    const { inserted } = sent.data.imported;
    const left = [read.pending && `${read.pending} pending`, read.unread && `${read.unread} not readable`].filter(Boolean);
    idle(
      spec,
      "done",
      `Read ${plural(read.reading.transactions.length, "posted transaction")} for card ••${read.reading.card_last4}` +
        (left.length ? ` (left out: ${left.join(", ")})` : "") +
        `. Server: ${inserted} new.`,
    );
  } catch (e) {
    idle(spec, "error", e instanceof Error ? e.message : String(e));
  } finally {
    const now = currentActivity();
    doneKey = now ? activityKey(now) : null;
    busy = false;
  }
}

// The extension's own popup may ask for the outline of the tab in view, so
// that a page no adapter reads yet can still be described.
chrome.runtime.onMessage.addListener((req: TabRequest, sender, respond: (r: TabReply) => void) => {
  if (sender.id !== chrome.runtime.id || sender.tab || (req?.type !== "outline" && req?.type !== "status")) return false;
  try {
    respond({ ok: true, text: req.type === "status" ? statusNow() : outlineNow() });
  } catch (e) {
    respond({ ok: false, error: e instanceof Error ? e.message : String(e) });
  }
  return false;
});

/** The cards last offered to the owner, to find the label of the one picked. */
let lastChoices: readonly CardHint[] = [];

// The owner said which card the page is for. On an offers page the pick is
// remembered for the issuer, as if typed on the options page. On an
// activity page that asks every time, it is used for this reading only.
async function pickCard(last4: string): Promise<void> {
  const hint: CardHint = lastChoices.find((c) => c.last4 === last4) ?? { last4 };
  const activity = currentAdapter() ? null : currentActivity();
  if (activity) return tickActivity(activity, true, hint);
  const adapter = currentAdapter();
  if (!adapter) return;
  const saved = await send({ type: "hint", issuer: adapter.issuer as IssuerId, hint });
  if (!saved.ok) return idle(adapter, "error", saved.error);
  return tick(true);
}

panel.onAction((a) => {
  if (busy) return;
  if (a === "outline") {
    void copyOutline();
  } else if (a.startsWith("card:")) {
    void pickCard(a.slice(5));
  } else if (a === "read") {
    void tick(true);
  } else if (a === "resend" && runner) {
    busy = true;
    void runner.resend().finally(() => {
      busy = false;
    });
  }
});

void tick(false);
setInterval(() => void tick(false), TICK_MS);
