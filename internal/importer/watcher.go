package importer

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pianocode470/cornmeal/internal/photos"
	"github.com/pianocode470/cornmeal/internal/recipes"
)

// DirName is the folder inside the data folder that holds our copies of
// accepted files, under random names and outside the web root.
const DirName = "imports"

// DefaultInterval is how often the recipes folder is scanned. Polling works
// on every NAS share, including network mounts where change events don't.
const DefaultInterval = 30 * time.Second

// Watcher scans the recipes folder and records new files. It only ever reads
// what is there: the one thing it writes to the folder is a new file for each
// PDF added in the app, and it never changes, moves or deletes a file.
type Watcher struct {
	Dir      string // the recipes folder; change it with SetDir once running
	DataDir  string // copies go in DataDir/imports
	Store    *Store
	Recipes  *recipes.Store
	Photos   *photos.Store // may be nil in tests
	Interval time.Duration
	Log      *slog.Logger
	// Household returns the household that owns the recipes folder, or
	// ok=false before first-time setup, when there is nobody to import for.
	Household func(ctx context.Context) (id int64, ok bool, err error)

	// Settle is how long Import now waits to see that a new file has
	// stopped changing. Zero means the default.
	Settle time.Duration

	// track is what the app's progress bar shows.
	track tracker

	// scanNow wakes Run when someone presses Import now.
	scanNow      chan struct{}
	scanWakeOnce sync.Once

	// next is a folder chosen while running, which the next import moves to.
	next atomic.Pointer[string]

	// mu serializes imports, so a browser upload and a folder scan never
	// read or save the same file at once.
	mu sync.Mutex

	// seen remembers each path's size and time from the last scan. A file is
	// read only once it is unchanged across two scans, so a copy still in
	// progress over the network is never half-read; after that it is not
	// read again until it changes.
	seen map[string]fileState
}

type fileState struct {
	size    int64
	modTime time.Time
	done    bool
}

// errMoved stops a scan because another recipes folder was chosen.
var errMoved = errors.New("the recipes folder was changed")

// SetDir moves the watcher to another recipes folder, chosen during setup or
// in Settings. Files already imported stay imported: fingerprints, not
// paths, decide what is new. It returns at once; a scan under way stops
// after the file it is on and starts over in the new folder.
func (w *Watcher) SetDir(dir string) {
	w.next.Store(&dir)
}

// move switches to the folder SetDir chose, if any. The caller holds w.mu.
func (w *Watcher) move() {
	if dir := w.next.Swap(nil); dir != nil {
		w.Dir = *dir
		w.seen = nil
	}
}

