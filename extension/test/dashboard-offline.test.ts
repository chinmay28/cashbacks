// The dashboard's offline helpers (internal/web/static/offline.js) are
// plain JavaScript with no test runner of their own; they are tested here.
import { describe, expect, it } from "vitest";
// @ts-expect-error a plain JavaScript module, with no types
import { createSaved, createWatch, retryDelayMs, unreachable } from "../../internal/web/static/offline.js";

const MIN = 60_000;

describe("retryDelayMs", () => {
  it("is five minutes, then doubles, and stops at an hour", () => {
    expect([0, 1, 2, 3, 4, 5, 50].map((n) => retryDelayMs(n) / MIN)).toEqual([5, 10, 20, 40, 60, 60, 60]);
  });
  it("treats nonsense as the first look", () => {
    expect([-3, NaN, undefined, "x"].map((n) => retryDelayMs(n) / MIN)).toEqual([5, 5, 5, 5]);
  });
});

describe("unreachable", () => {
  it("is true for a failed or timed-out request and a gateway with nothing behind it", () => {
    expect(unreachable(new TypeError("Failed to fetch"))).toBe(true);
    expect(unreachable({ name: "AbortError" })).toBe(true);
    for (const status of [502, 503, 504]) expect(unreachable({ status })).toBe(true);
  });
  it("is false when the server answered, even with a refusal", () => {
    for (const status of [400, 401, 404, 409, 500]) expect(unreachable({ status })).toBe(false);
    expect(unreachable(null)).toBe(false);
  });
});

function memory(limit = Infinity) {
  const m = new Map<string, string>();
  return {
    get length() {
      return m.size;
    },
    key: (i: number) => [...m.keys()][i] ?? null,
    getItem: (k: string) => m.get(k) ?? null,
    setItem(k: string, v: string) {
      const size = [...m].filter(([key]) => key !== k).reduce((n, [, val]) => n + val.length, 0) + v.length;
      if (size > limit) throw new Error("full");
      m.set(k, v);
    },
    removeItem: (k: string) => void m.delete(k),
  };
}

describe("createSaved", () => {
  it("keeps the last answer to each read, with when it was read", () => {
    let t = 1000;
    const saved = createSaved(memory(), () => t);
    expect(saved.get("/queue")).toBeNull();
    expect(saved.oldest()).toBeNull();
    saved.put("/queue", [{ ref: "a" }]);
    t = 2000;
    saved.put("/cards", []);
    saved.put("/queue", [{ ref: "b" }]);
    expect(saved.get("/queue")).toEqual({ at: 2000, data: [{ ref: "b" }] });
    expect(saved.get("/cards")).toEqual({ at: 2000, data: [] });
    t = 3000;
    saved.put("/cards", null);
    expect(saved.get("/cards")).toEqual({ at: 3000, data: null });
    expect(saved.oldest()).toBe(2000);
  });

  it("clears only what it kept, and ignores what it cannot read", () => {
    const store = memory();
    store.setItem("cashbacks.token", "secret");
    store.setItem("cashbacks.saved:/broken", "{not json");
    const saved = createSaved(store, () => 1);
    saved.put("/queue", 1);
    expect(saved.get("/broken")).toBeNull();
    expect(saved.oldest()).toBe(1);
    saved.clear();
    expect(saved.get("/queue")).toBeNull();
    expect(store.getItem("cashbacks.token")).toBe("secret");
    expect(store.length).toBe(1);
  });

  it("forgets everything to make room, and never throws", () => {
    const store = memory(60);
    const saved = createSaved(store, () => 1);
    saved.put("/a", "x".repeat(20));
    saved.put("/b", "y".repeat(20)); // does not fit beside /a
    expect(saved.get("/a")).toBeNull();
    expect(saved.get("/b")?.data).toBe("y".repeat(20));
    expect(() => saved.put("/c", "z".repeat(500))).not.toThrow();
    expect(saved.get("/c")).toBeNull();
  });
});

describe("createWatch", () => {
  function rig(answers: boolean[]) {
    const waits: number[] = [];
    let pending: (() => unknown) | null = null;
    let back = 0;
    let probes = 0;
    const watch = createWatch(
      async () => {
        probes++;
        return answers.shift() ?? false;
      },
      () => back++,
      {
        set: (fn: () => unknown, ms: number) => {
          waits.push(ms / MIN);
          pending = fn;
          return waits.length;
        },
        clear: () => {
          pending = null;
        },
      },
    );
    /** Lets the waited-for time pass. */
    const fire = async () => {
      const fn = pending;
      pending = null;
      await fn?.();
    };
    return { watch, waits, fire, back: () => back, probes: () => probes, armed: () => pending !== null };
  }

  it("looks after five minutes, backs off to an hour, and stops when the server is back", async () => {
    const r = rig([false, false, false, false, false, true]);
    r.watch.start();
    r.watch.start(); // a second start changes nothing
    expect(r.probes()).toBe(0);
    for (let i = 0; i < 6; i++) await r.fire();
    expect(r.waits).toEqual([5, 10, 20, 40, 60, 60]);
    expect(r.back()).toBe(1);
    expect(r.armed()).toBe(false);
    expect(r.watch.waiting).toBe(false);
  });

  it("looks at once when asked, and starts the schedule over when that fails", async () => {
    const r = rig([false, false, false]);
    r.watch.start();
    await r.fire();
    await r.fire();
    expect(r.waits).toEqual([5, 10, 20]);
    expect(await r.watch.now()).toBe(false);
    expect(r.waits).toEqual([5, 10, 20, 5]); // the schedule starts over
    expect(r.back()).toBe(0);
  });

  it("treats a probe that throws as no answer, and stop() ends the waiting", async () => {
    const waits: number[] = [];
    const watch = createWatch(
      async () => {
        throw new Error("no network");
      },
      () => {
        throw new Error("never back");
      },
      { set: (_: unknown, ms: number) => waits.push(ms), clear: () => {} },
    );
    expect(await watch.now()).toBe(false);
    expect(waits).toEqual([5 * MIN]);
    watch.stop();
    expect(watch.waiting).toBe(false);
  });
});
