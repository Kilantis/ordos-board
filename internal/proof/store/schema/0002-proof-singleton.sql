-- Proof filing is now one record per intent: filing replaces whatever was
-- there. Keep only the most recent filing for each intent before rebuilding
-- the table around intent as the primary key.
DELETE FROM proofs WHERE id NOT IN (
    SELECT id FROM (
        SELECT id, ROW_NUMBER() OVER (PARTITION BY intent ORDER BY recorded DESC, id DESC) AS latest
        FROM proofs
    ) WHERE latest = 1
);

-- archived is carried over unused: the calls schema's own first migration
-- (immutable) still creates a webhook trigger watching it on a fresh
-- install, which runs after this one. It is retired, trigger and column
-- together, by the notification schema's migration, which always runs last.
CREATE TABLE proofs_singleton (
    intent TEXT PRIMARY KEY REFERENCES intents(id) ON DELETE CASCADE,
    id TEXT NOT NULL,
    archived INTEGER NOT NULL DEFAULT 0,
    title TEXT NOT NULL,
    verdict TEXT NOT NULL,
    run INTEGER NOT NULL,
    passed INTEGER NOT NULL DEFAULT 0,
    failed INTEGER NOT NULL DEFAULT 0,
    skipped INTEGER NOT NULL DEFAULT 0,
    stopped INTEGER NOT NULL DEFAULT 0,
    kinds INTEGER NOT NULL DEFAULT 0,
    object_key TEXT NOT NULL,
    size INTEGER NOT NULL,
    recorded TEXT NOT NULL,
    request_hash BLOB NOT NULL DEFAULT X'',
    idempotency TEXT UNIQUE
);

INSERT INTO proofs_singleton (intent, id, title, verdict, run, passed, failed, skipped, stopped, kinds,
    object_key, size, recorded, request_hash, idempotency)
SELECT intent, id, title, verdict, run, passed, failed, skipped, stopped, kinds,
    object_key, size, recorded, request_hash, idempotency
FROM proofs;

-- Dropping the table also drops the triggers SQLite keeps on it
-- (proof_created_webhooks, proof_archive_webhooks). The calls schema's own
-- migrations restore the filing one and retire the archive one: this schema
-- runs before the calls schema even on a fresh install, so the calls table
-- this trigger's SELECT reads from does not exist yet here.
DROP TABLE proofs;
ALTER TABLE proofs_singleton RENAME TO proofs;

CREATE INDEX proofs_recorded ON proofs(recorded);

-- Reading markers move to the notification log: filing a proof is now one of
-- the events it records, and :markRead there replaces this table.
DROP TABLE proof_reading;
