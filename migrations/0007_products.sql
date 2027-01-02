-- A card's product can now be found from the name the bank's page gives
-- the card. product_by says who chose it: '' nobody yet, 'match' the
-- server, 'owner' the owner. A product the owner chose is never changed.
ALTER TABLE cards ADD COLUMN product_by TEXT NOT NULL DEFAULT '' CHECK (product_by IN ('', 'match', 'owner'));

-- The standard products whose credits and earn rates have been offered to
-- this catalog. Each is offered once, so what the owner then changes or
-- deletes stays changed or deleted.
CREATE TABLE standard_products (
    name      TEXT PRIMARY KEY,
    seeded_at TEXT NOT NULL
);

-- Issuers of standard products that no adapter reads. Their cards are
-- added by hand or by a statement.
INSERT OR IGNORE INTO issuers (id, name, captures) VALUES
    ('capitalone', 'Capital One', 0),
    ('citi', 'Citi', 0),
    ('wellsfargo', 'Wells Fargo', 0);
