-- The board assigns intent identifiers itself now, from a configured prefix
-- and this incrementing counter. A single row, updated atomically, is
-- enough: the counter never needs to be read on its own, only incremented.
--
-- Archiving is also dropped from the API in this change (a closed process
-- state now covers what it did), but the intents.archived column is left in
-- place here: the calls schema's own first migration still creates a
-- webhook trigger that watches it, and that migration is immutable and runs
-- after this one on a fresh install. The column and that trigger are
-- retired together in the notification schema's migration, which is always
-- the last one applied.
CREATE TABLE intent_id_counter (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    value INTEGER NOT NULL DEFAULT 0
);

INSERT INTO intent_id_counter (id, value) VALUES (1, 0);
