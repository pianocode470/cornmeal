package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pianocode470/cornmeal/internal/db"
	"github.com/pianocode470/cornmeal/internal/update"
)

// updateSetup is an installed v1 whose updater process is about to install
// v2. broken makes v2 damage the database and never start.
func updateSetup(t *testing.T, broken bool, dbName string) (*Installer, *Updater) {
	t.Helper()
	in, svc, _ := testInstaller(t)
	if _, err := in.Install(); err != nil {
		t.Fatal(err)
	}
	database := filepath.Join(in.Paths.Data, dbName)
	os.WriteFile(database, []byte("recipes"), 0o600)
	os.WriteFile(database+"-wal", []byte("latest recipe"), 0o600)

	in.Self = in.Paths.Bin
	u := NewUpdater(in, in.Paths.Data)
	if u == nil {
		t.Fatal("the installed copy should be able to update itself")
	}
	program, err := u.ProgramPath()
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(program, []byte("program v2"), 0o755)
	if err := u.Start("v1", "v2"); err != nil {
		t.Fatal(err)
	}
	if last := svc.calls[len(svc.calls)-1]; last != "apart apply-update" {
		t.Fatalf("last call %q", last)
	}
	if !u.Running() {
		t.Fatal("an update should be running")
	}

	// From here on this is the updater process: a copy of v1.
	in.Self = filepath.Join(u.dir, programFile("updater"))
	in.runProgram = func(p string, args ...string) error {
		if p != program || strings.Join(args, " ") != "install-update" {
			t.Errorf("ran %s %v", p, args)
		}
		copyFile(p, in.Paths.Bin)
		if broken {
			os.WriteFile(database, []byte("changed by v2"), 0o600)
			os.Remove(database + "-wal")
			os.WriteFile(database+"-shm", []byte("left by v2"), 0o600)
			return errors.New("did not start")
		}
		return nil
	}
	in.runningVersion = func(int) (string, error) {
		b, err := os.ReadFile(in.Paths.Bin)
		return strings.TrimPrefix(string(b), "program "), err
	}
	return in, u
}

func TestUpdateReplacesTheProgram(t *testing.T) {
	in, u := updateSetup(t, false, db.FileName)
	if err := in.ApplyUpdate(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(in.Paths.Bin); string(b) != "program v2" {
		t.Errorf("installed %q", b)
	}
	if last, ok := u.Last(); !ok || !last.OK || last.From != "v1" || last.To != "v2" || u.Running() {
		t.Errorf("last %+v %v running %v", last, ok, u.Running())
	}
	if dirExists(filepath.Join(u.dir, beforeFolder)) {
		t.Error("the copy of the database should be cleaned up")
	}
}

func TestUpdateThatDoesNotStartIsUndone(t *testing.T) {
	testUndone(t, db.FileName)
}

// Installs from when the app was called Foods Day keep their database name.
func TestInstallsFromBeforeTheRename(t *testing.T) {
	in, _ := updateSetup(t, false, "foodsday.db")
	if err := in.ApplyUpdate(); err != nil {
		t.Fatal(err)
	}
	testUndone(t, "foodsday.db")
}

func testUndone(t *testing.T, dbName string) {
	t.Helper()
	in, u := updateSetup(t, true, dbName)
	if err := in.ApplyUpdate(); err == nil {
		t.Fatal("want an error")
	}
	if b, _ := os.ReadFile(in.Paths.Bin); string(b) != "program v1" {
		t.Errorf("installed %q, want v1 back", b)
	}
	database := filepath.Join(in.Paths.Data, dbName)
	for name, want := range map[string]string{database: "recipes", database + "-wal": "latest recipe"} {
		if b, _ := os.ReadFile(name); string(b) != want {
			t.Errorf("%s holds %q, want %q", filepath.Base(name), b, want)
		}
	}
	if _, err := os.Stat(database + "-shm"); err == nil {
		t.Error("a file v2 left next to the database should be gone")
	}
	if last, ok := u.Last(); !ok || last.OK || u.Running() {
		t.Errorf("last %+v %v", last, ok)
	}
}

func TestWrongVersionAnsweringIsUndone(t *testing.T) {
	in, _ := updateSetup(t, false, db.FileName)
	in.runningVersion = func(int) (string, error) { return "v1", nil }
	if err := in.ApplyUpdate(); err == nil {
		t.Fatal("want an error when the old version still answers")
	}
	if b, _ := os.ReadFile(in.Paths.Bin); string(b) != "program v1" {
		t.Errorf("installed %q", b)
	}
}

func TestBrokenOffUpdateIsJudgedByWhatRuns(t *testing.T) {
	in, u := updateSetup(t, false, db.FileName)
	p, _ := u.pending()
	p.At = time.Now().Add(-updateLimit - time.Minute)
	writeJSONFile(filepath.Join(u.dir, pendingFile), p)
	if u.Running() {
		t.Error("an update from long ago isn't running")
	}
	if last, ok := u.Last(); !ok || last.OK {
		t.Errorf("v1 still runs, so the update to v2 failed: %+v", last)
	}
	in.Version = "v2"
	if last, _ := u.Last(); !last.OK {
		t.Error("v2 runs, so the update worked")
	}
}

func TestOnlyTheInstalledCopyUpdatesItself(t *testing.T) {
	in, _, _ := testInstaller(t)
	if _, err := in.Install(); err != nil {
		t.Fatal(err)
	}
	if NewUpdater(in, in.Paths.Data) != nil {
		t.Error("a copy in Downloads must not replace the installed one")
	}
}

var _ update.Installer = (*Updater)(nil)
