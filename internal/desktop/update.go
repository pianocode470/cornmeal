package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/pianocode470/cornmeal/internal/db"
	"github.com/pianocode470/cornmeal/internal/update"
)

// An update replaces the running program, so it needs a second process that
// outlives it. The server saves the new program in Home/updates, copies
// itself there as the updater, starts that copy, and is then stopped by it.
//
// The updater runs the new program's own install step, which knows best how
// that version is set up, and waits for the new version to answer. If it
// doesn't, the updater puts the database back as it was and runs its own
// install step, which puts the old version back.

const (
	updatesFolder = "updates"
	pendingFile   = "pending.json"
	resultFile    = "result.json"
	beforeFolder  = "before" // the database as it was before the update

	// updateLimit is how long an update can take before it counts as
	// broken off, for example because the computer was turned off.
	updateLimit = 10 * time.Minute
	// updateStartWait is how long a new version gets to start. The first
	// start can be slow, because it may bring the database up to date.
	updateStartWait = 90 * time.Second
)

type pendingUpdate struct {
	From    string    `json:"from"`
	To      string    `json:"to"`
	DataDir string    `json:"data_dir"`
	At      time.Time `json:"at"`
}

// Updater installs updates for the running server. It is an
// update.Installer.
type Updater struct {
	in      *Installer
	dataDir string
	dir     string
}

// NewUpdater returns the updater of the running server, or nil when the
// running program isn't the installed copy and so can't replace itself.
func NewUpdater(in *Installer, dataDir string) *Updater {
	if !in.Installed() {
		return nil
	}
	if abs, err := filepath.Abs(dataDir); err == nil {
		dataDir = abs
	}
	return &Updater{in: in, dataDir: dataDir, dir: filepath.Join(in.Paths.Home, updatesFolder)}
}

func programFile(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// ProgramPath is where the new program is put.
func (u *Updater) ProgramPath() (string, error) {
	return filepath.Join(u.dir, programFile("new")), os.MkdirAll(u.dir, 0o700)
}

// Start hands over to the updater process.
func (u *Updater) Start(from, to string) error {
	helper := filepath.Join(u.dir, programFile("updater"))
	if err := copyFile(u.in.Self, helper); err != nil {
		return fmt.Errorf("prepare the updater: %w", err)
	}
	pending := filepath.Join(u.dir, pendingFile)
	if err := writeJSONFile(pending, pendingUpdate{From: from, To: to, DataDir: u.dataDir, At: time.Now().UTC()}); err != nil {
		return err
	}
	if err := u.in.svc.RunApart(helper, "apply-update"); err != nil {
		os.Remove(pending)
		return fmt.Errorf("start the updater: %w", err)
	}
	return nil
}

func (u *Updater) pending() (pendingUpdate, bool) {
	var p pendingUpdate
	ok := readJSONFile(filepath.Join(u.dir, pendingFile), &p)
	return p, ok
}

// Running reports whether an update is being installed.
func (u *Updater) Running() bool {
	p, ok := u.pending()
	return ok && time.Since(p.At) < updateLimit
}

// Last is how the last update ended. One that was broken off is judged by
// the version that is running now.
func (u *Updater) Last() (update.Result, bool) {
	if p, ok := u.pending(); ok {
		return update.Result{From: p.From, To: p.To, OK: p.To == u.in.Version, At: p.At}, true
	}
	var r update.Result
	return r, readJSONFile(filepath.Join(u.dir, resultFile), &r)
}

// ApplyUpdate is what the updater process does.
func (in *Installer) ApplyUpdate() error {
	dir := filepath.Join(in.Paths.Home, updatesFolder)
	var p pendingUpdate
	if !readJSONFile(filepath.Join(dir, pendingFile), &p) {
		return errors.New("there is no update to install")
	}
	in.logf("updating from %s to %s", p.From, p.To)
	err := in.applyUpdate(dir, p)
	if err != nil {
		in.logf("update failed: %v", err)
	} else {
		in.logf("updated to %s", p.To)
	}
	result := update.Result{From: p.From, To: p.To, OK: err == nil, At: time.Now().UTC()}
	if werr := writeJSONFile(filepath.Join(dir, resultFile), result); werr != nil {
		in.logf("cannot save the result: %v", werr)
	}
	// Removing the pending file is what says the update is over.
	os.Remove(filepath.Join(dir, pendingFile))
	os.Remove(filepath.Join(dir, programFile("new")))
	return err
}

func (in *Installer) applyUpdate(dir string, p pendingUpdate) error {
	before := filepath.Join(dir, beforeFolder)
	in.svc.Stop()
	if err := saveDatabase(p.DataDir, before); err != nil {
		// Nothing has changed yet, so the old version just starts again.
		return errors.Join(fmt.Errorf("cannot copy the database: %w", err), in.goBack())
	}
	err := in.runProgram(filepath.Join(dir, programFile("new")), "install-update")
	if err == nil {
		err = in.checkRunning(p.To)
	}
	if err == nil {
		os.RemoveAll(before)
		return nil
	}
	in.logf("%s did not start, going back to %s: %v", p.To, p.From, err)
	in.svc.Stop()
	if rerr := restoreDatabase(before, p.DataDir); rerr != nil {
		// Keep the copy: it is the person's data.
		return errors.Join(err, fmt.Errorf("cannot put the database back, a copy is in %s: %w", before, rerr), in.goBack())
	}
	if berr := in.goBack(); berr != nil {
		return errors.Join(err, berr)
	}
	os.RemoveAll(before)
	return err
}

// goBack puts this program, the old version, back in place and starts it.
func (in *Installer) goBack() error {
	in.startWait = updateStartWait
	if _, err := in.Install(); err != nil {
		return fmt.Errorf("cannot go back to the old version: %w", err)
	}
	return nil
}

// InstallUpdate is the new version's install step during an update. It
// shows nothing: the person is looking at the app in their browser.
func (in *Installer) InstallUpdate() error {
	in.startWait = updateStartWait
	_, err := in.Install()
	return err
}

// checkRunning makes sure the server that answers is the new version.
func (in *Installer) checkRunning(want string) error {
	s, _, err := LoadSettings(in.Paths.Home)
	if err != nil {
		return err
	}
	got, err := in.runningVersion(s.Port)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("version %.60q is running, not %s", got, want)
	}
	return nil
}

