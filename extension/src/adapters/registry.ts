// The list of adapters. Each is independent: a lookup that throws in one
// adapter is swallowed so that the others keep working.

import type { IssuerAdapter } from "../adapter";
import amex, { spec as amexSpec } from "./amex";
import bananarepublic, { spec as bananarepublicSpec } from "./bananarepublic";
import bilt, { spec as biltSpec } from "./bilt";
import bofa, { spec as bofaSpec } from "./bofa";
import chase, { spec as chaseSpec } from "./chase";
import paypal, { spec as paypalSpec } from "./paypal";
import usbank, { spec as usbankSpec } from "./usbank";

export const adapters: readonly IssuerAdapter[] = [amex, chase, bofa, usbank, bilt, paypal, bananarepublic];

/** Every hostname the content script is injected on. manifest.json must list
 *  exactly these; a test checks that it does. */
export const ISSUER_HOSTS: readonly string[] = [amexSpec, chaseSpec, bofaSpec, usbankSpec, biltSpec, paypalSpec, bananarepublicSpec]
  .flatMap((s) => [...s.hosts, ...(s.offersHosts ?? [])]);

/** The adapter whose offers page this is, or null. Only the URL is looked at. */
export function findAdapter(url: URL, doc: Document, list: readonly IssuerAdapter[] = adapters): IssuerAdapter | null {
  for (const a of list) {
    try {
      if (a.matches(url, doc)) return a;
    } catch {
      // A broken adapter must not take the others down.
    }
  }
  return null;
}
