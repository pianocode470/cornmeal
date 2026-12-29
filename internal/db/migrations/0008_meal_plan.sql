-- The meal board: which recipes are planned for which day, in order, and
-- how much of each to make. Removing a recipe removes it from the board.
CREATE TABLE meal_plan (
    id           INTEGER PRIMARY KEY,
    household_id INTEGER NOT NULL REFERENCES households (id) ON DELETE CASCADE,
    day          TEXT NOT NULL CHECK (day GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
    position     INTEGER NOT NULL,
    recipe_id    INTEGER NOT NULL,
    scale        REAL NOT NULL DEFAULT 1 CHECK (scale >= 0.25 AND scale <= 12),
    created_at   TEXT NOT NULL,
    FOREIGN KEY (household_id, recipe_id) REFERENCES recipes (household_id, id) ON DELETE CASCADE
) STRICT;

CREATE INDEX meal_plan_household_day ON meal_plan (household_id, day, position);
CREATE INDEX meal_plan_recipe ON meal_plan (household_id, recipe_id);
