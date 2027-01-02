import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { defaultEnv, type EngineEnv } from "../src/adapters/engine";

/** Loads a synthetic fixture as a Document whose URL is `url`. */
export function loadFixture(name: string, url: string): Document {
  const path = resolve(process.cwd(), "fixtures", `${name}.html`); // vitest runs from extension/
  const doc = new DOMParser().parseFromString(readFileSync(path, "utf8"), "text/html");
  Object.defineProperty(doc, "URL", { value: url });
  return doc;
}

/** 10 January 2027, local noon. */
export const REF = new Date(2027, 0, 10, 12, 0, 0);

let n = 0;
/** A fast engine environment with a fixed clock date. */
export function testEnv(over: Partial<EngineEnv> = {}): EngineEnv {
  const started = Date.now();
  return {
    ...defaultEnv,
    // The date stays 10 Jan 2027; the time moves so that timeouts end.
    now: () => new Date(REF.getTime() + (Date.now() - started)),
    sleep: (ms) => new Promise((r) => setTimeout(r, Math.min(ms, 5))),
    uuid: () => `00000000-0000-4000-8000-${String(++n).padStart(12, "0")}`,
    appearTimeoutMs: 40,
    settleMs: 1,
    maxRounds: 30,
    confirmTimeoutMs: 120,
    pollMs: 5,
    href: (doc) => doc.URL,
    back: () => {},
    ...over,
  };
}

/** Makes the fixture's tabs behave: a click shows its panel and hides the rest. */
export function wireTabs(doc: Document, tabs: Array<[tab: string, panel: string]>): void {
  for (const [tabSel, panelSel] of tabs) {
    doc.querySelector(tabSel)!.addEventListener("click", () => {
      for (const [t, p] of tabs) {
        doc.querySelector(t)!.setAttribute("aria-selected", String(t === tabSel));
        doc.querySelector(p)!.toggleAttribute("hidden", p !== panelSel);
      }
    });
  }
}

/** Makes every add control in the fixture behave: a click is counted and,
 *  shortly after, `confirm` changes the page the way the issuer would. */
export function wireAdd(
  doc: Document,
  cardSel: string,
  buttonSel: string,
  confirm: ((card: Element, button: Element) => void) | null,
): { clicks: string[] } {
  const clicks: string[] = [];
  for (const card of Array.from(doc.querySelectorAll(cardSel))) {
    const button = card.querySelector(buttonSel);
    if (!button) continue;
    button.addEventListener("click", () => {
      clicks.push(card.getAttribute("data-offer-id") ?? card.textContent ?? "");
      if (confirm) setTimeout(() => confirm(card, button), 10);
    });
  }
  return { clicks };
}

export function planned(over: Partial<import("../src/wire").PlannedAdd> & { title: string }): import("../src/wire").PlannedAdd {
  return { attempt: "att-1", offer: "off-1", ...over };
}
