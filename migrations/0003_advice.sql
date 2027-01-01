-- 0003_advice: phase 3 (card advice and stacking).

-- What a card product earns. category '' is the base rate on everything.
CREATE TABLE earn_rates (
    id               TEXT PRIMARY KEY,
    product          TEXT NOT NULL,
    category         TEXT NOT NULL DEFAULT '',
    kind             TEXT NOT NULL CHECK (kind IN ('cash', 'points')),
    -- Cash back, in basis points of the purchase.
    rate_bp          INTEGER NOT NULL DEFAULT 0 CHECK (rate_bp >= 0),
    -- Points per dollar times 100, so that 1.5x is 150.
    points_x100      INTEGER NOT NULL DEFAULT 0 CHECK (points_x100 >= 0),
    program          TEXT NOT NULL DEFAULT '',
    -- Spend per period that earns this rate; beyond it the base rate
    -- applies. 0 means no cap.
    cap_cents        INTEGER NOT NULL DEFAULT 0 CHECK (cap_cents >= 0),
    cap_period       TEXT NOT NULL DEFAULT '' CHECK (cap_period IN ('', 'month', 'quarter', 'year')),
    -- A rotating category runs between two dates and may need activating.
    starts_on        TEXT,
    ends_on          TEXT,
    needs_activation INTEGER NOT NULL DEFAULT 0 CHECK (needs_activation IN (0, 1)),
    UNIQUE (product, category, starts_on)
) STRICT;

-- Per card: whether a rate is activated, and the spend counted against its
-- cap in the period that starts on period_start_on.
CREATE TABLE earn_state (
    rate_id         TEXT NOT NULL REFERENCES earn_rates (id) ON DELETE CASCADE,
    card_id         TEXT NOT NULL REFERENCES cards (id),
    activated       INTEGER NOT NULL DEFAULT 0 CHECK (activated IN (0, 1)),
    cap_spent_cents INTEGER NOT NULL DEFAULT 0 CHECK (cap_spent_cents >= 0),
    period_start_on TEXT,
    PRIMARY KEY (rate_id, card_id)
) STRICT;

-- What a point of each program is worth to the owner, in hundredths of a
-- cent: 125 is 1.25 cents a point.
CREATE TABLE point_values (
    program         TEXT PRIMARY KEY,
    centicents      INTEGER NOT NULL CHECK (centicents >= 0)
) STRICT;

-- A stacking deal the owner saved.
CREATE TABLE deals (
    id          TEXT PRIMARY KEY,
    merchant_id TEXT NOT NULL REFERENCES merchants (id),
    kind        TEXT NOT NULL
                CHECK (kind IN ('portal_cash', 'portal_points', 'gift_card', 'promo_code', 'coupon')),
    -- "Rakuten", "Costco".
    source      TEXT NOT NULL,
    -- portal_cash, promo_code and coupon: the share of the purchase back.
    rate_bp     INTEGER NOT NULL DEFAULT 0 CHECK (rate_bp >= 0),
    -- promo_code and coupon may instead take a fixed amount off.
    amount_cents INTEGER NOT NULL DEFAULT 0 CHECK (amount_cents >= 0),
    -- portal_points: points per dollar times 100, and their program.
    points_x100 INTEGER NOT NULL DEFAULT 0 CHECK (points_x100 >= 0),
    program     TEXT NOT NULL DEFAULT '',
    -- gift_card: what is paid for what face value.
    price_cents INTEGER NOT NULL DEFAULT 0 CHECK (price_cents >= 0),
    face_cents  INTEGER NOT NULL DEFAULT 0 CHECK (face_cents >= 0),
    code        TEXT NOT NULL DEFAULT '',
    limit_note  TEXT NOT NULL DEFAULT '',
    ends_on     TEXT,
    url         TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL
) STRICT;

CREATE INDEX deals_merchant ON deals (merchant_id);

-- Whether two kinds of layer combine. merchant_id NULL is a rule for every
-- merchant; a rule for one merchant outranks it. A pair with no rule at all
-- falls back to the defaults in the advise package.
CREATE TABLE layer_rules (
    id          TEXT PRIMARY KEY,
    merchant_id TEXT REFERENCES merchants (id) ON DELETE CASCADE,
    -- kind_a sorts before kind_b.
    kind_a      TEXT NOT NULL,
    kind_b      TEXT NOT NULL,
    combines    INTEGER NOT NULL CHECK (combines IN (0, 1)),
    -- 0 while nobody has confirmed the answer.
    confirmed   INTEGER NOT NULL DEFAULT 0 CHECK (confirmed IN (0, 1)),
    note        TEXT NOT NULL DEFAULT '',
    CHECK (kind_a < kind_b)
) STRICT;

CREATE UNIQUE INDEX layer_rules_pair ON layer_rules (COALESCE(merchant_id, ''), kind_a, kind_b);

-- Where a merchant is, for the best-card notice on arrival. Coordinates are
-- degrees times one million.
CREATE TABLE places (
    id          TEXT PRIMARY KEY,
    merchant_id TEXT NOT NULL REFERENCES merchants (id) ON DELETE CASCADE,
    label       TEXT NOT NULL DEFAULT '',
    lat_e6      INTEGER NOT NULL CHECK (lat_e6 BETWEEN -90000000 AND 90000000),
    lon_e6      INTEGER NOT NULL CHECK (lon_e6 BETWEEN -180000000 AND 180000000),
    radius_m    INTEGER NOT NULL DEFAULT 150 CHECK (radius_m > 0)
) STRICT;

-- Purchases the owner plans to make, for the weekly plan.
CREATE TABLE planned_purchases (
    id           TEXT PRIMARY KEY,
    merchant_id  TEXT REFERENCES merchants (id) ON DELETE CASCADE,
    category     TEXT NOT NULL DEFAULT '',
    amount_cents INTEGER NOT NULL CHECK (amount_cents > 0),
    note         TEXT NOT NULL DEFAULT '',
    done_at      TEXT,
    created_at   TEXT NOT NULL
) STRICT;
