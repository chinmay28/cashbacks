import { describe, expect, it } from "vitest";
import { CardUnknownError, PageNotRecognisedError } from "../src/adapter";
import { spec as chase } from "../src/activity/chase";
import { spec as usbank } from "../src/activity/usbank";
import { activityMatches, parseAmount, parsePosted, readActivity, type ActivitySpec } from "../src/activity/engine";
import { findActivity } from "../src/activity/registry";
import { findAdapter } from "../src/adapters/registry";
import { outline, transactionLike } from "../src/outline";
import { loadFixture } from "./helpers";

const URL_ACTIVITY = "https://secure.chase.com/web/auth/dashboard#/dashboard/summary/747055021/CARD/BAC";
const URL_OFFERS = "https://secure.chase.com/web/auth/dashboard#/dashboard/merchantOffers/offer-hub?accountId=747055021";
const env = { now: () => new Date("2027-01-10T20:00:00Z") };

// An invented page and a spec for it, on which the engine itself is tested.
const rows: ActivitySpec = {
  ...chase,
  version: 1,
  cardInTitle: false,
  cardAnywhere: false,
  selectors: {
    row: ["tr.txn"],
    date: [".d"],
    description: [".what"],
    amount: [".amt"],
    pending: [".pending"],
    extId: ["@data-id"],
    cardLabel: [".acct"],
  },
};

function page(body: string): Document {
  const doc = new DOMParser().parseFromString(`<html><head><title>Activity</title></head><body>${body}</body></html>`, "text/html");
  Object.defineProperty(doc, "URL", { value: URL_ACTIVITY });
  return doc;
}

const tr = (d: string, what: string, amt: string, extra = "") => `<tr class="txn" ${extra}><td class="d">${d}</td><td class="what">${what}</td><td class="amt">${amt}</td></tr>`;
const TABLE = (rowsHtml: string, acct = '<h1 class="acct">Example Reserve (...0806)</h1>') => `${acct}<table><tbody>${rowsHtml}</tbody></table>`;

describe("parsePosted", () => {
  it.each([
    ["Jan 5, 2027", "2027-01-05"],
    ["January 5, 2027", "2027-01-05"],
    ["Sept. 9, 2026", "2026-09-09"],
    ["01/05/2027", "2027-01-05"],
    ["1/5/27", "2027-01-05"],
    ["Posted 2026-12-31", "2026-12-31"],
  ])("%s", (text, want) => expect(parsePosted(text)).toBe(want));

  it.each(["Jan 5", "1/5", "Pending", "02/31/2027", "Foo 5, 2027", ""])("refuses %j", (text) => expect(parsePosted(text)).toBeNull());
});

describe("parseAmount", () => {
  it.each([
    ["$12.34", 1234],
    ["$1,300.00", 130000],
    ["-$300.00", -30000],
    ["\u2212$5", -500],
    ["$-7.50", -750],
    ["($45.10)", -4510],
    ["$20.00 CR", -2000],
    ["Amount $0.99", 99],
  ])("%s", (text, want) => expect(parseAmount(text)).toBe(want));

  it.each(["12.34", "free", ""])("refuses %j", (text) => expect(parseAmount(text)).toBeNull());
});

describe("readActivity", () => {
  it("reads posted rows as charges and credits, and leaves out the rest", () => {
    const doc = page(
      TABLE(
        tr("Pending", "EXAMPLE GAS", "$40.00") +
          tr("Jan 6, 2027", "HOLD", "$1.00", 'data-id="t0"').replace('class="what"', 'class="what pending"') +
          tr("Jan 5, 2027", "EXAMPLE  COFFEE", "$4.50", 'data-id="t1"') +
          tr("Jan 5, 2027", "TRAVEL CREDIT $300/YEAR", "-$300.00", 'data-id="t2"') +
          tr("Jan 4", "NO YEAR", "$9.00") +
          tr("Jan 3, 2027", "", "$9.00"),
      ),
    );
    const got = readActivity(rows, doc, env);
    expect(got.pending).toBe(2);
    expect(got.unread).toBe(2);
    expect(got.reading).toEqual({
      issuer: "chase",
      card_last4: "0806",
      card_label: "Example Reserve",
      adapter: "chase-activity/1",
      taken_at: "2027-01-10T20:00:00.000Z",
      transactions: [
        { posted: "2027-01-05", amount_cents: 450, description: "EXAMPLE COFFEE", ext_id: "t1" },
        { posted: "2027-01-05", amount_cents: -30000, description: "TRAVEL CREDIT $300/YEAR", ext_id: "t2" },
      ],
    });
  });

  it("flips the sign for a page that writes purchases as negative", () => {
    const doc = page(TABLE(tr("1/5/27", "EXAMPLE COFFEE", "-$4.50")));
    const got = readActivity({ ...rows, purchases: "negative" }, doc, env);
    expect(got.reading.transactions[0]!.amount_cents).toBe(450);
  });

  it("uses the owner's card hint only when the page names no card", () => {
    const doc = page(TABLE(tr("1/5/27", "EXAMPLE COFFEE", "$4.50"), ""));
    expect(() => readActivity(rows, doc, env)).toThrow(PageNotRecognisedError);
    expect(readActivity(rows, doc, env, { last4: "4288" }).reading.card_last4).toBe("4288");
  });

  it("finds the card by its masked digits when the spec allows it", () => {
    const doc = page(TABLE(tr("1/5/27", "PAYMENT ...9999", "-$4.50"), "<p>Example Reserve ...0806</p>"));
    expect(readActivity({ ...rows, cardAnywhere: true }, doc, env).reading.card_last4).toBe("0806");
  });

  it.each([
    ["no row", "<p>Nothing here</p>", /no transactions were found/],
    ["only pending rows", TABLE(tr("Pending", "EXAMPLE GAS", "$40.00")), /only pending/],
    ["rows it cannot read", TABLE(tr("soon", "EXAMPLE GAS", "$40.00")), /could be read/],
  ])("refuses a page with %s", (_n, body, why) => {
    expect(() => readActivity(rows, page(body), env)).toThrow(why);
  });
});

