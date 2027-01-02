// TypeScript mirrors of the server's wire types. The JSON field names are the
// contract; the Go side lives in internal/offer/capture.go, plan.go and
// reward.go.

/** The expiry of an offer whose page shows no end date: the last date there
 *  is, which the server knows by the same value (offer.NoExpiry). */
export const NO_EXPIRY = "9999-12-31";

export const ISSUERS = ["amex", "chase", "bofa", "usbank", "bilt", "paypal", "bananarepublic"] as const;
export type IssuerId = (typeof ISSUERS)[number];

export type RewardKind = "percent_back" | "fixed_back" | "points_per_dollar" | "fixed_points";

export interface Reward {
  kind: RewardKind;
  /** percent_back: the rate in basis points (10% = 1000). */
  rate_bp?: number;
  /** fixed_back: the amount in cents. 0 means "value unknown". */
  amount_cents?: number;
  /** fixed_points: a lump sum. points_per_dollar: points per dollar. */
  points?: number;
  program?: string;
  min_spend_cents?: number;
  /** percent_back cap. */
  max_reward_cents?: number;
  /** points_per_dollar cap. */
  max_points?: number;
}

export type SightingState = "available" | "added";

export interface Sighting {
  issuer_ref?: string;
  merchant_name: string;
  title: string;
  terms?: string;
  category?: string;
  reward: Reward;
  /** YYYY-MM-DD */
  expires: string;
  state: SightingState;
}

export interface Capture {
  /** UUID made by the extension; the idempotency key. */
  id: string;
  issuer: IssuerId;
  card_last4: string;
  card_label?: string;
  /** RFC 3339 */
  taken_at: string;
  complete: boolean;
  /** "<issuer>/<version>", for example "amex/1". */
  adapter: string;
  offers: Sighting[];
}

export interface PlannedAdd {
  attempt: string;
  offer: string;
  issuer_ref?: string;
  title: string;
  /** Sent by the server to help find the offer on the page; may be absent. */
  merchant_name?: string;
  /** YYYY-MM-DD; may be absent. */
  expires?: string;
}

export interface HeldOffer {
  offer: string;
  title: string;
  reason: string;
  cards: string[];
  recommended?: string;
}

export interface SweepCard {
  card: string;
  nickname: string;
  last4: string;
}

export interface AddPlan {
  add: PlannedAdd[] | null;
  held: HeldOffer[] | null;
  sweep: SweepCard[] | null;
}

export interface Result {
  capture_id: string;
  duplicate: boolean;
  new: number;
  updated: number;
  gone: number;
  plan: AddPlan;
}

export type AddOutcome = "added" | "failed" | "skipped";

export interface AddReport {
  attempt: string;
  outcome: AddOutcome;
  error?: string;
  /** RFC 3339 */
  at: string;
}

export interface AddReportsBody {
  reports: AddReport[];
}

export interface SummaryNext {
  ref: string;
  kind: string;
  title: string;
  action: string;
  deadline: string;
  safe_by: string;
  days_left: number;
  at_risk_cents: number;
  valued: boolean;
}

export interface Summary {
  today: string;
  at_risk_week_cents: number;
  items_week: number;
  queue_size: number;
  stale_cards: number;
  next: SummaryNext | null;
}

export type LayerKind =
  | "earn"
  | "card_offer"
  | "credit"
  | "portal_cash"
  | "portal_points"
  | "gift_card"
  | "promo_code"
  | "coupon";

export interface AdviceLayer {
  kind: LayerKind | string;
  value_cents: number;
  note: string;
}

export interface AdviceCard {
  id: string;
  nickname: string;
  last4: string;
  issuer: string;
}

export interface AdviceOption {
  card: AdviceCard;
  return_cents: number;
  unconfirmed: boolean;
  layers: AdviceLayer[] | null;
  reasons: string[] | null;
}

export interface AdviceOffer {
  id: string;
  title: string;
  card_nickname: string;
  card_last4: string;
  status: string;
  expires: string;
}

export interface AdviceDeal {
  id: string;
  kind: string;
  source: string;
  note: string;
  ends?: string;
  url?: string;
}

export interface Advice {
  merchant: { id: string; name: string; category?: string } | null;
  options: AdviceOption[] | null;
  offers: AdviceOffer[] | null;
  deals: AdviceDeal[] | null;
  portal_link?: string;
}

/** One posted transaction read from an activity page. */
export interface ReadTxn {
  posted: string; // YYYY-MM-DD
  /** Positive for a charge, negative for a credit. */
  amount_cents: number;
  description: string;
  /** The page's own id for the row, when it shows one. */
  ext_id?: string;
}

/** One reading of one card's activity page. Posted transactions only. */
export interface Reading {
  issuer: IssuerId;
  card_last4: string;
  card_label?: string;
  adapter: string; // "chase-activity/1"
  taken_at: string;
  transactions: ReadTxn[];
}

export interface ReadingResult {
  imported: { card: string; card_created: boolean; rows: number; inserted: number };
  reconciled: { fees_read?: number; credits_read?: number } & Record<string, unknown>;
}

export interface ApiErrorBody {
  error: { code: string; message: string };
}
