// American Express (Amex Offers) adapter.
//
// UNVERIFIED: the host, URL pattern and every selector below are best guesses
// written without sight of the live page. They match the synthetic fixture in
// fixtures/amex.html and nothing else is known to work. Tune them with the
// real page open (see README.md, "Tuning an adapter"), then set
// `verified: true` and raise `version`.

import { makeAdapter, type IssuerSpec } from "./engine";

export const spec: IssuerSpec = {
  issuer: "amex",
  version: 1,
  verified: false,
  hosts: ["global.americanexpress.com"],
  path: /^\/offers(?:[/?#]|$)/i,
  pointsProgram: "Membership Rewards",
  selectors: {
    offerCard: ['[data-testid="offer-card"]', "[data-offer-id]", '[class*="offer-card"]', '[class*="offerCard"]'],
    merchant: ['[data-testid="offer-merchant"]', ".offer-merchant", '[class*="merchant"]', "img[alt]@alt"],
    title: ['[data-testid="offer-title"]', ".offer-title", '[class*="offer-info"]', "h3", "p"],
    terms: ['[data-testid="offer-terms"]', ".offer-terms"],
    category: ['[data-testid="offer-category"]', ".offer-category"],
    expiry: ['[data-testid="offer-expiry"]', ".offer-expiry", '[class*="expir"]'],
    issuerRef: ["@data-offer-id", "@data-locator-id"],
    addedMarker: ['[data-testid="offer-added"]', '[data-enrolled="true"]', '[class*="enrolled"]'],
    addButton: ['button[data-testid="offer-add-button"]', 'button[aria-label^="Add to Card" i]', 'button[title^="Add to Card" i]'],
    cardLabel: ['[data-testid="card-switcher"]', '[class*="account-switcher"]', '[class*="card-name"]'],
    loadMore: ['button[data-testid="offers-load-more"]', 'button[class*="load-more"]'],
  },
  // Amex shows offers still to add and offers already on the card on two tabs.
  lists: {
    mode: "tabs",
    available: ['[data-testid="offers-tab-eligible"]', '[role="tab"][href*="eligible"]', 'a[href$="/offers/eligible"]'],
    added: ['[data-testid="offers-tab-enrolled"]', '[role="tab"][href*="enrolled"]', 'a[href$="/offers/enrolled"]'],
  },
};

export default makeAdapter(spec);
