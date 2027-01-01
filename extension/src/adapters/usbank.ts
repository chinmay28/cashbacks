// U.S. Bank (card offers) adapter.
//
// UNVERIFIED: the host, URL pattern and every selector below are best guesses
// written without sight of the live page. They match the synthetic fixture in
// fixtures/usbank.html and nothing else is known to work. Tune them with the
// real page open (see README.md, "Tuning an adapter"), then set
// `verified: true` and raise `version`.

import { makeAdapter, type IssuerSpec } from "./engine";

export const spec: IssuerSpec = {
  issuer: "usbank",
  version: 1,
  verified: false,
  hosts: ["onlinebanking.usbank.com"],
  path: /offers|cash-?back-?deals/i,
  pointsProgram: "",
  selectors: {
    offerCard: ['[data-testid="offer-item"]', '[class*="offer-item"]', 'li[class*="offer"]'],
    merchant: ['[data-testid="offer-merchant-name"]', '[class*="merchant"]', "h3", "img[alt]@alt"],
    title: ['[data-testid="offer-description"]', '[class*="offer-desc"]', "p"],
    terms: ['[data-testid="offer-details"]'],
    category: ['[data-testid="offer-category"]'],
    expiry: ['[data-testid="offer-end-date"]', '[class*="end-date"]', '[class*="expir"]'],
    issuerRef: ["@data-offer-id"],
    addedMarker: ['[data-testid="offer-activated"]', '[aria-pressed="true"]', '[class*="activated"]'],
    addButton: ['button[data-testid="offer-activate"]', 'button[aria-label^="Activate" i]', 'button[aria-label^="Add offer" i]'],
    cardLabel: ['[data-testid="offers-account"]', '[class*="account-selector"]', '[class*="account-name"]'],
    loadMore: ['button[data-testid="offers-view-more"]', 'button[class*="view-more"]'],
  },
  lists: { mode: "single" },
};

export default makeAdapter(spec);
