// The small status panel shown on an offers page. It lives in a closed shadow
// root so that the page's styles and the panel's do not touch each other.
// Everything is written with textContent; nothing from the page or the server
// is ever parsed as HTML.

import type { PanelState, Ui } from "./runner";

const ISSUER_NAMES: Record<string, string> = {
  amex: "Amex",
  chase: "Chase",
  bofa: "Bank of America",
  usbank: "U.S. Bank",
  bilt: "Bilt",
  paypal: "PayPal",
  bananarepublic: "Banana Republic",
};

const CSS = `
:host { all: initial; }
.box {
  position: fixed; right: 16px; bottom: 16px; z-index: 2147483647;
  width: 280px; box-sizing: border-box; padding: 12px 14px;
  font: 13px/1.45 system-ui, -apple-system, "Segoe UI", Roboto, sans-serif;
  color: #1a1a1a; background: #ffffff; border: 1px solid #e5e7eb; border-radius: 12px;
  box-shadow: 0 6px 24px rgba(16, 24, 40, 0.14);
}
.head { display: flex; align-items: center; justify-content: space-between; gap: 8px; margin-bottom: 6px; }
.name { font-weight: 600; }
.dot { display: inline-block; width: 8px; height: 8px; border-radius: 50%; margin-right: 6px; background: #6b7280; }
.dot.ok { background: #4ecdc4; } .dot.busy { background: #d97706; } .dot.bad { background: #ef4444; }
p { margin: 4px 0; }
.muted { color: #6b7280; }
.warn { color: #92400e; }
.bad { color: #ef4444; }
ul { margin: 4px 0 4px 18px; padding: 0; }
button {
  font: inherit; color: inherit; background: #fafafa; border: 1px solid #e5e7eb;
  border-radius: 6px; padding: 3px 9px; cursor: pointer;
}
button:hover { background: #f3f4f6; }
button.x { border: none; background: none; padding: 0 4px; font-size: 16px; line-height: 1; color: #6b7280; }
.actions { margin-top: 8px; display: flex; flex-wrap: wrap; gap: 6px; }
@media (prefers-color-scheme: dark) {
  .box { color: #f4f4f5; background: #232327; border-color: #3f3f46; }
  .muted { color: #a1a1aa; } .warn { color: #fde68a; } .bad { color: #f87171; }
  button { background: #18181b; border-color: #3f3f46; } button:hover { background: #3f3f46; }
  button.x { background: none; color: #a1a1aa; }
}
`;

/** "card:1234" is the owner's pick of the card a page is for. */
export type PanelAction = "read" | "resend" | "outline" | `card:${string}`;

export interface Panel extends Ui {
  hide(): void;
  onAction(cb: (a: PanelAction) => void): void;
}

/** The lines the panel shows for a state. Exported for tests. */
export function describe(s: PanelState): { tone: "ok" | "busy" | "bad" | "idle"; lines: string[]; sweep: string[] } {
  const lines: string[] = [];
  let tone: "ok" | "busy" | "bad" | "idle" = "idle";
  switch (s.phase) {
    case "setup":
      tone = "bad";
      lines.push(s.message ?? "Set the server address and token in the extension's options.");
      break;
    case "paused":
      lines.push(s.message ?? "Reading is paused on this tab.");
      break;
    case "reading":
      tone = "busy";
      lines.push("Reading offers…");
      break;
    case "unrecognised":
      if (s.choices && s.choices.length > 0) {
        // The page was read; only the card is missing, and the owner can
        // say which it is.
        tone = "busy";
        lines.push("Read, and not sent yet: this page does not say which card it is for.");
        break;
      }
      tone = "bad";
      lines.push("Page not recognised. Nothing was sent.");
      if (s.message) lines.push(s.message);
      break;
    case "sending":
      tone = "busy";
      break;
    case "adding":
      tone = "busy";
      break;
    case "error":
      tone = "bad";
      break;
    case "done":
      tone = "ok";
      break;
  }
  if (s.capture) {
    const n = s.capture.offers;
    lines.push(
      `Captured ${n} offer${n === 1 ? "" : "s"} for card ••${s.capture.last4}` +
        (s.capture.complete ? "." : ` (partial reading${s.capture.why ? `: ${s.capture.why}` : ""}; nothing is marked gone).`),
    );
  }
  if (s.phase === "sending") lines.push("Sending to your server…");
  if (s.result) {
    lines.push(
      `Server: ${s.result.new} new, ${s.result.updated} updated, ${s.result.gone} gone` +
        (s.result.duplicate ? " (already applied)." : "."),
    );
  }
  if (s.adding && s.phase === "adding") {
    const i = Math.min(s.adding.done + 1, s.adding.total);
    lines.push(`Adding ${i}/${s.adding.total}${s.adding.current ? `: ${s.adding.current}` : ""}`);
  }
  if (s.outcomes && s.phase !== "adding") {
    const o = s.outcomes;
    const parts = [`${o.added} added`];
    if (o.failed) parts.push(`${o.failed} failed`);
    if (o.skipped) parts.push(`${o.skipped} skipped`);
    lines.push(`Adds: ${parts.join(", ")}.`);
    if (o.failed || o.skipped) tone = "bad";
  }
  if ((s.phase === "error" || s.phase === "done") && s.message) lines.push(s.message);
  if (s.held.length > 0) {
    lines.push(`${s.held.length} offer${s.held.length === 1 ? "" : "s"} held for your choice of card (see the dashboard).`);
  }
  const sweep = s.sweep.map((c) => `${c.nickname || "Card"} ••${c.last4}`);
  return { tone, lines, sweep };
}

