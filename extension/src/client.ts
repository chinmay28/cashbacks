// The HTTP client for the cashbacks server. It is used only by the background
// worker, and it sends requests to the configured server and nowhere else.

import type { AddReport, Advice, ApiErrorBody, Capture, Reading, ReadingResult, Result, Summary } from "./wire";

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
  ) {
    super(message);
    this.name = "ApiError";
  }
}

/** The request never got an answer: offline, DNS, TLS, timeout. */
export class NetworkError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "NetworkError";
  }
}

export interface ClientDeps {
  fetch: typeof fetch;
  sleep(ms: number): Promise<void>;
  /** Total tries for a request that is safe to repeat. */
  attempts?: number;
  backoffMs?: number;
  timeoutMs?: number;
}

/**
 * Turns what the owner typed into the API base. Accepts the server's address
 * with or without a trailing slash or "/api/v1". Returns null when it is not
 * an http(s) URL.
 */
export function apiBase(serverUrl: string): string | null {
  let u: URL;
  try {
    u = new URL(serverUrl.trim());
  } catch {
    return null;
  }
  if (u.protocol !== "https:" && u.protocol !== "http:") return null;
  if (u.username || u.password) return null;
  const path = u.pathname.replace(/\/+$/, "").replace(/\/api\/v1$/, "");
  return `${u.origin}${path}/api/v1`;
}

/** The origin pattern to ask the browser's permission for. */
export function originPattern(serverUrl: string): string | null {
  const base = apiBase(serverUrl);
  return base ? `${new URL(base).origin}/*` : null;
}

export class ServerClient {
  private readonly base: string;
  private readonly attempts: number;
  private readonly backoffMs: number;
  private readonly timeoutMs: number;

  constructor(
    serverUrl: string,
    private readonly token: string,
    private readonly deps: ClientDeps,
  ) {
    const base = apiBase(serverUrl);
    if (!base) throw new Error("the server address is not a valid http(s) URL");
    this.base = base;
    this.attempts = deps.attempts ?? 3;
    this.backoffMs = deps.backoffMs ?? 1500;
    this.timeoutMs = deps.timeoutMs ?? 20_000;
  }

  /**
   * Sends a capture. A capture is idempotent on its id, so when the network
   * fails or the server answers 5xx the very same body, with the same id, is
   * sent again.
   */
  postCapture(capture: Capture): Promise<Result> {
    return this.request<Result>("POST", "/captures", JSON.stringify(capture), true);
  }

  /** Sends a reading of an activity page. The server recognises rows it
   *  already holds, so sending one again adds nothing. */
  postReading(reading: Reading): Promise<ReadingResult> {
    return this.request<ReadingResult>("POST", "/transactions/readings", JSON.stringify(reading), true);
  }

  /** Reports add outcomes. Repeating a report of the same attempt is safe. */
  async postReports(reports: AddReport[]): Promise<void> {
    await this.request<unknown>("POST", "/adds/reports", JSON.stringify({ reports }), true);
  }

  summary(): Promise<Summary> {
    return this.request<Summary>("GET", "/summary", undefined, false);
  }

  advice(domain: string, amountCents?: number): Promise<Advice> {
    const q = new URLSearchParams({ domain });
    if (amountCents !== undefined) q.set("amount_cents", String(amountCents));
    return this.request<Advice>("GET", `/advice?${q.toString()}`, undefined, false);
  }

  private async request<T>(method: string, path: string, body: string | undefined, retry: boolean): Promise<T> {
    const tries = retry ? this.attempts : 1;
    let last: unknown;
    for (let i = 0; i < tries; i++) {
      if (i > 0) await this.deps.sleep(this.backoffMs * i);
      try {
        return await this.once<T>(method, path, body);
      } catch (e) {
        last = e;
        const again = e instanceof NetworkError || (e instanceof ApiError && e.status >= 500);
        if (!again) throw e;
      }
    }
    throw last;
  }

  private async once<T>(method: string, path: string, body: string | undefined): Promise<T> {
    const ctl = new AbortController();
    const timer = setTimeout(() => ctl.abort(), this.timeoutMs);
    let res: Response;
    try {
      res = await this.deps.fetch(this.base + path, {
        method,
        headers: {
          Authorization: `Bearer ${this.token}`,
          Accept: "application/json",
          ...(body !== undefined ? { "Content-Type": "application/json" } : {}),
        },
        ...(body !== undefined ? { body } : {}),
        credentials: "omit",
        cache: "no-store",
        redirect: "error",
        signal: ctl.signal,
      });
    } catch (e) {
      throw new NetworkError(`could not reach the server: ${e instanceof Error ? e.message : String(e)}`);
    } finally {
      clearTimeout(timer);
    }

    if (res.status === 204) return undefined as T;
    const text = await res.text().catch(() => "");
    if (!res.ok) {
      let code = "http_" + res.status;
      let message = `the server answered ${res.status}`;
      try {
        const parsed = JSON.parse(text) as Partial<ApiErrorBody>;
        if (parsed.error?.code) code = parsed.error.code;
        if (parsed.error?.message) message = parsed.error.message;
      } catch {
        // not JSON; keep the status line
      }
      throw new ApiError(res.status, code, message);
    }
    if (text === "") return undefined as T;
    try {
      return JSON.parse(text) as T;
    } catch {
      throw new ApiError(res.status, "bad_json", "the server's answer was not JSON");
    }
  }
}
