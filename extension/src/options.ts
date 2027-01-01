// Options page: the server address, the token, and the browser's permission
// to reach that one origin.

import { apiBase, originPattern } from "./client";
import { send, type Config } from "./messages";
import { formatCents } from "./parse/money";
import { ISSUERS, type IssuerId } from "./wire";

const NAMES: Record<IssuerId, string> = {
  amex: "Amex",
  chase: "Chase",
  bofa: "Bank of America",
  usbank: "U.S. Bank",
  bilt: "Bilt",
  paypal: "PayPal",
  bananarepublic: "Banana Republic",
};

function byId<T extends HTMLElement>(id: string): T {
  return document.getElementById(id) as T;
}

const form = byId<HTMLFormElement>("form");
const serverUrl = byId<HTMLInputElement>("serverUrl");
const token = byId<HTMLInputElement>("token");
const status = byId<HTMLParagraphElement>("status");
const httpWarning = byId<HTMLParagraphElement>("httpWarning");
const hintsBody = document.querySelector<HTMLTableSectionElement>("#hints tbody")!;

function say(text: string, cls: "" | "ok" | "bad" = ""): void {
  status.textContent = text;
  status.className = cls;
}

function warnIfPlainHttp(): void {
  let plain = false;
  try {
    const u = new URL(serverUrl.value.trim());
    plain = u.protocol === "http:" && !["localhost", "127.0.0.1", "[::1]"].includes(u.hostname);
  } catch {
    // not a URL yet
  }
  httpWarning.hidden = !plain;
}

function buildHints(hints: Config["hints"]): void {
  hintsBody.replaceChildren();
  for (const issuer of ISSUERS) {
    const tr = document.createElement("tr");
    const name = document.createElement("td");
    name.textContent = NAMES[issuer];
    const last4 = document.createElement("input");
    last4.id = `hint-last4-${issuer}`;
    last4.inputMode = "numeric";
    last4.maxLength = 4;
    last4.pattern = "\\d{4}";
    last4.size = 6;
    last4.value = hints[issuer]?.last4 ?? "";
    last4.setAttribute("aria-label", `${NAMES[issuer]} last four digits`);
    const label = document.createElement("input");
    label.id = `hint-label-${issuer}`;
    label.maxLength = 80;
    label.value = hints[issuer]?.label ?? "";
    label.setAttribute("aria-label", `${NAMES[issuer]} card name`);
    const a = document.createElement("td");
    const b = document.createElement("td");
    a.append(last4);
    b.append(label);
    tr.append(name, a, b);
    hintsBody.append(tr);
  }
}

function readHints(): Config["hints"] | null {
  const hints: Config["hints"] = {};
  for (const issuer of ISSUERS) {
    const last4 = byId<HTMLInputElement>(`hint-last4-${issuer}`).value.trim();
    const label = byId<HTMLInputElement>(`hint-label-${issuer}`).value.trim();
    if (last4 === "") continue;
    if (!/^\d{4}$/.test(last4)) return null;
    hints[issuer] = { last4, ...(label ? { label } : {}) };
  }
  return hints;
}

async function load(): Promise<void> {
  const got = await chrome.storage.local.get(["serverUrl", "token", "hints"]);
  serverUrl.value = typeof got.serverUrl === "string" ? got.serverUrl : "";
  token.value = typeof got.token === "string" ? got.token : "";
  buildHints((got.hints as Config["hints"] | undefined) ?? {});
  warnIfPlainHttp();
}

serverUrl.addEventListener("input", warnIfPlainHttp);

form.addEventListener("submit", (ev) => {
  ev.preventDefault();
  const url = serverUrl.value.trim();
  const pattern = originPattern(url);
  const hints = readHints();
  if (!pattern || !apiBase(url)) return say("The server address must be an http(s) URL.", "bad");
  if (token.value.trim() === "") return say("Enter the access token.", "bad");
  if (!hints) return say("A card's last four must be exactly four digits.", "bad");

  // Asked for straight from the click, as the browser requires.
  chrome.permissions.request({ origins: [pattern] }).then(
    async (granted) => {
      if (!granted) return say("The browser's permission to reach the server was declined. Nothing was saved.", "bad");
      await chrome.storage.local.set({ serverUrl: url, token: token.value.trim(), hints });
      say("Saved.", "ok");
    },
    (e: unknown) => say(`Could not ask for permission: ${e instanceof Error ? e.message : String(e)}`, "bad"),
  );
});

byId<HTMLButtonElement>("test").addEventListener("click", async () => {
  say("Testing…");
  const r = await send({ type: "test" });
  if (!r.ok) return say(`Not connected: ${r.error}`, "bad");
  const s = r.data;
  say(
    `Connected. ${formatCents(s.at_risk_week_cents)} at risk this week across ${s.items_week} item${s.items_week === 1 ? "" : "s"}; ` +
      `${s.queue_size} in the queue; ${s.stale_cards} card${s.stale_cards === 1 ? "" : "s"} with stale offers.`,
    "ok",
  );
});

void load();
