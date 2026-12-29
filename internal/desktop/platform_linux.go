package desktop

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
)

func newService(p Paths, _ string) (service, error) { return newSystemd(p) }

// openBrowser opens the app if the computer has a desktop. On a headless
// server it quietly does nothing; the address is printed instead.
func openBrowser(url string) error {
	cmd := exec.Command("xdg-open", url)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// showMessage does nothing on Linux: the program is run from a terminal,
// which already shows the message.
func showMessage(string) {}

// newSystemd returns the Linux service, or a plain-language error on
// systems without systemd (some small distributions, WSL, containers).
func newSystemd(p Paths) (service, error) {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return nil, errors.New("this computer doesn't use systemd, so Cornmeal can't start by itself; run \"cornmeal serve\" instead, or use the container")
	}
	configDir := os.Getenv("XDG_CONFIG_HOME")
	if configDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		configDir = filepath.Join(home, ".config")
	}
	return &systemd{paths: p, configDir: configDir, run: runQuiet}, nil
}

// documentsDir is the user's Documents folder.
func documentsDir(home string) string { return filepath.Join(home, "Documents") }

// chooseFolder has no window to show on Linux, where Cornmeal may run on
// a server without a desktop; setup takes a typed folder instead.
func chooseFolder(string) (string, bool) { return "", false }

// canBrowse: no folder window here; setup takes a typed folder.
const canBrowse = false
