// Money parsing. Everything is integer cents; no floats leave this file.

const MONEY_BODY = String.raw`(\d{1,3}(?:,\d{3})+|\d+)(?:\.(\d{1,2}))?(?!\d)`;

/** Source of a regex that matches "$1,234.56". Groups: 1 whole, 2 fraction. */
export const MONEY_SOURCE = String.raw`\$\s*` + MONEY_BODY;

function toCents(whole: string, frac: string | undefined): number {
  const dollars = Number(whole.replace(/,/g, ""));
  const cents = frac === undefined ? 0 : Number(frac.padEnd(2, "0"));
  return dollars * 100 + cents;
}

/** Parses the first dollar amount in s ("$1,234.56", "$75", "75.5").
 *  A bare number is accepted only when it is the whole string. */
export function parseMoneyCents(s: string): number | null {
  const withSign = new RegExp(MONEY_SOURCE).exec(s);
  if (withSign) return toCents(withSign[1]!, withSign[2]);
  const bare = new RegExp("^\\s*" + MONEY_BODY + "\\s*$").exec(s);
  if (bare) return toCents(bare[1]!, bare[2]);
  return null;
}

export interface MoneyToken {
  cents: number;
  /** Index of the "$". */
  start: number;
  /** Index just past the amount. */
  end: number;
}

/** Every dollar amount in s, in order. */
export function findMoney(s: string): MoneyToken[] {
  const out: MoneyToken[] = [];
  const re = new RegExp(MONEY_SOURCE, "g");
  for (let m = re.exec(s); m; m = re.exec(s)) {
    out.push({ cents: toCents(m[1]!, m[2]), start: m.index, end: m.index + m[0].length });
  }
  return out;
}

/** Parses "5,000" or "5000" as an integer. */
export function parseCount(s: string): number | null {
  const m = /^\s*(\d{1,3}(?:,\d{3})+|\d+)\s*$/.exec(s);
  return m ? Number(m[1]!.replace(/,/g, "")) : null;
}

/** 1850 -> "$18.50", 1500 -> "$15". For display only. */
export function formatCents(cents: number): string {
  const sign = cents < 0 ? "-" : "";
  const abs = Math.abs(cents);
  const dollars = Math.floor(abs / 100).toLocaleString("en-US");
  const rest = abs % 100;
  return rest === 0 ? `${sign}$${dollars}` : `${sign}$${dollars}.${String(rest).padStart(2, "0")}`;
}
