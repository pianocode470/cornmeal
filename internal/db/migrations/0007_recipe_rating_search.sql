-- Star ratings (0 means not rated yet) and a folded, lower-case copy of
-- each recipe's words for search. search_text is filled by the app, which
-- also fills it for older recipes at startup.
ALTER TABLE recipes ADD COLUMN rating INTEGER NOT NULL DEFAULT 0 CHECK (rating BETWEEN 0 AND 5);
ALTER TABLE recipes ADD COLUMN search_text TEXT NOT NULL DEFAULT '';

CREATE INDEX recipes_household_rating ON recipes (household_id, rating);
