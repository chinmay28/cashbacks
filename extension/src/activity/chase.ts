// Chase card activity.
//
// UNVERIFIED: the URL pattern and every selector below are guesses written
// without sight of the live page. Tune them from an outline of the page
// (the panel's, or the popup's, "Copy page details"), then set
// `verified: true` and raise `version`.
import type { ActivitySpec } from "./engine";

export const spec: ActivitySpec = {
  issuer: "chase",
  version: 1,
  verified: false,
  hosts: ["secure.chase.com"],
  // The routes live in the URL hash. The offers hub is another adapter's.
  path: /#\/dashboard\/(?:summary|transactions|accountDetails|overviewAccounts\/overview\/(?:singleCard|multiProduct))/i,
  purchases: "positive",
  cardAnywhere: true,
  selectors: {
    row: ['tr[data-testid*="transaction" i]', '[data-testid="activity-row"]', "table#activityTableslideInActivity tbody tr", 'tr[id*="transaction" i]'],
    date: ['[data-testid*="date" i]', 'td[class*="date" i]', "td:first-child"],
    description: ['[data-testid*="description" i]', '[data-testid*="merchant" i]', 'td[class*="description" i]'],
    amount: ['[data-testid*="amount" i]', 'td[class*="amount" i]'],
    pending: ['[data-testid*="pending" i]'],
    extId: ["@data-transaction-id"],
    cardLabel: ['[data-testid="account-selector-trigger"]', '[class*="accountName" i]', "h1", "h2"],
  },
};
