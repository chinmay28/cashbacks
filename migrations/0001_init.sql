-- 0001_init: phase 1 (offers) and the tables every later phase builds on.
--
-- Conventions
--   ids        TEXT made by the server, except issuers.id (a short slug) and
--              captures.id (a UUID made by the extension)
--   instants   TEXT, RFC 3339 in UTC, in columns ending in _at
--   dates      TEXT, YYYY-MM-DD, in columns ending in _on
--   money      INTEGER cents, in columns ending in _cents
--   rates      INTEGER basis points, in columns ending in _bp
--   booleans   INTEGER 0 or 1
--
-- Foreign keys are enforced per connection: the server runs
-- PRAGMA foreign_keys = ON on every connection it opens.
--
-- No table holds a full card number, a password or a cookie.

CREATE TABLE issuers (
    id               TEXT PRIMARY KEY,
    name             TEXT NOT NULL,
    -- What the issuer does with one offer that shows on several cards.
    -- 'unknown' is treated like 'one_card'.
    offer_scope      TEXT NOT NULL DEFAULT 'unknown'
                     CHECK (offer_scope IN ('unknown', 'per_card', 'one_card')),
    -- Off until the owner has checked the issuer's terms.
    auto_add         INTEGER NOT NULL DEFAULT 0 CHECK (auto_add IN (0, 1)),
    stale_after_days INTEGER NOT NULL DEFAULT 7 CHECK (stale_after_days > 0)
) STRICT;

INSERT INTO issuers (id, name) VALUES
    ('amex', 'American Express'),
    ('chase', 'Chase'),
    ('bofa', 'Bank of America'),
    ('usbank', 'U.S. Bank'),
    ('bilt', 'Bilt'),
    ('paypal', 'PayPal'),
    ('bananarepublic', 'Banana Republic');

