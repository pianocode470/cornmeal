-- One row describing this installation. This is install-wide, not household
-- data, so it is the one kind of table without a household_id.
CREATE TABLE installation (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    install_id TEXT NOT NULL,
    created_at TEXT NOT NULL
) STRICT;
