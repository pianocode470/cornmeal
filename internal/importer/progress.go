package importer

import (
	"context"
	"sync"
	"time"
)

// defaultSettle is how long Import now waits before looking at new files a
// second time. It is much shorter than the regular scan, so files that are
// still being copied are also caught by their missing end (see importFile).
const defaultSettle = 2 * time.Second

// Progress says what the importer is doing, for the app's progress bar.
// It is kept in memory only: after a restart there is nothing to show until
// the next scan.
type Progress struct {
	// Scanning is set while the recipes folder is being read, and from the
	// moment someone presses Import now until that import has finished.
	Scanning bool   `json:"scanning"`
	Total    int    `json:"total"` // files to handle in this import
	Done     int    `json:"done"`
	File     string `json:"file,omitempty"` // the file being handled now

	// What became of the files in the current or last import.
	Added    int `json:"added"`    // became recipes
	Rejected int `json:"rejected"` // couldn't be imported; listed with the reason
	TooBig   int `json:"too_big"`  // over the size limit; not listed
	Copying  int `json:"copying"`  // still being copied; a later scan gets them
	// FolderError is set when Import now couldn't look in the folder.
	FolderError bool `json:"folder_error,omitempty"`
}

// tracker guards the progress with its own lock, so the app can ask how an
// import is going while the scan holds the watcher's.
type tracker struct {
	mu        sync.Mutex
	household int64 // whose files the progress names
	asked     bool  // Import now was pressed and hasn't finished
	scanning  bool
	counting  bool // the pass under way has found files
	p         Progress
}

func (t *tracker) update(f func(p *Progress)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f(&t.p)
}

// reset clears the last import's counts. The caller holds t.mu.
func (t *tracker) reset() {
	t.p = Progress{}
}

func (t *tracker) begin(household int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.household = household
	t.scanning = true
}

// found adds the files a pass is about to import. Only now are the last
// import's counts cleared, so a regular scan with nothing to do doesn't wipe
// them. Passes that belong to one Import now add up.
func (t *tracker) found(files int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if files == 0 {
		return
	}
	if !t.asked && !t.counting {
		t.reset()
	}
	t.counting = true
	t.p.Total += files
}

func (t *tracker) end() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.scanning, t.counting = false, false
	t.p.File = ""
	if !t.asked {
		t.p.Total, t.p.Done = 0, 0
	}
}

// ask notes that a person pressed Import now. If a scan is already under
// way its counts are kept, since those files are what they're waiting for.
func (t *tracker) ask(household int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.asked {
		return
	}
	if !t.counting {
		t.reset()
	}
	t.household = household
	t.asked = true
}

func (t *tracker) answered(copying int, failed bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.asked = false
	t.p.Total, t.p.Done = 0, 0
	t.p.Copying = copying
	t.p.FolderError = failed
}

// Progress returns what the importer is doing for this household. Another
// household sees nothing, because the progress names files.
func (w *Watcher) Progress(household int64) Progress {
	w.track.mu.Lock()
	defer w.track.mu.Unlock()
	if household != w.track.household {
		return Progress{}
	}
	p := w.track.p
	p.Scanning = w.track.asked || w.track.scanning
	return p
}

// ImportNow asks the running watcher to scan the folder right away rather
// than at its next turn. It returns at once; Progress tells the rest.
// Pressing it again while it works changes nothing.
func (w *Watcher) ImportNow(ctx context.Context, household int64) error {
	owner, ok, err := w.Household(ctx)
	if err != nil {
		return err
	}
	if !ok || owner != household {
		return ErrNoFolder
	}
	w.track.ask(household)
	select {
	case w.scanWake() <- struct{}{}:
	default: // already asked
	}
	return nil
}

func (w *Watcher) scanWake() chan struct{} {
	w.scanWakeOnce.Do(func() { w.scanNow = make(chan struct{}, 1) })
	return w.scanNow
}

// importNow does the work of Import now: look, wait a moment for new files
// to settle, and look again.
func (w *Watcher) importNow(ctx context.Context) error {
	copying, err := w.scan(ctx, true)
	if err == nil && copying > 0 {
		settle := w.Settle
		if settle <= 0 {
			settle = defaultSettle
		}
		select {
		case <-ctx.Done():
			err = ctx.Err()
		case <-time.After(settle):
			copying, err = w.scan(ctx, true)
		}
	}
	w.track.answered(copying, err != nil)
	return err
}
