import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it, vi } from "vitest";
import { ISSUER_HOSTS } from "../src/adapters/registry";
import { ApiError, apiBase, NetworkError, originPattern, ServerClient } from "../src/client";
import type { Capture, Result } from "../src/wire";

const capture: Capture = {
  id: "0194c3f2-7b1e-7c3a-9f41-2d6a8e5b1c90",
  issuer: "amex",
  card_last4: "1234",
  card_label: "Example Gold Card",
  taken_at: "2027-01-10T18:04:11Z",
  complete: true,
  adapter: "amex/1",
  offers: [
    {
      issuer_ref: "A1B2C3",
      merchant_name: "Example Store",
      title: "Spend $75 or more, get $15 back",
      reward: { kind: "fixed_back", amount_cents: 1500, min_spend_cents: 7500 },
      expires: "2027-01-31",
      state: "available",
    },
  ],
};

const okResult: Result = {
  capture_id: capture.id,
  duplicate: false,
  new: 1,
  updated: 0,
  gone: 0,
  plan: { add: [], held: [], sweep: [] },
};

function json(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

type Call = { url: string; init: RequestInit };

function make(responders: Array<() => Response | Promise<Response>>) {
  const calls: Call[] = [];
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    calls.push({ url: String(input), init: init ?? {} });
    const next = responders.shift();
    if (!next) throw new Error("unexpected fetch");
    return next();
  });
  const sleeps: number[] = [];
  const client = new ServerClient("https://cash.example.net/", "tok-123", {
    fetch: fetchMock as unknown as typeof fetch,
    sleep: async (ms) => void sleeps.push(ms),
    backoffMs: 10,
  });
  return { client, calls, sleeps };
}

const offline = () => {
  throw new TypeError("Failed to fetch");
};

describe("apiBase", () => {
  it.each([
    ["https://cash.example.net", "https://cash.example.net/api/v1"],
    ["https://cash.example.net/", "https://cash.example.net/api/v1"],
    ["https://cash.example.net/api/v1/", "https://cash.example.net/api/v1"],
    ["http://192.168.1.20:8080", "http://192.168.1.20:8080/api/v1"],
    ["https://home.example.net/cashbacks/", "https://home.example.net/cashbacks/api/v1"],
    ["  https://cash.example.net  ", "https://cash.example.net/api/v1"],
  ])("%j -> %j", (input, want) => {
    expect(apiBase(input)).toBe(want);
  });
  it.each(["", "cash.example.net", "ftp://cash.example.net", "javascript:alert(1)", "https://user:pw@cash.example.net"])(
    "refuses %j",
    (input) => {
      expect(apiBase(input)).toBeNull();
      expect(originPattern(input)).toBeNull();
    },
  );
  it("asks permission for the origin only", () => {
    expect(originPattern("https://home.example.net:8443/cashbacks/")).toBe("https://home.example.net:8443/*");
  });
});

