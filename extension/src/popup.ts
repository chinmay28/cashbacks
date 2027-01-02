// Popup: advice for the site in the active tab (A4), and the state of the
// last capture. The tab's address is read through the activeTab permission,
// which the browser grants only when the owner opens the popup. Only the
// hostname is sent, and only to the configured server.

import { ISSUER_HOSTS } from "./adapters/registry";
import { send, type LastCapture, type TabReply, type TabRequest } from "./messages";
import { formatCents } from "./parse/money";
import { NO_EXPIRY, type Advice, type AdviceOption } from "./wire";

const adviceEl = document.getElementById("advice")!;
const lastEl = document.getElementById("last")!;

function el<K extends keyof HTMLElementTagNameMap>(tag: K, text = "", cls = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  e.textContent = text;
  if (cls) e.className = cls;
  return e;
}

function safeLink(url: string | undefined, text: string): HTMLAnchorElement | null {
  if (!url) return null;
  try {
    const u = new URL(url);
    if (u.protocol !== "https:" && u.protocol !== "http:") return null;
  } catch {
    return null;
  }
  const a = el("a", text);
  a.href = url;
  a.target = "_blank";
  a.rel = "noopener noreferrer";
  return a;
}

function renderOption(o: AdviceOption, best: boolean): HTMLElement {
  const box = el("div", "", best ? "best" : "");
  const head = el("div", "", "layer");
  head.append(
    el("span", `${o.card.nickname || o.card.issuer} ••${o.card.last4}`),
    el("span", formatCents(o.return_cents) + (o.unconfirmed ? " (unconfirmed)" : ""), best ? "amount" : ""),
  );
  box.append(head);
  if (best) {
    for (const l of o.layers ?? []) {
      const row = el("div", "", "layer muted");
      row.append(el("span", l.note), el("span", formatCents(l.value_cents)));
      box.append(row);
    }
    const reasons = o.reasons ?? [];
    if (reasons.length > 0) {
      const ul = el("ul");
      for (const r of reasons) ul.append(el("li", r));
      box.append(ul);
    }
  }
  return box;
}

export function renderAdvice(root: HTMLElement, host: string, a: Advice): void {
  root.replaceChildren();
  if (!a.merchant) {
    root.append(el("p", `No advice for ${host}: the server does not know this site.`, "muted"));
    return;
  }
  root.append(el("p", a.merchant.name + (a.merchant.category ? ` · ${a.merchant.category.replace(/_/g, " ")}` : "")));

  const options = a.options ?? [];
  if (options.length === 0) {
    root.append(el("p", "No card advice yet for this merchant.", "muted"));
  } else {
    root.append(el("h3", "Best card"));
    root.append(renderOption(options[0]!, true));
    if (options.length > 1) {
      root.append(el("h3", "Other cards"));
      for (const o of options.slice(1, 4)) root.append(renderOption(o, false));
    }
  }

  const offers = a.offers ?? [];
  if (offers.length > 0) {
    root.append(el("h3", "Offers here"));
    const ul = el("ul");
    for (const o of offers) {
      ul.append(el("li", `${o.title} — ${o.card_nickname} ••${o.card_last4}, ${o.status}, ${o.expires === NO_EXPIRY ? "no end date shown" : `expires ${o.expires}`}`));
    }
    root.append(ul);
  }

  const deals = a.deals ?? [];
  if (deals.length > 0 || a.portal_link) {
    root.append(el("h3", "Stack with"));
    const ul = el("ul");
    for (const d of deals) {
      const li = el("li", `${d.source}: ${d.note}${d.ends ? ` (ends ${d.ends})` : ""} `);
      const link = safeLink(d.url, "open");
      if (link) li.append(link);
      ul.append(li);
    }
    root.append(ul);
    const portal = safeLink(a.portal_link, "Open the shopping portal link");
    if (portal) {
      const p = el("p");
      p.append(portal);
      root.append(p);
    }
  }
}

