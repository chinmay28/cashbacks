// What the content script does on an offers page: read, send, then carry out
// the server's add plan one offer at a time. No chrome.* calls here, so it
// runs under test.

import { CardUnknownError, PageNotRecognisedError, type CardHint, type IssuerAdapter } from "./adapter";
import type { AddReport, Capture, HeldOffer, PlannedAdd, Result, SweepCard } from "./wire";

export type Phase = "reading" | "sending" | "adding" | "done" | "unrecognised" | "error" | "paused" | "setup";

export interface PanelState {
  phase: Phase;
  issuer: string;
  /** False: the adapter's selectors were never checked against the live page. */
  verified: boolean;
  message?: string;
  capture?: { offers: number; complete: boolean; last4: string; why?: string };
  result?: { new: number; updated: number; gone: number; duplicate: boolean };
  adding?: { done: number; total: number; current: string };
  outcomes?: { added: number; failed: number; skipped: number };
  held: HeldOffer[];
  sweep: SweepCard[];
  /** True when the last capture can be sent again as it is. */
  canResend: boolean;
  /** Set when the page does not say which card it is for: the cards it
   *  mentions, for the owner to pick one. */
  choices?: readonly CardHint[];
}

export interface Ui {
  show(state: PanelState): void;
}

export interface Transport {
  capture(c: Capture): Promise<Result>;
  report(reports: AddReport[]): Promise<void>;
}

export interface RunnerDeps {
  adapter: IssuerAdapter;
  doc: Document;
  transport: Transport;
  ui: Ui;
  /** True while the page is still the adapter's offers page. */
  stillOnPage(): boolean;
  now(): Date;
  sleep(ms: number): Promise<void>;
  /** Pause between two adds. */
  betweenAddsMs: number;
  cardHint?: CardHint;
}