describe("ServerClient", () => {
  it("posts a capture with the bearer token to the configured server", async () => {
    const { client, calls } = make([() => json(200, okResult)]);
    expect(await client.postCapture(capture)).toEqual(okResult);
    expect(calls).toHaveLength(1);
    expect(calls[0]!.url).toBe("https://cash.example.net/api/v1/captures");
    expect(calls[0]!.init.method).toBe("POST");
    const headers = calls[0]!.init.headers as Record<string, string>;
    expect(headers.Authorization).toBe("Bearer tok-123");
    expect(headers["Content-Type"]).toBe("application/json");
    expect(calls[0]!.init.credentials).toBe("omit");
    expect(JSON.parse(calls[0]!.init.body as string)).toEqual(capture);
  });

  it("retries a capture with the same id after a network failure", async () => {
    const { client, calls, sleeps } = make([offline, offline, () => json(200, { ...okResult, duplicate: true })]);
    const r = await client.postCapture(capture);
    expect(r.duplicate).toBe(true);
    expect(calls).toHaveLength(3);
    const bodies = calls.map((c) => c.init.body as string);
    expect(bodies[1]).toBe(bodies[0]);
    expect(bodies[2]).toBe(bodies[0]);
    expect(bodies.map((b) => (JSON.parse(b) as Capture).id)).toEqual([capture.id, capture.id, capture.id]);
    expect(sleeps).toEqual([10, 20]);
  });

  it("retries on a 5xx answer", async () => {
    const { client, calls } = make([
      () => json(503, { error: { code: "unavailable", message: "try later" } }),
      () => json(200, okResult),
    ]);
    await client.postCapture(capture);
    expect(calls).toHaveLength(2);
  });

  it("gives up after three tries with a NetworkError", async () => {
    const { client, calls } = make([offline, offline, offline]);
    await expect(client.postCapture(capture)).rejects.toBeInstanceOf(NetworkError);
    expect(calls).toHaveLength(3);
  });

  it("does not retry a refused capture, and carries the server's error", async () => {
    const { client, calls } = make([() => json(400, { error: { code: "bad_capture", message: "card_last4 must be four digits" } })]);
    const err = await client.postCapture(capture).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect(err).toMatchObject({ status: 400, code: "bad_capture", message: "card_last4 must be four digits" });
    expect(calls).toHaveLength(1);
  });

  it("does not retry a 401", async () => {
    const { client, calls } = make([() => new Response("nope", { status: 401 })]);
    await expect(client.postCapture(capture)).rejects.toMatchObject({ status: 401, code: "http_401" });
    expect(calls).toHaveLength(1);
  });

  it("posts add reports and accepts 204", async () => {
    const { client, calls } = make([() => new Response(null, { status: 204 })]);
    const reports = [{ attempt: "att-1", outcome: "added" as const, at: "2027-01-10T18:05:00Z" }];
    await expect(client.postReports(reports)).resolves.toBeUndefined();
    expect(calls[0]!.url).toBe("https://cash.example.net/api/v1/adds/reports");
    expect(JSON.parse(calls[0]!.init.body as string)).toEqual({ reports });
  });

  it("asks for advice by domain", async () => {
    const advice = { merchant: null, options: [], offers: [], deals: [] };
    const { client, calls } = make([() => json(200, advice), () => json(200, advice)]);
    expect(await client.advice("www.example-store.test")).toEqual(advice);
    expect(calls[0]!.url).toBe("https://cash.example.net/api/v1/advice?domain=www.example-store.test");
    expect(calls[0]!.init.method).toBe("GET");
    expect(calls[0]!.init.body).toBeUndefined();
    await client.advice("a b&c", 12345);
    expect(calls[1]!.url).toBe("https://cash.example.net/api/v1/advice?domain=a+b%26c&amount_cents=12345");
  });

  it("reads the summary without retrying", async () => {
    const { client, calls } = make([offline]);
    await expect(client.summary()).rejects.toBeInstanceOf(NetworkError);
    expect(calls).toHaveLength(1);
  });

  it("refuses a server address that is not a URL", () => {
    expect(() => new ServerClient("not a url", "t", { fetch, sleep: async () => {} })).toThrow();
  });
});

describe("manifest", () => {
  const manifest = JSON.parse(readFileSync(resolve(process.cwd(), "manifest.json"), "utf8")) as chrome.runtime.ManifestV3;

  it("asks for no more than it needs", () => {
    expect(manifest.manifest_version).toBe(3);
    expect([...(manifest.permissions ?? [])].sort()).toEqual(["activeTab", "storage"]);
    expect(manifest.host_permissions ?? []).toEqual([]);
    const all = JSON.stringify(manifest);
    for (const banned of ["<all_urls>", "cookies", "webRequest", "scripting", "tabs\""]) {
      expect(all).not.toContain(banned);
    }
  });

  it("injects the content script on the adapters' hosts and nowhere else", () => {
    const matches = (manifest.content_scripts ?? []).flatMap((c) => c.matches ?? []);
    expect(matches.sort()).toEqual(ISSUER_HOSTS.map((h) => `https://${h}/*`).sort());
  });
});
