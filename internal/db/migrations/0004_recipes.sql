-- Recipes and their ingredient and step lines. Every row carries the
-- household id, and child rows must belong to the same household as their
-- recipe (enforced by the composite foreign keys).
CREATE TABLE recipes (
    id                INTEGER PRIMARY KEY,
    household_id      INTEGER NOT NULL REFERENCES households (id) ON DELETE CASCADE,
    import_file_id    INTEGER UNIQUE REFERENCES import_files (id) ON DELETE SET NULL,
    title             TEXT NOT NULL,
    servings          TEXT NOT NULL DEFAULT '',
    source_url        TEXT NOT NULL DEFAULT '',
    -- How the recipe was read: pdf_text (no AI), ai_text or ai_vision.
    method            TEXT NOT NULL,
    -- Filled only when AI was used, for the AI badge and usage totals.
    ai_model          TEXT,
    ai_input_tokens   INTEGER,
    ai_output_tokens  INTEGER,
    ai_pages          INTEGER,
    created_at        TEXT NOT NULL,
    updated_at        TEXT NOT NULL,
    UNIQUE (household_id, id)
) STRICT;

CREATE INDEX recipes_household ON recipes (household_id, title);

CREATE TABLE recipe_ingredients (
    id           INTEGER PRIMARY KEY,
    household_id INTEGER NOT NULL,
    recipe_id    INTEGER NOT NULL,
    position     INTEGER NOT NULL,
    text         TEXT NOT NULL,
    FOREIGN KEY (household_id, recipe_id) REFERENCES recipes (household_id, id) ON DELETE CASCADE,
    UNIQUE (recipe_id, position)
) STRICT;

CREATE TABLE recipe_steps (
    id           INTEGER PRIMARY KEY,
    household_id INTEGER NOT NULL,
    recipe_id    INTEGER NOT NULL,
    position     INTEGER NOT NULL,
    text         TEXT NOT NULL,
    FOREIGN KEY (household_id, recipe_id) REFERENCES recipes (household_id, id) ON DELETE CASCADE,
    UNIQUE (recipe_id, position)
) STRICT;
