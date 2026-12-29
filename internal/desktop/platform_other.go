//go:build !windows && !darwin && !linux

package desktop

import (
	"errors"
	"path/filepath"
	"runtime"
)

func newService(Paths, string) (service, error) {
	return nil, errors.New("installing is not supported on " + runtime.GOOS + " yet; run \"cornmeal serve\" instead")
}

func openBrowser(string) error { return errors.ErrUnsupported }

func showMessage(string) {}

// documentsDir is the user's Documents folder.
func documentsDir(home string) string { return filepath.Join(home, "Documents") }

func chooseFolder(string) (string, bool) { return "", false }

// canBrowse: no folder window here; setup takes a typed folder.
const canBrowse = false
