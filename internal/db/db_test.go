package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenCreatesAndMigrates(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "data")

	d, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, FileName)); err != nil {
		t.Fatalf("database file not created: %v", err)
	}
	files, err := migrationFiles()
	if err != nil {
		t.Fatal(err)
	}
	v, err := d.SchemaVersion(ctx)
	if err != nil || v != files[len(files)-1].version {
		t.Fatalf("schema version = %d, %v; want %d", v, err, files[len(files)-1].version)
	}
	id1, err := d.InstallID(ctx)
	if err != nil || len(id1) < 20 {
		t.Fatalf("install id = %q, %v", id1, err)
	}
	d.Close()

	// Reopening must not re-run migrations or change the install id.
	d, err = Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	id2, _ := d.InstallID(ctx)
	if id1 != id2 {
		t.Fatalf("install id changed on reopen: %q -> %q", id1, id2)
	}
	var n int
	d.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&n)
	if n != len(files) {
		t.Fatalf("schema_migrations has %d rows, want %d", n, len(files))
	}
}

func TestPragmas(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var mode string
	var fk int
	d.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&mode)
	d.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&fk)
	if mode != "wal" || fk != 1 {
		t.Fatalf("journal_mode = %q, foreign_keys = %d", mode, fk)
	}
}

func TestMigrationNames(t *testing.T) {
	if _, err := migrationFiles(); err != nil {
		t.Fatal(err)
	}
}

func TestOpenFailsOnUnwritableFolder(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can write anywhere")
	}
	dir := t.TempDir()
	os.Chmod(dir, 0o500)
	defer os.Chmod(dir, 0o700)
	if _, err := Open(context.Background(), filepath.Join(dir, "data")); err == nil {
		t.Fatal("expected an error for a folder we cannot write")
	}
}

func TestMigrationsMergedOutOfOrderStillRun(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	// An install that got a newer migration before this one.
	if _, err := d.ExecContext(ctx, `DROP TABLE grocery_checks; DELETE FROM schema_migrations WHERE version = 9`); err != nil {
		t.Fatal(err)
	}
	d.Close()
	d, err = Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var n int
	if err := d.QueryRowContext(ctx, `SELECT COUNT(*) FROM grocery_checks`).Scan(&n); err != nil {
		t.Fatal(err)
	}
}

