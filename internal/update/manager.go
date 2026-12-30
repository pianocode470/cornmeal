package update

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// How a copy of the app gets its updates.
const (
	// BySelf: installed on a computer, so it can replace itself.
	BySelf = "self"
	// ByContainer: a container image can't be replaced from inside, so the
	// app says a new version is out and how to get it.
	ByContainer = "container"
	// ByHand: run directly, so the person downloads the new version.
	ByHand = "manual"
	// Off: a build that isn't a release, or has nowhere to look.
	Off = "off"
)

// States of an update.
const (
	Idle        = "idle"
	Checking    = "checking"
	Downloading = "downloading"
	Installing  = "installing"
)

// When the app looks for a new version by itself.
const (
	firstCheck = 5 * time.Second
	checkEvery = time.Hour
	// retryAfter is for a check that failed, often because the computer has
	// just started and isn't online yet.
	retryAfter = 5 * time.Minute
)

// Problem is an error message written for the person using the app.
type Problem string

func (p Problem) Error() string { return string(p) }

// Installer swaps the running program for a new one. internal/desktop has
// the real one.
type Installer interface {
	// ProgramPath is where the new program must be put.
	ProgramPath() (string, error)
	// Start hands over to a separate process that installs the program at
	// ProgramPath and restarts the app. It returns right away.
	Start(from, to string) error
	// Last is how the last update went, if there was one.
	Last() (Result, bool)
	// Running reports whether an update is being installed now.
	Running() bool
}

// Result is how an update ended.
type Result struct {
	From string    `json:"from"`
	To   string    `json:"to"`
	OK   bool      `json:"ok"`
	At   time.Time `json:"at"`
}

