-- 0006_adding: the extension adds offers unless the owner says not to.
--
-- Adding was off for every issuer until the owner switched it on, and no
-- issuer's rule for an offer on several cards was known, which held every
-- such offer back. In use that read as "offers are captured and never
-- added". An issuer the owner has not touched now starts with adding on and
-- with the rule its programme is known to follow. Both stay the owner's to
-- change under Cards.
--
-- Bank of America is left as it was: its list has no add control.

UPDATE issuers SET auto_add = 1 WHERE id IN ('amex', 'chase', 'usbank', 'paypal') AND captures = 1;

-- Amex puts an offer on one card and takes it from the others. At the rest
-- an offer is added on each card, or belongs to the account as a whole.
UPDATE issuers SET offer_scope = 'one_card' WHERE id = 'amex' AND offer_scope = 'unknown';
UPDATE issuers SET offer_scope = 'per_card' WHERE id IN ('chase', 'bofa', 'usbank', 'paypal') AND offer_scope = 'unknown';
