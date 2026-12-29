package backup

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pianocode470/cornmeal/internal/db"
)

func newManager(t *testing.T) (*Manager, *db.DB, string) {
	t.Helper()
	dir := t.TempDir()
	d, err := db.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return New(d.DB, dir, slog.New(slog.DiscardHandler)), d, dir
}

func TestBackupIsARestorableCopy(t *testing.T) {
	ctx := context.Background()
	m, d, _ := newManager(t)
	want, _ := d.InstallID(ctx)

	b, err := m.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(m.Dir, b.Name)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("backup permissions = %v, want 0600", info.Mode().Perm())
	}

	// Open the backup on its own and check the data is there.
	copyDB, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer copyDB.Close()
	var got string
	if err := copyDB.QueryRow(`SELECT install_id FROM installation WHERE id = 1`).Scan(&got); err != nil || got != want {
		t.Fatalf("backup install id = %q, %v; want %q", got, err, want)
	}
	var check string
	copyDB.QueryRow(`PRAGMA integrity_check`).Scan(&check)
	if check != "ok" {
		t.Fatalf("integrity check: %s", check)
	}
}

func TestKeepsNewest(t *testing.T) {
	ctx := context.Background()
	m, _, _ := newManager(t)
	m.Keep = 3
	start := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	for i := range 5 {
		m.now = func() time.Time { return start.AddDate(0, 0, i) }
		if _, err := m.Run(ctx); err != nil {
			t.Fatal(err)
		}
	}
	// Backups from when the app was called Foods Day count and get pruned too.
	old := filepath.Join(m.Dir, "foodsday-20261130-030000.db")
	os.WriteFile(old, nil, 0o600)
	if list, _ := m.List(); len(list) != 4 || list[3].Name != filepath.Base(old) {
		t.Fatalf("the older backup should be listed last: %v", list)
	}
	if err := m.prune(); err != nil {
		t.Fatal(err)
	}
	list, _ := m.List()
	if len(list) != 3 {
		t.Fatalf("kept %d backups, want 3", len(list))
	}
	if list[0].Name != "cornmeal-20261205-030000.db" || list[2].Name != "cornmeal-20261203-030000.db" {
		t.Fatalf("wrong backups kept: %v", list)
	}
}

func TestIgnoresOtherFiles(t *testing.T) {
	m, _, _ := newManager(t)
	os.MkdirAll(m.Dir, 0o700)
	os.WriteFile(filepath.Join(m.Dir, "notes.txt"), []byte("mine"), 0o600)
	os.WriteFile(filepath.Join(m.Dir, "cornmeal-20261201-030000.db.partial"), nil, 0o600)
	m.Keep = 0
	if err := m.prune(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(m.Dir, "notes.txt")); err != nil {
		t.Fatal("pruning removed a file that isn't a backup")
	}
}

func TestDue(t *testing.T) {
	ctx := context.Background()
	m, _, _ := newManager(t)
	if !m.due() {
		t.Fatal("no backups yet, so one is due")
	}
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	m.Run(ctx)
	if m.due() {
		t.Fatal("just backed up, so none is due")
	}
	m.now = func() time.Time { return now.Add(25 * time.Hour) }
	if !m.due() {
		t.Fatal("over a day old, so one is due")
	}
}

func TestNextRun(t *testing.T) {
	loc := time.UTC
	cases := []struct{ now, want time.Time }{
		{time.Date(2026, 12, 17, 1, 0, 0, 0, loc), time.Date(2026, 12, 17, 3, 0, 0, 0, loc)},
		{time.Date(2026, 12, 17, 3, 0, 0, 0, loc), time.Date(2026, 12, 18, 3, 0, 0, 0, loc)},
		{time.Date(2026, 12, 31, 23, 0, 0, 0, loc), time.Date(2027, 1, 1, 3, 0, 0, 0, loc)},
	}
	for _, c := range cases {
		if got := nextRun(c.now, 3); !got.Equal(c.want) {
			t.Errorf("nextRun(%v) = %v, want %v", c.now, got, c.want)
		}
	}
}
