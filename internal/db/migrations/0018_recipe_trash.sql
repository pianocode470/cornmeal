-- When a recipe was put in the trash, or '' when it isn't there. A recipe in
-- the trash stays whole, so it can be put back, until it is deleted for good.
ALTER TABLE recipes ADD COLUMN deleted_at TEXT NOT NULL DEFAULT '';

CREATE INDEX recipes_trash ON recipes (deleted_at) WHERE deleted_at <> '';

-- The highest recipe id ever deleted for good. SQLite would hand it out
-- again, and a phone that still has the old recipe open would then change
-- the new one.
ALTER TABLE installation ADD COLUMN last_recipe_id INTEGER NOT NULL DEFAULT 0;
