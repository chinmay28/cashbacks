import { describe, expect, it } from "vitest";
import { CardUnknownError, PageNotRecognisedError } from "../src/adapter";
import { spec as amex } from "../src/adapters/amex";
import { spec as bananarepublic } from "../src/adapters/bananarepublic";
import { spec as bilt } from "../src/adapters/bilt";
import { spec as bofa } from "../src/adapters/bofa";
import { spec as chase } from "../src/adapters/chase";
import { addWithSpec, partialReason, readWithSpec, specMatches, type IssuerSpec } from "../src/adapters/engine";
import { spec as paypal } from "../src/adapters/paypal";
import { adapters, findAdapter } from "../src/adapters/registry";
import { spec as usbank } from "../src/adapters/usbank";
import { ISSUERS, NO_EXPIRY } from "../src/wire";
import { loadFixture, planned, testEnv, wireAdd, wireTabs } from "./helpers";

const URLS = {
  amex: "https://global.americanexpress.com/offers/eligible",
  chase: "https://secure.chase.com/web/auth/dashboard#/dashboard/merchantOffers/offer-hub?accountId=1",
  bofa: "https://secure.bankofamerica.com/customer-deals/",
  usbank: "https://onlinebanking.usbank.com/digital/servicing/offers",
  bilt: "https://www.biltrewards.com/card-offers",
  paypal: "https://www.paypal.com/offers",
  bananarepublic: "https://www.barclaycardus.com/servicing/offers",
} as const;

// Two invented pages, and specs for them, on which the engine itself is
// tested: tiles with relative dates and an add control, and a plain list.
const tiles: IssuerSpec = {
  ...chase,
  expiry: "required",
  cardAnywhere: false,
  repeats: false,
  adding: undefined,
  selectors: {
    offerCard: ['[data-testid="commerce-tile"]'],
    merchant: ['[data-testid="tile-merchant"]'],
    title: ['[data-testid="tile-headline"]'],
    terms: ['[data-testid="tile-terms"]'],
    expiry: ['[data-testid="tile-expiry"]'],
    issuerRef: ["@data-offer-id"],
    addedMarker: ['[data-testid="offer-tile-alert-container-success"]'],
    addButton: ['[data-testid="commerce-tile-button"]'],
    cardLabel: ['[data-testid="offers-account-selector"]'],
  },
};
const tabbed: IssuerSpec = {
  ...amex,
  version: 1,
  partial: false,
  selectors: {
    offerCard: ['[data-testid="offer-card"]', "[data-offer-id]", '[class*="offer-card"]', '[class*="offerCard"]'],
    merchant: ['[data-testid="offer-merchant"]', ".offer-merchant", '[class*="merchant"]', "img[alt]@alt"],
    title: ['[data-testid="offer-title"]', ".offer-title", '[class*="offer-info"]', "h3", "p"],
    terms: ['[data-testid="offer-terms"]', ".offer-terms"],
    category: ['[data-testid="offer-category"]', ".offer-category"],
    expiry: ['[data-testid="offer-expiry"]', ".offer-expiry", '[class*="expir"]'],
    issuerRef: ["@data-offer-id", "@data-locator-id"],
    addedMarker: ['[data-testid="offer-added"]', '[data-enrolled="true"]', '[class*="enrolled"]'],
    addButton: ['button[data-testid="offer-add-button"]', 'button[aria-label^="Add to Card" i]', 'button[title^="Add to Card" i]'],
    cardLabel: ['[data-testid="card-switcher"]', '[class*="account-switcher"]', '[class*="card-name"]'],
    loadMore: ['button[data-testid="offers-load-more"]', 'button[class*="load-more"]'],
  },
  lists: {
    mode: "tabs",
    available: ['[data-testid="offers-tab-eligible"]'],
    added: ['[data-testid="offers-tab-enrolled"]'],
  },
};
const more: IssuerSpec = {
  ...bofa,
  expiry: "required",
  partial: false,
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
};
const list: IssuerSpec = {
  ...usbank,
  expiry: "required",
  selectors: {
    offerCard: ['[data-testid="offer-item"]'],
    merchant: ['[data-testid="offer-merchant-name"]'],
    title: ['[data-testid="offer-description"]'],
    expiry: ['[data-testid="offer-end-date"]'],
    issuerRef: ["@data-offer-id"],
    addedMarker: ['[aria-pressed="true"]'],
    addButton: ['button[data-testid="offer-activate"]'],
    cardLabel: ['[data-testid="offers-account"]'],
  },
};

