-- Ticks on grocery lists, shared by everyone in the household so two
-- people can shop from the same list. A list is "plan:<first day>" for
-- the meal board's week or "recipe:<id>" for one recipe; an item is the
-- ingredient's folded name.
CREATE TABLE grocery_checks (
    household_id INTEGER NOT NULL REFERENCES households (id) ON DELETE CASCADE,
    list_key     TEXT NOT NULL,
    item_key     TEXT NOT NULL,
    checked_at   TEXT NOT NULL,
    PRIMARY KEY (household_id, list_key, item_key)
) STRICT, WITHOUT ROWID;
