-- 0005_statements: what the statements say about a card's year.

-- The earliest day an annual fee posted on the card, as far back as the
-- imported statements go. It is read, never typed: a reconcile run sets it.
-- A card with no opened_on counts its membership year from it.
ALTER TABLE cards ADD COLUMN fee_first_on TEXT;

-- Words that a posted credit's description holds when it is this credit,
-- such as 'travel credit'. A credit on the card's statement that holds them
-- is recorded as a use of the rule. '' leaves the rule to be checked off by
-- hand.
ALTER TABLE credit_rules ADD COLUMN statement_text TEXT NOT NULL DEFAULT '';