// Run scans until ctx ends: on a timer, and whenever ImportNow asks.
func (w *Watcher) Run(ctx context.Context) {
	interval := w.Interval
	if interval <= 0 {
		interval = DefaultInterval
	}
	if err := w.Store.Recheck(ctx); err != nil {
		w.Log.Error("could not recheck files that could not be read", "err", err)
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	scan := w.Scan
	for {
		if err := scan(ctx); err != nil && ctx.Err() == nil {
			w.Log.Error("recipes folder scan failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			scan = w.Scan
		case <-w.scanWake():
			scan = w.importNow
			// Start the wait over, so a file still being copied has time to
			// finish before the regular scan judges it.
			t.Reset(interval)
		}
	}
}

// Scan makes one pass over the recipes folder, then reads any waiting
// files into recipes.
func (w *Watcher) Scan(ctx context.Context) error {
	_, err := w.scan(ctx, false)
	return err
}

// foundFile is a settled file that a scan is about to import.
type foundFile struct {
	path  string
	state fileState
}

// scan is Scan, and also returns how many files are not settled yet. quick
// is set for Import now, whose two passes are only moments apart.
func (w *Watcher) scan(ctx context.Context, quick bool) (unsettled int, err error) {
	for {
		unsettled, err = w.scanFolder(ctx, quick)
		if !errors.Is(err, errMoved) {
			return unsettled, err
		}
	}
}

// scanFolder is one pass over one folder. It returns errMoved if another
// folder was chosen meanwhile.
func (w *Watcher) scanFolder(ctx context.Context, quick bool) (unsettled int, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.move()
	household, ok, err := w.Household(ctx)
	if err != nil || !ok {
		return 0, err
	}
	w.track.begin(household)
	defer w.track.end()
	if w.seen == nil {
		w.seen = map[string]fileState{}
	}
	present := map[string]bool{}
	var found []foundFile
	err = filepath.WalkDir(w.Dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == w.Dir {
				return err
			}
			return nil // an unreadable subfolder shouldn't stop the rest
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if w.next.Load() != nil {
			return errMoved
		}
		if path != w.Dir && skipName(d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil // folders are walked; links and devices are ignored
		}
		// Only PDFs are imported. Other files (photos, notes, a NAS's own
		// files) are left alone and never shown in the app. A file named
		// .pdf still has to prove it is one by its contents.
		if !strings.EqualFold(filepath.Ext(d.Name()), ".pdf") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		present[path] = true
		now := fileState{size: info.Size(), modTime: info.ModTime()}
		prev, had := w.seen[path]
		if had && prev.done && prev.size == now.size && prev.modTime.Equal(now.modTime) {
			return nil
		}
		if !had || prev.size != now.size || !prev.modTime.Equal(now.modTime) {
			w.seen[path] = now // wait one more scan for it to settle
			unsettled++
			return nil
		}
		found = append(found, foundFile{path, now})
		return nil
	})
	for path := range w.seen {
		if !present[path] {
			delete(w.seen, path)
		}
	}
	if err != nil {
		return unsettled, err
	}

	w.track.found(len(found))
	for _, f := range found {
		if ctx.Err() != nil {
			return unsettled, ctx.Err()
		}
		if w.next.Load() != nil {
			// The files left over aren't coming, so stop counting them.
			w.track.update(func(p *Progress) { p.Total = p.Done })
			return 0, errMoved
		}
		w.track.update(func(p *Progress) { p.File = w.rel(f.path) })
		err := w.importFile(ctx, household, f.path, f.state.size, quick)
		switch {
		case errors.Is(err, errUnfinished):
			unsettled++
		case err != nil:
			w.Log.Error("could not import a file", "file", w.rel(f.path), "err", err)
			// Not marked done, so the next scan tries again.
		default:
			f.state.done = true
			w.seen[f.path] = f.state
		}
		w.track.update(func(p *Progress) { p.Done++ })
	}
	if err := w.forgetReplaced(ctx, household, present); err != nil {
		return unsettled, err
	}
	if err := w.rereadOutdated(ctx, household); err != nil {
		return unsettled, err
	}
	if err := w.readWaiting(ctx, household); err != nil {
		return unsettled, err
	}
	return unsettled, w.findPhotos(ctx, household)
}

// errUnfinished means Import now met a PDF without its ending, which is
// most likely still being copied. Some systems reserve a file's full size
// first, so an unchanged size and time a moment apart don't prove it's whole.
var errUnfinished = errors.New("the file is still being copied")

// forgetReplaced clears the note about a PDF that couldn't be read once
// that PDF is gone from the recipes folder, or a new one has its name.
func (w *Watcher) forgetReplaced(ctx context.Context, household int64, present map[string]bool) error {
	files, err := w.Store.List(ctx, household)
	if err != nil {
		return err
	}
	newest := map[string]int64{}
	for _, f := range files {
		newest[f.OriginalName] = max(newest[f.OriginalName], f.ID)
	}
	for _, f := range files {
		here := present[filepath.Join(w.Dir, filepath.FromSlash(f.OriginalName))]
		if (f.Status != StatusReprint && f.Status != StatusUnread) || (here && newest[f.OriginalName] == f.ID) {
			continue
		}
		if err := w.Store.Forget(ctx, household, f.ID); err != nil {
			return err
		}
		// This is the app's own copy, never the file in the recipes folder.
		if f.StoredName != "" {
			os.Remove(filepath.Join(w.DataDir, DirName, f.StoredName))
		}
	}
	return nil
}

// importFile fingerprints one settled file and records it, keeping a copy
// if it passes the checks, then reads it into a recipe if it can. Known fingerprints are skipped without a copy.
func (w *Watcher) importFile(ctx context.Context, household int64, path string, size int64, quick bool) error {
	name := w.rel(path)
	if size > MaxFileBytes {
		// Too big to read into memory; it isn't recorded, so the reason is
		// only logged (once, since the path is then marked done).
		w.Log.Warn("skipped a file in the recipes folder", "file", name, "reason", string(RejectTooBig))
		w.track.update(func(p *Progress) { p.TooBig++ })
		return nil
	}
	data, err := readCapped(path)
	if err != nil {
		return err
	}
	if quick && !hasPDFEnd(data) {
		return errUnfinished // the next regular scan decides
	}
	f, err := w.record(ctx, household, name, data)
	if errors.Is(err, ErrKnown) {
		return nil
	}
	if err != nil {
		return err
	}
	if f.Status == StatusWaiting {
		// Read it now rather than after the whole folder, so recipes appear
		// one by one. The file is already recorded, so a failure here is
		// left for the end of the scan, which tries again.
		if err := w.readWaiting(ctx, household); err != nil {
			w.Log.Error("could not read a file", "file", name, "err", err)
			return nil
		}
		if f.Status, err = w.Store.Status(ctx, household, f.ID); err != nil {
			w.Log.Error("could not look up a file", "file", name, "err", err)
			return nil
		}
	}
	w.track.update(func(p *Progress) {
		switch f.Status {
		case StatusDone:
			p.Added++
		default:
			p.Rejected++
		}
	})
	return nil
}

// record fingerprints data and saves it as a new import file, returning
// ErrKnown for a file the household already has.
func (w *Watcher) record(ctx context.Context, household int64, name string, data []byte) (File, error) {
	sum := sha256Sum(data)
	known, err := w.Store.Known(ctx, household, sum)
	if err != nil {
		return File{}, err
	}
	if known {
		return File{}, ErrKnown
	}

	f := File{SHA256: sum, OriginalName: name, Size: int64(len(data))}
	kind, pages, checkErr := Check(data)
	f.Kind, f.Pages = kind, pages
	var rej Rejection
	switch {
	case errors.As(checkErr, &rej):
		f.Status, f.Reason = StatusRejected, string(rej)
	case checkErr != nil:
		return File{}, checkErr
	default:
		f.Status = StatusWaiting
		if f.StoredName, err = w.keepCopy(data, kind); err != nil {
			return File{}, err
		}
	}
	if f.Kind == "" {
		f.Kind = "unknown"
	}

	if f.ID, err = w.Store.Add(ctx, household, f); err != nil {
		if f.StoredName != "" {
			os.Remove(filepath.Join(w.DataDir, DirName, f.StoredName))
		}
		return File{}, err
	}
	if f.Status == StatusRejected {
		w.Log.Warn("rejected a recipe file", "file", name, "reason", f.Reason)
	} else {
		w.Log.Info("new recipe file", "file", name, "pages", f.Pages)
	}
	return f, nil
}

// keepCopy writes data under a random name in DataDir/imports and returns
// that name. Writing to a temporary name first means a crash never leaves
// a half-written copy under a real name.
func (w *Watcher) keepCopy(data []byte, kind string) (string, error) {
	dir := filepath.Join(w.DataDir, DirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	name := strings.ToLower(rand.Text()) + "." + kind
	final := filepath.Join(dir, name)
	tmp := final + ".partial"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, final); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return name, nil
}

// rel returns path relative to the recipes folder, with forward slashes,
// for display and logs.
func (w *Watcher) rel(path string) string {
	r, err := filepath.Rel(w.Dir, path)
	if err != nil {
		return filepath.Base(path)
	}
	return filepath.ToSlash(r)
}

// readCapped reads a file but never more than MaxFileBytes+1 bytes, in case
// it grew after it was measured.
func readCapped(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read: %w", err)
	}
	return data, nil
}

// skipName reports files and folders that NAS systems, Windows and macOS
// create on their own: hidden files, Office lock files, Synology's @eaDir
// and recycle bins.
func skipName(name string) bool {
	return strings.HasPrefix(name, ".") ||
		strings.HasPrefix(name, "~$") ||
		strings.HasPrefix(name, "@") ||
		strings.HasPrefix(name, "#") ||
		strings.EqualFold(name, "Thumbs.db") ||
		strings.EqualFold(name, "desktop.ini")
}

func sha256Sum(data []byte) []byte {
	s := sha256.Sum256(data)
	return s[:]
}