export function renderLast(root: HTMLElement, last: LastCapture | null): void {
  root.replaceChildren();
  if (!last) {
    root.append(el("p", "No offers captured yet. Open a card's offers page while signed in.", "muted"));
    return;
  }
  const when = new Date(last.at);
  root.append(
    el(
      "p",
      `Last capture: ${last.issuer} ••${last.card_last4}, ${last.offers} offers` +
        `${last.complete ? "" : " (partial)"}, ${isNaN(when.getTime()) ? last.at : when.toLocaleString()}.`,
    ),
  );
  if (last.error) {
    root.append(el("p", `Not sent: ${last.error}`, "bad"));
    return;
  }
  root.append(el("p", `${last.new} new, ${last.updated} updated, ${last.gone} gone.`, "muted"));
  if (last.planned > 0) {
    root.append(
      el(
        "p",
        `Adds: ${last.added} of ${last.planned} added` +
          (last.failed ? `, ${last.failed} failed` : "") +
          (last.skipped ? `, ${last.skipped} skipped` : "") +
          ".",
        last.failed || last.skipped ? "bad" : "muted",
      ),
    );
  }
  if (last.held > 0) root.append(el("p", `${last.held} held for your choice of card.`, "warn"));
  if (last.sweep.length > 0) {
    root.append(
      el("p", `Also open the offers pages of: ${last.sweep.map((c) => `${c.nickname || "Card"} ••${c.last4}`).join(", ")}.`, "warn"),
    );
  }
}

async function activeHost(): Promise<string | null> {
  const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
  if (!tab?.url) return null;
  try {
    const u = new URL(tab.url);
    if (u.protocol !== "https:" && u.protocol !== "http:") return null;
    // An issuer's own site is not a shop; its address is not sent anywhere.
    if (ISSUER_HOSTS.includes(u.hostname)) return null;
    return u.hostname;
  } catch {
    return null;
  }
}

/** On an issuer's site, offers to copy an outline of the page in view: the
 *  way to describe a page no adapter reads yet. The text comes from the
 *  tab's content script and goes to the clipboard, nowhere else. */
async function offerOutline(): Promise<void> {
  const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
  const tools = document.getElementById("tools");
  const note = document.getElementById("outline-note");
  let onIssuer = false;
  try {
    onIssuer = !!tab?.url && ISSUER_HOSTS.includes(new URL(tab.url).hostname);
  } catch {
    // not a page with an address
  }
  if (!tools || !note || !onIssuer || tab?.id === undefined) return;
  const tabId = tab.id;
  tools.hidden = false;
  // What the tab's content script makes of the page, so that "nothing
  // happens" can be told apart: no reader, or a page that needs a reload.
  const build = `Extension ${chrome.runtime.getManifest().version}.`;
  try {
    const status = (await chrome.tabs.sendMessage(tabId, { type: "status" } satisfies TabRequest)) as TabReply | undefined;
    note.textContent = `${status?.ok ? status.text : "This page did not answer."} ${build}`;
  } catch {
    note.textContent = `This page has not loaded the extension: reload the page. ${build}`;
  }
  document.getElementById("outline")?.addEventListener("click", async () => {
    try {
      const reply = (await chrome.tabs.sendMessage(tabId, { type: "outline" } satisfies TabRequest)) as TabReply | undefined;
      if (!reply?.ok) throw new Error(reply?.error ?? "the page did not answer; reload it and try again");
      await navigator.clipboard.writeText(reply.text);
      note.textContent = `Copied (${reply.text.split("\n").length} lines). Read it before you paste it: it can show two offers or two transactions as the page words them. Nothing was sent.`;
    } catch (e) {
      note.textContent = `Not copied: ${e instanceof Error ? e.message : String(e)}`;
    }
  });
}

async function main(): Promise<void> {
  document.getElementById("options")?.addEventListener("click", () => void chrome.runtime.openOptionsPage());

  const last = await send({ type: "lastCapture" });
  renderLast(lastEl, last.ok ? last.data : null);

  await offerOutline();

  const host = await activeHost();
  if (!host) {
    adviceEl.append(el("p", "Open a shop's site and click here for the best card to use.", "muted"));
    return;
  }
  adviceEl.append(el("p", `Looking up ${host}…`, "muted"));
  const r = await send({ type: "advice", domain: host });
  if (!r.ok) {
    adviceEl.replaceChildren(el("p", `No advice: ${r.error}`, "bad"));
    return;
  }
  renderAdvice(adviceEl, host, r.data);
}

if (typeof chrome !== "undefined" && chrome.runtime?.id) void main();