export function createPanel(doc: Document): Panel {
  let host: HTMLElement | null = null;
  let body: HTMLElement | null = null;
  let dismissedFor: string | null = null;
  let action: (a: PanelAction) => void = () => {};

  function ensure(): HTMLElement {
    if (host && body && host.isConnected) return body;
    host = doc.createElement("div");
    host.setAttribute("data-cashbacks-panel", "");
    const root = host.attachShadow({ mode: "closed" });
    const style = doc.createElement("style");
    style.textContent = CSS;
    body = doc.createElement("div");
    body.className = "box";
    body.setAttribute("role", "status");
    root.append(style, body);
    doc.documentElement.append(host);
    return body;
  }

  function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls: string, text: string): HTMLElementTagNameMap[K] {
    const e = doc.createElement(tag);
    if (cls) e.className = cls;
    e.textContent = text;
    return e;
  }

  function hide(): void {
    host?.remove();
    host = null;
    body = null;
  }

  return {
    hide,
    onAction(cb) {
      action = cb;
    },
    show(s: PanelState) {
      // Once closed, stay closed until something new happens.
      if (dismissedFor === s.phase) return;
      dismissedFor = null;

      const box = ensure();
      box.replaceChildren();
      const d = describe(s);

      const head = el("div", "head", "");
      const name = el("span", "name", "");
      name.append(el("span", `dot ${d.tone}`, ""), `Cashbacks · ${ISSUER_NAMES[s.issuer] ?? s.issuer}`);
      const close = el("button", "x", "×");
      close.setAttribute("aria-label", "Close");
      close.addEventListener("click", () => {
        dismissedFor = s.phase;
        hide();
      });
      head.append(name, close);
      box.append(head);

      for (const line of d.lines) box.append(el("p", d.tone === "bad" ? "bad" : "", line));

      if (d.sweep.length > 0) {
        box.append(el("p", "warn", "Before offers can be added here, also open these cards' offers pages:"));
        const ul = doc.createElement("ul");
        for (const c of d.sweep) ul.append(el("li", "", c));
        box.append(ul);
      }
      if (!s.verified) {
        box.append(el("p", "muted", "This adapter's selectors are not yet verified against the live page."));
      }

      // The page names no card: the owner says which, once.
      if (s.choices) {
        box.append(el("p", "", s.choices.length > 0 ? "Which card is this page for?" : "Set this bank's card (last four digits) in the extension's options."));
        const pick = el("div", "actions", "");
        for (const c of s.choices) {
          const b = el("button", "", `${c.label || "Card"} ••${c.last4}`);
          b.addEventListener("click", () => action(`card:${c.last4}`));
          pick.append(b);
        }
        if (s.choices.length > 0) box.append(pick);
      }

      const actions = el("div", "actions", "");
      if (s.canResend) {
        const b = el("button", "", "Send again");
        b.addEventListener("click", () => action("resend"));
        actions.append(b);
      }
      if (["done", "error", "unrecognised", "paused"].includes(s.phase)) {
        const b = el("button", "", s.phase === "paused" ? "Read offers" : "Read again");
        b.addEventListener("click", () => action("read"));
        actions.append(b);
      }
      // A page that could not be read can be described, so that the
      // selectors can be fixed. The text goes to the clipboard only.
      if (s.phase === "unrecognised" || (!s.verified && (s.phase === "done" || s.phase === "error"))) {
        const b = el("button", "", "Copy page details");
        b.title = "Copies an outline of this page's structure, for fixing the adapter. Account numbers are masked; nothing is sent.";
        b.addEventListener("click", () => action("outline"));
        actions.append(b);
      }
      if (actions.childElementCount > 0) box.append(actions);
    },
  };
}
