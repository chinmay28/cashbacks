// Bank of America (BankAmeriDeals) adapter.
//
// PARTLY CHECKED: the deal tile, its merchant and headline were taken from an
// outline of the live deals site (January 2027). Not checked: what a tile
// looks like once its deal is added, and adding. `verified` stays false
// until they are.
//
// What the live site showed:
//   - the deals open in a tab of their own on deals.merchant-rewards.com;
//   - a tile is a[data-testid^="offerTile-"], a link to the deal's own page.
//     It has no add control, so nothing can be added from the list;
//   - tiles carry no end date, so deals are read with none;
//   - the site names no card. The card is the one set on the options page;
//   - the list is rows of carousels with "View more" links that lead
//     elsewhere, so one reading is never known to be whole: every capture is
//     sent as partial and the server marks no deal gone.
import { makeAdapter, type IssuerSpec } from "./engine";

export const spec: IssuerSpec = {
  issuer: "bofa",
  version: 2,
  verified: false,
  hosts: ["secure.bankofamerica.com"],
  offersHosts: ["deals.merchant-rewards.com"],
  path: /customer-deals|bankamerideals|\/deals(?:[/?#]|$)/i,
  pointsProgram: "",
  expiry: "optional",
  partial: true,
  selectors: {
    offerCard: ['a[data-testid^="offerTile-"]', '[class*="_offerTile_"]'],
    merchant: ['[class*="_merchantName_"]'],
    title: ['[class*="_headlineText_"] [aria-hidden="true"]', '[class*="_headlineText_"]'],
    expiry: ['[class*="_expir"]', '[class*="_daysLeft"]'],
    issuerRef: ["@data-deal-id"],
    // Guesses: the live site was outlined with no deal added.
    addedMarker: ['[class*="_activated"]', '[class*="_addedBadge"]', '[data-testid*="activated" i]'],
    addButton: [],
    cardLabel: [],
  },
  lists: { mode: "single" },
};

export default makeAdapter(spec);
