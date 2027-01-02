// Content script. It is injected on the issuers' signed-in sites, and stays
// inert until the URL is an offers page that an adapter matches: before that
// it looks at location.href and nothing else.
//
// It never reads cookies, localStorage, sessionStorage, form values or
// password fields, and it talks only to the extension's background worker.

import type { IssuerAdapter } from "./adapter";
import { findAdapter } from "./adapters/registry";
import { send } from "./messages";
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

function idle(a: IssuerAdapter, phase: PanelState["phase"], message: string): void {
  panel.show({ phase, issuer: a.issuer, verified: a.verified, message, held: [], sweep: [], canResend: false });
}

async function tick(manual: boolean): Promise<void> {
  if (busy) return;
  const adapter = currentAdapter();
  if (!adapter) {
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

// Puts the page's outline on the clipboard, and says so. The press is the
// owner's, which is what lets a page write to the clipboard.
async function copyOutline(): Promise<void> {
  const adapter = currentAdapter();
  if (!adapter?.outline) return;
  let message: string;
  try {
    const text = adapter.outline(document);
    await navigator.clipboard.writeText(text);
    message = `Page details copied (${text.split("\n").length} lines). Paste them where the adapter is being fixed. Nothing was sent.`;
  } catch (e) {
    message = `The page details could not be copied: ${e instanceof Error ? e.message : String(e)}`;
  }
  // Shown as its own state, so that a reading's result is not relabelled.
  idle(adapter, "paused", message);
}

panel.onAction((a) => {
  if (busy) return;
  if (a === "outline") {
    void copyOutline();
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
