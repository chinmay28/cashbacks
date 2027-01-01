// Banana Republic Rewards card (Barclays) adapter.
//
// UNVERIFIED: the host, URL pattern and every selector below are best guesses
// written without sight of the live page. They match the synthetic fixture in
// fixtures/bananarepublic.html and nothing else is known to work. Tune them with the
// real page open (see README.md, "Tuning an adapter"), then set
// `verified: true` and raise `version`.
//
// The card is issued by Barclays US, so the offers are looked for on the
// Barclays card-servicing site. That guess is the weakest of the seven.
import { makeAdapter, type IssuerSpec } from "./engine";

export const spec: IssuerSpec = {
  issuer: "bananarepublic",
  version: 1,
  verified: false,
  hosts: ["www.barclaycardus.com", "cards.barclaycardus.com"],
  path: /offers|card-?linked/i,
  pointsProgram: "Banana Republic Rewards",
  selectors: {
    offerCard: [".merchant-offer", "[data-offer-code]", '[class*="offer-card"]', "li.offer"],
    merchant: [".merchant-offer__name", '[class*="merchant-name"]', "img[alt]@alt"],
    title: [".merchant-offer__headline", '[class*="headline"]', "h3"],
    terms: [".merchant-offer__terms"],
    category: [".merchant-offer__category"],
    expiry: [".merchant-offer__expires", '[class*="expires"]', '[class*="expir"]'],
    issuerRef: ["@data-offer-code"],
    addedMarker: [".merchant-offer--activated", ".merchant-offer__activated", '[data-activated="true"]'],
    addButton: ["button.merchant-offer__activate", 'button[aria-label^="Activate offer" i]'],
    cardLabel: [".account-summary__card", "#accountName", '[class*="account-name"]'],
    loadMore: ["button.merchant-offers__more", 'button[class*="load-more"]'],
  },
  lists: { mode: "single" },
};

export default makeAdapter(spec);
