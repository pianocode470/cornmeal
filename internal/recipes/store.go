// Package recipes stores recipes. Every method takes the household id, so
// one household can never read or change another's recipes.
package recipes

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"
)

// How a recipe was read. Every method that starts with ai_ gets the AI
// badge; ai_text and ai_vision are from versions that used Claude.
const (
	MethodPDFText = "pdf_text"
	MethodAIPage  = "ai_page" // from a recipe page the person's own AI made
)

// UsedAI is SQL for whether an AI had a hand in a recipe, in a query that has
// the recipes table as r.
const UsedAI = `r.method LIKE 'ai\_%' ESCAPE '\'`

// Errors returned by the store.
var (
	ErrNotFound      = errors.New("recipe not found")
	ErrAlreadySaved  = errors.New("a recipe from this file already exists")
	ErrInvalidRecipe = errors.New("a recipe needs a title, ingredients and steps")
)

// Recipe is a stored recipe.
type Recipe struct {
	ID           int64  `json:"id"`
	ImportFileID int64  `json:"-"`
	Title        string `json:"title"`
	// OriginalTitle is the title read from the PDF, set only once the
	// recipe has been renamed.
	OriginalTitle string    `json:"original_title,omitempty"`
	Rating        int       `json:"rating"` // 1-5 stars, 0 when not rated
	Servings      string    `json:"servings"`
	SourceURL     string    `json:"source_url"`
	Method        string    `json:"-"`
	ReaderVersion int       `json:"-"`      // of the PDF reader that read the recipe
	AI            bool      `json:"ai"`     // an AI had a hand in it; not used by Create
	Edited        bool      `json:"edited"` // a person changed or renamed it; not used by Create
	Ingredients   []string  `json:"ingredients"`
	Steps         []string  `json:"steps"`
	Photo         string    `json:"photo,omitempty"` // names the photo to show
	CreatedAt     time.Time `json:"created_at"`
}

// PhotoColumn is SQL for the name of the photo a recipe shows, or ” for none,
// in a query that has the recipes table as r. Package photos keeps the table.
const PhotoColumn = `COALESCE((SELECT CASE ph.showing WHEN 'own' THEN ph.own_file WHEN 'pdf' THEN ph.pdf_file ELSE '' END
	FROM recipe_photos ph WHERE ph.household_id = r.household_id AND ph.recipe_id = r.id), '')`

// Store reads and writes recipes. Recipes in the trash (see package trash)
// are left out everywhere, as if they didn't exist.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// NewStore returns a Store using db.
func NewStore(db *sql.DB) *Store {
	return &Store{db: db, now: time.Now}
}

