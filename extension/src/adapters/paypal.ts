// PayPal (Offers) adapter.
//
// PARTLY CHECKED: the offer card, its merchant, headline and save button were
// taken from an outline of the live page (January 2027). Not checked: what a
// saved offer looks like, where saved offers are listed, and saving.
// `verified` stays false until they are.
//
// What the live page showed:
//   - a card is section[data-cy="tertiary_offer_card"]; the page may hold
//     other kinds of card, so any data-cy ending in "_offer_card" is taken;
//   - cards carry no end date, so offers are read with none;
//   - the page names no card: offers belong to the PayPal account. The card
//     is the one set on the options page;
//   - the logo's alt text is the word "Logo", so it is never the merchant.
//
// Until the list of saved offers is known, every capture is sent as partial:
// the server adds and updates offers and marks none gone.
import { makeAdapter, type IssuerSpec } from "./engine";

export const spec: IssuerSpec = {
  issuer: "paypal",
  version: 2,
  verified: false,
  hosts: ["www.paypal.com"],
  path: /^\/offers(?:[/?#]|$)/i,
  pointsProgram: "PayPal Rewards",
  expiry: "optional",
  partial: true,
  selectors: {
    offerCard: ['section[data-cy$="_offer_card"]', '[data-cy$="_offer_card"]'],
    merchant: ['[data-cy$="offer_card__tile"] p[data-ppui-info^="caption-text"]'],
    title: ['[data-cy$="offer_card__tile"] p[data-ppui-info^="body-text"]'],
    category: ['[data-cy$="offer_card__tile"] div div p[data-ppui-info^="caption-text"]'],
    expiry: ['[data-cy*="expir"]'],
    issuerRef: ["@data-offer-id"],
    // Guesses: the live page was outlined with no offer saved.
    addedMarker: ['button[data-cy*="auto_save"][aria-pressed="true"]', 'button[data-cy*="unsave"]', 'button[data-cy*="saved"]'],
    addButton: ['button[data-cy="base_offer_card__auto_save"]'],
    cardLabel: [],
  },
  addedText: /^(?:saved|offer saved|remove offer|unsave offer)$/i,
  lists: { mode: "single" },
};

export default makeAdapter(spec);