// Info is what Settings shows.
type Info struct {
	How       string     `json:"how"`
	Current   string     `json:"current"`
	Auto      bool       `json:"auto"` // looks for new versions by itself
	State     string     `json:"state"`
	Available string     `json:"available,omitempty"`
	Page      string     `json:"page,omitempty"`
	Percent   int        `json:"percent"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
	Problem   string     `json:"problem,omitempty"`
	Last      *Result    `json:"last,omitempty"`
}

// Options sets up a Manager.
type Options struct {
	Current   string // the running version
	Source    *Source
	Installer Installer // nil when this copy can't replace itself
	Container bool
	Auto      bool // look for new versions without being asked
	Log       *slog.Logger
	// Backup writes a database backup before an update.
	Backup func(context.Context) error
}

// Manager checks for updates and starts them.
type Manager struct {
	opts    Options
	current Version
	how     string

	mu        sync.Mutex
	state     string
	available Manifest
	percent   int
	checkedAt time.Time
	problem   string
}

// NewManager works out how this copy gets updates.
func NewManager(opts Options) *Manager {
	m := &Manager{opts: opts, state: Idle, how: Off}
	v, ok := ParseVersion(opts.Current)
	if !ok || opts.Source == nil {
		return m
	}
	m.current = v
	switch {
	case opts.Container:
		m.how = ByContainer
	case opts.Installer != nil:
		m.how = BySelf
	default:
		m.how = ByHand
	}
	return m
}

// Info returns the current state.
func (m *Manager) Info() Info {
	m.mu.Lock()
	defer m.mu.Unlock()
	info := Info{How: m.how, Current: m.opts.Current, State: m.state, Available: m.available.Version, Percent: m.percent, Problem: m.problem}
	if m.how == Off {
		return info
	}
	info.Auto = m.opts.Auto
	info.Page = m.opts.Source.Page(m.available.Version)
	if !m.checkedAt.IsZero() {
		t := m.checkedAt
		info.CheckedAt = &t
	}
	if m.opts.Installer != nil {
		if m.opts.Installer.Running() {
			info.State = Installing
		} else if last, ok := m.opts.Installer.Last(); ok {
			info.Last = &last
		}
	}
	return info
}

// Run checks right after the app starts and then about every hour, unless
// that is turned off.
func (m *Manager) Run(ctx context.Context) {
	if m.how == Off || !m.opts.Auto {
		return
	}
	keepChecking(ctx, m.Check)
}

func keepChecking(ctx context.Context, check func(context.Context) error) {
	// Timers can stand still while a computer sleeps. Looking at the clock
	// every minute means a laptop checks soon after it wakes up. Round(0)
	// keeps the wall clock only, which does move on during sleep.
	wall := func() time.Time { return time.Now().Round(0) }
	next := wall().Add(firstCheck)
	for {
		wait := next.Sub(wall())
		if wait <= 0 || wait > 2*checkEvery { // far off: the clock was set back
			// Spread out, so every copy doesn't ask at the same moment.
			wait = checkEvery + rand.N(5*time.Minute)
			if check(ctx) != nil { // Check has logged why
				wait = retryAfter
			}
			next = wall().Add(wait)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(min(wait, time.Minute)):
		}
	}
}

const alreadyUpdating = Problem("An update is already running.")

// Check looks for a newer version now.
func (m *Manager) Check(ctx context.Context) error {
	if m.how == Off {
		return Problem("This copy can't check for updates.")
	}
	if !m.enter(Checking) {
		return nil // already checking or updating; its result will do
	}
	// People on test builds are offered newer test builds. Everyone else
	// only hears about finished releases.
	latest, found, err := m.opts.Source.Latest(ctx, m.current.Test())
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state = Idle
	if err != nil {
		m.opts.Log.Warn("update check failed", "err", err)
		if errors.Is(err, errSignature) {
			// Don't keep offering anything while something is wrong.
			m.available = Manifest{}
			m.problem = "The newest version isn't signed by the makers of this app, so it was ignored. You're still on a safe version."
		} else {
			m.problem = "Couldn't check for updates. Check that this server is connected to the internet, then try again."
		}
		return Problem(m.problem)
	}
	m.problem, m.checkedAt, m.available = "", time.Now().UTC(), Manifest{}
	if !found {
		return nil
	}
	if v, _ := ParseVersion(latest.Version); v.Compare(m.current) > 0 {
		if _, ok := latest.For(runtime.GOOS, runtime.GOARCH); ok || m.how == ByContainer {
			m.available = latest
			m.opts.Log.Info("a newer version is available", "version", latest.Version)
		}
	}
	return nil
}

// enter moves from idle to state, or reports false when busy.
func (m *Manager) enter(state string) bool {
	busy := m.opts.Installer != nil && m.opts.Installer.Running()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state != Idle || busy {
		return false
	}
	m.state, m.percent = state, 0
	return true
}

// Install starts updating to the version that was found, in the background.
func (m *Manager) Install() error {
	if m.how != BySelf {
		return Problem("This copy can't update itself.")
	}
	m.mu.Lock()
	target := m.available
	m.mu.Unlock()
	if target.Version == "" {
		return Problem("There is no newer version to install.")
	}
	if !m.enter(Downloading) {
		return alreadyUpdating
	}
	m.mu.Lock()
	m.problem = ""
	m.mu.Unlock()
	go func() {
		// Not tied to the request: closing the page must not stop it.
		err := m.install(context.Background(), target)
		m.mu.Lock()
		defer m.mu.Unlock()
		if err == nil {
			// The installer now reports progress, until it restarts us.
			m.state = Idle
			return
		}
		m.opts.Log.Error("update failed; still on the old version", "to", target.Version, "err", err)
		m.state = Idle
		m.problem = "The update didn't work, so nothing was changed. Please try again."
		var p Problem
		if errors.As(err, &p) {
			m.problem = string(p)
		}
	}()
	return nil
}

func (m *Manager) install(ctx context.Context, target Manifest) error {
	file, ok := target.For(runtime.GOOS, runtime.GOARCH)
	if !ok {
		return Problem("This version has no download for your computer.")
	}
	program, err := m.opts.Installer.ProgramPath()
	if err != nil {
		return err
	}
	m.opts.Log.Info("downloading an update", "from", m.opts.Current, "to", target.Version)
	err = m.opts.Source.Fetch(ctx, target.Version, file, program, func(n int64) {
		m.mu.Lock()
		m.percent = int(n * 100 / file.Size)
		m.mu.Unlock()
	})
	switch {
	case errors.Is(err, errDamaged):
		m.opts.Log.Error("refused a download", "err", err)
		return Problem("The download was damaged, so it wasn't used. Nothing was changed. Please try again.")
	case err != nil:
		m.opts.Log.Error("download failed", "err", err)
		return Problem("The download didn't finish, so nothing was changed. Please try again.")
	}
	m.mu.Lock()
	m.state = Installing
	m.mu.Unlock()
	if err := tryProgram(ctx, program, target.Version); err != nil {
		m.opts.Log.Error("the new version does not run here", "err", err)
		return Problem("The new version doesn't run on this computer, so nothing was changed.")
	}
	if m.opts.Backup != nil {
		if err := m.opts.Backup(ctx); err != nil {
			return fmt.Errorf("backup before the update: %w", err)
		}
	}
	return m.opts.Installer.Start(m.opts.Current, target.Version)
}

// tryProgram makes sure the new program runs on this computer and is the
// version it should be, before anything is replaced.
func tryProgram(ctx context.Context, program, want string) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute) // virus scanners can be slow
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "version")
	cmd.Dir = filepath.Dir(program)
	cmd.Env = os.Environ()
	out, err := cmd.Output()
	if err != nil {
		return err
	}
	if got := strings.TrimSpace(string(out)); got != want {
		return fmt.Errorf("it says it is version %.60q, not %s", got, want)
	}
	return nil
}
