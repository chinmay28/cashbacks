// Chase (Chase Offers) adapter.
//
// UNVERIFIED: the host, URL pattern and every selector below are best guesses
// written without sight of the live page. They match the synthetic fixture in
// fixtures/chase.html and nothing else is known to work. Tune them with the
// real page open (see README.md, "Tuning an adapter"), then set
// `verified: true` and raise `version`.
//
// Chase's site is a single-page app whose routes live in the URL hash, so the
// pattern is tested against the hash as well as the path.
import { makeAdapter, type IssuerSpec } from "./engine";

export const spec: IssuerSpec = {
  issuer: "chase",
  version: 1,
  verified: false,
  hosts: ["secure.chase.com"],
  path: /merchantOffers|offer-?hub/i,
  pointsProgram: "Ultimate Rewards",
  selectors: {
    offerCard: ['[data-testid="commerce-tile"]', '[data-cy="commerce-tile"]', '[class*="offer-tile"]', '[role="listitem"][class*="tile"]'],
    merchant: ['[data-testid="tile-merchant"]', ".mds-body-small-heavier", '[class*="merchant-name"]', "img[alt]@alt"],
    title: ['[data-testid="tile-headline"]', ".mds-body-large-heavier", '[class*="headline"]'],
    terms: ['[data-testid="tile-terms"]'],
    category: ['[data-testid="tile-category"]'],
    expiry: ['[data-testid="tile-expiry"]', '[class*="days-left"]', '[class*="expir"]'],
    issuerRef: ["@data-offer-id", "@data-tile-id"],
    addedMarker: ['[data-testid="offer-tile-alert-container-success"]', '[data-cy="offer-tile-alert-container-success"]', '[aria-label*="Added" i][role="img"]'],
    addButton: ['[data-testid="commerce-tile-button"]', '[data-cy="commerce-tile-button"]', '[role="button"][aria-label^="Add" i]', 'button[aria-label^="Add" i]'],
    cardLabel: ['[data-testid="offers-account-selector"]', "#select-credit-card-account", '[class*="account-name"]'],
    loadMore: ['button[data-testid="see-all-offers"]', 'button[class*="see-all"]'],
  },
  lists: { mode: "single" },
};

export default makeAdapter(spec);
