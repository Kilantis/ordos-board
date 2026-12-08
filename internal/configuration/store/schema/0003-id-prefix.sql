-- The prefix the board combines with its incrementing counter to assign a
-- new intent's identifier. Empty until somebody sets one.
ALTER TABLE configuration ADD COLUMN id_prefix TEXT NOT NULL DEFAULT '';