describe("Chase card activity", () => {
  const doc = loadFixture("chase-activity", URL_ACTIVITY);

  it("reads the table as the live page lays it out", () => {
    const got = readActivity(chase, doc, env);
    expect(got.pending).toBe(0);
    expect(got.unread).toBe(0);
    expect(got.reading.card_last4).toBe("0806");
    expect(got.reading.card_label).toBe("Example Reserve");
    expect(got.reading.adapter).toBe("chase-activity/3");
    expect(got.reading.transactions).toEqual([
      { posted: "2026-12-28", amount_cents: 2114, description: "Example Delivery, EX DELIVERY MOONTEA" },
      { posted: "2026-12-21", amount_cents: 999, description: "Example Delivery, EXPASS" },
      { posted: "2026-12-20", amount_cents: -12050, description: "Travel credit, TRAVEL CREDIT $300/YEAR" },
      { posted: "2026-12-19", amount_cents: -130000, description: "Payment, Payment Thank You - Web" },
      { posted: "2026-12-19", amount_cents: 450, description: "Example Cafe, EXAMPLE CAFE 123" },
    ]);
  });

  it("does not read rows outside the activity table", () => {
    expect(doc.querySelectorAll("tr")).toHaveLength(6);
    expect(readActivity(chase, doc, env).reading.transactions).toHaveLength(5);
  });
});

describe("U.S. Bank account activity", () => {
  const URL_USB = "https://onlinebanking.usbank.com/digital/servicing/account-dashboard";
  const doc = loadFixture("usbank-activity", URL_USB);

  it("is matched by its address", () => {
    expect(findActivity(new URL(URL_USB))?.issuer).toBe("usbank");
    expect(findActivity(new URL("https://onlinebanking.usbank.com/digital/servicing/dominjection/cashback-deals"))).toBeNull();
  });

  it("asks which card, offering the cards the page mentions and no other account", () => {
    let thrown: unknown;
    try {
      readActivity(usbank, doc, env);
    } catch (e) {
      thrown = e;
    }
    expect(thrown).toBeInstanceOf(CardUnknownError);
    expect((thrown as CardUnknownError).choices).toEqual([
      { last4: "4287", label: "Credit Card" },
      { last4: "7064", label: "Credit Card" },
    ]);
  });

  it("reads the rows for the card the owner picked", () => {
    const got = readActivity(usbank, doc, env, { last4: "4287", label: "Credit Card" });
    expect(got.reading.card_last4).toBe("4287");
    expect(got.reading.adapter).toBe("usbank-activity/1");
    expect(got.reading.transactions).toEqual([
      { posted: "2027-01-01", amount_cents: 7999, description: "Example Wholesale" },
      { posted: "2027-01-01", amount_cents: -7999, description: "Example Wholesale" },
      { posted: "2026-12-30", amount_cents: 120410, description: "Example Grocer" },
    ]);
  });
});

describe("which reader a page gets", () => {
  it("an activity page is not an offers page, and the other way round", () => {
    expect(activityMatches(chase, new URL(URL_ACTIVITY))).toBe(true);
    expect(findAdapter(new URL(URL_ACTIVITY), document)).toBeNull();
    expect(findActivity(new URL(URL_OFFERS))).toBeNull();
    expect(findAdapter(new URL(URL_OFFERS), document)?.issuer).toBe("chase");
    expect(findActivity(new URL("http://secure.chase.com/web/auth/dashboard#/dashboard/summary/1/CARD/BAC"))).toBeNull();
    expect(findActivity(new URL("https://secure.chase.com/web/auth/dashboard#/dashboard/overview"))).toBeNull();
    expect(findActivity(new URL("https://secure.chase.com/web/auth/dashboard#/dashboard/summary/1/DDA/CHK"))).toBeNull();
    expect(findActivity(new URL("https://secure.chase.com/web/auth/dashboard#/dashboard/transactions/1/CARD/BAC"))?.issuer).toBe("chase");
  });
});

describe("outline of an activity page", () => {
  const doc = page(
    TABLE(tr("Jan 5, 2027", "EXAMPLE COFFEE", "$4.50") + tr("Jan 4, 2027", "EXAMPLE BOOKS", "$12.99") + tr("Jan 3, 2027", "EXAMPLE GAS", "$40.00")),
  );

  it("finds the rows by their text", () => {
    expect(transactionLike(doc)).toHaveLength(3);
  });

  it("shows two of them and what the selectors matched", () => {
    const text = outline(doc, { issuer: "chase-activity", version: 1, selectors: rows.selectors, look: ["transactions"] });
    expect(text).toContain("cashbacks page outline · chase-activity/1");
    expect(text).toContain("  3  tr.txn");
    expect(text).toContain("elements that look like transactions: 3");
    expect(text).toContain('td .amt  "$4.50"');
    expect(text).not.toContain("EXAMPLE GAS");
    expect(text).not.toContain("look like offers");
    expect(text).not.toContain("747055021");
  });
});
