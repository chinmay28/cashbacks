// Bank of America (BankAmeriDeals) adapter.
//
// UNVERIFIED: the host, URL pattern and every selector below are best guesses
// written without sight of the live page. They match the synthetic fixture in
// fixtures/bofa.html and nothing else is known to work. Tune them with the
// real page open (see README.md, "Tuning an adapter"), then set
// `verified: true` and raise `version`.

import { makeAdapter, type IssuerSpec } from "./engine";

export const spec: IssuerSpec = {
  issuer: "bofa",
  version: 1,
  verified: false,
  hosts: ["secure.bankofamerica.com"],
  // BankAmeriDeals open in a tab of their own, on a site that serves only
  // the deals (seen January 2027).
  offersHosts: ["deals.merchant-rewards.com"],
  path: /customer-deals|bankamerideals|\/deals(?:[/?#]|$)/i,
  pointsProgram: "",
  selectors: {
    offerCard: [".deal-card", "[data-deal-id]", '[class*="deal-tile"]', "li.deal"],
    merchant: [".deal-merchant", '[class*="merchant"]', "img.deal-logo@alt", "img[alt]@alt"],
    title: [".deal-offer", '[class*="deal-title"]', '[class*="cashback"]'],
    terms: [".deal-terms", '[class*="terms"]'],
    category: [".deal-category"],
    expiry: [".deal-exp-date", '[class*="exp-date"]', '[class*="expir"]'],
    issuerRef: ["@data-deal-id"],
    addedMarker: [".deal-added", '[class*="in-wallet"]', '[data-deal-status="added"]'],
    addButton: ["a.add-deal", "button.add-deal", '[name="add-deal"]', 'button[aria-label^="Add deal" i]'],
    cardLabel: [".deals-card-name", "#deals-account-name", '[class*="account-name"]'],
    loadMore: ["#show-more-deals", "button.show-more-deals", 'a[class*="show-more"]'],
  },
  addedText: /^(?:added|deal added|in your deals)$/i,
  lists: { mode: "single" },
};

export default makeAdapter(spec);