func TestAnytimeMigrationKeepsThePlan(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	old, err := migrations.ReadFile("migrations/0008_meal_plan.sql")
	if err != nil {
		t.Fatal(err)
	}
	// Put the database back to how it was before 0013, with a meal planned.
	for _, q := range []string{
		`DROP TABLE meal_plan`,
		string(old),
		`DELETE FROM schema_migrations WHERE version = 13`,
		`INSERT INTO households (id, name, password_hash, created_at) VALUES (1, 'x', 'x', 'now')`,
		`INSERT INTO recipes (id, household_id, title, method, created_at, updated_at) VALUES (5, 1, 'Soup', 'pdf-text', 'now', 'now')`,
		`INSERT INTO meal_plan (id, household_id, day, position, recipe_id, scale, created_at) VALUES (7, 1, '2026-12-14', 3, 5, 2, 'now')`,
	} {
		if _, err := d.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	d.Close()

	d, err = Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var day string
	var position, recipe int
	var scale float64
	if err := d.QueryRowContext(ctx, `SELECT day, position, recipe_id, scale FROM meal_plan WHERE id = 7 AND household_id = 1`).Scan(&day, &position, &recipe, &scale); err != nil {
		t.Fatal(err)
	}
	if day != "2026-12-14" || position != 3 || recipe != 5 || scale != 2 {
		t.Fatalf("meal changed: %s %d %d %v", day, position, recipe, scale)
	}
	// Deleting a recipe still takes it off the board.
	if _, err := d.ExecContext(ctx, `DELETE FROM recipes WHERE id = 5`); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := d.QueryRowContext(ctx, `SELECT COUNT(*) FROM meal_plan`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d meals left, %v", n, err)
	}
}

func TestRemovingClaudeKeepsRecipesAndRetriesFiles(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	old, err := migrations.ReadFile("migrations/0011_claude_connections.sql")
	if err != nil {
		t.Fatal(err)
	}
	// Put the database back to how it was before 0015.
	for _, q := range []string{
		string(old),
		`DELETE FROM schema_migrations WHERE version = 15`,
		`INSERT INTO households (id, name, password_hash, created_at) VALUES (1, 'x', 'x', 'now')`,
		`INSERT INTO claude_connections (household_id, sealed, created_at) VALUES (1, x'00', 'now')`,
		`INSERT INTO import_files (id, household_id, sha256, original_name, kind, size_bytes, pages, status, reason, created_at) VALUES
			(1, 1, x'01', 'a', 'pdf', 1, 1, 'needs_ai', NULL, 'now'), (2, 1, x'02', 'b', 'pdf', 1, 1, 'failed', 'why', 'now'),
			(3, 1, x'03', 'c', 'pdf', 1, 1, 'done', NULL, 'now'), (4, 1, x'04', 'd', 'pdf', 1, 1, 'reprint', 'why', 'now')`,
		`INSERT INTO recipes (id, household_id, import_file_id, title, method, ai_model, created_at, updated_at) VALUES (5, 1, 3, 'Soup', 'ai_vision', 'm', 'now', 'now')`,
	} {
		if _, err := d.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	d.Close()

	d, err = Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var statuses, title string
	var tables int
	d.QueryRowContext(ctx, `SELECT group_concat(status, ' ') FROM (SELECT status FROM import_files ORDER BY id)`).Scan(&statuses)
	d.QueryRowContext(ctx, `SELECT title FROM recipes WHERE id = 5`).Scan(&title)
	d.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE name = 'claude_connections'`).Scan(&tables)
	if statuses != "waiting waiting done reprint" || title != "Soup" || tables != 0 {
		t.Fatalf("statuses %q, recipe %q, %d claude tables", statuses, title, tables)
	}
}

// Installs from when the app was called Foods Day keep their database file.
func TestOpenKeepsTheFoodsDayDatabase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	id, err := d.InstallID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	d.Close()
	old := filepath.Join(dir, "foodsday.db")
	if err := os.Rename(filepath.Join(dir, FileName), old); err != nil {
		t.Fatal(err)
	}

	d, err = Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if got, _ := d.InstallID(ctx); got != id {
		t.Errorf("opened a different database: %q, want %q", got, id)
	}
	if _, err := os.Stat(filepath.Join(dir, FileName)); !os.IsNotExist(err) {
		t.Error("a second, empty database was created")
	}
}

func TestEditedMigrationMarksOlderEdits(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	// Put the database back to how it was before 0017.
	for _, q := range []string{
		`ALTER TABLE recipes DROP COLUMN edited`,
		`DELETE FROM schema_migrations WHERE version = 17`,
		`INSERT INTO households (id, name, password_hash, created_at) VALUES (1, 'Home', 'x', 'now')`,
		`INSERT INTO recipes (id, household_id, title, method, rating, created_at, updated_at) VALUES
			(1, 1, 'Untouched', 'pdf_text', 0, 'then', 'then'),
			(2, 1, 'Edited', 'pdf_text', 0, 'then', 'later'),
			(3, 1, 'Rated, maybe edited', 'pdf_text', 5, 'then', 'later')`,
	} {
		if _, err := d.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	d.Close()
	if d, err = Open(ctx, dir); err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for id, want := range map[int]int{1: 0, 2: 1, 3: 0} {
		var got int
		if err := d.QueryRowContext(ctx, `SELECT edited FROM recipes WHERE id = ?`, id).Scan(&got); err != nil || got != want {
			t.Errorf("recipe %d: edited = %d, %v; want %d", id, got, err, want)
		}
	}
}
