// Messages between the pages of the extension and its background worker.
// The background worker is the only part that talks to the server.

import type { CardHint } from "./adapter";
import type { AddReport, Advice, Capture, IssuerId, Reading, ReadingResult, Result, Summary, SweepCard } from "./wire";

export type Request =
  | { type: "begin"; issuer: IssuerId; manual: boolean }
  | { type: "capture"; capture: Capture }
  | { type: "reading"; reading: Reading }
  | { type: "report"; reports: AddReport[] }
  | { type: "advice"; domain: string }
  | { type: "hint"; issuer: IssuerId; hint: CardHint }
  | { type: "test" }
  | { type: "lastCapture" };

export interface BeginReply {
  configured: boolean;
  /** False when this tab has started too many automatic reads in a row. */
  allowed: boolean;
  hint?: CardHint;
}

/** What the popup shows about the most recent capture. */
export interface LastCapture {
  issuer: IssuerId;
  card_last4: string;
  card_label?: string;
  at: string;
  complete: boolean;
  offers: number;
  new: number;
  updated: number;
  gone: number;
  planned: number;
  added: number;
  failed: number;
  skipped: number;
  held: number;
  sweep: SweepCard[];
  error?: string;
}

export interface ReplyData {
  begin: BeginReply;
  capture: Result;
  reading: ReadingResult;
  report: null;
  hint: null;
  advice: Advice;
  test: Summary;
  lastCapture: LastCapture | null;
}

export type Reply<T> = { ok: true; data: T } | { ok: false; error: string; code?: string };

export interface Config {
  serverUrl: string;
  token: string;
  /** Card digits for issuers whose page does not show them. */
  hints: Partial<Record<IssuerId, CardHint>>;
}

/** What a page of the extension asks the content script of a tab. */
/** "outline": the page's outline. "status": one line on what reads it. */
export type TabRequest = { type: "outline" } | { type: "status" };
export type TabReply = { ok: true; text: string } | { ok: false; error: string };

/** Sends a request to the background worker. Never rejects. */
export async function send<K extends Request["type"]>(
  req: Extract<Request, { type: K }>,
): Promise<Reply<ReplyData[K]>> {
  try {
    const reply = (await chrome.runtime.sendMessage(req)) as Reply<ReplyData[K]> | undefined;
    return reply ?? { ok: false, error: "the extension's background worker did not answer" };
  } catch (e) {
    return { ok: false, error: e instanceof Error ? e.message : String(e) };
  }
}
