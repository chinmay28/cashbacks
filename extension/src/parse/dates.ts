// Expiry-date parsing. Issuer pages are US sites, so 01/02 is January 2.
// Dates are calendar dates in the browser's local zone; no time of day.

const MONTHS = ["jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"];
const MONTH = String.raw`(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\.?`;

function pad(n: number): string {
  return String(n).padStart(2, "0");
}

function ymd(y: number, m: number, d: number): string | null {
  if (m < 1 || m > 12 || d < 1) return null;
  const last = new Date(y, m, 0).getDate();
  if (d > last) return null;
  return `${String(y).padStart(4, "0")}-${pad(m)}-${pad(d)}`;
}

/** The local calendar date of d as YYYY-MM-DD. */
export function localDate(d: Date): string {
  return ymd(d.getFullYear(), d.getMonth() + 1, d.getDate())!;
}

function addDays(ref: Date, n: number): string {
  return localDate(new Date(ref.getFullYear(), ref.getMonth(), ref.getDate() + n));
}

/** A date with no year is the next such date on or after ref. */
function withInferredYear(m: number, d: number, ref: Date): string | null {
  const thisYear = ymd(ref.getFullYear(), m, d);
  if (thisYear !== null && thisYear >= localDate(ref)) return thisYear;
  return ymd(ref.getFullYear() + 1, m, d) ?? thisYear;
}

function fullYear(y: string): number {
  return y.length === 2 ? 2000 + Number(y) : Number(y);
}

/**
 * Finds an expiry date in text such as "Expires 01/31/2027", "Exp. Jan 31,
 * 2027" or "Expires in 5 days". Returns YYYY-MM-DD, or null when the text has
 * no date it can be sure of.
 */
export function parseExpiry(raw: string, ref: Date): string | null {
  const text = raw.replace(/\s+/g, " ").trim();
  let m: RegExpExecArray | null;

  if ((m = /(?<!\d)(\d{4})-(\d{2})-(\d{2})(?!\d)/.exec(text))) {
    return ymd(Number(m[1]), Number(m[2]), Number(m[3]));
  }
  if ((m = /(?<![\d/])(\d{1,2})\/(\d{1,2})(?:\/(\d{4}|\d{2}))?(?![\d/])/.exec(text))) {
    const mo = Number(m[1]);
    const d = Number(m[2]);
    return m[3] ? ymd(fullYear(m[3]), mo, d) : withInferredYear(mo, d, ref);
  }
  if ((m = new RegExp(String.raw`\b${MONTH}\s+(\d{1,2})(?!\d)(?:st|nd|rd|th)?(?:,?\s+(\d{4})(?!\d))?`, "i").exec(text))) {
    const mo = MONTHS.indexOf(m[1]!.toLowerCase()) + 1;
    const d = Number(m[2]);
    return m[3] ? ymd(Number(m[3]), mo, d) : withInferredYear(mo, d, ref);
  }
  if ((m = new RegExp(String.raw`(?<!\d)(\d{1,2})(?:st|nd|rd|th)?\s+${MONTH}(?:,?\s+(\d{4})(?!\d))?`, "i").exec(text))) {
    const mo = MONTHS.indexOf(m[2]!.toLowerCase()) + 1;
    const d = Number(m[1]);
    return m[3] ? ymd(Number(m[3]), mo, d) : withInferredYear(mo, d, ref);
  }

  if (/\b(today|tonight)\b/i.test(text)) return addDays(ref, 0);
  if (/\btomorrow\b/i.test(text)) return addDays(ref, 1);
  if ((m = /\b(?:in\s+)?(\d{1,3})\s+(day|week)s?\b(?:\s+(?:left|remaining))?/i.exec(text))) {
    const relative = /\bin\s+\d/i.test(m[0]) || /(left|remaining)/i.test(m[0]);
    if (relative) return addDays(ref, Number(m[1]) * (m[2]!.toLowerCase() === "week" ? 7 : 1));
  }
  return null;
}
