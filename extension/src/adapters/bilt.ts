// Bilt (card-linked offers) adapter.
//
// UNVERIFIED: the host, URL pattern and every selector below are best guesses
// written without sight of the live page. They match the synthetic fixture in
// fixtures/bilt.html and nothing else is known to work. Tune them with the
// real page open (see README.md, "Tuning an adapter"), then set
// `verified: true` and raise `version`.
//
// Bilt's page may not show the card's last four digits. When it does not, the
// owner sets them on the options page (the card hint).
import { makeAdapter, type IssuerSpec } from "./engine";

export const spec: IssuerSpec = {
  issuer: "bilt",
  version: 1,
  verified: false,
  hosts: ["www.biltrewards.com", "biltrewards.com"],
  path: /\/(?:card-offers|offers|deals)(?:[/?#]|$)/i,
  pointsProgram: "Bilt Points",
  selectors: {
    offerCard: ['[data-testid="card-offer"]', "article[data-offer]", '[class*="OfferCard"]', '[class*="offer-card"]'],
    merchant: ['[data-testid="card-offer-merchant"]', "h3", '[class*="merchant"]', "img[alt]@alt"],
    title: ['[data-testid="card-offer-title"]', '[class*="OfferTitle"]', "p"],
    terms: ['[data-testid="card-offer-terms"]'],
    category: ['[data-testid="card-offer-category"]'],
    expiry: ["time@datetime", '[data-testid="card-offer-expiry"]', '[class*="expir"]'],
    issuerRef: ["@data-offer"],
    addedMarker: ['[data-state="activated"]', '[data-testid="card-offer-activated"]', '[class*="activated"]'],
    addButton: ['button[data-testid="card-offer-activate"]', 'button[aria-label^="Activate" i]'],
    cardLabel: ['[data-testid="linked-card"]', '[class*="linked-card"]', '[class*="card-label"]'],
    loadMore: ['button[data-testid="card-offers-more"]'],
  },
  lists: { mode: "single" },
};

export default makeAdapter(spec);
