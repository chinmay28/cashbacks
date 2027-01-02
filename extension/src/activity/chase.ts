// Chase card activity: the transactions table on a card's summary page.
//
// Written from an outline of the live page (January 2027):
//   - the page is secure.chase.com/web/auth/dashboard#/dashboard/summary/
//     <account>/CARD/BAC, and its title is "Sapphire Reserve (...0806) -
//     chase.com". The heading with the card's name is inside a shadow root
//     and its print copy is not drawn, so the title is where the card is
//     read from;
//   - a transaction is a tr with the id "ACTIVITY-dataTableId-row-N". Its
//     date is the row header ("Dec 28, 2026"), its description the text
//     written for screen readers ("DoorDash, DD DOORDASH MOONTEA": the
//     merchant, then the words the statement carries), and its amount the
//     right-aligned cell ("$21.14");
//   - only rows of the ACTIVITY table are read. Where pending charges sit
//     has not been seen: a row whose date is not a full date is left out
//     whatever table it is in.
//
// UNVERIFIED in use: how a credit or a payment is signed, and whether the
// date shown is the day of the purchase or the day it posted.
import type { ActivitySpec } from "./engine";

export const spec: ActivitySpec = {
  issuer: "chase",
  version: 3,
  verified: false,
  hosts: ["secure.chase.com"],
  // The routes live in the URL hash. The offers hub is another adapter's.
  // A card's summary page is the one that was outlined. The other two are
  // matched so that a page of transactions elsewhere gets a panel that says
  // it was not recognised, with Copy page details, instead of silence.
  path: /#\/dashboard\/(?:summary\/[^/]+\/CARD\b|transactions\b|accountDetails\b)/i,
  purchases: "positive",
  cardInTitle: true,
  cardAnywhere: true,
  selectors: {
    row: ['tr[id^="ACTIVITY-dataTableId-row-"]'],
    date: ["th.mds-activity-table__row-header", "th"],
    description: ['[data-testid="rich-text-accessible-text"]', ".merchant__secondary-name"],
    amount: ["td.mds-activity-table__row-value--right"],
    pending: ['[data-testid*="pending" i]'],
    cardLabel: [".nav-bar__print-header"],
  },
};
