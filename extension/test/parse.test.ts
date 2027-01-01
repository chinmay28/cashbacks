import { describe, expect, it } from "vitest";
import { localDate, parseExpiry } from "../src/parse/dates";
import { extractLast4, identify } from "../src/parse/last4";
import { findMoney, formatCents, parseCount, parseMoneyCents } from "../src/parse/money";
import { parseReward } from "../src/parse/reward";
import type { Reward } from "../src/wire";

describe("parseMoneyCents", () => {
  const cases: Array<[string, number | null]> = [
    ["$75", 7500],
    ["$15.00", 1500],
    ["$1,234.56", 123456],
    ["$0.5", 50],
    ["$ 20", 2000],
    ["get $15 back", 1500],
    ["75", 7500],
    ["12.34", 1234],
    ["seventy", null],
    ["", null],
    ["10% back", null],
  ];
  it.each(cases)("%j -> %j", (text, want) => {
    expect(parseMoneyCents(text)).toBe(want);
  });

  it("finds every amount in order", () => {
    expect(findMoney("Spend $75 or more, get $15 back").map((t) => t.cents)).toEqual([7500, 1500]);
  });
  it("parses counts", () => {
    expect(parseCount("5,000")).toBe(5000);
    expect(parseCount("12")).toBe(12);
    expect(parseCount("1,00")).toBeNull();
  });
  it("formats cents", () => {
    expect(formatCents(1850)).toBe("$18.50");
    expect(formatCents(1500)).toBe("$15");
    expect(formatCents(123456)).toBe("$1,234.56");
    expect(formatCents(5)).toBe("$0.05");
  });
});

describe("parseReward", () => {
  const cases: Array<[string, Reward]> = [
    ["Spend $75 or more, get $15 back", { kind: "fixed_back", amount_cents: 1500, min_spend_cents: 7500 }],
    ["Earn 10% back, up to $20", { kind: "percent_back", rate_bp: 1000, max_reward_cents: 2000 }],
    [
      "Earn 5,000 Membership Rewards points after spending $200",
      { kind: "fixed_points", points: 5000, program: "Membership Rewards", min_spend_cents: 20000 },
    ],
    ["+3 points per dollar, up to 10,000 points", { kind: "points_per_dollar", points: 3, max_points: 10000 }],
    ["Get $15 back on $75+", { kind: "fixed_back", amount_cents: 1500, min_spend_cents: 7500 }],
    ["Earn $15 back after you spend $75", { kind: "fixed_back", amount_cents: 1500, min_spend_cents: 7500 }],
    ["$10 back on a purchase of $50 or more", { kind: "fixed_back", amount_cents: 1000, min_spend_cents: 5000 }],
    ["$20 back when you spend $100", { kind: "fixed_back", amount_cents: 2000, min_spend_cents: 10000 }],
    ["$10 statement credit on $60 or more", { kind: "fixed_back", amount_cents: 1000, min_spend_cents: 6000 }],
    ["$5 cash back", { kind: "fixed_back", amount_cents: 500 }],
    ["Spend $1,000.50, get $100 back", { kind: "fixed_back", amount_cents: 10000, min_spend_cents: 100050 }],
    ["10% cash back", { kind: "percent_back", rate_bp: 1000 }],
    ["2.5% back", { kind: "percent_back", rate_bp: 250 }],
    ["5% back on purchases, up to a total of $25", { kind: "percent_back", rate_bp: 500, max_reward_cents: 2500 }],
    ["10% cash back. Maximum cash back of $15.", { kind: "percent_back", rate_bp: 1000, max_reward_cents: 1500 }],
    ["Get 10% back on $50+ (max $20)", { kind: "percent_back", rate_bp: 1000, max_reward_cents: 2000, min_spend_cents: 5000 }],
    ["Earn 2 additional points per $1 spent", { kind: "points_per_dollar", points: 2 }],
    ["Earn 5X points", { kind: "points_per_dollar", points: 5 }],
    ["Earn 4 Membership Rewards points per dollar", { kind: "points_per_dollar", points: 4, program: "Membership Rewards" }],
    ["Spend $200, earn 2,500 points", { kind: "fixed_points", points: 2500, min_spend_cents: 20000 }],
    ["Earn 10,000 bonus miles", { kind: "fixed_points", points: 10000 }],
  ];
  it.each(cases)("%j", (text, want) => {
    const got = parseReward(text);
    expect(got.known).toBe(true);
    expect(got.reward).toEqual(want);
  });

  it("uses the default program when the text names none", () => {
    expect(parseReward("Earn 5X points", "Bilt Points").reward).toEqual({
      kind: "points_per_dollar",
      points: 5,
      program: "Bilt Points",
    });
    expect(parseReward("Earn 1,000 points", "Ultimate Rewards").reward.program).toBe("Ultimate Rewards");
  });

  it.each(["Special savings event", "", "Free shipping on all orders", "Buy one, get one"])(
    "sends %j as fixed_back with amount 0",
    (text) => {
      expect(parseReward(text)).toEqual({ known: false, reward: { kind: "fixed_back", amount_cents: 0 } });
    },
  );
});

