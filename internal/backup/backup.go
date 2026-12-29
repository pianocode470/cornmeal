// Package backup writes nightly copies of the database into the data
// folder, where NAS snapshots and backup tools can pick them up.
package backup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	prefix      = "cornmeal-"
	oldPrefix   = "foodsday-" // from when the app was called Foods Day
	suffix      = ".db"
	stampFmt    = "20060102-150405"
	DirName     = "backups"
	DefaultKeep = 14
)

// Backup is one backup file.
type Backup struct {
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	TakenAt time.Time `json:"taken_at"`
}

// Manager takes and prunes backups.
type Manager struct {
	DB   *sql.DB
	Dir  string // usually <data>/backups
	Keep int    // how many backups to keep
	Log  *slog.Logger
	now  func() time.Time
}

// New returns a Manager writing into dataDir/backups.
func New(db *sql.DB, dataDir string, log *slog.Logger) *Manager {
	return &Manager{DB: db, Dir: filepath.Join(dataDir, DirName), Keep: DefaultKeep, Log: log, now: time.Now}
}

// Run takes one backup and removes the oldest beyond Keep. VACUUM INTO
// writes a consistent, compacted copy while the app keeps running.
func (m *Manager) Run(ctx context.Context) (Backup, error) {
	if err := os.MkdirAll(m.Dir, 0o700); err != nil {
		return Backup{}, err
	}
	taken := m.now().UTC()
	name := prefix + taken.Format(stampFmt) + suffix
	final := filepath.Join(m.Dir, name)
	tmp := final + ".partial"
	os.Remove(tmp)

	if _, err := m.DB.ExecContext(ctx, `VACUUM INTO ?`, tmp); err != nil {
		os.Remove(tmp)
		return Backup{}, fmt.Errorf("backup: %w", err)
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		os.Remove(tmp)
		return Backup{}, err
	}
	// Renaming last means a half-written file is never mistaken for a backup.
	if err := os.Rename(tmp, final); err != nil {
		os.Remove(tmp)
		return Backup{}, err
	}
	info, err := os.Stat(final)
	if err != nil {
		return Backup{}, err
	}
	if err := m.prune(); err != nil {
		return Backup{}, err
	}
	return Backup{Name: name, Size: info.Size(), TakenAt: taken}, nil
}

// List returns the backups, newest first.
func (m *Manager) List() ([]Backup, error) {
	entries, err := os.ReadDir(m.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Backup
	for _, e := range entries {
		t, ok := parseName(e.Name())
		if !ok || e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, Backup{Name: e.Name(), Size: info.Size(), TakenAt: t})
	}
	slices.SortFunc(out, func(a, b Backup) int { return b.TakenAt.Compare(a.TakenAt) })
	return out, nil
}

func (m *Manager) prune() error {
	list, err := m.List()
	if err != nil {
		return err
	}
	for i := m.Keep; i < len(list); i++ {
		if err := os.Remove(filepath.Join(m.Dir, list[i].Name)); err != nil {
			return err
		}
	}
	return nil
}

// Schedule takes a backup at hour:00 local time every day, and also right
// away if the newest backup is more than a day old (the NAS may have been
// off at backup time). It returns when ctx ends.
func (m *Manager) Schedule(ctx context.Context, hour int) {
	if m.due() {
		m.runAndLog(ctx)
	}
	for {
		wait := time.Until(nextRun(m.now(), hour))
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
			m.runAndLog(ctx)
		}
	}
}

func (m *Manager) due() bool {
	list, err := m.List()
	if err != nil || len(list) == 0 {
		return true
	}
	return m.now().Sub(list[0].TakenAt) > 24*time.Hour
}

func (m *Manager) runAndLog(ctx context.Context) {
	b, err := m.Run(ctx)
	if err != nil {
		m.Log.Error("backup failed", "err", err)
		return
	}
	m.Log.Info("backup written", "file", b.Name, "bytes", b.Size)
}

// nextRun returns the next time at hour:00 in now's location.
func nextRun(now time.Time, hour int) time.Time {
	next := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, now.Location())
	if !next.After(now) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

func parseName(name string) (time.Time, bool) {
	stamp, ok := strings.CutPrefix(name, prefix)
	if !ok {
		stamp, ok = strings.CutPrefix(name, oldPrefix)
	}
	if !ok || !strings.HasSuffix(name, suffix) {
		return time.Time{}, false
	}
	t, err := time.Parse(stampFmt, strings.TrimSuffix(stamp, suffix))
	return t, err == nil
}
