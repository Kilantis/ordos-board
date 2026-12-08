-- A brainstorm: a conversation that belongs to no intent.
CREATE TABLE topics (
    id TEXT PRIMARY KEY,
    title TEXT NOT NULL,
    archived INTEGER NOT NULL DEFAULT 0,
    created TEXT NOT NULL,
    updated TEXT NOT NULL
);

CREATE INDEX topics_updated ON topics(updated);

-- A file somebody attached. The bytes are in the object store under a key the
-- board chose; a caller's filename is a name shown on screen, never a path.
CREATE TABLE files (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    size INTEGER NOT NULL,
    media_type TEXT NOT NULL DEFAULT '',
    object_key TEXT NOT NULL,
    owner TEXT NOT NULL,
    created TEXT NOT NULL
);

CREATE INDEX files_created ON files(created);

-- One comment. The thread is an intent or a topic; a comment written from a
-- proof hangs on that proof's intent and records which proof it came from, so
-- both pages show one conversation.
--
-- The thread is not a foreign key to either table: the two parents live in
-- different schemas, and a conversation about work that was deleted is removed
-- by the operation that deletes it rather than by a constraint that could only
-- point at one of them.
CREATE TABLE comments (
    id TEXT PRIMARY KEY,
    thread_about TEXT NOT NULL CHECK (thread_about IN ('intent', 'topic')),
    thread_id TEXT NOT NULL,
    author TEXT NOT NULL,
    author_name TEXT NOT NULL DEFAULT '',
    author_kind TEXT NOT NULL DEFAULT 'user',
    text TEXT NOT NULL,
    context TEXT NOT NULL DEFAULT '',
    step TEXT NOT NULL DEFAULT '',
    note TEXT NOT NULL DEFAULT '',
    at TEXT NOT NULL,
    edited TEXT,
    -- What a retried creation is recognized by, so a repeat writes one comment.
    request_hash BLOB NOT NULL DEFAULT X'',
    idempotency TEXT UNIQUE
);

CREATE INDEX comments_thread ON comments(thread_about, thread_id, at, id);

CREATE TABLE comment_files (
    comment TEXT NOT NULL REFERENCES comments(id) ON DELETE CASCADE,
    file TEXT NOT NULL REFERENCES files(id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    PRIMARY KEY (comment, file)
);

-- How far somebody has read a conversation. Reading is somebody saying they
-- have read it; opening the page does not move this.
CREATE TABLE thread_reading (
    account TEXT NOT NULL,
    thread_about TEXT NOT NULL,
    thread_id TEXT NOT NULL,
    -- Comments written at or before this moment are read. A timestamp rather
    -- than a comment identifier, so a comment inserted later still counts as
    -- unread even if it is written by somebody whose clock disagrees.
    read_through TEXT NOT NULL,
    at TEXT NOT NULL,
    PRIMARY KEY (account, thread_about, thread_id)
);