const AMEX_TABS: Array<[string, string]> = [
  ['[data-testid="offers-tab-eligible"]', "#panel-eligible"],
  ['[data-testid="offers-tab-enrolled"]', "#panel-enrolled"],
];

function bofaLoadMore(doc: Document): { clicks: number } {
  const state = { clicks: 0 };
  const btn = doc.querySelector("#show-more-deals")!;
  btn.addEventListener("click", () => {
    state.clicks++;
    // One more deal per click, then the control goes away.
    const next = doc.querySelector(".deal-card[hidden]");
    next?.removeAttribute("hidden");
    if (!doc.querySelector(".deal-card[hidden]")) btn.remove();
  });
  return state;
}

describe("registry", () => {
  it("has one unverified adapter per issuer", () => {
    expect(adapters.map((a) => a.issuer).sort()).toEqual([...ISSUERS].sort());
    for (const a of adapters) expect(a.verified).toBe(false);
  });

  it.each(Object.entries(URLS))("%s matches its offers page and only its own", (issuer, url) => {
    const doc = loadFixture(issuer, url);
    expect(findAdapter(new URL(url), doc)?.issuer).toBe(issuer);
  });

  it.each([
    "https://global.americanexpress.com/dashboard",
    "https://global.americanexpress.com/login",
    "https://secure.chase.com/web/auth/dashboard#/dashboard/overview",
    "https://secure.bankofamerica.com/login/sign-in/signOnV2Screen.go",
    "https://www.paypal.com/myaccount/summary",
    "https://www.paypal.com/signin",
    "http://www.paypal.com/offers",
    "https://example.com/offers",
    "https://evil.example/global.americanexpress.com/offers",
  ])("nothing matches %s", (url) => {
    expect(findAdapter(new URL(url), document)).toBeNull();
  });

  it("keeps working when one adapter throws", () => {
    const broken = { ...adapters[0]!, matches: () => { throw new Error("boom"); } };
    const url = new URL(URLS.chase);
    expect(findAdapter(url, document, [broken, ...adapters.slice(1)])?.issuer).toBe("chase");
  });
});

describe("tabbed read", () => {
  it("reads both tabs and returns to the available tab", async () => {
    const doc = loadFixture("engine-tabs", URLS.amex);
    wireTabs(doc, AMEX_TABS);
    const c = await readWithSpec(tabbed, doc, testEnv());
    expect(c).toMatchObject({
      issuer: "amex",
      card_last4: "1007",
      card_label: "Example Gold Card",
      complete: true,
      adapter: "amex/1",
    });
    expect(c.id).toMatch(/^[0-9a-f-]{36}$/);
    expect(new Date(c.taken_at).toISOString()).toBe(c.taken_at);
    expect(c.offers).toEqual([
      {
        issuer_ref: "A1B2C3",
        merchant_name: "Example Store",
        title: "Spend $75 or more, get $15 back",
        reward: { kind: "fixed_back", amount_cents: 1500, min_spend_cents: 7500 },
        expires: "2027-01-31",
        state: "available",
      },
      {
        issuer_ref: "D4E5F6",
        merchant_name: "Sample Coffee Roasters",
        title: "Earn 10% back, up to $20",
        reward: { kind: "percent_back", rate_bp: 1000, max_reward_cents: 2000 },
        expires: "2027-02-14",
        state: "available",
      },
      {
        issuer_ref: "G7H8I9",
        merchant_name: "Placeholder Airlines",
        title: "Earn 5,000 Membership Rewards points after spending $200",
        reward: { kind: "fixed_points", points: 5000, program: "Membership Rewards", min_spend_cents: 20000 },
        expires: "2027-03-01",
        state: "available",
      },
      {
        issuer_ref: "J1K2L3",
        merchant_name: "Demo Hotels",
        title: "+3 points per dollar, up to 10,000 points",
        reward: { kind: "points_per_dollar", points: 3, program: "Membership Rewards", max_points: 10000 },
        expires: "2027-02-28",
        state: "added",
      },
    ]);
    expect(doc.querySelector('[data-testid="offers-tab-eligible"]')!.getAttribute("aria-selected")).toBe("true");
  });

  it("is not recognised without its tabs, rather than guessing which list it sees", async () => {
    const doc = loadFixture("engine-tabs", URLS.amex);
    doc.querySelector('[data-testid="offers-tab-enrolled"]')!.remove();
    await expect(readWithSpec(tabbed, doc, testEnv())).rejects.toBeInstanceOf(PageNotRecognisedError);
  });

  it("never calls an offer added when a slow tab switch shows it in both lists", async () => {
    const doc = loadFixture("engine-tabs", URLS.amex);
    // The "added" tab re-renders the available offers as new elements.
    doc.querySelector('[data-testid="offers-tab-enrolled"]')!.addEventListener("click", () => {
      const panel = doc.querySelector("#panel-eligible")!;
      panel.innerHTML = panel.innerHTML;
    });
    const c = await readWithSpec(tabbed, doc, testEnv());
    expect(c.offers.every((o) => o.state === "available")).toBe(true);
    expect(c.complete).toBe(false);
  });
});

