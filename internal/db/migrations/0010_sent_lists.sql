-- The grocery list last sent from one device (usually a computer) for a
-- phone to pick up into store mode. One per household: sending again
-- replaces it. AUTOINCREMENT because a phone remembers the ids it has
-- seen, so an id must never be used twice.
CREATE TABLE sent_lists (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    household_id INTEGER NOT NULL UNIQUE REFERENCES households (id) ON DELETE CASCADE,
    title        TEXT NOT NULL,
    -- The items as they were when sent, as JSON. The phone gets a copy
    -- that stands on its own, so later plan changes don't alter it.
    items        TEXT NOT NULL,
    sent_from    TEXT NOT NULL,
    sent_at      TEXT NOT NULL,
    -- The device that saved it, NULL while it waits.
    saved_on     TEXT
) STRICT;
