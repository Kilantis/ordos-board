-- The process an installation's work moves through. An intent references a
-- state by key, so renaming a state changes what people read and nothing else,
-- and removing a state work is in is refused by the intents' foreign key.
CREATE TABLE process_states (
    key TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    roadmap_status TEXT NOT NULL,
    note TEXT NOT NULL DEFAULT '',
    outside INTEGER NOT NULL DEFAULT 0,
    closed INTEGER NOT NULL DEFAULT 0 CHECK (closed IN (0, 1)),
    position INTEGER NOT NULL
);

CREATE TABLE roadmap_statuses (
    label TEXT PRIMARY KEY,
    division TEXT NOT NULL CHECK (division IN ('backlog', 'active', 'finished')),
    position INTEGER NOT NULL
);

CREATE TABLE calls (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    trigger_on TEXT NOT NULL,
    method TEXT NOT NULL,
    endpoint TEXT NOT NULL,
    authentication TEXT NOT NULL DEFAULT 'none',
    audience TEXT NOT NULL DEFAULT '',
    body TEXT NOT NULL DEFAULT '',
    enabled INTEGER NOT NULL DEFAULT 1,
    position INTEGER NOT NULL
);

-- One row holds what is not a list, and the version a save is checked against.
CREATE TABLE configuration (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    ordos_address TEXT NOT NULL DEFAULT '',
    version INTEGER NOT NULL DEFAULT 0,
    upload_limit INTEGER NOT NULL DEFAULT 8388608 CHECK (upload_limit > 0),
    updated TEXT NOT NULL
);

INSERT INTO configuration (id, ordos_address, version, updated)
VALUES (1, '', 0, '1970-01-01T00:00:00.000000000Z');

-- A starting process, so a new installation can write its first intent before
-- anybody opens the settings screen. Every part of it is meant to be edited.
INSERT INTO roadmap_statuses (label, division, position) VALUES
    ('specified', 'backlog', 0),
    ('coded', 'active', 1),
    ('reviewed', 'active', 2),
    ('released', 'finished', 3);

INSERT INTO process_states (key, name, roadmap_status, note, outside, closed, position) VALUES
    ('written', 'written', 'specified', 'The intent is written and waiting to be picked up.', 0, 0, 0),
    ('coding', 'being coded', 'coded', 'ordos is running the workflow for this intent.', 0, 0, 1),
    ('review', 'waiting for review', 'reviewed', 'A proof was recorded and is waiting to be read.', 0, 0, 2),
    ('released', 'released', 'released', 'The work is finished.', 0, 1, 3),
    ('parked', 'parked', 'specified', 'Set aside, outside the ordinary sequence.', 1, 0, 4);

CREATE TABLE outgoing_keys (
 id TEXT PRIMARY KEY,
 account TEXT NOT NULL,
 public_key TEXT NOT NULL,
 ciphertext BLOB NOT NULL,
 active INTEGER NOT NULL DEFAULT 0,
 created TEXT NOT NULL
);
CREATE UNIQUE INDEX outgoing_active_key ON outgoing_keys(active) WHERE active = 1;