function errText(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

/**
 * Carries out the plan: one add at a time, in order, each outcome reported as
 * it happens. Stops at the first add that does not end as `added`, or when
 * the page is no longer the offers page, and reports the rest as skipped.
 * Nothing outside `adds` is ever pressed.
 */
export async function executePlan(
  adds: readonly PlannedAdd[],
  deps: Pick<RunnerDeps, "adapter" | "doc" | "transport" | "stillOnPage" | "now" | "sleep" | "betweenAddsMs">,
  onProgress: (done: number, current: PlannedAdd | null, reports: readonly AddReport[]) => void = () => {},
): Promise<AddReport[]> {
  const { adapter, doc, transport } = deps;
  const reports: AddReport[] = [];
  const skip = (p: PlannedAdd, why: string): AddReport => ({
    attempt: p.attempt,
    outcome: "skipped",
    error: why,
    at: deps.now().toISOString(),
  });

  let stop: string | null = null;
  let i = 0;
  for (; i < adds.length; i++) {
    const planned = adds[i]!;
    if (!adapter.add) {
      stop = "this adapter can only capture";
      break;
    }
    if (!deps.stillOnPage()) {
      stop = "the page is no longer the offers page";
      break;
    }
    onProgress(i, planned, reports);

    let report: AddReport;
    try {
      report = await adapter.add(doc, planned);
    } catch (e) {
      // The control may or may not have been pressed; say so and stop.
      report = { attempt: planned.attempt, outcome: "failed", error: `adapter error: ${errText(e)}`, at: deps.now().toISOString() };
    }
    report = { ...report, attempt: planned.attempt };
    reports.push(report);

    try {
      await transport.report([report]);
    } catch (e) {
      // The server does not know how this add ended. Adding more would only
      // widen the gap, so stop here; the rest cannot be reported either.
      onProgress(i + 1, null, reports);
      throw new ReportError(`could not report an add to the server: ${errText(e)}`, reports);
    }

    if (report.outcome !== "added") {
      stop = report.outcome === "failed" ? "an earlier add failed" : "an earlier add was not tried";
      i++;
      break;
    }
    if (i < adds.length - 1) await deps.sleep(deps.betweenAddsMs);
  }

  const rest = adds.slice(i).map((p) => skip(p, stop ?? "stopped"));
  if (rest.length > 0) {
    reports.push(...rest);
    onProgress(adds.length, null, reports);
    try {
      await transport.report(rest);
    } catch (e) {
      throw new ReportError(`could not report skipped adds to the server: ${errText(e)}`, reports);
    }
  }
  onProgress(adds.length, null, reports);
  return reports;
}

export class ReportError extends Error {
  constructor(
    message: string,
    readonly reports: AddReport[],
  ) {
    super(message);
    this.name = "ReportError";
  }
}

function tally(reports: readonly AddReport[]): { added: number; failed: number; skipped: number } {
  const t = { added: 0, failed: 0, skipped: 0 };
  for (const r of reports) t[r.outcome]++;
  return t;
}

export class PageRunner {
  private last: Capture | null = null;
  private state: PanelState;

  constructor(private readonly deps: RunnerDeps) {
    this.state = {
      phase: "reading",
      issuer: deps.adapter.issuer,
      verified: deps.adapter.verified,
      held: [],
      sweep: [],
      canResend: false,
    };
  }

  private show(patch: Partial<PanelState>): PanelState {
    this.state = { ...this.state, ...patch };
    this.deps.ui.show(this.state);
    return this.state;
  }

  /** Reads the page and, when it was read with confidence, sends the capture
   *  and carries out the plan. */
  async run(): Promise<PanelState> {
    const { adapter, doc } = this.deps;
    this.last = null;
    this.show({
      phase: "reading",
      message: undefined,
      capture: undefined,
      result: undefined,
      adding: undefined,
      outcomes: undefined,
      held: [],
      sweep: [],
      canResend: false,
    });

    let capture: Capture;
    try {
      capture = await adapter.read(doc, { cardHint: this.deps.cardHint });
    } catch (e) {
      if (e instanceof CardUnknownError) return this.show({ phase: "unrecognised", message: e.message, choices: e.choices });
      if (e instanceof PageNotRecognisedError) return this.show({ phase: "unrecognised", message: e.message });
      return this.show({ phase: "error", message: `reading failed: ${errText(e)}` });
    }
    if (capture.offers.length === 0) {
      // An adapter must not return this, and it is never sent if it does.
      return this.show({ phase: "unrecognised", message: "no offers were read" });
    }
    this.last = capture;
    return this.submit(capture);
  }

  /** Sends the last capture again, with the same id. */
  async resend(): Promise<PanelState> {
    if (!this.last) return this.state;
    return this.submit(this.last);
  }

  private async submit(capture: Capture): Promise<PanelState> {
    this.show({
      phase: "sending",
      message: undefined,
      canResend: false,
      capture: {
        offers: capture.offers.length,
        complete: capture.complete,
        last4: capture.card_last4,
        ...(capture.complete ? {} : { why: this.deps.adapter.partialReason?.() || undefined }),
      },
    });

    let result: Result;
    try {
      result = await this.deps.transport.capture(capture);
    } catch (e) {
      return this.show({ phase: "error", message: errText(e), canResend: true });
    }

    const plan = result.plan ?? { add: [], held: [], sweep: [] };
    const adds = plan.add ?? [];
    this.show({
      result: { new: result.new, updated: result.updated, gone: result.gone, duplicate: result.duplicate },
      held: plan.held ?? [],
      sweep: plan.sweep ?? [],
    });
    if (adds.length === 0) return this.show({ phase: "done" });

    this.show({ phase: "adding", adding: { done: 0, total: adds.length, current: adds[0]!.title } });
    try {
      const reports = await executePlan(adds, this.deps, (done, current, soFar) => {
        this.show({
          adding: { done, total: adds.length, current: current?.title ?? "" },
          outcomes: tally(soFar),
        });
      });
      const t = tally(reports);
      const stopped = reports.find((r) => r.outcome !== "added");
      return this.show({ phase: "done", outcomes: t, message: stopped?.error });
    } catch (e) {
      const reports = e instanceof ReportError ? e.reports : [];
      return this.show({ phase: "error", outcomes: tally(reports), message: errText(e) });
    }
  }
}
