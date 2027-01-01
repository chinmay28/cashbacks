// Turns an offer's headline ("Spend $75 or more, get $15 back") into the
// numbers the server stores. Pure; no DOM.

import type { Reward } from "../wire";
import { findMoney, type MoneyToken } from "./money";

export interface ParsedReward {
  reward: Reward;
  /** False when the text gave no basis for a value. The reward is then
   *  fixed_back with amount_cents 0, which the server reads as "unknown". */
  known: boolean;
}

export const UNKNOWN_REWARD: Reward = { kind: "fixed_back", amount_cents: 0 };

const COUNT = String.raw`(\d{1,3}(?:,\d{3})+|\d+)`;
// Up to four words between the number and "points", e.g. "Membership Rewards".
const WORDS = String.raw`((?:[A-Za-z][A-Za-z®™'-]*\s+){0,4}?)`;
const UNIT = String.raw`(points?|pts|miles?)`;
const PER = String.raw`(?:per|for\s+(?:each|every)|on\s+(?:each|every)|\/)\s*(?:\$\s*1(?:\.00)?(?!\d)|(?:eligible\s+)?dollar)`;

const PER_DOLLAR = new RegExp(String.raw`\+?\s*${COUNT}\s*(?:x\s+)?${WORDS}${UNIT}\s+${PER}`, "i");
const MULTIPLIER = new RegExp(String.raw`(?:^|[^\w.,$])${COUNT}\s*x\b\s*${WORDS}${UNIT}?`, "i");
const POINTS = new RegExp(String.raw`(?:^|[^\w.,$])${COUNT}\s+${WORDS}${UNIT}\b`, "gi");
const PERCENT = /(\d+(?:\.\d+)?)\s*%/;

const FILLER = new Set(["additional", "extra", "bonus", "more", "total", "in", "of"]);

function count(s: string): number {
  return Number(s.replace(/,/g, ""));
}

function programOf(words: string | undefined, fallback: string): string | undefined {
  const kept = (words ?? "")
    .trim()
    .split(/\s+/)
    .filter((w) => w !== "" && !FILLER.has(w.toLowerCase()));
  const name = kept.join(" ");
  return name !== "" ? name : fallback !== "" ? fallback : undefined;
}

type Role = "min" | "cap" | "amount" | "ignore" | "none";

const AFTER_MIN = /^\s*(\+|or\s+more|or\s+greater|and\s+(?:up|over|above)|minimum)/i;
const BEFORE_IGNORE = /(?:per|each|every)\s*$/i;
const BEFORE_CAP =
  /(?:up\s+to|max(?:imum)?\.?(?:\s+(?:reward|cash\s*back|credit|savings))?(?:\s+of)?|total\s+of|limit\s+of|capped\s+at|no\s+more\s+than)\s*(?:a\s+)?(?:total\s+of\s+|maximum\s+of\s+)?$/i;
const AFTER_CAP = /^\s*(?:max(?:imum)?|total|cap)\b/i;
const AFTER_AMOUNT =
  /^\s*(?:cash\s*)?(?:back|statement\s+credits?|credits?|off|in\s+(?:cash\s*back|rewards|statement\s+credits?)|bonus|rewards?)\b/i;
const BEFORE_MIN =
  /(?:spend(?:ing)?|spent|(?:purchases?|orders?|transactions?)\s+(?:of|totaling|over|above)|minimum\s+(?:purchase|spend)(?:\s+of)?|\bon|over)\s*(?:at\s+least\s+|a\s+total\s+of\s+|a\s+minimum\s+of\s+)?$/i;
const BEFORE_AMOUNT = /(?:get|earn|receive|save)\s*$/i;

function roleOf(text: string, t: MoneyToken): Role {
  const before = text.slice(Math.max(0, t.start - 48), t.start);
  const after = text.slice(t.end, t.end + 32);
  if (BEFORE_IGNORE.test(before)) return "ignore";
  if (AFTER_MIN.test(after)) return "min";
  if (BEFORE_CAP.test(before) || AFTER_CAP.test(after)) return "cap";
  if (AFTER_AMOUNT.test(after)) return "amount";
  if (BEFORE_MIN.test(before)) return "min";
  if (BEFORE_AMOUNT.test(before)) return "amount";
  return "none";
}

/**
 * Parses an offer headline. `defaultProgram` names the points currency when
 * the text says only "points".
 */
export function parseReward(raw: string, defaultProgram = ""): ParsedReward {
  const text = raw.replace(/\s+/g, " ").trim();
  if (text === "") return { reward: { ...UNKNOWN_REWARD }, known: false };

  let minSpend: number | undefined;
  let cap: number | undefined;
  let amount: number | undefined;
  for (const t of findMoney(text)) {
    const role = roleOf(text, t);
    if (role === "min" && minSpend === undefined) minSpend = t.cents;
    else if (role === "cap" && cap === undefined) cap = t.cents;
    else if (role === "amount" && amount === undefined) amount = t.cents;
  }
  const spend = minSpend !== undefined && minSpend > 0 ? { min_spend_cents: minSpend } : {};

  // Points per dollar: "+3 points per dollar", "5X points".
  const per = PER_DOLLAR.exec(text) ?? MULTIPLIER.exec(text);
  if (per) {
    const program = programOf(per[2], defaultProgram);
    const capMatch = new RegExp(String.raw`up\s+to\s+(?:a\s+total\s+of\s+)?${COUNT}\s+${WORDS}${UNIT}`, "i").exec(text);
    return {
      known: true,
      reward: {
        kind: "points_per_dollar",
        points: count(per[1]!),
        ...(program ? { program } : {}),
        ...(capMatch ? { max_points: count(capMatch[1]!) } : {}),
        ...spend,
      },
    };
  }

  const pct = PERCENT.exec(text);
  if (pct) {
    return {
      known: true,
      reward: {
        kind: "percent_back",
        rate_bp: Math.round(Number(pct[1]) * 100),
        ...(cap !== undefined && cap > 0 ? { max_reward_cents: cap } : {}),
        ...spend,
      },
    };
  }

  POINTS.lastIndex = 0;
  const pts = POINTS.exec(text);
  if (pts) {
    const program = programOf(pts[2], defaultProgram);
    return {
      known: true,
      reward: { kind: "fixed_points", points: count(pts[1]!), ...(program ? { program } : {}), ...spend },
    };
  }

  const back = amount ?? cap;
  if (back !== undefined && back > 0) {
    return { known: true, reward: { kind: "fixed_back", amount_cents: back, ...spend } };
  }
  return { reward: { ...UNKNOWN_REWARD }, known: false };
}
