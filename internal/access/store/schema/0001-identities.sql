CREATE TABLE identities (
    id TEXT PRIMARY KEY,
    kind TEXT NOT NULL CHECK (kind IN ('user', 'service')),
    roles TEXT NOT NULL, -- JSON array of role names; may be empty
    name TEXT NOT NULL DEFAULT '',
    enabled INTEGER NOT NULL DEFAULT 1,
    -- A bcrypt hash for a person, and nothing for a service account: a program
    -- authenticates with a key it signs with, never with a shared secret.
    password BLOB,
    created TEXT NOT NULL,
    password_changed TEXT
);

CREATE TABLE service_keys (
    account_id TEXT NOT NULL REFERENCES identities(id) ON DELETE CASCADE,
    key_id TEXT NOT NULL,
    public_key BLOB NOT NULL,
    created TEXT NOT NULL,
    PRIMARY KEY (account_id, key_id)
);

-- One table for both credentials: a browser session and a service account's
-- access token are the same thing, a revocable secret with an owner and an
-- expiry. Only a browser session carries a CSRF hash, and only an access token
-- names the key that issued it, so revoking that key revokes the token with it.
CREATE TABLE sessions (
    id TEXT PRIMARY KEY,
    account_id TEXT NOT NULL REFERENCES identities(id) ON DELETE CASCADE,
    key_id TEXT,
    token_hash BLOB NOT NULL UNIQUE,
    csrf_hash BLOB,
    created TEXT NOT NULL,
    expires TEXT NOT NULL
);

CREATE INDEX sessions_account ON sessions(account_id);
CREATE INDEX sessions_expiry ON sessions(expires);

-- An admitted assertion is remembered until it expires, so one signature buys
-- one token. Rows past their expiry are removed by the next exchange.
CREATE TABLE assertions (
    account_id TEXT NOT NULL REFERENCES identities(id) ON DELETE CASCADE,
    assertion_id TEXT NOT NULL,
    expires TEXT NOT NULL,
    PRIMARY KEY (account_id, assertion_id)
);

CREATE INDEX assertions_expiry ON assertions(expires);

CREATE TABLE identity_initialization (initialized INTEGER PRIMARY KEY CHECK (initialized = 1));

-- A custom role's permissions. Its name must not collide with a builtin name
-- (reader/editor/admin/integration), checked in code, not by this schema.
CREATE TABLE auth_custom_roles (
    name TEXT PRIMARY KEY,
    permissions TEXT NOT NULL, -- JSON array of permission names
    created TEXT NOT NULL,
    updated TEXT NOT NULL
);

-- A trusted external token issuer. issuer is unique so an incoming token's
-- unverified iss alone resolves which federation to verify it against.
CREATE TABLE auth_federations (
    id TEXT PRIMARY KEY,
    name TEXT,                        -- optional display name; NULL/empty renders as id
    issuer TEXT NOT NULL UNIQUE,
    discovery_url TEXT,               -- NULL = issuer + /.well-known/openid-configuration
    audiences TEXT NOT NULL,          -- JSON array; token aud must intersect
    ca_bundle TEXT,                   -- optional extra trusted PEM CA(s); NULL = system roots only.
                                       -- TLS verification is always performed; this only widens
                                       -- the trust root for a legitimately private issuer.
    attribute_mapping TEXT NOT NULL,  -- JSON: {"attributes":[...], "subject":{"claims":[...]}}
    enabled INTEGER NOT NULL DEFAULT 1,
    created TEXT NOT NULL,
    updated TEXT NOT NULL
);

-- One row grants a set of roles to every federated caller whose resolved
-- attributes satisfy this grant's predicates (a subset match, see
-- internal/federation). predicates = '[]' matches every identity in the
-- federation.
CREATE TABLE auth_federation_grants (
    id TEXT PRIMARY KEY,
    federation_id TEXT NOT NULL REFERENCES auth_federations(id) ON DELETE CASCADE,
    predicates TEXT NOT NULL, -- JSON array of {"attribute":"...","value":"..."}, canonical sorted
    roles TEXT NOT NULL,      -- JSON array of role names (builtin or custom)
    created TEXT NOT NULL,
    created_by TEXT NOT NULL
);

CREATE UNIQUE INDEX auth_federation_grants_unique ON auth_federation_grants(federation_id, predicates);
CREATE INDEX auth_federation_grants_federation ON auth_federation_grants(federation_id);