describe("tiles read", () => {
  it("reads tiles, relative expiry and the cap from the terms", async () => {
    const c = await readWithSpec(tiles, loadFixture("engine-tiles", URLS.chase), testEnv());
    expect(c).toMatchObject({ card_last4: "5678", card_label: "Example Freedom Card", complete: true });
    expect(c.offers.map((o) => [o.issuer_ref, o.merchant_name, o.reward, o.expires, o.state])).toEqual([
      ["ch-1001", "Example Store", { kind: "percent_back", rate_bp: 500, max_reward_cents: 2500 }, "2027-01-22", "available"],
      ["ch-1002", "Sample Grocer", { kind: "fixed_back", amount_cents: 1000, min_spend_cents: 5000 }, "2027-01-15", "available"],
      ["ch-1003", "Placeholder Pizza", { kind: "percent_back", rate_bp: 1000 }, "2027-02-09", "added"],
    ]);
  });
});

describe("amex read", () => {
  it("reads the rows, the card from the switcher, and sends the capture as partial", async () => {
    const c = await readWithSpec(amex, loadFixture("amex", URLS.amex), testEnv());
    expect(c).toMatchObject({ issuer: "amex", adapter: "amex/2", card_last4: "1007", card_label: "Example Cash Card®", complete: false });
    expect(c.offers.map((o) => [o.merchant_name, o.title, o.reward, o.expires, o.state])).toEqual([
      ["Example Hotels", "Earn 10% back on purchases, up to a total of $125", { kind: "percent_back", rate_bp: 1000, max_reward_cents: 12500 }, "2027-01-18", "available"],
      ["Sample Deals", "Spend $50 or more, earn $10 back", { kind: "fixed_back", amount_cents: 1000, min_spend_cents: 5000 }, "2027-01-15", "added"],
    ]);
  });

  it("adds with the row's own button", async () => {
    const doc = loadFixture("amex", URLS.amex);
    const adds = wireAdd(doc, '[data-testid="listViewContainer"] > div', '[data-testid="merchantOfferListAddButton"]', (_c, b) => b.remove());
    const r = await addWithSpec(amex, doc, planned({ title: "Earn 10% back on purchases, up to a total of $125", merchant_name: "Example Hotels", expires: "2027-01-18" }), testEnv());
    expect(r.outcome).toBe("added");
    expect(adds.clicks).toHaveLength(1);
  });
});

describe("bofa read", () => {
  it("reads each deal once, without the words kept for screen readers", async () => {
    const doc = loadFixture("bofa", "https://deals.merchant-rewards.com/?ff-upside=true");
    const c = await readWithSpec(bofa, doc, testEnv(), { cardHint: { last4: "2468" } });
    expect(c).toMatchObject({ issuer: "bofa", adapter: "bofa/2", card_last4: "2468", complete: false });
    expect(c.offers.map((o) => [o.merchant_name, o.title, o.reward, o.expires, o.state])).toEqual([
      ["Example Store", "4% Cash back", { kind: "percent_back", rate_bp: 400 }, NO_EXPIRY, "available"],
      ["Sample Wine & More", "2% Cash back", { kind: "percent_back", rate_bp: 200 }, NO_EXPIRY, "available"],
    ]);
  });

  it("adds nothing: a tile has no add control", async () => {
    const doc = loadFixture("bofa", "https://deals.merchant-rewards.com/");
    const r = await addWithSpec(bofa, doc, planned({ title: "4% Cash back", merchant_name: "Example Store", expires: NO_EXPIRY }), testEnv());
    expect(r.outcome).not.toBe("added");
  });
});

