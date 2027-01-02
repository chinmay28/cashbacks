-- An offer the owner does not want to see. It stays stored, is still read
-- and still counts where it pays; it is only left out of the offers list,
-- the queue and the alerts until the owner brings it back.
ALTER TABLE offers ADD COLUMN archived INTEGER NOT NULL DEFAULT 0 CHECK (archived IN (0, 1));
