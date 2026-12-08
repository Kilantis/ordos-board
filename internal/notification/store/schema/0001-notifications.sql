-- A persisted occurrence of a fired event, independent of whether any
-- webhook is configured to receive it. Intent is not a foreign key with
-- cascading semantics baked into every read: a brainstorm event carries none,
-- and the reference is nulled rather than the notification vanishing if the
-- intent it was about is ever removed.
CREATE TABLE notifications (
    id TEXT PRIMARY KEY,
    kind TEXT NOT NULL,
    intent TEXT REFERENCES intents(id) ON DELETE SET NULL,
    summary TEXT NOT NULL DEFAULT '',
    at TEXT NOT NULL
);

CREATE INDEX notifications_intent ON notifications(intent, at, id);
CREATE INDEX notifications_at ON notifications(at, id);
CREATE INDEX notifications_kind ON notifications(kind, at, id);

-- Individually marked read, like proof_reading before it: a caller can
-- acknowledge one notification without the rest being read yet.
CREATE TABLE notification_reading (
    account TEXT NOT NULL,
    notification TEXT NOT NULL REFERENCES notifications(id) ON DELETE CASCADE,
    at TEXT NOT NULL,
    PRIMARY KEY (account, notification)
);

-- Archiving intents and proofs is gone from the API: a closed process state,
-- and a new filing, now cover what it did. Retire the webhook triggers that
-- watched the archived columns, and the columns themselves, together: the
-- notification schema is always the last one applied, so every earlier
-- schema -- including the calls schema's own immutable first migration,
-- which still creates those triggers on a fresh install -- has already run.
DROP TRIGGER IF EXISTS intent_archive_webhooks;
DROP TRIGGER IF EXISTS proof_archive_webhooks;
ALTER TABLE intents DROP COLUMN archived;
ALTER TABLE proofs DROP COLUMN archived;
