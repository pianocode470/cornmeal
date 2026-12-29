-- Which version of the free PDF reader read a recipe. When the reader gets
-- better, recipes read by an older one are read again from the app's own
-- copy of the PDF. 0 means before this was recorded.
ALTER TABLE recipes ADD COLUMN reader_version INTEGER NOT NULL DEFAULT 0;
