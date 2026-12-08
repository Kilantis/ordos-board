-- What the board knows about a recorded proof without opening it. The document
-- itself is a file: SQL keeps the summary and the object it is stored under.
CREATE TABLE proofs (
    id TEXT PRIMARY KEY,
    archived INTEGER NOT NULL DEFAULT 0 CHECK (archived IN (0, 1)),
    intent TEXT NOT NULL REFERENCES intents(id) ON DELETE CASCADE,
    title TEXT NOT NULL,
    verdict TEXT NOT NULL,
    run INTEGER NOT NULL,
    passed INTEGER NOT NULL DEFAULT 0,
    failed INTEGER NOT NULL DEFAULT 0,
    skipped INTEGER NOT NULL DEFAULT 0,
    stopped INTEGER NOT NULL DEFAULT 0,
    kinds INTEGER NOT NULL DEFAULT 0,
    -- The storage address of the document. It is the board's own: no caller
    -- supplies it, and no response returns it.
    object_key TEXT NOT NULL,
    size INTEGER NOT NULL,
    recorded TEXT NOT NULL,
    -- What a retried creation is recognized by, so a repeat files one proof.
    request_hash BLOB NOT NULL DEFAULT X'',
    idempotency TEXT UNIQUE
);

CREATE INDEX proofs_intent ON proofs(intent, recorded);
CREATE INDEX proofs_recorded ON proofs(recorded);

-- Each immutable report has its own reading marker per account.
CREATE TABLE proof_reading (
    account TEXT NOT NULL,
    proof TEXT NOT NULL REFERENCES proofs(id) ON DELETE CASCADE,
    at TEXT NOT NULL,
    PRIMARY KEY (account, proof)
);
