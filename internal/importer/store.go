// Package importer watches the recipes folder and records each new file,
// fingerprinted so that no file is ever imported twice.
package importer

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Status of an imported file.
const (
	StatusWaiting  = "waiting"  // accepted, waiting to be read into a recipe
	StatusRejected = "rejected" // failed the safety checks; Reason says why
	StatusDone     = "done"     // read into a recipe
	StatusReprint  = "reprint"  // saved in a way that lost its text; Reason says how to redo it
	StatusUnread   = "unread"   // no recipe could be read from it; Reason says why
	StatusDeleted  = "deleted"  // its recipe was deleted for good; not imported again unless a person picks it
)

// reprintReason tells people how to get a PDF that can be read for free.
const reprintReason = "This PDF couldn't be imported because it was saved with \"Microsoft Print to PDF\", " +
	"which turns the words into pictures. Print the recipe again and choose \"Save as PDF\" as the printer, " +
	"then add the new PDF."

// Reasons for StatusUnread. A recipe page that doesn't match its layout has
// its own, from package recipepage.
const (
	noTextReason = "This PDF is a picture, such as a scan or a photo, so it has no words to read. " +
		"The Cornmeal recipe prompt has your own AI turn it into a PDF that imports."
	noRecipeReason = "No recipe was found in this PDF. It needs an ingredients list and then the steps, each under its own heading. " +
		"If it came from a website, open the site's Print button first, then save that page as a PDF."
)

// ErrKnown means the household already has a file with this fingerprint.
var ErrKnown = errors.New("file already imported")

// ErrInTrash is ErrKnown for a file whose recipe is in the trash.
var ErrInTrash = errors.New("the recipe from this file is in the trash")

// File is one distinct file from the recipes folder.
type File struct {
	ID           int64     `json:"id"`
	SHA256       []byte    `json:"-"`
	OriginalName string    `json:"original_name"`
	Kind         string    `json:"kind"`
	Size         int64     `json:"size"`
	Pages        int       `json:"pages"`
	StoredName   string    `json:"-"`
	Status       string    `json:"status"`
	Reason       string    `json:"reason,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// Store reads and writes import_files. Every method takes the household
// id, so one household can never see or block another's files.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// NewStore returns a Store using db.
func NewStore(db *sql.DB) *Store {
	return &Store{db: db, now: time.Now}
}

// Known reports whether the household already has a file with this
// SHA-256 fingerprint.
func (s *Store) Known(ctx context.Context, household int64, sum []byte) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM import_files WHERE household_id = ? AND sha256 = ?`,
		household, sum).Scan(&n)
	return n > 0, err
}

// past says what became of a known file: whether its recipe is in the trash,
// or was deleted for good. name is the file's name in the recipes folder.
func (s *Store) past(ctx context.Context, household int64, sum []byte) (name string, inTrash, deleted bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT f.original_name, COALESCE(r.deleted_at, '') <> '', f.status = ?
		FROM import_files f LEFT JOIN recipes r ON r.household_id = f.household_id AND r.import_file_id = f.id
		WHERE f.household_id = ? AND f.sha256 = ?`, StatusDeleted, household, sum).Scan(&name, &inTrash, &deleted)
	return name, inTrash, deleted, err
}

// forgetDeleted lets a file be imported again after its recipe was deleted
// for good.
func (s *Store) forgetDeleted(ctx context.Context, household int64, sum []byte) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM import_files WHERE household_id = ? AND sha256 = ? AND status = ?`,
		household, sum, StatusDeleted)
	return err
}

// Add records a new file. It returns ErrKnown if the fingerprint is already
// recorded, which also covers two scans racing on the same file.
func (s *Store) Add(ctx context.Context, household int64, f File) (int64, error) {
	var stored, reason any
	if f.StoredName != "" {
		stored = f.StoredName
	}
	if f.Reason != "" {
		reason = f.Reason
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO import_files
		(household_id, sha256, original_name, kind, size_bytes, pages, stored_name, status, reason, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (household_id, sha256) DO NOTHING`,
		household, f.SHA256, f.OriginalName, f.Kind, f.Size, f.Pages, stored, f.Status, reason,
		s.now().UTC().Format(time.RFC3339))
	if err != nil {
		return 0, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, ErrKnown
	}
	return res.LastInsertId()
}

// List returns the household's files, newest first.
func (s *Store) List(ctx context.Context, household int64) ([]File, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, sha256, original_name, kind, size_bytes, pages,
		COALESCE(stored_name, ''), status, COALESCE(reason, ''), created_at
		FROM import_files WHERE household_id = ? ORDER BY id DESC`, household)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []File
	for rows.Next() {
		var f File
		var created string
		if err := rows.Scan(&f.ID, &f.SHA256, &f.OriginalName, &f.Kind, &f.Size, &f.Pages,
			&f.StoredName, &f.Status, &f.Reason, &created); err != nil {
			return nil, err
		}
		f.CreatedAt, _ = time.Parse(time.RFC3339, created)
		out = append(out, f)
	}
	return out, rows.Err()
}

// Waiting returns the household's files that are waiting to be read,
// oldest first.
func (s *Store) Waiting(ctx context.Context, household int64) ([]File, error) {
	return s.WithStatus(ctx, household, StatusWaiting)
}

// Status returns a file's current status.
func (s *Store) Status(ctx context.Context, household, id int64) (string, error) {
	var status string
	err := s.db.QueryRowContext(ctx, `SELECT status FROM import_files WHERE household_id = ? AND id = ?`,
		household, id).Scan(&status)
	return status, err
}

// SetStatus moves a file to a new status.
func (s *Store) SetStatus(ctx context.Context, household, id int64, status string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE import_files SET status = ? WHERE household_id = ? AND id = ?`,
		status, household, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("import file not found")
	}
	return nil
}

// SetAside marks a file that didn't become a recipe, with the reason to show.
func (s *Store) SetAside(ctx context.Context, household, id int64, status, reason string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE import_files SET status = ?, reason = ? WHERE household_id = ? AND id = ?`,
		status, reason, household, id)
	return err
}

// Forget removes a file that didn't become a recipe, once it is gone from
// the recipes folder. Any other status is kept, so an imported recipe is
// never imported again.
func (s *Store) Forget(ctx context.Context, household, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM import_files WHERE household_id = ? AND id = ? AND status IN (?, ?)`,
		household, id, StatusReprint, StatusUnread)
	return err
}

// Recheck puts files that couldn't be read back in line, for every
// household. It runs once at startup, so an update that reads more PDFs also
// helps the ones already there.
func (s *Store) Recheck(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `UPDATE import_files SET status = ?, reason = NULL WHERE status = ?`,
		StatusWaiting, StatusUnread)
	return err
}

// WithStatus returns the household's files in one status, oldest first.
func (s *Store) WithStatus(ctx context.Context, household int64, status string) ([]File, error) {
	all, err := s.List(ctx, household)
	if err != nil {
		return nil, err
	}
	var out []File
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].Status == status {
			out = append(out, all[i])
		}
	}
	return out, nil
}