CREATE TABLE cards (
    id               TEXT PRIMARY KEY,
    issuer_id        TEXT NOT NULL REFERENCES issuers (id),
    product          TEXT NOT NULL DEFAULT '',
    nickname         TEXT NOT NULL,
    last4            TEXT NOT NULL CHECK (last4 GLOB '[0-9][0-9][0-9][0-9]'),
    owner            TEXT NOT NULL DEFAULT 'me',
    opened_on        TEXT CHECK (opened_on IS NULL
                         OR opened_on GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
    annual_fee_cents INTEGER NOT NULL DEFAULT 0 CHECK (annual_fee_cents >= 0),
    closed_on        TEXT CHECK (closed_on IS NULL
                         OR closed_on GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
    created_at       TEXT NOT NULL,
    -- A capture finds its card by these three.
    UNIQUE (issuer_id, last4, owner)
) STRICT;

CREATE TABLE merchants (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    category   TEXT NOT NULL DEFAULT '',
    -- On the owner's watchlist: offers and deals here count as wanted.
    watch      INTEGER NOT NULL DEFAULT 0 CHECK (watch IN (0, 1)),
    -- 0 for a merchant made from an unmatched name and not yet reviewed.
    confirmed  INTEGER NOT NULL DEFAULT 0 CHECK (confirmed IN (0, 1)),
    created_at TEXT NOT NULL
) STRICT;

-- Every spelling that resolves to a merchant, in normalised form.
CREATE TABLE merchant_aliases (
    alias       TEXT PRIMARY KEY,
    merchant_id TEXT NOT NULL REFERENCES merchants (id) ON DELETE CASCADE
) STRICT;

CREATE INDEX merchant_aliases_merchant ON merchant_aliases (merchant_id);

-- Site hosts, for advice while shopping online (phase 3).
CREATE TABLE merchant_domains (
    domain      TEXT PRIMARY KEY,
    merchant_id TEXT NOT NULL REFERENCES merchants (id) ON DELETE CASCADE
) STRICT;

CREATE INDEX merchant_domains_merchant ON merchant_domains (merchant_id);

-- One row per reading of one card's offers page. The id is the idempotency
-- key, and result_json is replayed when the same capture arrives again.
CREATE TABLE captures (
    id          TEXT PRIMARY KEY,
    issuer_id   TEXT NOT NULL REFERENCES issuers (id),
    card_id     TEXT NOT NULL REFERENCES cards (id),
    taken_at    TEXT NOT NULL,
    received_at TEXT NOT NULL,
    complete    INTEGER NOT NULL CHECK (complete IN (0, 1)),
    adapter     TEXT NOT NULL,
    offer_count INTEGER NOT NULL CHECK (offer_count >= 0),
    result_json TEXT NOT NULL
) STRICT;

CREATE INDEX captures_card_taken ON captures (card_id, taken_at);

CREATE TABLE offers (
    id               TEXT PRIMARY KEY,
    card_id          TEXT NOT NULL REFERENCES cards (id),
    issuer_ref       TEXT NOT NULL DEFAULT '',
    -- Identity on one card: 'ref:<issuer_ref>' when the issuer gives an id,
    -- else 'fp:<hash of merchant, terms and expiry>'.
    fingerprint      TEXT NOT NULL,
    -- Equal for the same offer on different cards of one issuer.
    group_key        TEXT NOT NULL,
    merchant_id      TEXT NOT NULL REFERENCES merchants (id),
    merchant_name    TEXT NOT NULL,
    title            TEXT NOT NULL,
    terms            TEXT NOT NULL DEFAULT '',
    category         TEXT NOT NULL DEFAULT '',
    reward_kind      TEXT NOT NULL
                     CHECK (reward_kind IN ('percent_back', 'fixed_back', 'points_per_dollar', 'fixed_points')),
    rate_bp          INTEGER NOT NULL DEFAULT 0 CHECK (rate_bp >= 0),
    amount_cents     INTEGER NOT NULL DEFAULT 0 CHECK (amount_cents >= 0),
    points           INTEGER NOT NULL DEFAULT 0 CHECK (points >= 0),
    points_program   TEXT NOT NULL DEFAULT '',
    min_spend_cents  INTEGER NOT NULL DEFAULT 0 CHECK (min_spend_cents >= 0),
    max_reward_cents INTEGER NOT NULL DEFAULT 0 CHECK (max_reward_cents >= 0),
    max_points       INTEGER NOT NULL DEFAULT 0 CHECK (max_points >= 0),
    expires_on       TEXT NOT NULL
                     CHECK (expires_on GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
    status           TEXT NOT NULL
                     CHECK (status IN ('available', 'added', 'used', 'expired', 'gone')),
    hold             TEXT NOT NULL DEFAULT 'none' CHECK (hold IN ('none', 'one_card')),
    starred          INTEGER NOT NULL DEFAULT 0 CHECK (starred IN (0, 1)),
    source           TEXT NOT NULL CHECK (source IN ('capture', 'manual')),
    first_seen_at    TEXT NOT NULL,
    last_seen_at     TEXT NOT NULL,
    added_at         TEXT,
    used_at          TEXT,
    UNIQUE (card_id, fingerprint)
) STRICT;

-- The queue reads live offers by expiry.
CREATE INDEX offers_live ON offers (expires_on) WHERE status IN ('available', 'added');
CREATE INDEX offers_group ON offers (group_key);
CREATE INDEX offers_merchant ON offers (merchant_id);

-- Every status change of every offer. Rows are only ever inserted.
CREATE TABLE offer_events (
    id          INTEGER PRIMARY KEY,
    offer_id    TEXT NOT NULL REFERENCES offers (id),
    at          TEXT NOT NULL,
    event       TEXT NOT NULL,
    from_status TEXT NOT NULL,
    to_status   TEXT NOT NULL,
    capture_id  TEXT REFERENCES captures (id),
    note        TEXT NOT NULL DEFAULT ''
) STRICT;

CREATE INDEX offer_events_offer ON offer_events (offer_id, at);

-- The add log: every add the server planned and how it ended.
CREATE TABLE add_attempts (
    id           TEXT PRIMARY KEY,
    offer_id     TEXT NOT NULL REFERENCES offers (id),
    card_id      TEXT NOT NULL REFERENCES cards (id),
    -- 'auto' for an add the planner chose, 'pick' for one the owner asked for.
    requested_by TEXT NOT NULL CHECK (requested_by IN ('auto', 'pick')),
    planned_at   TEXT NOT NULL,
    finished_at  TEXT,
    outcome      TEXT NOT NULL DEFAULT 'pending'
                 CHECK (outcome IN ('pending', 'added', 'failed', 'skipped')),
    error        TEXT NOT NULL DEFAULT ''
) STRICT;

CREATE INDEX add_attempts_offer ON add_attempts (offer_id);

-- One row per alert that went out, so that none repeats.
CREATE TABLE alerts_sent (
    item_ref  TEXT NOT NULL,
    lead_days INTEGER NOT NULL,
    sent_at   TEXT NOT NULL,
    PRIMARY KEY (item_ref, lead_days)
) STRICT;

-- Owner settings as JSON values: alert floor, lead days, digest time, zone.
CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
) STRICT;