describe("chase read", () => {
  it("reads the hub's tiles once each, with no end date, for the card in the selector", async () => {
    const c = await readWithSpec(chase, loadFixture("chase", URLS.chase), testEnv());
    expect(c).toMatchObject({ issuer: "chase", card_last4: "4821", card_label: "Example Preferred", complete: true });
    expect(c.offers.map((o) => [o.merchant_name, o.title, o.reward, o.expires, o.state])).toEqual([
      ["Example Store", "10% back", { kind: "percent_back", rate_bp: 1000 }, NO_EXPIRY, "available"],
      ["Sample Rentals", "$30 cash back", { kind: "fixed_back", amount_cents: 3000 }, NO_EXPIRY, "added"],
      ["Placeholder Cafe", "5% cash back", { kind: "percent_back", rate_bp: 500 }, NO_EXPIRY, "available"],
    ]);
  });

  it("finds the card by its masked digits when the selector is gone", async () => {
    const doc = loadFixture("chase", URLS.chase);
    doc.querySelector("button")!.removeAttribute("data-testid");
    doc.querySelector("button")!.removeAttribute("data-cy");
    expect((await readWithSpec(chase, doc, testEnv())).card_last4).toBe("4821");
  });

  it("presses the tile's icon, which is an svg, and sees the offer added", async () => {
    const doc = loadFixture("chase", URLS.chase);
    const adds = wireAdd(doc, '[data-testid="commerce-tile"]', '[data-testid="commerce-tile-button"]', (_card, icon) => {
      icon.setAttribute("data-testid", "offer-tile-alert-container-success");
    });
    const r = await addWithSpec(chase, doc, planned({ title: "5% cash back", merchant_name: "Placeholder Cafe", expires: NO_EXPIRY }), testEnv());
    expect(r.outcome).toBe("added");
    expect(adds.clicks).toHaveLength(1);
  });

  it("goes back to the hub when the press opens the offer's own page, and adds the next", async () => {
    const doc = loadFixture("chase", URLS.chase);
    const hub = Array.from(doc.body.children);
    let href: string = URLS.chase;
    let backs = 0;
    // The site: a press opens the offer's page in place of the hub; going
    // back puts the hub there again, with the tile no longer offering.
    for (const icon of Array.from(doc.querySelectorAll('[data-testid="commerce-tile-button"]'))) {
      icon.addEventListener("click", () => {
        const tile = icon.closest('[data-testid="commerce-tile"]')!;
        for (const t of Array.from(doc.querySelectorAll(`[id="${tile.id}"]`))) {
          t.setAttribute("aria-label", t.getAttribute("aria-label")!.replace("Add Offer", "Success Added"));
        }
        doc.body.replaceChildren(doc.createElement("h1"));
        href = URLS.chase.replace("offer-hub", "offer-activated");
      });
    }
    const env = testEnv({
      href: () => href,
      back: () => {
        backs++;
        href = URLS.chase;
        doc.body.replaceChildren(...hub);
      },
    });
    // "Example Store" is in the carousel and in the full list: one offer.
    const first = await addWithSpec(chase, doc, planned({ title: "10% back", merchant_name: "Example Store", expires: NO_EXPIRY }), env);
    const second = await addWithSpec(chase, doc, planned({ title: "5% cash back", merchant_name: "Placeholder Cafe", expires: NO_EXPIRY }), env);
    expect([first.outcome, second.outcome]).toEqual(["added", "added"]);
    expect(backs).toBe(2);
    expect(doc.querySelectorAll('[data-testid="commerce-tile"]')).toHaveLength(4);
  });

  it("takes the offer's own page at its word", async () => {
    const doc = loadFixture("chase", URLS.chase);
    const hub = Array.from(doc.body.children);
    let href: string = URLS.chase;
    doc.querySelectorAll('[data-testid="commerce-tile-button"]')[2]!.addEventListener("click", () => {
      const said = doc.createElement("p");
      said.textContent = "Offer added to your card";
      doc.body.replaceChildren(said);
      href += "/detail";
    });
    const env = testEnv({ href: () => href, back: () => { href = URLS.chase; doc.body.replaceChildren(...hub); } });
    const r = await addWithSpec(chase, doc, planned({ title: "5% cash back", merchant_name: "Placeholder Cafe", expires: NO_EXPIRY }), env);
    expect(r.outcome).toBe("added");
  });

  it("says why a reading was partial", async () => {
    const doc = loadFixture("chase", URLS.chase);
    doc.querySelectorAll(".mds-body-small-heavier")[3]!.remove(); // one tile loses its merchant
    const c = await readWithSpec(chase, doc, testEnv());
    expect(c.complete).toBe(false);
    expect(partialReason()).toBe("1 offer could not be read");
  });
});

