// U.S. Bank account activity: the transactions on the account dashboard.
//
// Written from an outline of the live page (January 2027):
//   - the page is onlinebanking.usbank.com/digital/servicing/
//     account-dashboard, the same address for every account, and nothing
//     that was outlined says which account is in view. The owner therefore
//     picks the card at every reading (`askCard`);
//   - a transaction is a div.transaction-container whose label reads
//     "01/01/2027 Costco Debit $79.99". Its date, description and amount
//     are .date, .description and .balance. A purchase is a plain amount
//     and a credit carries a minus.
//
// UNVERIFIED: where pending transactions sit and how they are marked, and
// whether the dashboard of a checking account looks the same (its rows
// must not be filed under a card: pick no card there).
import type { ActivitySpec } from "./engine";

export const spec: ActivitySpec = {
  issuer: "usbank",
  version: 1,
  verified: false,
  hosts: ["onlinebanking.usbank.com"],
  path: /\/account-dashboard\b/i,
  purchases: "positive",
  askCard: true,
  selectors: {
    row: [".transaction-container"],
    date: [".first-column .date", ".date"],
    description: [".description"],
    amount: [".balance"],
    pending: ['[class*="pending" i]'],
    cardLabel: [],
  },
};
