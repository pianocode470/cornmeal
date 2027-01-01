-- 1 once a person has changed a recipe's servings, source, ingredients or
-- steps, for the "Edited" tag. A new name isn't counted here, because
-- original_title already tells, and goes away when the name is put back.
ALTER TABLE recipes ADD COLUMN edited INTEGER NOT NULL DEFAULT 0;

-- Until now an edit left the same trace as a star rating: a later
-- updated_at. Without a rating it was almost surely an edit. With one there
-- is no telling, so those stay unmarked until they are edited again.
UPDATE recipes SET edited = 1 WHERE updated_at <> created_at AND rating = 0 AND original_title = '';