describe("usbank read", () => {
  it("reads the deals with no end date, for the card set in the options and no other", async () => {
    const doc = loadFixture("usbank", URLS.usbank);
    // The page names no card: the refusal carries the cards it mentions.
    const refused = await readWithSpec(usbank, doc, testEnv()).catch((e: unknown) => e);
    expect(refused).toBeInstanceOf(CardUnknownError);
    expect((refused as CardUnknownError).choices.every((c) => /^\d{4}$/.test(c.last4))).toBe(true);
    const c = await readWithSpec(usbank, doc, testEnv(), { cardHint: { last4: "4287", label: "Cash+" } });
    expect(c).toMatchObject({ issuer: "usbank", card_last4: "4287", card_label: "Cash+", complete: true });
    expect(c.offers.map((o) => [o.merchant_name, o.title, o.category, o.reward, o.expires, o.state])).toEqual([
      ["Example Garden", "20% cash back", "Online only", { kind: "percent_back", rate_bp: 2000 }, NO_EXPIRY, "available"],
      ["Sample Pizzeria", "5% cash back", "In store only", { kind: "percent_back", rate_bp: 500 }, NO_EXPIRY, "added"],
    ]);
  });
});

describe("show-more read", () => {
  it("presses 'show more' until the list is whole", async () => {
    const doc = loadFixture("engine-more", URLS.bofa);
    const pressed = bofaLoadMore(doc);
    const c = await readWithSpec(more, doc, testEnv());
    expect(pressed.clicks).toBe(2);
    expect(c).toMatchObject({ card_last4: "2468", card_label: "Example Cash Rewards Visa", complete: true });
    expect(c.offers.map((o) => [o.issuer_ref, o.merchant_name, o.state, o.expires])).toEqual([
      ["77001", "Example Store", "available", "2027-02-10"],
      ["77002", "Sample Gas", "added", "2027-01-20"],
      ["77003", "Placeholder Books", "available", "2027-03-15"],
      ["77004", "Demo Diner", "available", "2027-02-01"],
    ]);
    expect(c.offers[0]!.reward).toEqual({ kind: "percent_back", rate_bp: 1000, max_reward_cents: 1500 });
    expect(c.offers[0]!.category).toBe("Shopping");
    expect(c.offers[1]!.reward).toEqual({ kind: "fixed_back", amount_cents: 500, min_spend_cents: 4000 });
  });

  it("sends an unparsable reward as fixed_back 0 with the raw title kept", async () => {
    const doc = loadFixture("engine-more", URLS.bofa);
    bofaLoadMore(doc);
    const c = await readWithSpec(more, doc, testEnv());
    const odd = c.offers.find((o) => o.issuer_ref === "77003")!;
    expect(odd.reward).toEqual({ kind: "fixed_back", amount_cents: 0 });
    expect(odd.title).toBe("Special savings event");
  });

  it("is incomplete when the list never stops growing", async () => {
    const doc = loadFixture("engine-more", URLS.bofa);
    // A control that is always there: the engine cannot know it has everything.
    const c = await readWithSpec(more, doc, testEnv({ maxRounds: 6 }));
    expect(c.complete).toBe(false);
    expect(c.offers).toHaveLength(2);
  });
});

describe("list read", () => {
  it("drops an offer with no readable expiry and marks the capture incomplete", async () => {
    const c = await readWithSpec(list, loadFixture("engine-list", URLS.usbank), testEnv());
    expect(c.complete).toBe(false);
    expect(c.card_last4).toBe("1357");
    expect(c.offers.map((o) => [o.issuer_ref, o.state, o.expires])).toEqual([
      ["us-31", "available", "2027-01-31"],
      ["us-32", "added", "2027-02-05"],
    ]);
    expect(c.offers[0]!.reward).toEqual({ kind: "fixed_back", amount_cents: 1500, min_spend_cents: 7500 });
    expect(c.offers[1]!.reward).toEqual({ kind: "percent_back", rate_bp: 800, max_reward_cents: 1200 });
  });
});

describe("bilt read", () => {
  it("reads the machine date and the default points program", async () => {
    const c = await readWithSpec(bilt, loadFixture("bilt", URLS.bilt), testEnv());
    expect(c).toMatchObject({ card_last4: "9012", card_label: "Example Rewards Card", complete: true });
    expect(c.offers).toEqual([
      {
        issuer_ref: "bilt-a",
        merchant_name: "Example Bistro",
        title: "Earn 5X points",
        reward: { kind: "points_per_dollar", points: 5, program: "Bilt Points" },
        expires: "2027-02-20",
        state: "available",
      },
      {
        issuer_ref: "bilt-b",
        merchant_name: "Sample Fitness",
        title: "Earn 2,500 points after spending $100",
        reward: { kind: "fixed_points", points: 2500, program: "Bilt Points", min_spend_cents: 10000 },
        expires: "2027-03-31",
        state: "added",
      },
    ]);
  });
});

