// U.S. Bank (cash-back deals) adapter.
//
// PARTLY CHECKED: the offer tile, the merchant and the headline were taken
// from an outline of the live deals page (January 2027). Not checked: what a
// tile looks like once its deal is activated, and activating. `verified`
// stays false until both are.
//
// What the live page showed:
//   - a tile is section.vicinityCard__contentWrapper; its merchant and
//     headline are the two paragraphs of .vicinityCard__offer;
//   - tiles carry no end date, so deals are read with none;
//   - the deals are the customer's, not one card's, and the page's menus
//     list every account. The card is therefore the one set on the options
//     page, and never read from the page.
import { makeAdapter, type IssuerSpec } from "./engine";

export const spec: IssuerSpec = {
  issuer: "usbank",
  version: 2,
  verified: false,
  hosts: ["onlinebanking.usbank.com"],
  path: /offers|cash-?back-?deals/i,
  pointsProgram: "",
  expiry: "optional",
  selectors: {
    offerCard: ["section.vicinityCard__contentWrapper", '[class*="vicinityCard__contentWrapper"]'],
    merchant: [".vicinityCard__offer--head", "img[alt]@alt"],
    title: [".vicinityCard__offer--title"],
    category: [".vicinityCard__activate--text"],
    expiry: ['[class*="vicinityCard__expir"]', '[class*="expir"]'],
    // Guesses: the live page was outlined with no deal activated.
    addedMarker: ['[data-testid="activated-offer"]', '[data-testid="offer-activated"]', '[class*="activated-offer"]'],
    addButton: ['[data-testid="activate-offer"]'],
    cardLabel: [],
  },
  lists: { mode: "single" },
};

export default makeAdapter(spec);
