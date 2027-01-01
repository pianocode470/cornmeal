// Package trash deletes recipes: first into the trash, where they can be put
// back, and later for good. Every method takes the household id, so one
// household can never see or delete another's recipes. The PDFs in the recipes
// folder are never touched.
package trash

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/pianocode470/cornmeal/internal/grocery"
	"github.com/pianocode470/cornmeal/internal/importer"
	"github.com/pianocode470/cornmeal/internal/photos"
	"github.com/pianocode470/cornmeal/internal/recipes"
)

// KeepDays is how long a recipe stays in the trash before it is deleted for
// good.
const KeepDays = 30

const keep = KeepDays * 24 * time.Hour

// Item is a recipe in the trash.
type Item struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	Photo     string    `json:"photo,omitempty"` // names the photo to show
	DeletedAt time.Time `json:"deleted_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Store moves recipes in and out of the trash.
type Store struct {
	db      *sql.DB
	dataDir string
	log     *slog.Logger
	now     func() time.Time
}

// NewStore returns a Store for the database and the files in dataDir.
func NewStore(db *sql.DB, dataDir string, log *slog.Logger) *Store {
	return &Store{db: db, dataDir: dataDir, log: log, now: time.Now}
}

// Put moves a recipe to the trash. It keeps everything it has, including its
// places on the meal board, which only show again once it is put back.
func (s *Store) Put(ctx context.Context, household, id int64) error {
	return s.mark(ctx, `UPDATE recipes SET deleted_at = ? WHERE household_id = ? AND id = ? AND deleted_at = ''`,
		s.now().UTC().Format(time.RFC3339), household, id)
}

// Restore puts a recipe back where it was.
func (s *Store) Restore(ctx context.Context, household, id int64) error {
	return s.mark(ctx, `UPDATE recipes SET deleted_at = '' WHERE household_id = ? AND id = ? AND deleted_at <> ''`, household, id)
}

func (s *Store) mark(ctx context.Context, query string, args ...any) error {
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return recipes.ErrNotFound
	}
	return nil
}

// Count returns how many recipes are in the household's trash.
func (s *Store) Count(ctx context.Context, household int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM recipes WHERE household_id = ? AND deleted_at <> ''`, household).Scan(&n)
	return n, err
}

// List returns the household's trash, last deleted first.
func (s *Store) List(ctx context.Context, household int64) ([]Item, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, title, deleted_at, `+recipes.PhotoColumn+`
		FROM recipes r WHERE household_id = ? AND deleted_at <> '' ORDER BY deleted_at DESC, id DESC`, household)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		var it Item
		var deleted string
		if err := rows.Scan(&it.ID, &it.Title, &deleted, &it.Photo); err != nil {
			return nil, err
		}
		it.DeletedAt, _ = time.Parse(time.RFC3339, deleted)
		it.ExpiresAt = it.DeletedAt.Add(keep)
		out = append(out, it)
	}
	return out, rows.Err()
}

// Delete deletes a recipe in the trash for good. One that isn't in the trash
// is ErrNotFound, so nothing is ever lost in a single step.
func (s *Store) Delete(ctx context.Context, household, id int64) error {
	return s.delete(ctx, household, id, s.now())
}

// Expire deletes, in every household, what has been in the trash for
// KeepDays. It returns how many recipes that were.
func (s *Store) Expire(ctx context.Context) (int, error) {
	before := s.now().Add(-keep)
	rows, err := s.db.QueryContext(ctx, `SELECT household_id, id FROM recipes WHERE deleted_at <> '' AND deleted_at <= ?`,
		before.UTC().Format(time.RFC3339))
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	type key struct{ household, id int64 }
	var old []key
	for rows.Next() {
		var k key
		if err := rows.Scan(&k.household, &k.id); err != nil {
			return 0, err
		}
		old = append(old, k)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	n := 0
	for _, k := range old {
		err := s.delete(ctx, k.household, k.id, before)
		if errors.Is(err, recipes.ErrNotFound) {
			continue // put back just now
		}
		if err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// Run expires old trash until ctx ends: at startup, then every hour.
func (s *Store) Run(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if n, err := s.Expire(ctx); err != nil && ctx.Err() == nil {
			s.log.Error("could not empty old trash", "err", err)
		} else if n > 0 {
			s.log.Info("deleted recipes that were in the trash for a long time", "recipes", n, "days", KeepDays)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// delete removes a recipe that went into the trash at or before a time, with
// the app's own files of it. Its import file stays on record as deleted, so
// the PDF still in the recipes folder isn't imported again by itself.
func (s *Store) delete(ctx context.Context, household, id int64, before time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Writing first keeps everyone else from changing the recipe meanwhile.
	res, err := tx.ExecContext(ctx, `UPDATE recipes SET deleted_at = deleted_at
		WHERE household_id = ? AND id = ? AND deleted_at <> '' AND deleted_at <= ?`,
		household, id, before.UTC().Format(time.RFC3339))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return recipes.ErrNotFound
	}
	var file int64
	var pdf, own, fromPDF string
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(r.import_file_id, 0), COALESCE(f.stored_name, ''), COALESCE(p.own_file, ''), COALESCE(p.pdf_file, '')
		FROM recipes r
		LEFT JOIN import_files f ON f.household_id = r.household_id AND f.id = r.import_file_id
		LEFT JOIN recipe_photos p ON p.household_id = r.household_id AND p.recipe_id = r.id
		WHERE r.household_id = ? AND r.id = ?`, household, id).Scan(&file, &pdf, &own, &fromPDF); err != nil {
		return err
	}
	for _, q := range []struct {
		query string
		args  []any
	}{
		// Its lines, photos and places on the meal board go along with it.
		{`DELETE FROM recipes WHERE household_id = ? AND id = ?`, []any{household, id}},
		{`DELETE FROM grocery_checks WHERE household_id = ? AND list_key = ?`, []any{household, grocery.RecipeList(id)}},
		{`UPDATE import_files SET status = ?, stored_name = NULL WHERE household_id = ? AND id = ?`, []any{importer.StatusDeleted, household, file}},
		{`UPDATE installation SET last_recipe_id = MAX(last_recipe_id, ?)`, []any{id}},
	} {
		if _, err := tx.ExecContext(ctx, q.query, q.args...); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	// Files go last: a crash in between leaves a stray file, never a recipe
	// that has lost its photo.
	for _, name := range []string{own, fromPDF} {
		if name != "" {
			s.remove(filepath.Join(photos.DirName, name+".jpg"))
		}
	}
	if pdf != "" {
		s.remove(filepath.Join(importer.DirName, pdf))
	}
	return nil
}

func (s *Store) remove(name string) {
	if err := os.Remove(filepath.Join(s.dataDir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.log.Warn("could not remove a deleted recipe's file", "file", name, "err", err)
	}
}
