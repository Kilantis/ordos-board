-- Disable legacy mappings and retain their grants for operator recovery.
UPDATE auth_federations SET enabled = 0;

DROP INDEX auth_federation_grants_unique;
DROP INDEX auth_federation_grants_federation;
ALTER TABLE auth_federation_grants RENAME TO auth_federation_grants_v1;

CREATE TABLE auth_federation_grants (
    id TEXT PRIMARY KEY,
    federation_id TEXT NOT NULL REFERENCES auth_federations(id) ON DELETE CASCADE,
    attribute TEXT NOT NULL, -- "subject", or a name the federation's mapping declares
    value TEXT NOT NULL,     -- what that attribute's template must render to
    roles TEXT NOT NULL,     -- JSON array of role names (builtin or custom)
    created TEXT NOT NULL,
    created_by TEXT NOT NULL
);

CREATE UNIQUE INDEX auth_federation_grants_unique ON auth_federation_grants(federation_id, attribute, value);
CREATE INDEX auth_federation_grants_federation ON auth_federation_grants(federation_id);
