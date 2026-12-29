package importer

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
)

// ErrNoOriginal means the app has no copy of the PDF a recipe came from.
var ErrNoOriginal = errors.New("the original PDF is not available")

// Original opens the app's own copy of an imported PDF and returns it with
// the file name it arrived with. The copy is used rather than the recipes
// folder, so it works after the file there is renamed, moved or deleted.
// The caller closes the file.
func (w *Watcher) Original(ctx context.Context, household, id int64) (*os.File, string, error) {
	name, stored, err := w.Store.original(ctx, household, id)
	if err != nil {
		return nil, "", err
	}
	f, err := os.OpenInRoot(filepath.Join(w.DataDir, DirName), stored)
	if errors.Is(err, fs.ErrNotExist) {
		// Restoring only a database backup leaves the copies behind.
		return nil, "", ErrNoOriginal
	}
	if err != nil {
		return nil, "", err
	}
	return f, path.Base(name), nil
}

// original returns the display name and stored name of a PDF we kept.
func (s *Store) original(ctx context.Context, household, id int64) (name, stored string, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT original_name, stored_name FROM import_files
		WHERE household_id = ? AND id = ? AND kind = ? AND stored_name IS NOT NULL`,
		household, id, KindPDF).Scan(&name, &stored)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrNoOriginal
	}
	return name, stored, err
}
