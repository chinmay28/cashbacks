import { describe, expect, it, vi } from "vitest";
import { PageNotRecognisedError, type IssuerAdapter } from "../src/adapter";
import { createPanel, describe as describePanel } from "../src/panel";
import { executePlan, PageRunner, ReportError, type PanelState, type RunnerDeps, type Transport } from "../src/runner";
import type { AddOutcome, AddReport, Capture, PlannedAdd, Result } from "../src/wire";

const AT = "2027-01-10T18:04:11.000Z";

function capture(over: Partial<Capture> = {}): Capture {
  return {
    id: "11111111-1111-4111-8111-111111111111",
    issuer: "amex",
    card_last4: "1234",
    card_label: "Example Gold Card",
    taken_at: AT,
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
    ...over,
  };
}

function plan(n: number): PlannedAdd[] {
  return Array.from({ length: n }, (_, i) => ({ attempt: `att-${i + 1}`, offer: `off-${i + 1}`, title: `Offer ${i + 1}` }));
}

function result(adds: PlannedAdd[], over: Partial<Result["plan"]> = {}): Result {
  return { capture_id: capture().id, duplicate: false, new: 3, updated: 5, gone: 1, plan: { add: adds, held: [], sweep: [], ...over } };
}

interface Rig {
  deps: RunnerDeps;
  added: string[];
  sent: Capture[];
  reported: AddReport[][];
  states: PanelState[];
  events: string[];
}

function rig(opts: {
  outcomes?: Record<string, AddOutcome | Error>;
  read?: () => Promise<Capture>;
  result?: Result;
  captureFails?: number;
  reportFails?: boolean;
  onPage?: () => boolean;
  noAdd?: boolean;
} = {}): Rig {
  const added: string[] = [];
  const sent: Capture[] = [];
  const reported: AddReport[][] = [];
  const states: PanelState[] = [];
  const events: string[] = [];
  let captureFails = opts.captureFails ?? 0;

  const adapter: IssuerAdapter = {
    issuer: "amex",
    version: 1,
    verified: false,
    matches: () => true,
    read: opts.read ?? (async () => capture()),
    ...(opts.noAdd
      ? {}
      : {
          add: async (_doc, p) => {
            events.push(`add:${p.attempt}`);
            added.push(p.attempt);
            const o = opts.outcomes?.[p.attempt] ?? "added";
            if (o instanceof Error) throw o;
            return { attempt: p.attempt, outcome: o, ...(o === "failed" ? { error: "no confirmation" } : {}), at: AT };
          },
        }),
  };
  const transport: Transport = {
    capture: async (c) => {
      sent.push(c);
      if (captureFails-- > 0) throw new Error("could not reach the server");
      return opts.result ?? result([]);
    },
    report: async (r) => {
      events.push(`report:${r.map((x) => `${x.attempt}=${x.outcome}`).join(",")}`);
      if (opts.reportFails) throw new Error("offline");
      reported.push(r);
    },
  };
  return {
    added,
    sent,
    reported,
    states,
    events,
    deps: {
      adapter,
      doc: document,
      transport,
      ui: { show: (s) => states.push(s) },
      stillOnPage: opts.onPage ?? (() => true),
      now: () => new Date(AT),
      sleep: async () => {},
      betweenAddsMs: 0,
    },
  };
}

describe("executePlan", () => {
  it("adds one at a time, in order, reporting each before the next", async () => {
    const r = rig();
    const reports = await executePlan(plan(3), r.deps);
    expect(r.events).toEqual([
      "add:att-1",
      "report:att-1=added",
      "add:att-2",
      "report:att-2=added",
      "add:att-3",
      "report:att-3=added",
    ]);
    expect(reports.map((x) => x.outcome)).toEqual(["added", "added", "added"]);
  });

  it("stops at the first failure and reports the rest as skipped", async () => {
    const r = rig({ outcomes: { "att-2": "failed" } });
    const reports = await executePlan(plan(4), r.deps);
    expect(r.added).toEqual(["att-1", "att-2"]); // att-3 and att-4 are never tried
    expect(reports.map((x) => [x.attempt, x.outcome])).toEqual([
      ["att-1", "added"],
      ["att-2", "failed"],
      ["att-3", "skipped"],
      ["att-4", "skipped"],
    ]);
    expect(r.events.at(-1)).toBe("report:att-3=skipped,att-4=skipped");
    expect(reports[2]!.error).toMatch(/earlier add failed/);
    for (const x of reports) expect(x.at).toBe(AT);
  });

  it("stops when the adapter itself says skipped (offer not found)", async () => {
    const r = rig({ outcomes: { "att-1": "skipped" } });
    const reports = await executePlan(plan(2), r.deps);
    expect(r.added).toEqual(["att-1"]);
    expect(reports.map((x) => x.outcome)).toEqual(["skipped", "skipped"]);
  });

  it("treats an adapter that throws as a failure and stops", async () => {
    const r = rig({ outcomes: { "att-1": new Error("boom") } });
    const reports = await executePlan(plan(2), r.deps);
    expect(reports.map((x) => x.outcome)).toEqual(["failed", "skipped"]);
    expect(reports[0]!.error).toMatch(/boom/);
  });

  it("presses nothing once the page is no longer the offers page", async () => {
    let calls = 0;
    const r = rig({ onPage: () => ++calls <= 1 });
    const reports = await executePlan(plan(3), r.deps);
    expect(r.added).toEqual(["att-1"]);
    expect(reports.map((x) => x.outcome)).toEqual(["added", "skipped", "skipped"]);
    expect(reports[1]!.error).toMatch(/no longer the offers page/);
  });

  it("reports everything skipped for a capture-only adapter", async () => {
    const r = rig({ noAdd: true });
    const reports = await executePlan(plan(2), r.deps);
    expect(reports.map((x) => x.outcome)).toEqual(["skipped", "skipped"]);
    expect(r.reported).toHaveLength(1);
  });

  it("stops adding when an outcome cannot be reported", async () => {
    const r = rig({ reportFails: true });
    await expect(executePlan(plan(3), r.deps)).rejects.toBeInstanceOf(ReportError);
    expect(r.added).toEqual(["att-1"]);
  });

  it("does nothing for an empty plan", async () => {
    const r = rig();
    expect(await executePlan([], r.deps)).toEqual([]);
    expect(r.events).toEqual([]);
  });
});

