-- One row per time Claude was asked to read a file, whether or not a
-- recipe came out of it, so AI usage can be shown and totalled later.
-- Only token counts are kept, never prices.
CREATE TABLE ai_extractions (
    id             INTEGER PRIMARY KEY,
    household_id   INTEGER NOT NULL REFERENCES households (id) ON DELETE CASCADE,
    import_file_id INTEGER REFERENCES import_files (id) ON DELETE SET NULL,
    model          TEXT NOT NULL,
    method         TEXT NOT NULL,     -- ai_text or ai_vision
    input_tokens   INTEGER NOT NULL,
    output_tokens  INTEGER NOT NULL,
    pages          INTEGER NOT NULL,
    outcome        TEXT NOT NULL,     -- recipe or failed
    created_at     TEXT NOT NULL
) STRICT;

CREATE INDEX ai_extractions_household ON ai_extractions (household_id, created_at);