func runningVersion(port int) (string, error) {
	c := &http.Client{Timeout: 10 * time.Second}
	res, err := c.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/api/version")
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var v struct {
		Version string `json:"version"`
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 4<<10)).Decode(&v)
	return v.Version, err
}

func (in *Installer) logf(format string, args ...any) {
	if in.Out != nil {
		fmt.Fprintf(in.Out, "%s %s\n", time.Now().Format(time.RFC3339), fmt.Sprintf(format, args...))
	}
}

// databaseFiles names the SQLite database in dir and the files next to it
// that can hold changes not yet written into it. Older installs have a
// different name for it, which db.File knows.
func databaseFiles(dir string) []string {
	name := filepath.Base(db.File(dir))
	return []string{name, name + "-wal", name + "-shm"}
}

// saveDatabase copies the database while the server is stopped.
func saveDatabase(dataDir, to string) error {
	if err := os.RemoveAll(to); err != nil {
		return err
	}
	if err := os.MkdirAll(to, 0o700); err != nil {
		return err
	}
	names := databaseFiles(dataDir)
	for _, name := range names {
		if err := copyData(filepath.Join(dataDir, name), filepath.Join(to, name)); err != nil {
			if errors.Is(err, fs.ErrNotExist) && name != names[0] {
				continue
			}
			return err
		}
	}
	return nil
}

// restoreDatabase undoes anything a new version did to the database. The
// new version never finished starting, so no one's changes are lost.
func restoreDatabase(from, dataDir string) error {
	names := databaseFiles(from)
	if _, err := os.Stat(filepath.Join(from, names[0])); err != nil {
		return err // never delete the database without a copy to put back
	}
	for _, name := range names {
		dst := filepath.Join(dataDir, name)
		err := copyData(filepath.Join(from, name), dst)
		if errors.Is(err, fs.ErrNotExist) {
			// A -wal file left by the new version doesn't belong to the
			// old database and would damage it.
			if err = os.Remove(dst); errors.Is(err, fs.ErrNotExist) {
				err = nil
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// copyData copies a file, retrying for a moment: Windows can be slow to let
// go of the files of a program that was just stopped.
func copyData(src, dst string) error {
	var err error
	for i := 0; i < 20; i++ {
		if err = copyDataOnce(src, dst); err == nil || errors.Is(err, fs.ErrNotExist) {
			return err
		}
		time.Sleep(250 * time.Millisecond)
	}
	return err
}

func copyDataOnce(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err = errors.Join(err, out.Sync(), out.Close()); err == nil {
		err = os.Rename(tmp, dst)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

func writeJSONFile(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	// Renamed into place, so the server never reads half a file.
	if err := os.WriteFile(path+".tmp", append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

func readJSONFile(path string, v any) bool {
	b, err := os.ReadFile(path)
	return err == nil && json.Unmarshal(b, v) == nil
}

// OpenUpdateLog opens logs/update.log, which says how each update went.
func OpenUpdateLog(home string) (io.WriteCloser, error) {
	return openLog(home, "update.log")
}

func runProgram(program string, args ...string) error {
	out, err := quietCommand(program, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %w: %.2000s", filepath.Base(program), strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}
