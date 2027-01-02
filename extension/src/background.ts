// Background service worker. It holds the server address and token, and it is
// the only part of the extension that makes network requests: every one goes
// to the configured server.

import { ApiError, originPattern, ServerClient } from "./client";
import type { BeginReply, Config, LastCapture, Reply, Request } from "./messages";
import { ISSUERS, type AddReport, type Capture, type IssuerId, type Result } from "./wire";

const AUTO_READS_PER_MINUTE = 3;

async function loadConfig(): Promise<Config> {
  const got = await chrome.storage.local.get(["serverUrl", "token", "hints"]);
  return {
    serverUrl: typeof got.serverUrl === "string" ? got.serverUrl : "",
    token: typeof got.token === "string" ? got.token : "",
    hints: (got.hints as Config["hints"] | undefined) ?? {},
  };
}

async function client(): Promise<ServerClient> {
  const cfg = await loadConfig();
  if (!cfg.serverUrl || !cfg.token) throw new Error("the server address and token are not set; open the extension's options");
  const pattern = originPattern(cfg.serverUrl);
  if (!pattern) throw new Error("the server address is not a valid URL; open the extension's options");
  if (!(await chrome.permissions.contains({ origins: [pattern] }))) {
    throw new Error("the browser has not been allowed to reach the server; open the extension's options and save again");
  }
  return new ServerClient(cfg.serverUrl, cfg.token, {
    fetch: (input, init) => fetch(input, init),
    sleep: (ms) => new Promise((r) => setTimeout(r, ms)),
  });
}

/** Stops a tab that reloads itself from reading over and over. */
async function mayAutoRead(tabId: number | undefined): Promise<boolean> {
  if (tabId === undefined) return true;
  const key = `reads:${tabId}`;
  const now = Date.now();
  const got = await chrome.storage.session.get(key);
  const recent = (Array.isArray(got[key]) ? (got[key] as number[]) : []).filter((t) => now - t < 60_000);
  if (recent.length >= AUTO_READS_PER_MINUTE) return false;
  recent.push(now);
  await chrome.storage.session.set({ [key]: recent });
  return true;
}

async function saveLast(capture: Capture, result: Result | null, error?: string): Promise<void> {
  const last: LastCapture = {
    issuer: capture.issuer,
    card_last4: capture.card_last4,
    card_label: capture.card_label,
    at: capture.taken_at,
    complete: capture.complete,
    offers: capture.offers.length,
    new: result?.new ?? 0,
    updated: result?.updated ?? 0,
    gone: result?.gone ?? 0,
    planned: result?.plan?.add?.length ?? 0,
    added: 0,
    failed: 0,
    skipped: 0,
    held: result?.plan?.held?.length ?? 0,
    sweep: result?.plan?.sweep ?? [],
    ...(error ? { error } : {}),
  };
  await chrome.storage.local.set({ lastCapture: last });
}

async function countReports(reports: AddReport[]): Promise<void> {
  const got = await chrome.storage.local.get("lastCapture");
  const last = got.lastCapture as LastCapture | undefined;
  if (!last) return;
  for (const r of reports) last[r.outcome]++;
  await chrome.storage.local.set({ lastCapture: last });
}

async function handle(req: Request, sender: chrome.runtime.MessageSender): Promise<unknown> {
  switch (req.type) {
    case "begin": {
      const cfg = await loadConfig();
      const issuer: IssuerId | undefined = ISSUERS.find((i) => i === req.issuer);
      const reply: BeginReply = {
        configured: cfg.serverUrl !== "" && cfg.token !== "",
        allowed: req.manual || (await mayAutoRead(sender.tab?.id)),
        ...(issuer && cfg.hints[issuer] ? { hint: cfg.hints[issuer] } : {}),
      };
      return reply;
    }
    case "capture": {
      try {
        const result = await (await client()).postCapture(req.capture);
        await saveLast(req.capture, result);
        return result;
      } catch (e) {
        await saveLast(req.capture, null, e instanceof Error ? e.message : String(e));
        throw e;
      }
    }
    case "reading":
      return (await client()).postReading(req.reading);
    case "report":
      await (await client()).postReports(req.reports);
      await countReports(req.reports);
      return null;
    case "advice":
      return (await client()).advice(req.domain);
    case "hint": {
      // The owner's pick of the card an issuer's page is for, kept with
      // the ones typed on the options page.
      const issuer = ISSUERS.find((i) => i === req.issuer);
      if (!issuer || !/^\d{4}$/.test(req.hint.last4)) throw new Error("a card is four digits at a known issuer");
      const cfg = await loadConfig();
      const label = req.hint.label?.slice(0, 80);
      await chrome.storage.local.set({ hints: { ...cfg.hints, [issuer]: { last4: req.hint.last4, ...(label ? { label } : {}) } } });
      return null;
    }
    case "test":
      return (await client()).summary();
    case "lastCapture": {
      const got = await chrome.storage.local.get("lastCapture");
      return (got.lastCapture as LastCapture | undefined) ?? null;
    }
  }
}

chrome.runtime.onMessage.addListener((req: Request, sender, sendResponse: (r: Reply<unknown>) => void) => {
  // Only this extension's own pages and content scripts are answered.
  if (sender.id !== chrome.runtime.id) return false;
  handle(req, sender).then(
    (data) => sendResponse({ ok: true, data }),
    (e: unknown) =>
      sendResponse({
        ok: false,
        error: e instanceof Error ? e.message : String(e),
        ...(e instanceof ApiError ? { code: e.code } : {}),
      }),
  );
  return true; // the answer comes later
});

chrome.runtime.onInstalled.addListener((details) => {
  if (details.reason === "install") void chrome.runtime.openOptionsPage();
});
