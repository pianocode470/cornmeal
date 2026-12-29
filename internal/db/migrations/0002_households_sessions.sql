-- A household is everyone who shares one recipe library. For now each
-- install has one household with one shared password; the household_id on
-- every other table keeps the door open for more later.
CREATE TABLE households (
    id            INTEGER PRIMARY KEY,
    name          TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    created_at    TEXT NOT NULL
) STRICT;

-- One row per signed-in device. The cookie holds a random token; only its
-- SHA-256 hash is stored, so a copy of the database cannot be used to sign in.
-- id is a separate random value shown in the "Signed-in devices" list.
CREATE TABLE sessions (
    id           TEXT PRIMARY KEY,
    household_id INTEGER NOT NULL REFERENCES households (id) ON DELETE CASCADE,
    token_hash   BLOB NOT NULL UNIQUE,
    device_name  TEXT NOT NULL,
    created_at   TEXT NOT NULL,
    last_seen_at TEXT NOT NULL
) STRICT;

CREATE INDEX sessions_household ON sessions (household_id);
