package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	systemdUnitName    = "cornmeal.service"
	oldSystemdUnitName = "foodsday.service" // from when the app was called Foods Day
)

// systemd runs Cornmeal on Linux as a systemd user service: it starts at
// login and restarts if it crashes. No root is needed.
type systemd struct {
	paths     Paths
	configDir string // $XDG_CONFIG_HOME or ~/.config
	run       func(name string, args ...string) error
}

func (s *systemd) unitPath() string { return s.unitFile(systemdUnitName) }

func (s *systemd) unitFile(name string) string {
	return filepath.Join(s.configDir, "systemd", "user", name)
}

func (s *systemd) Register(string, Settings) error {
	if err := os.MkdirAll(filepath.Dir(s.unitPath()), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(s.unitPath(), []byte(systemdUnit(s.paths)), 0o644); err != nil {
		return err
	}
	if err := s.run("systemctl", "--user", "daemon-reload"); err != nil {
		// Usually a session without a desktop sign-in, such as sudo or
		// some SSH setups, where per-user services aren't running.
		return fmt.Errorf("%w\n\nPer-user services aren't running in this session. Sign in to the computer itself and try again, or run \"cornmeal serve\" yourself", err)
	}
	return s.run("systemctl", "--user", "enable", systemdUnitName)
}

func (s *systemd) Unregister() error {
	s.run("systemctl", "--user", "disable", "--now", systemdUnitName)
	if err := os.Remove(s.unitPath()); err != nil && !os.IsNotExist(err) {
		return err
	}
	return s.run("systemctl", "--user", "daemon-reload")
}

func (s *systemd) Start() error {
	return s.run("systemctl", "--user", "restart", systemdUnitName)
}

func (s *systemd) Stop() error {
	if exists(s.unitFile(oldSystemdUnitName)) {
		s.run("systemctl", "--user", "stop", oldSystemdUnitName)
	}
	return s.run("systemctl", "--user", "stop", systemdUnitName)
}

// RunApart starts the program as its own short-lived unit. A plain child
// process would belong to the server's unit, and systemd stops everything in
// a unit together.
func (s *systemd) RunApart(program string, args ...string) error {
	run := []string{"--user", "--collect", "--unit=" + strings.TrimSuffix(systemdUnitName, ".service") + "-update", "--", program}
	return s.run("systemd-run", append(run, args...)...)
}

func (s *systemd) RemoveProgram() error {
	if err := os.Remove(s.paths.Bin); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (s *systemd) RemoveOld() error {
	if exists(s.unitFile(oldSystemdUnitName)) {
		s.run("systemctl", "--user", "disable", oldSystemdUnitName)
		if err := removeIfThere(s.unitFile(oldSystemdUnitName)); err != nil {
			return err
		}
		if err := s.run("systemctl", "--user", "daemon-reload"); err != nil {
			return err
		}
	}
	return removeIfThere(s.paths.OldBin)
}

// systemdUnit is the user service file. The hardening lines are ones a
// user service may set without root.
func systemdUnit(p Paths) string {
	return `[Unit]
Description=Cornmeal recipe server
After=network-online.target

[Service]
ExecStart=` + systemdQuote(p.Bin) + ` serve --desktop
Restart=on-failure
RestartSec=5
NoNewPrivileges=true
UMask=0077

[Install]
WantedBy=default.target
`
}

// systemdQuote quotes a path for ExecStart, where % starts a specifier.
func systemdQuote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, "%", "%%")
	return `"` + s + `"`
}
