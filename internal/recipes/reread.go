package recipes

import (
	"context"
	"regexp"
)

// Outdated returns the household's recipes that were read by a reader older
// than version. Only ID and ImportFileID are filled in. One in the trash
// waits until it is put back.
func (s *Store) Outdated(ctx context.Context, household int64, version int) ([]Recipe, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, COALESCE(import_file_id, 0) FROM recipes
		WHERE household_id = ? AND method IN (?, ?) AND reader_version < ? AND deleted_at = '' ORDER BY id`, household, MethodPDFText, MethodAIPage, version)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Recipe
	for rows.Next() {
		var r Recipe
		if err := rows.Scan(&r.ID, &r.ImportFileID); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// MarkReread records that a recipe needs no more reading by this version.
func (s *Store) MarkReread(ctx context.Context, household, id int64, version int) error {
	_, err := s.db.ExecContext(ctx, `UPDATE recipes SET reader_version = ? WHERE household_id = ? AND id = ?`,
		version, household, id)
	return err
}

// printHeader matches the date line a browser prints above a page, which
// older readers took for the title.
var printHeader = regexp.MustCompile(`^\d{1,4}[/.-]\d{1,2}[/.-]\d{1,4},? +\d{1,2}[:.]?\d{2}`)

// Reread replaces what an older reader made of a PDF with a better reading,
// without undoing anything a person did. It reports whether it changed the
// recipe.
//
// A recipe nobody has touched is replaced whole. One that was changed in any
// way (even just rated, which looks the same here) keeps its servings,
// ingredients and steps. There, only a title that is plainly a print header
// and a missing source are fixed. A name a person chose is always kept.
func (s *Store) Reread(ctx context.Context, household, id int64, r Recipe) (bool, error) {
	old, err := s.Get(ctx, household, id)
	if err != nil {
		return false, err
	}
	var untouched bool
	if err := s.db.QueryRowContext(ctx, `SELECT updated_at = created_at FROM recipes WHERE household_id = ? AND id = ?`,
		household, id).Scan(&untouched); err != nil {
		return false, err
	}

	title, original, source, servings := old.Title, old.OriginalTitle, old.SourceURL, old.Servings
	if untouched || (original == "" && printHeader.MatchString(title)) {
		title = r.Title
	}
	if printHeader.MatchString(original) {
		original = r.Title
	}
	if original == title {
		original = "" // named by hand what the better reading says
	}
	if untouched || source == "" {
		source = r.SourceURL
	}
	if untouched {
		servings = r.Servings
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	// The times stay as they are, since no person changed anything. Matching
	// updated_at means a change made just now is never overwritten.
	res, err := tx.ExecContext(ctx, `UPDATE recipes SET title = ?, original_title = ?, source_url = ?, servings = ?, reader_version = ?
		WHERE household_id = ? AND id = ? AND title = ? AND (? = 0 OR updated_at = created_at)`,
		title, original, source, servings, r.ReaderVersion, household, id, old.Title, untouched)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil // changed meanwhile; the next scan looks again
	}
	if untouched {
		if err := replaceLines(ctx, tx, household, id, r.Ingredients, r.Steps); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, s.reindex(ctx, household, id)
}