describe("PageRunner", () => {
  it("reads, sends, then adds only what the plan lists", async () => {
    const r = rig({ result: result(plan(2)) });
    const end = await new PageRunner(r.deps).run();
    expect(r.sent).toHaveLength(1);
    expect(r.added).toEqual(["att-1", "att-2"]);
    expect(end.phase).toBe("done");
    expect(end.outcomes).toEqual({ added: 2, failed: 0, skipped: 0 });
    expect(end.result).toEqual({ new: 3, updated: 5, gone: 1, duplicate: false });
    expect(r.states.map((s) => s.phase)).toContain("adding");
  });

  it("sends nothing when the page is not recognised", async () => {
    const r = rig({
      read: async () => {
        throw new PageNotRecognisedError("no offers were found by any selector");
      },
    });
    const end = await new PageRunner(r.deps).run();
    expect(end.phase).toBe("unrecognised");
    expect(r.sent).toEqual([]);
    expect(describePanel(end).lines[0]).toMatch(/Page not recognised/);
  });

  it("never sends an empty capture, even if an adapter returns one", async () => {
    const r = rig({ read: async () => capture({ offers: [] }) });
    const end = await new PageRunner(r.deps).run();
    expect(end.phase).toBe("unrecognised");
    expect(r.sent).toEqual([]);
  });

  it("sends nothing and adds nothing when reading throws", async () => {
    const r = rig({
      read: async () => {
        throw new Error("boom");
      },
    });
    const end = await new PageRunner(r.deps).run();
    expect(end.phase).toBe("error");
    expect(r.sent).toEqual([]);
    expect(r.added).toEqual([]);
  });

  it("sends the same capture, same id, when asked to send again", async () => {
    const r = rig({ captureFails: 1, result: result(plan(1)) });
    const runner = new PageRunner(r.deps);
    const first = await runner.run();
    expect(first.phase).toBe("error");
    expect(first.canResend).toBe(true);
    expect(r.added).toEqual([]);
    const second = await runner.resend();
    expect(second.phase).toBe("done");
    expect(r.sent).toHaveLength(2);
    expect(r.sent[1]).toBe(r.sent[0]);
    expect(r.added).toEqual(["att-1"]);
  });

  it("shows held offers and the sweep list", async () => {
    const r = rig({
      result: result([], {
        held: [{ offer: "o1", title: "Offer", reason: "one_card", cards: ["c1", "c2"] }],
        sweep: [{ card: "c2", nickname: "Blue Card", last4: "5678" }],
      }),
    });
    const end = await new PageRunner(r.deps).run();
    const d = describePanel(end);
    expect(d.lines.join("\n")).toMatch(/Captured 1 offer for card ••1234/);
    expect(d.lines.join("\n")).toMatch(/1 offer held/);
    expect(d.sweep).toEqual(["Blue Card ••5678"]);
    expect(r.added).toEqual([]);
  });

  it("tolerates null lists in the plan", async () => {
    const r = rig({ result: { ...result([]), plan: { add: null, held: null, sweep: null } } });
    const end = await new PageRunner(r.deps).run();
    expect(end.phase).toBe("done");
  });

  it("ends with the failure shown when an add fails", async () => {
    const r = rig({ result: result(plan(3)), outcomes: { "att-1": "failed" } });
    const end = await new PageRunner(r.deps).run();
    expect(end.outcomes).toEqual({ added: 0, failed: 1, skipped: 2 });
    expect(describePanel(end).tone).toBe("bad");
  });
});

describe("panel", () => {
  it("renders into the page without reading it, and can be closed", () => {
    const panel = createPanel(document);
    const onAction = vi.fn();
    panel.onAction(onAction);
    panel.show({ phase: "reading", issuer: "amex", verified: false, held: [], sweep: [], canResend: false });
    expect(document.querySelectorAll("[data-cashbacks-panel]")).toHaveLength(1);
    panel.show({ phase: "done", issuer: "amex", verified: false, held: [], sweep: [], canResend: false });
    expect(document.querySelectorAll("[data-cashbacks-panel]")).toHaveLength(1);
    panel.hide();
    expect(document.querySelectorAll("[data-cashbacks-panel]")).toHaveLength(0);
  });

  it("says how far the adds are", () => {
    const d = describePanel({
      phase: "adding",
      issuer: "chase",
      verified: false,
      held: [],
      sweep: [],
      canResend: false,
      capture: { offers: 12, complete: false, last4: "5678" },
      adding: { done: 1, total: 4, current: "5% cash back" },
    });
    expect(d.lines).toContain("Adding 2/4: 5% cash back");
    expect(d.lines[0]).toMatch(/Captured 12 offers for card ••5678 \(partial reading/);
  });
});
