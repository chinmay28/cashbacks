// Chase (Chase Offers) adapter.
//
// PARTLY CHECKED: the offer tile, the merchant, the headline and the account
// selector were taken from an outline of the live offers hub (January 2027).
// Not checked: what a tile looks like once its offer is added, and adding.
// `verified` stays false until both are.
//
// What the live page showed:
//   - a tile is a[data-testid="commerce-tile"] whose aria-label ends with
//     "Add Offer" while the offer is not on the card;
//   - tiles carry no end date, so offers are read with none;
//   - the add control inside a tile is an svg, hidden from assistive
//     technology and drawn for everyone else. It is what a person presses,
//     so it is what is pressed here;
//   - "See more offers" leaves the hub for another view, so it is not
//     pressed: the hub's own tiles are what is read.
//
// Chase's site is a single-page app whose routes live in the URL hash, so the
// pattern is tested against the hash as well as the path.
import { makeAdapter, type IssuerSpec } from "./engine";

export const spec: IssuerSpec = {
  issuer: "chase",
  version: 3,
  verified: false,
  hosts: ["secure.chase.com"],
  path: /merchantOffers|offer-?hub/i,
  pointsProgram: "Ultimate Rewards",
  expiry: "optional",
  cardAnywhere: true,
  selectors: {
    offerCard: ['[data-testid="commerce-tile"]', '[data-cy="commerce-tile"]'],
    merchant: [".mds-body-small-heavier", '[class*="titleTag"]', "img[alt]@alt"],
    title: [".mds-body-large-heavier", '[class*="subtitleTag"]'],
    expiry: ['[data-testid="tile-expiry"]', '[class*="daysLeftText"]'],
    issuerRef: ["@data-offer-id"],
    // Guesses: the live page was outlined with no offer added.
    addedMarker: [
      '[data-testid="offer-tile-alert-container-success"]',
      '[data-cy="offer-tile-alert-container-success"]',
      '[data-testid="commerce-tile"][aria-label$="Added" i]',
      '[data-testid="commerce-tile"][aria-label*="Success" i]',
    ],
    addButton: ['[data-testid="commerce-tile-button"]', '[data-cy="commerce-tile-button"]'],
    cardLabel: ['[data-testid="account-selector-trigger"]', '[data-cy="account-selector-trigger"]'],
  },
  lists: { mode: "single" },
};

export default makeAdapter(spec);