// Create saves a recipe with its ingredients and steps in one transaction.
// A file can produce only one recipe: a second Create for the same
// ImportFileID returns ErrAlreadySaved.
func (s *Store) Create(ctx context.Context, household int64, r Recipe) (int64, error) {
	if strings.TrimSpace(r.Title) == "" || len(r.Ingredients) == 0 || len(r.Steps) == 0 {
		return 0, ErrInvalidRecipe
	}
	var fileID any
	if r.ImportFileID != 0 {
		fileID = r.ImportFileID
	}
	stamp := s.now().UTC().Format(time.RFC3339)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO recipes
		(id, household_id, import_file_id, title, servings, source_url, method, search_text, reader_version, created_at, updated_at)
		VALUES ((SELECT MAX(last_recipe_id, (SELECT COALESCE(MAX(id), 0) FROM recipes)) + 1 FROM installation), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (import_file_id) DO NOTHING`,
		household, fileID, r.Title, r.Servings, r.SourceURL, r.Method, searchText(r), r.ReaderVersion, stamp, stamp)
	if err != nil {
		return 0, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, ErrAlreadySaved
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	for table, lines := range map[string][]string{"recipe_ingredients": r.Ingredients, "recipe_steps": r.Steps} {
		for i, text := range lines {
			if _, err := tx.ExecContext(ctx, `INSERT INTO `+table+` (household_id, recipe_id, position, text) VALUES (?, ?, ?, ?)`,
				household, id, i, text); err != nil {
				return 0, err
			}
		}
	}
	return id, tx.Commit()
}

// Get returns one recipe with its ingredients and steps.
func (s *Store) Get(ctx context.Context, household, id int64) (Recipe, error) {
	var r Recipe
	var fileID sql.NullInt64
	var created string
	err := s.db.QueryRowContext(ctx, `SELECT id, import_file_id, title, original_title, servings, source_url, method,
		`+UsedAI+`, edited = 1 OR original_title <> '', rating, created_at, `+PhotoColumn+`
		FROM recipes r WHERE household_id = ? AND id = ? AND deleted_at = ''`, household, id).
		Scan(&r.ID, &fileID, &r.Title, &r.OriginalTitle, &r.Servings, &r.SourceURL, &r.Method, &r.AI, &r.Edited, &r.Rating, &created, &r.Photo)
	if errors.Is(err, sql.ErrNoRows) {
		return Recipe{}, ErrNotFound
	}
	if err != nil {
		return Recipe{}, err
	}
	r.ImportFileID = fileID.Int64
	r.CreatedAt, _ = time.Parse(time.RFC3339, created)
	if r.Ingredients, err = lines(ctx, s.db, "recipe_ingredients", household, id); err != nil {
		return Recipe{}, err
	}
	if r.Steps, err = lines(ctx, s.db, "recipe_steps", household, id); err != nil {
		return Recipe{}, err
	}
	return r, nil
}

// Rename gives a recipe a custom title. The first rename keeps the title
// from the PDF in original_title. An empty title goes back to the original.
func (s *Store) Rename(ctx context.Context, household, id int64, title string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE recipes SET
		original_title = CASE WHEN original_title = '' THEN title ELSE original_title END,
		title = CASE WHEN ? = '' THEN CASE WHEN original_title = '' THEN title ELSE original_title END ELSE ? END,
		updated_at = ?
		WHERE household_id = ? AND id = ? AND deleted_at = ''`,
		title, title, s.now().UTC().Format(time.RFC3339), household, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	// Back to the original name: forget that it was ever renamed.
	if _, err = s.db.ExecContext(ctx, `UPDATE recipes SET original_title = '' WHERE household_id = ? AND id = ? AND title = original_title`, household, id); err != nil {
		return err
	}
	return s.reindex(ctx, household, id)
}

// ByImportFile returns the id of the recipe read from an import file.
func (s *Store) ByImportFile(ctx context.Context, household, fileID int64) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT id FROM recipes WHERE household_id = ? AND import_file_id = ? AND deleted_at = ''`,
		household, fileID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

// Summary is a recipe as shown in a list.
type Summary struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	Servings  string    `json:"servings"`
	AI        bool      `json:"ai"`
	Rating    int       `json:"rating"`
	Photo     string    `json:"photo,omitempty"` // names the photo to show
	CreatedAt time.Time `json:"created_at"`
}

// Ways to sort a recipe list.
const (
	SortNewest = "newest"
	SortRating = "rating" // best rated first, unrated last
	SortName   = "name"
)

// ListOptions narrows and orders a recipe list.
type ListOptions struct {
	// Query matches recipes containing every word, anywhere in the name,
	// the PDF's name, ingredients or steps. Parts of words match too.
	Query string
	Sort  string
}

// Count returns how many recipes the household has, not counting the trash.
func (s *Store) Count(ctx context.Context, household int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM recipes WHERE household_id = ? AND deleted_at = ''`, household).Scan(&n)
	return n, err
}