describe("paypal read", () => {
  it("is not recognised when the page names no card and no hint is set", async () => {
    await expect(readWithSpec(paypal, loadFixture("paypal", URLS.paypal), testEnv())).rejects.toBeInstanceOf(
      PageNotRecognisedError,
    );
  });

  it("uses the owner's card hint when the page names no card", async () => {
    const c = await readWithSpec(paypal, loadFixture("paypal", URLS.paypal), testEnv(), {
      cardHint: { last4: "7788", label: "Example PayPal Card" },
    });
    // Partial: where saved offers are listed is not known yet.
    expect(c).toMatchObject({ issuer: "paypal", card_last4: "7788", card_label: "Example PayPal Card", complete: false });
    expect(c.offers.map((o) => [o.merchant_name, o.title, o.category, o.reward, o.expires, o.state])).toEqual([
      ["Example Store", "4% back", "Online only", { kind: "percent_back", rate_bp: 400 }, NO_EXPIRY, "available"],
      ["Sample Shoes", "$20 back on $100", "Online only", { kind: "fixed_back", amount_cents: 2000, min_spend_cents: 10000 }, NO_EXPIRY, "added"],
    ]);
  });

  it("ignores a hint that is not four digits", async () => {
    await expect(
      readWithSpec(paypal, loadFixture("paypal", URLS.paypal), testEnv(), { cardHint: { last4: "77889" } }),
    ).rejects.toBeInstanceOf(PageNotRecognisedError);
  });
});

describe("bananarepublic read", () => {
  it("reads offers and the added class", async () => {
    const c = await readWithSpec(bananarepublic, loadFixture("bananarepublic", URLS.bananarepublic), testEnv());
    expect(c).toMatchObject({ card_last4: "4321", card_label: "Example Rewards Mastercard", complete: true });
    expect(c.offers.map((o) => [o.issuer_ref, o.reward, o.expires, o.state])).toEqual([
      ["BR-9", { kind: "points_per_dollar", points: 2, program: "Banana Republic Rewards" }, "2027-01-31", "available"],
      ["BR-10", { kind: "fixed_back", amount_cents: 1000, min_spend_cents: 6000 }, "2027-02-15", "added"],
    ]);
  });
});

describe("a page that matches by URL but not by content", () => {
  const blank = "<!doctype html><html><body><h1>Something else</h1><form><input type='password' value='secret'></form></body></html>";
  const specs: IssuerSpec[] = [amex, chase, bofa, usbank, bilt, paypal, bananarepublic];

  it.each(specs.map((s) => [s.issuer, s] as const))("%s: read refuses instead of returning an empty capture", async (_n, s) => {
    const doc = new DOMParser().parseFromString(blank, "text/html");
    await expect(readWithSpec(s, doc, testEnv(), { cardHint: { last4: "1111" } })).rejects.toBeInstanceOf(
      PageNotRecognisedError,
    );
  });

  it("is not recognised when offers are there but the card is not named", async () => {
    const doc = loadFixture("engine-tiles", URLS.chase);
    doc.querySelector('[data-testid="offers-account-selector"]')!.remove();
    await expect(readWithSpec(tiles, doc, testEnv())).rejects.toBeInstanceOf(PageNotRecognisedError);
  });
});

describe("read presses nothing that changes the account", () => {
  it.each([
    ["amex", amex, URLS.amex, '[data-testid="listViewContainer"] > div', '[data-testid="merchantOfferListAddButton"]'],
    ["chase", chase, URLS.chase, '[data-testid="commerce-tile"]', '[data-testid="commerce-tile-button"]'],
    ["bofa", bofa, URLS.bofa, 'a[data-testid^="offerTile-"]', "button"],
    ["usbank", usbank, URLS.usbank, ".vicinityCard__contentWrapper", '[data-testid="activate-offer"]'],
    ["bilt", bilt, URLS.bilt, '[data-testid="card-offer"]', '[data-testid="card-offer-activate"]'],
    ["paypal", paypal, URLS.paypal, '[data-cy="tertiary_offer_card"]', '[data-cy="base_offer_card__auto_save"]'],
    ["bananarepublic", bananarepublic, URLS.bananarepublic, ".merchant-offer", ".merchant-offer__activate"],
  ] as const)("%s", async (name, s, url, cardSel, buttonSel) => {
    const doc = loadFixture(name, url);


    const adds = wireAdd(doc, cardSel, buttonSel, null);
    await readWithSpec(s, doc, testEnv(), { cardHint: { last4: "7788" } });
    expect(adds.clicks).toEqual([]);
  });
});

