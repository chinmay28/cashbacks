// American Express (Amex Offers) adapter.
//
// PARTLY CHECKED: the offer row, its merchant, headline, end date, add button
// and the card switcher were taken from an outline of the live page
// (January 2027). Not checked: where offers already on the card are shown,
// what they look like, and adding. `verified` stays false until they are.
//
// What the live page showed:
//   - the offers are the children of [data-testid="listViewContainer"];
//   - a row that can be added holds merchantOfferListAddButton. A row with
//     no such button is taken to be on the card already, which is a guess;
//   - the card is named in the switcher's aria-label, "... ending in 12345".
//
// Until the view of added offers is known, every capture is sent as partial:
// the server adds and updates offers and marks none gone.

import { makeAdapter, type IssuerSpec } from "./engine";

export const spec: IssuerSpec = {
  issuer: "amex",
  version: 2,
  verified: false,
  hosts: ["global.americanexpress.com"],
  path: /^\/offers(?:[/?#]|$)/i,
  pointsProgram: "Membership Rewards",
  partial: true,
  selectors: {
    offerCard: ['[data-testid="listViewContainer"] > div'],
    merchant: ["h3", "img[alt]@alt"],
    title: ['[data-testid="overflowTextContainer"].body', '[data-testid="overflowTextContainer"]:not(:first-child)'],
    expiry: ["p.body-small"],
    issuerRef: ["@data-offer-id"],
    addedMarker: [
      '[data-testid="merchantOfferListRemoveButton"]',
      '[data-testid="listViewContainer"] > div:not(:has([data-testid="merchantOfferListAddButton"]))',
    ],
    addButton: ['button[data-testid="merchantOfferListAddButton"]'],
    cardLabel: ['[data-testid="simple_switcher_selected_option_display"]@aria-label', '[data-testid="simple_switcher_display_label"]'],
  },
  lists: { mode: "single" },
};

export default makeAdapter(spec);
