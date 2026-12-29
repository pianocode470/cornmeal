// Package db opens the SQLite database and applies migrations.
//
// SQLite runs inside our process through modernc.org/sqlite, a pure-Go
// build of SQLite, so there is no database server and no C compiler.
package db

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

// FileName is the database file inside the data folder.
const FileName = "cornmeal.db"

// oldFileName is the database of installs from when the app was called Foods
// Day. They keep it: renaming a live database and its -wal file risks losing
// data, and an older version put back would no longer find it.
const oldFileName = "foodsday.db"

// File returns the database file to use in dataDir.
func File(dataDir string) string {
	path, old := filepath.Join(dataDir, FileName), filepath.Join(dataDir, oldFileName)
	if _, err := os.Stat(path); err == nil {
		return path
	}
	if _, err := os.Stat(old); err == nil {
		return old
	}
	return path
}

//go:embed migrations/*.sql
var migrations embed.FS

// pragmas apply to every connection. WAL lets readers and the writer work
// at once; temp_store=MEMORY keeps temporary tables off the read-only root
// filesystem.
var pragmas = []string{
	"journal_mode(WAL)",
	"foreign_keys(ON)",
	"busy_timeout(5000)",
	"synchronous(NORMAL)",
	"temp_store(MEMORY)",
}

// DB is the app's database handle.
type DB struct {
	*sql.DB
}

// Open opens (creating if needed) the database in dataDir and brings its
// schema up to date.
func Open(ctx context.Context, dataDir string) (*DB, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create data folder: %w", err)
	}
	q := make([]string, len(pragmas))
	for i, p := range pragmas {
		q[i] = "_pragma=" + p
	}
	dsn := "file:" + File(dataDir) + "?" + strings.Join(q, "&")

	sqldb, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	d := &DB{sqldb}
	if err := d.PingContext(ctx); err != nil {
		sqldb.Close()
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := d.migrate(ctx); err != nil {
		sqldb.Close()
		return nil, err
	}
	if err := d.ensureInstallation(ctx); err != nil {
		sqldb.Close()
		return nil, err
	}
	return d, nil
}

// migrate applies each embedded NNNN_name.sql file that has not run yet, in
// order, each in its own transaction.
func (d *DB) migrate(ctx context.Context) error {
	if _, err := d.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    INTEGER PRIMARY KEY,
		name       TEXT NOT NULL,
		applied_at TEXT NOT NULL
	) STRICT`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	files, err := migrationFiles()
	if err != nil {
		return err
	}
	for _, m := range files {
		// Ask about each one rather than comparing with the newest: two
		// pull requests can add migrations that are merged, and so
		// shipped, out of order.
		var done bool
		if err := d.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = ?)`, m.version).Scan(&done); err != nil {
			return err
		}
		if done {
			continue
		}
		body, err := fs.ReadFile(migrations, "migrations/"+m.name)
		if err != nil {
			return err
		}
		tx, err := d.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, string(body)); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s: %w", m.name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`,
			m.version, m.name, now()); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("migration %s: %w", m.name, err)
		}
	}
	return nil
}

type migration struct {
	version int
	name    string
}

// migrationFiles lists the embedded migrations sorted by version and
// rejects bad names or duplicate versions, so a mistake fails the tests
// instead of a user's upgrade.
func migrationFiles() ([]migration, error) {
	entries, err := fs.ReadDir(migrations, "migrations")
	if err != nil {
		return nil, err
	}
	var out []migration
	seen := map[int]string{}
	for _, e := range entries {
		num, _, ok := strings.Cut(e.Name(), "_")
		v, err := strconv.Atoi(num)
		if !ok || err != nil || v <= 0 || len(num) != 4 {
			return nil, fmt.Errorf("migration %q must be named NNNN_description.sql", e.Name())
		}
		if prev, dup := seen[v]; dup {
			return nil, fmt.Errorf("migrations %q and %q share version %d", prev, e.Name(), v)
		}
		seen[v] = e.Name()
		out = append(out, migration{version: v, name: e.Name()})
	}
	slices.SortFunc(out, func(a, b migration) int { return a.version - b.version })
	return out, nil
}

// ensureInstallation creates the single row that identifies this install.
// The id is random and is used later for licensing; it holds no personal data.
func (d *DB) ensureInstallation(ctx context.Context) error {
	_, err := d.ExecContext(ctx, `INSERT INTO installation (id, install_id, created_at) VALUES (1, ?, ?)
		ON CONFLICT (id) DO NOTHING`, rand.Text(), now())
	return err
}

// InstallID returns this installation's random id.
func (d *DB) InstallID(ctx context.Context) (string, error) {
	var id string
	err := d.QueryRowContext(ctx, `SELECT install_id FROM installation WHERE id = 1`).Scan(&id)
	return id, err
}

// SchemaVersion returns the newest applied migration.
func (d *DB) SchemaVersion(ctx context.Context) (int, error) {
	var v int
	err := d.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&v)
	return v, err
}

func now() string { return time.Now().UTC().Format(time.RFC3339) }