describe("add", () => {
  it("tabbed: one click, and the offer is confirmed on the added tab", async () => {
    const doc = loadFixture("engine-tabs", URLS.amex);
    wireTabs(doc, AMEX_TABS);
    const adds = wireAdd(doc, '[data-testid="offer-card"]', '[data-testid="offer-add-button"]', (card, button) => {
      button.remove();
      const badge = doc.createElement("span");
      badge.setAttribute("data-testid", "offer-added");
      card.append(badge);
      doc.querySelector("#panel-enrolled")!.append(card); // it moves to the other list
    });
    const r = await addWithSpec(tabbed, doc, planned({ issuer_ref: "D4E5F6", title: "Earn 10% back, up to $20" }), testEnv());
    expect(r).toMatchObject({ attempt: "att-1", outcome: "added" });
    expect(r.error).toBeUndefined();
    expect(new Date(r.at).toISOString()).toBe(r.at);
    expect(adds.clicks).toEqual(["D4E5F6"]);
    expect(doc.querySelector('[data-testid="offers-tab-eligible"]')!.getAttribute("aria-selected")).toBe("true");
  });

  it("tiles: one click, confirmed in place", async () => {
    const doc = loadFixture("engine-tiles", URLS.chase);
    const adds = wireAdd(doc, '[data-testid="commerce-tile"]', '[data-testid="commerce-tile-button"]', (card, button) => {
      button.remove();
      const ok = doc.createElement("div");
      ok.setAttribute("data-testid", "offer-tile-alert-container-success");
      card.append(ok);
    });
    const r = await addWithSpec(tiles, doc, planned({ issuer_ref: "ch-1002", title: "$10 cash back" }), testEnv());
    expect(r.outcome).toBe("added");
    expect(adds.clicks).toEqual(["ch-1002"]);
  });

  it("show-more: confirmed by the status text", async () => {
    const doc = loadFixture("engine-more", URLS.bofa);
    const adds = wireAdd(doc, ".deal-card", ".add-deal", (_card, button) => {
      button.textContent = "Added";
    });
    const r = await addWithSpec(more, doc, planned({ issuer_ref: "77001", title: "10% cash back" }), testEnv());
    expect(r.outcome).toBe("added");
    expect(adds.clicks).toHaveLength(1);
  });

  it("list: confirmed by aria-pressed", async () => {
    const doc = loadFixture("engine-list", URLS.usbank);
    wireAdd(doc, '[data-testid="offer-item"]', '[data-testid="offer-activate"]', (_c, b) => b.setAttribute("aria-pressed", "true"));
    const r = await addWithSpec(list, doc, planned({ issuer_ref: "us-31", title: "Get $15 back on $75+" }), testEnv());
    expect(r.outcome).toBe("added");
  });

  it("bilt: confirmed by data-state", async () => {
    const doc = loadFixture("bilt", URLS.bilt);
    wireAdd(doc, '[data-testid="card-offer"]', '[data-testid="card-offer-activate"]', (c) => c.setAttribute("data-state", "activated"));
    const r = await addWithSpec(bilt, doc, planned({ issuer_ref: "bilt-a", title: "Earn 5X points" }), testEnv());
    expect(r.outcome).toBe("added");
  });

  it("paypal: confirmed by the button's text", async () => {
    const doc = loadFixture("paypal", URLS.paypal);
    const adds = wireAdd(doc, '[data-cy="tertiary_offer_card"]', '[data-cy="base_offer_card__auto_save"]', (_c, b) => {
      b.querySelector("span:last-child")!.textContent = "Saved";
    });
    const r = await addWithSpec(paypal, doc, planned({ title: "4% back", merchant_name: "Example Store", expires: NO_EXPIRY }), testEnv());
    expect(r.outcome).toBe("added");
    expect(adds.clicks).toHaveLength(1);
  });

  it("bananarepublic: confirmed by the activated class", async () => {
    const doc = loadFixture("bananarepublic", URLS.bananarepublic);
    wireAdd(doc, ".merchant-offer", ".merchant-offer__activate", (c) => c.classList.add("merchant-offer--activated"));
    const r = await addWithSpec(
      bananarepublic,
      doc,
      planned({ issuer_ref: "BR-9", title: "Earn 2 additional points per $1 spent" }),
      testEnv(),
    );
    expect(r.outcome).toBe("added");
  });

  it("fails, after exactly one click, when the page never confirms", async () => {
    const doc = loadFixture("engine-tiles", URLS.chase);
    const adds = wireAdd(doc, '[data-testid="commerce-tile"]', '[data-testid="commerce-tile-button"]', null);
    const r = await addWithSpec(tiles, doc, planned({ issuer_ref: "ch-1001", title: "5% cash back" }), testEnv());
    expect(r.outcome).toBe("failed");
    expect(r.error).toMatch(/did not show the offer as added/);
    expect(adds.clicks).toEqual(["ch-1001"]);
  });

  it("presses nothing for an offer that is not on the page", async () => {
    const doc = loadFixture("engine-tiles", URLS.chase);
    const adds = wireAdd(doc, '[data-testid="commerce-tile"]', '[data-testid="commerce-tile-button"]', null);
    const r = await addWithSpec(tiles, doc, planned({ issuer_ref: "ch-9999", title: "5% cash back" }), testEnv());
    expect(r.outcome).toBe("skipped");
    expect(r.error).toMatch(/not found/);
    expect(adds.clicks).toEqual([]);
  });

  it("presses nothing for an offer that already shows as added", async () => {
    const doc = loadFixture("engine-tiles", URLS.chase);
    const adds = wireAdd(doc, '[data-testid="commerce-tile"]', '[data-testid="commerce-tile-button"]', null);
    const r = await addWithSpec(tiles, doc, planned({ issuer_ref: "ch-1003", title: "10% cash back" }), testEnv());
    expect(r.outcome).toBe("added");
    expect(adds.clicks).toEqual([]);
  });

  it("finds an offer by title, merchant and expiry when the plan has no issuer ref", async () => {
    const doc = loadFixture("engine-tiles", URLS.chase);
    for (const t of Array.from(doc.querySelectorAll("[data-offer-id]"))) t.removeAttribute("data-offer-id");
    const adds = wireAdd(doc, '[data-testid="commerce-tile"]', '[data-testid="commerce-tile-button"]', (card, button) => {
      button.remove();
      const ok = doc.createElement("div");
      ok.setAttribute("data-testid", "offer-tile-alert-container-success");
      card.append(ok);
    });
    const r = await addWithSpec(
      tiles,
      doc,
      planned({ title: "$10 cash back", merchant_name: "Sample Grocer", expires: "2027-01-15" }),
      testEnv(),
    );
    expect(r.outcome).toBe("added");
    expect(adds.clicks).toHaveLength(1);
  });

  it("presses nothing when two offers match the plan", async () => {
    const doc = loadFixture("engine-tiles", URLS.chase);
    for (const t of Array.from(doc.querySelectorAll("[data-offer-id]"))) t.removeAttribute("data-offer-id");
    const twin = doc.querySelector('[data-testid="commerce-tile"]')!;
    twin.parentElement!.append(twin.cloneNode(true));
    const adds = wireAdd(doc, '[data-testid="commerce-tile"]', '[data-testid="commerce-tile-button"]', null);
    const r = await addWithSpec(tiles, doc, planned({ title: "5% cash back" }), testEnv());
    expect(r.outcome).toBe("skipped");
    expect(r.error).toMatch(/several/);
    expect(adds.clicks).toEqual([]);
  });
});

describe("specMatches", () => {
  it("needs https and the exact host", () => {
    expect(specMatches(amex, new URL("https://global.americanexpress.com/offers"))).toBe(true);
    expect(specMatches(amex, new URL("https://global.americanexpress.com/offers/enrolled"))).toBe(true);
    expect(specMatches(amex, new URL("https://global.americanexpress.com/offersx"))).toBe(false);
    expect(specMatches(amex, new URL("https://www.americanexpress.com/offers"))).toBe(false);
  });

  it("takes every page of a host that serves only the offers", () => {
    expect(specMatches(bofa, new URL("https://deals.merchant-rewards.com/?ff-upside=true"))).toBe(true);
    expect(specMatches(bofa, new URL("http://deals.merchant-rewards.com/"))).toBe(false);
    expect(specMatches(bofa, new URL("https://secure.bankofamerica.com/myaccounts/"))).toBe(false);
    expect(findAdapter(new URL("https://deals.merchant-rewards.com/"), document)?.issuer).toBe("bofa");
  });
});
