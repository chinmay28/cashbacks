import type { AddReport, Capture, IssuerId, PlannedAdd } from "./wire";

/** Thrown by `read` when the URL matched but the page could not be read as
 *  an offers page. Nothing is sent to the server in that case. */
export class PageNotRecognisedError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "PageNotRecognisedError";
  }
}

/** The page was read but does not say which card it is for. `choices` are
 *  the cards the page mentions anywhere, for the owner to pick from. */
export class CardUnknownError extends PageNotRecognisedError {
  constructor(
    message: string,
    readonly choices: readonly CardHint[],
  ) {
    super(message);
    this.name = "CardUnknownError";
  }
}

/** The card the owner says a page belongs to, used only when the page itself
 *  shows no last four digits (set on the options page). */
export interface CardHint {
  last4: string;
  label?: string;
}

export interface ReadOptions {
  cardHint?: CardHint;
}

export interface IssuerAdapter {
  readonly issuer: IssuerId; // "amex"
  readonly version: number; // raised whenever the page logic changes
  /** False until the selectors have been checked against the live page. */
  readonly verified: boolean;

  /** True when the page is this issuer's offers page for one card. Looks at
   *  the URL only, so that no other page is ever read. */
  matches(url: URL, doc: Document): boolean;

  /** Reads every offer on the page. Never presses anything that changes the
   *  account. Throws PageNotRecognisedError rather than return a capture it
   *  is not sure of. */
  read(doc: Document, opts?: ReadOptions): Promise<Capture>;

  /** Presses the add control of one offer and waits for the page to confirm.
   *  An adapter that can only capture leaves this out. */
  add?(doc: Document, planned: PlannedAdd): Promise<AddReport>;

  /** A cheap string that changes when the page switches to another card, so
   *  the content script knows to read again. */
  cardKey?(doc: Document): string;

  /** Why the last reading was partial, in words for the panel, or "". */
  partialReason?(): string;

  /** Text that describes the page's structure, for fixing the selectors
   *  when the page was not recognised. It reads the page and sends nothing;
   *  see outline.ts for what it leaves out. */
  outline?(doc: Document): string;
}