// List returns the household's recipes, newest first unless asked
// otherwise.
func (s *Store) List(ctx context.Context, household int64, opt ListOptions) ([]Summary, error) {
	where := []string{"household_id = ?", "deleted_at = ''"}
	args := []any{household}
	for _, w := range searchWords(opt.Query) {
		where = append(where, `search_text LIKE ? ESCAPE '\'`)
		args = append(args, "%"+likeEscape(w)+"%")
	}
	// Fixed strings only; the sort never comes from the request as SQL.
	order := "id DESC"
	switch opt.Sort {
	case SortRating:
		order = "rating DESC, id DESC"
	case SortName:
		order = "title COLLATE NOCASE, id DESC"
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, title, servings, `+UsedAI+`, rating, created_at, `+PhotoColumn+`
		FROM recipes r WHERE `+strings.Join(where, " AND ")+` ORDER BY `+order, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Summary{}
	for rows.Next() {
		var r Summary
		var created string
		if err := rows.Scan(&r.ID, &r.Title, &r.Servings, &r.AI, &r.Rating, &created, &r.Photo); err != nil {
			return nil, err
		}
		r.CreatedAt, _ = time.Parse(time.RFC3339, created)
		out = append(out, r)
	}
	return out, rows.Err()
}

// querier is a database or a transaction.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// lines reads a recipe's ingredient or step lines in order. table is one
// of two fixed names, never user input.
func lines(ctx context.Context, q querier, table string, household, id int64) ([]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT text FROM `+table+`
		WHERE household_id = ? AND recipe_id = ? ORDER BY position`, household, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Edit is what a person can change about a recipe.
type Edit struct {
	Title       string
	Servings    string
	SourceURL   string
	Ingredients []string
	Steps       []string
}

// Update saves a person's changes to a recipe. A new title is handled
// like Rename, so the PDF's own title is kept. The AI badge stays: AI
// still helped, even if the recipe was corrected by hand afterwards. Saving
// without changing anything doesn't mark the recipe as edited.
func (s *Store) Update(ctx context.Context, household, id int64, e Edit) error {
	if strings.TrimSpace(e.Title) == "" || len(e.Ingredients) == 0 || len(e.Steps) == 0 {
		return ErrInvalidRecipe
	}
	stamp := s.now().UTC().Format(time.RFC3339)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// The lines are compared before they are replaced, but after the first
	// write, so no other change can slip in between.
	res, err := tx.ExecContext(ctx, `UPDATE recipes SET
		original_title = CASE WHEN original_title = '' AND title <> ? THEN title ELSE original_title END,
		edited = edited = 1 OR trim(servings) <> ? OR trim(source_url) <> ?,
		title = ?, servings = ?, source_url = ?, updated_at = ?
		WHERE household_id = ? AND id = ? AND deleted_at = ''`,
		e.Title, e.Servings, e.SourceURL, e.Title, e.Servings, e.SourceURL, stamp, household, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	// Renamed back to the PDF's own title: forget the rename.
	if _, err := tx.ExecContext(ctx, `UPDATE recipes SET original_title = '' WHERE household_id = ? AND id = ? AND title = original_title`, household, id); err != nil {
		return err
	}
	for table, now := range map[string][]string{"recipe_ingredients": e.Ingredients, "recipe_steps": e.Steps} {
		before, err := lines(ctx, tx, table, household, id)
		if err != nil {
			return err
		}
		if sameLines(before, now) {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE recipes SET edited = 1 WHERE household_id = ? AND id = ?`, household, id); err != nil {
			return err
		}
	}
	if err := replaceLines(ctx, tx, household, id, e.Ingredients, e.Steps); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return s.reindex(ctx, household, id)
}

// sameLines compares lines the way the edit form sends them back: spaces
// around a line and blank lines are not a person's change.
func sameLines(a, b []string) bool {
	tidy := func(in []string) []string {
		var out []string
		for _, l := range strings.Split(strings.Join(in, "\n"), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				out = append(out, l)
			}
		}
		return out
	}
	return slices.Equal(tidy(a), tidy(b))
}

func replaceLines(ctx context.Context, tx *sql.Tx, household, id int64, ingredients, steps []string) error {
	for table, lines := range map[string][]string{"recipe_ingredients": ingredients, "recipe_steps": steps} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE household_id = ? AND recipe_id = ?`, household, id); err != nil {
			return err
		}
		for i, text := range lines {
			if _, err := tx.ExecContext(ctx, `INSERT INTO `+table+` (household_id, recipe_id, position, text) VALUES (?, ?, ?, ?)`,
				household, id, i, text); err != nil {
				return err
			}
		}
	}
	return nil
}
