// Finds the last four digits a page shows for a card. The extension never
// handles a full card number: anything longer than five digits in a row is
// refused rather than trimmed.

const MASK = String.raw`[•●∙·*xX.\u2022\u2026-]`;

const PATTERNS: RegExp[] = [
  // "ending in 1234", "ending with: 1234", "ending in 41007" (Amex shows five)
  new RegExp(String.raw`ending\s+(?:in|with)\s*:?\s*${MASK}*\s*(\d{4,5})(?!\d)`, "i"),
  // "(-1234)", "(...1234)", "(1234)"
  new RegExp(String.raw`\(\s*${MASK}*\s*(\d{4,5})\s*\)`),
  // "••••1234", "****1234", "...1234", "xxxx-1234"
  new RegExp(String.raw`${MASK}{2,}\s*(\d{4,5})(?!\d)`),
  // "x1234"
  /(?<![A-Za-z\d])[xX](\d{4})(?!\d)/,
  // "Card - 1234", "Card -1234"
  /(?<!\d)\s[-–—]\s?(\d{4,5})(?!\d)/,
];

export interface CardIdentity {
  last4: string;
  /** The page's name for the card with the digits removed. */
  label: string;
}

/** The last four digits in text such as "Gold Card (-1234)", or null. */
export function extractLast4(text: string): string | null {
  return identify(text)?.last4 ?? null;
}

/** Last four digits plus the card's label with the digits stripped. */
export function identify(raw: string): CardIdentity | null {
  const text = raw.replace(/\s+/g, " ").trim();
  for (const re of PATTERNS) {
    const m = re.exec(text);
    if (!m) continue;
    const digits = m[1]!;
    const label = (text.slice(0, m.index) + " " + text.slice(m.index + m[0].length))
      .replace(/\b(?:card\s+)?ending\s+(?:in|with)\b/gi, " ")
      .replace(/\(\s*\)/g, " ")
      .replace(/\s+/g, " ")
      .replace(/^[\s,:;|-]+|[\s,:;|-]+$/g, "")
      .replace(/\s+\.$/, ""); // the full stop that followed the digits
    return { last4: digits.slice(-4), label: label.slice(0, 80) };
  }
  return null;
}
