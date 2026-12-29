-- The photo each recipe shows. The files are in the data folder; a name here
-- is random and has no ending. A person's own photo and the one from the PDF
-- are kept apart, so switching between them loses nothing.
CREATE TABLE recipe_photos (
    recipe_id      INTEGER PRIMARY KEY,
    household_id   INTEGER NOT NULL,
    own_file       TEXT NOT NULL DEFAULT '',
    pdf_file       TEXT NOT NULL DEFAULT '',
    showing        TEXT NOT NULL DEFAULT 'none' CHECK (showing IN ('none', 'own', 'pdf')),
    -- 1 once a person has picked, so the app never changes it on its own.
    chosen         INTEGER NOT NULL DEFAULT 0,
    -- Which version of the photo finder looked at the PDF.
    finder_version INTEGER NOT NULL DEFAULT 0,
    FOREIGN KEY (household_id, recipe_id) REFERENCES recipes (household_id, id) ON DELETE CASCADE
) STRICT;
