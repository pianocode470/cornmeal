-- The import code or Claude key a household pasted into Settings. It is
-- encrypted with the key in <data>/secret.key, which is not in the
-- database, so a copy or backup of the database alone doesn't reveal it.
CREATE TABLE claude_connections (
    household_id INTEGER PRIMARY KEY REFERENCES households (id) ON DELETE CASCADE,
    sealed       BLOB NOT NULL,
    created_at   TEXT NOT NULL
) STRICT;
