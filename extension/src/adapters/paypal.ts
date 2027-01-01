// PayPal (offers) adapter.
//
// UNVERIFIED: the host, URL pattern and every selector below are best guesses
// written without sight of the live page. They match the synthetic fixture in
// fixtures/paypal.html and nothing else is known to work. Tune them with the
// real page open (see README.md, "Tuning an adapter"), then set
// `verified: true` and raise `version`.
//
// PayPal offers are saved to the account, not to one card, and the page may
// show no card digits at all. When it does not, the owner sets the last four
// digits of the PayPal card on the options page (the card hint).
import { makeAdapter, type IssuerSpec } from "./engine";

export const spec: IssuerSpec = {
  issuer: "paypal",
  version: 1,
  verified: false,
  hosts: ["www.paypal.com"],
  path: /^\/offers(?:[/?#]|$)/i,
  pointsProgram: "PayPal Rewards",
  selectors: {
    offerCard: ['[data-testid="offer-tile"]', '[data-pa-click*="offer"]', '[class*="offer_tile"]', '[class*="OfferTile"]'],
    merchant: ['[data-testid="offer-tile-merchant"]', '[class*="merchant"]', "img[alt]@alt"],
    title: ['[data-testid="offer-tile-headline"]', '[class*="headline"]', "h3"],
    terms: ['[data-testid="offer-tile-terms"]'],
    category: ['[data-testid="offer-tile-category"]'],
    expiry: ['[data-testid="offer-tile-expiry"]', '[class*="expir"]'],
    issuerRef: ["@data-offer-id"],
    addedMarker: ['[data-testid="offer-tile-saved"]', 'button[aria-pressed="true"]', '[class*="saved"]'],
    addButton: ['button[data-testid="offer-tile-save"]', 'button[aria-label^="Save offer" i]'],
    cardLabel: ['[data-testid="offers-funding-card"]', '[class*="funding-card"]'],
    loadMore: ['button[data-testid="offers-show-more"]', 'button[class*="show-more"]'],
  },
  lists: { mode: "single" },
};

export default makeAdapter(spec);
