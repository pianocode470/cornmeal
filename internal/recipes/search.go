package recipes

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// fold makes text easy to match: lower case, accents removed (so "creme"
// finds "crème") and spaces collapsed.
func fold(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, err := transform.String(t, s)
	if err != nil {
		out = s
	}
	return strings.Join(strings.Fields(strings.ToLower(out)), " ")
}

// searchText is everything a person might remember about a recipe: its
// name, the name from the PDF, ingredients and steps.
func searchText(r Recipe) string {
	parts := append([]string{r.Title, r.OriginalTitle}, r.Ingredients...)
	parts = append(parts, r.Steps...)
	return fold(strings.Join(parts, "\n"))
}

// maxSearchWords keeps a pasted paragraph from becoming a huge query.
const maxSearchWords = 8

// searchWords splits a query into folded words.
func searchWords(q string) []string {
	words := strings.Fields(fold(q))
	if len(words) > maxSearchWords {
		words = words[:maxSearchWords]
	}
	return words
}

// likeEscape escapes LIKE's wildcards so a typed % or _ matches itself.
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// reindex refreshes one recipe's search text from what is stored.
func (s *Store) reindex(ctx context.Context, household, id int64) error {
	r, err := s.Get(ctx, household, id)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE recipes SET search_text = ? WHERE household_id = ? AND id = ?`,
		searchText(r), household, id)
	return err
}

// IndexMissing fills the search text of recipes saved before search
// existed. It runs once at startup and is quick when there is nothing to do.
func (s *Store) IndexMissing(ctx context.Context) (int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT household_id, id FROM recipes WHERE search_text = '' AND deleted_at = ''`)
	if err != nil {
		return 0, err
	}
	type key struct{ household, id int64 }
	var todo []key
	for rows.Next() {
		var k key
		if err := rows.Scan(&k.household, &k.id); err != nil {
			rows.Close()
			return 0, err
		}
		todo = append(todo, k)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, k := range todo {
		if err := s.reindex(ctx, k.household, k.id); err != nil {
			return 0, err
		}
	}
	return len(todo), nil
}

// ErrBadRating means a rating outside 0 to 5 stars.
var ErrBadRating = errors.New("rating must be 0 to 5 stars")

// Rate sets a recipe's star rating; 0 clears it.
func (s *Store) Rate(ctx context.Context, household, id int64, stars int) error {
	if stars < 0 || stars > 5 {
		return ErrBadRating
	}
	res, err := s.db.ExecContext(ctx, `UPDATE recipes SET rating = ?, updated_at = ? WHERE household_id = ? AND id = ? AND deleted_at = ''`,
		stars, s.now().UTC().Format(time.RFC3339), household, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
