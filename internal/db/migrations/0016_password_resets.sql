-- The one-time code that lets someone at the computer or NAS itself choose a
-- new household password. A household has at most one at a time, it works
-- once and for a few minutes, and only its SHA-256 hash is stored.
CREATE TABLE password_resets (
    household_id INTEGER PRIMARY KEY REFERENCES households (id) ON DELETE CASCADE,
    code_hash    BLOB NOT NULL,
    expires_at   TEXT NOT NULL
) STRICT;
