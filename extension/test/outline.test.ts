import { describe, expect, it } from "vitest";
import chase, { spec as chaseSpec } from "../src/adapters/chase";
import { cardIdentity, soleCardOnPage } from "../src/adapters/engine";
import { line, offerLike, outline, scrub } from "../src/outline";

function page(body: string, url = "https://secure.chase.com/web/auth/dashboard#/dashboard/merchantOffers/offer-hub?accountId=747055021"): Document {
  const doc = new DOMParser().parseFromString(`<html><head><title>Chase Offers</title></head><body>${body}</body></html>`, "text/html");
  Object.defineProperty(doc, "URL", { value: url });
  return doc;
}

const TILES = `
  <div class="acct"><button class="pick" aria-label="Choose account"><span>Sapphire Reserve</span><span>...0806</span></button></div>
  <div class="grid" data-grid="all">
    <div class="tile-x" data-id="a1"><img alt="Shake Shack"><span class="m">Shake Shack</span><span class="r">10% cash back</span><input value="4111111111111111"></div>
    <div class="tile-x" data-id="a2"><span class="m">Fanatics</span><span class="r">10% cash back</span></div>
    <div class="tile-x" data-id="a3"><span class="m">Turo</span><span class="r">$30 cash back</span></div>
  </div>
  <button class="more">See more offers</button>`;

describe("scrub", () => {
  it("masks long digit runs and addresses, keeps a card's last four", () => {
    expect(scrub("acct 747055021 ...0806 a@b.co")).toBe("acct ###### ...0806 <email>");
    expect(scrub("x".repeat(200)).length).toBe(81);
  });
});

describe("outline", () => {
  const doc = page(TILES);
  const text = outline(doc, { issuer: "chase", version: 1, selectors: { offerCard: ['[data-testid="commerce-tile"]', ".tile-x", "::bad("], issuerRef: ["@data-offer-id"] } });

  it("finds what looks like offers by their text", () => {
    expect(offerLike(doc).map((e) => e.getAttribute("data-id"))).toEqual(["a1", "a2", "a3"]);
  });

  it("says what each selector matched", () => {
    expect(text).toContain('  0  [data-testid="commerce-tile"]');
    expect(text).toContain("  3  .tile-x");
    expect(text).toContain("  not a selector  ::bad(");
    expect(text).toContain("attribute of the offer itself  @data-offer-id");
  });

  it("shows the structure of two offers, the card's name and the more control", () => {
    expect(text).toContain("elements that look like offers: 3");
    expect(text).toContain('span .r  "10% cash back"');
    expect(text).toContain('div .grid [data-grid="all"]');
    expect(text).not.toContain("Turo"); // only the first two are shown
    expect(text).toContain('span  "...0806"');
    expect(text).toContain('span  "Sapphire Reserve"');
    expect(text).toContain('button .pick [aria-label="Choose account"]');
    expect(text).toContain('button .more  "See more offers"');
  });

  it("leaves out form values and the account number in the address", () => {
    expect(text).not.toContain("4111");
    expect(text).not.toContain("747055021");
    expect(text).toContain("page: secure.chase.com/web/auth/dashboard#/dashboard/merchantOffers/offer-hub");
  });

  it("every adapter can outline its page", () => {
    expect(chase.outline!(doc)).toMatch(/^cashbacks page outline · chase\/\d+\n/);
  });

  it("describes one element", () => {
    const el = page('<a id="x" href="https://e.example/secret" class="a b" data-k="">Go</a>').querySelector("a")!;
    expect(line(el)).toBe('a [id="x"] .a.b [data-k]  "Go"');
  });
});

describe("the card named outside the offers", () => {
  it("is found without a selector when it is the only one", () => {
    const doc = page(TILES);
    expect(soleCardOnPage(chaseSpec, doc)).toEqual({ last4: "0806", label: "Sapphire Reserve" });
    expect(cardIdentity(chaseSpec, doc)?.last4).toBe("0806");
  });

  it("is not guessed when the page shows two cards", () => {
    expect(soleCardOnPage(chaseSpec, page(TILES + "<p>Freedom ...1234</p>"))).toBeNull();
  });

  it("ignores hidden text, prices and digits inside an offer", () => {
    const doc = page(
      '<p hidden>Freedom ...1234</p><p>$30.0806 back</p>' +
        '<div data-testid="commerce-tile"><span>Code ...9999</span></div><p>Ink ••••4321</p>',
    );
    expect(soleCardOnPage(chaseSpec, doc)).toEqual({ last4: "4321", label: "Ink" });
  });
});
