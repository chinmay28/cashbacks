-- 0002_credits: phase 2 (credits and other dated value), plus three columns
-- phase 1 turned out to need once it was built.
--
-- Conventions are those of 0001_init.

-- 1 for an issuer the extension can capture. An issuer the owner adds for
-- manual entry gets 0, and its cards never raise a stale-capture reminder.
ALTER TABLE issuers ADD COLUMN captures INTEGER NOT NULL DEFAULT 0 CHECK (captures IN (0, 1));
UPDATE issuers SET captures = 1;

-- 1 on the copy of a held offer that the owner picked. Recomputing holds
-- leaves a picked copy released.
ALTER TABLE offers ADD COLUMN picked INTEGER NOT NULL DEFAULT 0 CHECK (picked IN (0, 1));

-- What the owner could downgrade the card to, in words, for the fee review.
ALTER TABLE cards ADD COLUMN downgrade_note TEXT NOT NULL DEFAULT '';

-- A recurring credit of a card product. A card gets the rules of its
-- cards.product. Rules are the owner's own data.
CREATE TABLE credit_rules (
    id            TEXT PRIMARY KEY,
    product       TEXT NOT NULL,
    name          TEXT NOT NULL,
    amount_cents  INTEGER NOT NULL CHECK (amount_cents > 0),
    cycle         TEXT NOT NULL
                  CHECK (cycle IN ('monthly', 'quarterly', 'semiannual', 'annual', 'every_n_years')),
    -- Years per window for every_n_years; 1 otherwise.
    every_n       INTEGER NOT NULL DEFAULT 1 CHECK (every_n >= 1),
    basis         TEXT NOT NULL CHECK (basis IN ('calendar', 'anniversary')),
    enrollment    INTEGER NOT NULL DEFAULT 0 CHECK (enrollment IN (0, 1)),
    -- What purchase earns it, in words.
    qualifies     TEXT NOT NULL DEFAULT '',
    -- Optional: the merchant or category the credit pays at, so that card
    -- advice can count it (phase 3).
    merchant_id   TEXT REFERENCES merchants (id) ON DELETE SET NULL,
    category      TEXT NOT NULL DEFAULT '',
    -- Days taken off the deadline, for charges that post slowly.
    safe_days     INTEGER NOT NULL DEFAULT 0 CHECK (safe_days >= 0),
    UNIQUE (product, name)
) STRICT;

-- A card that has switched on a credit that needs enrollment.
CREATE TABLE credit_enrollments (
    rule_id TEXT NOT NULL REFERENCES credit_rules (id) ON DELETE CASCADE,
    card_id TEXT NOT NULL REFERENCES cards (id),
    PRIMARY KEY (rule_id, card_id)
) STRICT;

-- An amount used against one window of one credit on one card.
CREATE TABLE credit_uses (
    id              TEXT PRIMARY KEY,
    rule_id         TEXT NOT NULL REFERENCES credit_rules (id) ON DELETE CASCADE,
    card_id         TEXT NOT NULL REFERENCES cards (id),
    -- The first day of the window, which identifies it.
    window_start_on TEXT NOT NULL,
    amount_cents    INTEGER NOT NULL CHECK (amount_cents > 0),
    used_on         TEXT NOT NULL,
    note            TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL
) STRICT;

CREATE INDEX credit_uses_window ON credit_uses (rule_id, card_id, window_start_on);

-- Other dated value: a sign-up bonus spend deadline, a rotating category, a
-- free-night certificate.
CREATE TABLE dated_items (
    id             TEXT PRIMARY KEY,
    kind           TEXT NOT NULL CHECK (kind IN ('bonus_goal', 'rotation', 'certificate')),
    card_id        TEXT REFERENCES cards (id),
    title          TEXT NOT NULL,
    note           TEXT NOT NULL DEFAULT '',
    -- What is lost if it lapses. 0 means the owner gave no figure.
    value_cents    INTEGER NOT NULL DEFAULT 0 CHECK (value_cents >= 0),
    -- Spend needed and spend so far, for a bonus goal.
    target_cents   INTEGER NOT NULL DEFAULT 0 CHECK (target_cents >= 0),
    progress_cents INTEGER NOT NULL DEFAULT 0 CHECK (progress_cents >= 0),
    starts_on      TEXT,
    deadline_on    TEXT NOT NULL,
    safe_days      INTEGER NOT NULL DEFAULT 0 CHECK (safe_days >= 0),
    -- Set when the owner checks it off.
    done_at        TEXT,
    created_at     TEXT NOT NULL
) STRICT;
