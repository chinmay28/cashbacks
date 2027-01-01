-- 0004_reconcile: phase 4 (proof of payoff).

-- One run of an importer. A CSV import is one transaction, so a crash leaves
-- no row here and nothing imported; running it again starts clean.
CREATE TABLE imports (
    id          TEXT PRIMARY KEY,
    source      TEXT NOT NULL CHECK (source IN ('csv', 'feed')),
    card_id     TEXT REFERENCES cards (id),
    row_count   INTEGER NOT NULL,
    inserted    INTEGER NOT NULL,
    imported_at TEXT NOT NULL
) STRICT;

-- A posted transaction. amount_cents is positive for a charge and negative
-- for a credit.
CREATE TABLE transactions (
    id           TEXT PRIMARY KEY,
    card_id      TEXT NOT NULL REFERENCES cards (id),
    posted_on    TEXT NOT NULL,
    amount_cents INTEGER NOT NULL,
    description  TEXT NOT NULL,
    source       TEXT NOT NULL CHECK (source IN ('csv', 'feed')),
    -- The feed's own id, or for a CSV row a hash of its date, amount,
    -- description and how many equal rows came before it in the file.
    dedupe_key   TEXT NOT NULL,
    import_id    TEXT NOT NULL REFERENCES imports (id),
    UNIQUE (card_id, dedupe_key)
) STRICT;

CREATE INDEX transactions_card_posted ON transactions (card_id, posted_on);

-- A credit the owner expects on a statement, raised when an offer or a
-- credit is marked used.
CREATE TABLE expectations (
    id           TEXT PRIMARY KEY,
    -- The queue item that raised it: 'offer:<id>' or 'credit_use:<id>'.
    ref          TEXT NOT NULL UNIQUE,
    card_id      TEXT NOT NULL REFERENCES cards (id),
    title        TEXT NOT NULL,
    -- 0 when the amount is not known in advance.
    amount_cents INTEGER NOT NULL DEFAULT 0 CHECK (amount_cents >= 0),
    -- Normalised merchant name to look for in the description; may be ''.
    match_text   TEXT NOT NULL DEFAULT '',
    from_on      TEXT NOT NULL,
    until_on     TEXT NOT NULL,
    status       TEXT NOT NULL DEFAULT 'open'
                 CHECK (status IN ('open', 'matched', 'flagged', 'dismissed')),
    created_at   TEXT NOT NULL
) STRICT;

CREATE INDEX expectations_status ON expectations (status);

-- A transaction that answers an expectation. Each transaction answers at
-- most one.
CREATE TABLE matches (
    expectation_id TEXT NOT NULL REFERENCES expectations (id) ON DELETE CASCADE,
    txn_id         TEXT NOT NULL UNIQUE REFERENCES transactions (id),
    matched_at     TEXT NOT NULL,
    -- 'auto' for the matcher, 'manual' for the owner.
    by             TEXT NOT NULL CHECK (by IN ('auto', 'manual')),
    PRIMARY KEY (expectation_id, txn_id)
) STRICT;

-- An account of the read-only feed and the card it is.
CREATE TABLE feed_accounts (
    account_id TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    org        TEXT NOT NULL DEFAULT '',
    card_id    TEXT REFERENCES cards (id),
    synced_at  TEXT
) STRICT;