describe("parseExpiry", () => {
  const ref = new Date(2027, 0, 10, 9, 30); // 10 Jan 2027
  const cases: Array<[string, string | null]> = [
    ["Expires 01/31/2027", "2027-01-31"],
    ["Exp. Jan 31, 2027", "2027-01-31"],
    ["Expires in 5 days", "2027-01-15"],
    ["Expires 1/31/27", "2027-01-31"],
    ["Expires 2/5", "2027-02-05"],
    ["Expires 1/5", "2028-01-05"], // already past this year
    ["Ends January 31, 2027", "2027-01-31"],
    ["Ends Feb 20", "2027-02-20"],
    ["Valid through 31 Jan 2027", "2027-01-31"],
    ["Valid through 5 March", "2027-03-05"],
    ["Ends 2027-02-05", "2027-02-05"],
    ["12 days left", "2027-01-22"],
    ["1 day remaining", "2027-01-11"],
    ["Expires in 2 weeks", "2027-01-24"],
    ["Expires today", "2027-01-10"],
    ["Expires tomorrow", "2027-01-11"],
    ["Expires Sept. 3rd, 2027", "2027-09-03"],
    ["Expires 02/30/2027", null],
    ["Expires 13/01/2027", null],
    ["While supplies last", null],
    ["Spend $75 on 3 days of rentals", null],
    ["", null],
  ];
  it.each(cases)("%j -> %j", (text, want) => {
    expect(parseExpiry(text, ref)).toBe(want);
  });

  it("crosses a month end", () => {
    expect(parseExpiry("Expires in 5 days", new Date(2027, 0, 29))).toBe("2027-02-03");
  });
  it("gives the local date", () => {
    expect(localDate(new Date(2027, 11, 31, 23, 59))).toBe("2027-12-31");
  });
});

describe("extractLast4", () => {
  const cases: Array<[string, string | null]> = [
    ["Gold Card (-1234)", "1234"],
    ["ending in 1234", "1234"],
    ["••••1234", "1234"],
    ["Example Card ending in 41007", "1007"], // Amex shows five digits
    ["Example Freedom Card (...5678)", "5678"],
    ["Example Cash Rewards Visa - 2468", "2468"],
    ["Card ****9012", "9012"],
    ["Checking x4321", "4321"],
    ["Card ending with: 0042", "0042"],
    ["Example Card", null],
    ["Earn 5,000 points", null],
    ["4111111111111111", null],
    ["Call 800-555-0100 ext 1234", null],
  ];
  it.each(cases)("%j -> %j", (text, want) => {
    expect(extractLast4(text)).toBe(want);
  });

  it("strips the digits from the label", () => {
    expect(identify("Example Gold Card ending in 41007")).toEqual({ last4: "1007", label: "Example Gold Card" });
    expect(identify("Example Freedom Card (...5678)")).toEqual({ last4: "5678", label: "Example Freedom Card" });
    expect(identify("Example Rewards Card ••••9012")).toEqual({ last4: "9012", label: "Example Rewards Card" });
  });
});
