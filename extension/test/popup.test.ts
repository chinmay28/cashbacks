import { readdirSync, readFileSync } from "node:fs";
import { join, resolve } from "node:path";
import { describe, expect, it } from "vitest";
import { renderAdvice, renderLast } from "../src/popup";
import type { Advice } from "../src/wire";

const advice: Advice = {
  merchant: { id: "m1", name: "Example Store", category: "department_store" },
  options: [
    {
      card: { id: "c1", nickname: "Blue Card", last4: "5678", issuer: "amex" },
      return_cents: 1850,
      unconfirmed: false,
      layers: [
        { kind: "earn", value_cents: 350, note: "3.5% on department stores" },
        { kind: "card_offer", value_cents: 1500, note: "Spend $75, get $15 back (expires 2027-01-31)" },
      ],
      reasons: ["Has an added offer here"],
    },
    {
      card: { id: "c2", nickname: "Green Card", last4: "1111", issuer: "chase" },
      return_cents: 200,
      unconfirmed: true,
      layers: [],
      reasons: [],
    },
  ],
  offers: [{ id: "o1", title: "Spend $75, get $15 back", card_nickname: "Blue Card", card_last4: "5678", status: "added", expires: "2027-01-31" }],
  deals: [
    { id: "d1", kind: "portal_cash", source: "Example Portal", note: "4% back", ends: "2027-02-01", url: "https://portal.example/go" },
    { id: "d2", kind: "promo_code", source: "Example Codes", note: "<img src=x onerror=alert(1)>", url: "javascript:alert(1)" },
  ],
  portal_link: "https://portal.example/store",
};

describe("popup", () => {
  it("shows the best card, its reasons, the offers and the stacking deals", () => {
    const root = document.createElement("div");
    renderAdvice(root, "www.example-store.test", advice);
    const text = root.textContent ?? "";
    expect(root.querySelector(".best")!.textContent).toContain("Blue Card ••5678");
    expect(root.querySelector(".best .amount")!.textContent).toBe("$18.50");
    expect(text).toContain("3.5% on department stores");
    expect(text).toContain("Has an added offer here");
    expect(text).toContain("Green Card ••1111");
    expect(text).toContain("$2 (unconfirmed)");
    expect(text).toContain("Spend $75, get $15 back — Blue Card ••5678, added, expires 2027-01-31");
    expect(text).toContain("Example Portal: 4% back (ends 2027-02-01)");
  });

  it("writes server text as text and links only to http(s)", () => {
    const root = document.createElement("div");
    renderAdvice(root, "www.example-store.test", advice);
    expect(root.querySelector("img")).toBeNull();
    const hrefs = Array.from(root.querySelectorAll("a")).map((a) => a.getAttribute("href"));
    expect(hrefs).toEqual(["https://portal.example/go", "https://portal.example/store"]);
  });

  it("says so when the server does not know the site", () => {
    const root = document.createElement("div");
    renderAdvice(root, "unknown.example", { merchant: null, options: [], offers: [], deals: [] });
    expect(root.textContent).toMatch(/No advice for unknown\.example/);
  });

  it("shows the last capture, with the sweep list", () => {
    const root = document.createElement("div");
    renderLast(root, null);
    expect(root.textContent).toMatch(/No offers captured yet/);
    renderLast(root, {
      issuer: "amex",
      card_last4: "1234",
      at: "2027-01-10T18:04:11Z",
      complete: true,
      offers: 42,
      new: 3,
      updated: 5,
      gone: 1,
      planned: 3,
      added: 2,
      failed: 1,
      skipped: 0,
      held: 2,
      sweep: [{ card: "c2", nickname: "Blue Card", last4: "5678" }],
    });
    const text = root.textContent ?? "";
    expect(text).toContain("amex ••1234, 42 offers");
    expect(text).toContain("Adds: 2 of 3 added, 1 failed.");
    expect(text).toContain("2 held for your choice of card.");
    expect(text).toContain("Blue Card ••5678");
  });
});

describe("safety: what the source never touches", () => {
  function sources(dir: string): string[] {
    return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
      e.isDirectory() ? sources(join(dir, e.name)) : e.name.endsWith(".ts") ? [join(dir, e.name)] : [],
    );
  }
  const files = sources(resolve(process.cwd(), "src"));
  const code = (f: string) =>
    readFileSync(f, "utf8")
      .split("\n")
      .filter((l) => !/^\s*(\/\/|\*|\/\*)/.test(l))
      .join("\n");

  it("has source files to check", () => {
    expect(files.length).toBeGreaterThan(15);
  });

  it.each([
    ["cookies", /\.cookie\b|chrome\.cookies/],
    ["page storage", /\blocalStorage\b|\bsessionStorage\b|\bindexedDB\b/],
    ["web requests", /chrome\.webRequest|chrome\.declarativeNetRequest/],
    ["script injection", /chrome\.scripting|\beval\(|new Function\(/],
    ["HTML from strings", /\.innerHTML\s*=|\.outerHTML\s*=|insertAdjacentHTML|document\.write/],
    ["form values", /\.value\b(?!s)/],
  ])("no %s", (name, re) => {
    // The options page reads its own form; nothing else reads any input.
    const scope = name === "form values" ? files.filter((f) => !f.endsWith("options.ts")) : files;
    const hits = scope.filter((f) => re.test(code(f)));
    expect(hits).toEqual([]);
  });

  it("only the server client calls fetch", () => {
    const hits = files.filter((f) => /\bfetch\(|XMLHttpRequest|WebSocket|sendBeacon/.test(code(f)));
    expect(hits.map((f) => f.split("/src/")[1]).sort()).toEqual(["background.ts", "client.ts"]);
  });
});
