-- Lets a planned recipe have no date: its day is then 'anytime'. SQLite
-- can't change a CHECK, so the table is copied into a new one.
CREATE TABLE meal_plan_new (
    id           INTEGER PRIMARY KEY,
    household_id INTEGER NOT NULL REFERENCES households (id) ON DELETE CASCADE,
    day          TEXT NOT NULL CHECK (day = 'anytime' OR day GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
    position     INTEGER NOT NULL,
    recipe_id    INTEGER NOT NULL,
    scale        REAL NOT NULL DEFAULT 1 CHECK (scale >= 0.25 AND scale <= 12),
    created_at   TEXT NOT NULL,
    FOREIGN KEY (household_id, recipe_id) REFERENCES recipes (household_id, id) ON DELETE CASCADE
) STRICT;

INSERT INTO meal_plan_new (id, household_id, day, position, recipe_id, scale, created_at)
SELECT id, household_id, day, position, recipe_id, scale, created_at FROM meal_plan;

DROP TABLE meal_plan;
ALTER TABLE meal_plan_new RENAME TO meal_plan;

CREATE INDEX meal_plan_household_day ON meal_plan (household_id, day, position);
CREATE INDEX meal_plan_recipe ON meal_plan (household_id, recipe_id);
