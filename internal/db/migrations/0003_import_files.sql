-- One row per distinct file dropped into the recipes folder, keyed by its
-- SHA-256 fingerprint within the household. The fingerprint is what keeps a
-- file from being imported (and sent to Claude) more than once, even when it
-- is renamed or dropped again.
--
-- status and kind are checked in Go rather than with CHECK constraints, so
-- new values do not need a table rebuild.
CREATE TABLE import_files (
    id            INTEGER PRIMARY KEY,
    household_id  INTEGER NOT NULL REFERENCES households (id) ON DELETE CASCADE,
    sha256        BLOB NOT NULL,
    original_name TEXT NOT NULL,   -- path inside the recipes folder, for display
    kind          TEXT NOT NULL,   -- pdf, jpeg or png, from the file's magic bytes
    size_bytes    INTEGER NOT NULL,
    pages         INTEGER NOT NULL,
    stored_name   TEXT,            -- random name of our copy in <data>/imports; NULL when rejected
    status        TEXT NOT NULL,   -- waiting or rejected
    reason        TEXT,            -- plain-language reason when rejected
    created_at    TEXT NOT NULL,
    UNIQUE (household_id, sha256)
) STRICT;

CREATE INDEX import_files_household_status ON import_files (household_id, status);
