-- People can rename a recipe in the app. The title read from the PDF is
-- kept here the first time it is renamed, so it can still be shown and
-- restored. Empty means the recipe has never been renamed.
ALTER TABLE recipes ADD COLUMN original_title TEXT NOT NULL DEFAULT '';
