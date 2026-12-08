-- An intent references a process state by key. The foreign key is what refuses
-- removing a state work is still in, inside the transaction that removes it;
-- renaming a state changes its name and leaves these references alone.
CREATE TABLE intents (
    id TEXT PRIMARY KEY,
    archived INTEGER NOT NULL DEFAULT 0 CHECK (archived IN (0, 1)),
    title TEXT NOT NULL,
    want TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL REFERENCES process_states(key),
    short TEXT NOT NULL DEFAULT '',
    -- The written intent. These are read and written whole, and nothing is
    -- queried inside them, so they are stored as the documents they are.
    document TEXT NOT NULL DEFAULT '[]',
    points TEXT NOT NULL DEFAULT '[]',
    facts TEXT NOT NULL DEFAULT '[]',
    written_by TEXT NOT NULL DEFAULT '',
    published TEXT,
    -- position orders the roadmap. It is not unique: two intents sharing a
    -- position are ordered by identifier, which keeps a reordering from having
    -- to rewrite the whole list to stay consistent.
    position INTEGER NOT NULL,
    created TEXT NOT NULL,
    updated TEXT NOT NULL,
    moved TEXT NOT NULL
);

CREATE INDEX intents_position ON intents(position, id);
CREATE INDEX intents_state ON intents(state);
CREATE INDEX intents_updated ON intents(updated);

-- What an intent comes after. Both directions are read from this one table.
CREATE TABLE intent_dependencies (
    intent TEXT NOT NULL REFERENCES intents(id) ON DELETE CASCADE,
    depends_on TEXT NOT NULL REFERENCES intents(id) ON DELETE CASCADE,
    created TEXT NOT NULL,
    PRIMARY KEY (intent, depends_on),
    -- An intent that comes after itself would be a dependency nothing can
    -- satisfy, so the table refuses it rather than the screens hiding it.
    CHECK (intent <> depends_on)
);

CREATE INDEX intent_dependencies_depends_on ON intent_dependencies(depends_on);

-- What ordos reported about a run of its own. The board stores it and links out.
CREATE TABLE runs (
    id TEXT PRIMARY KEY,
    intent TEXT NOT NULL REFERENCES intents(id) ON DELETE CASCADE,
    workflow TEXT NOT NULL DEFAULT '',
    url TEXT NOT NULL DEFAULT '',
    branch TEXT NOT NULL DEFAULT '',
    request TEXT NOT NULL DEFAULT '',
    progress TEXT,
    steps TEXT NOT NULL DEFAULT '[]',
    reported TEXT NOT NULL
);

CREATE INDEX runs_intent ON runs(intent, reported);

-- When the priority order last changed. A reorder changes where intents sit
-- relative to each other rather than anything about one of them, so it is
-- recorded here instead of touching every intent it moved past.
CREATE TABLE roadmap_order (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    updated TEXT NOT NULL
);

INSERT INTO roadmap_order (id, updated) VALUES (1, '1970-01-01T00:00:00.000000000Z');
