package desktop

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func newService(p Paths, _ string) (service, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return &launchd{paths: p, home: home, uid: os.Getuid(), run: runQuiet}, nil
}

func openBrowser(url string) error { return exec.Command("open", url).Run() }

// showMessage shows a dialog with AppleScript, which every Mac has. The
// text is passed as an argument, never pasted into the script.
func showMessage(text string) {
	exec.Command("osascript",
		"-e", "on run argv",
		"-e", `display dialog (item 1 of argv) with title "Cornmeal" buttons {"OK"} default button "OK"`,
		"-e", "end run",
		text).Run()
}

// documentsDir is the user's Documents folder.
func documentsDir(home string) string { return filepath.Join(home, "Documents") }

// chooseFolder shows the Mac "choose folder" window, opened in def. Paths
// are passed as arguments, never pasted into the script.
func chooseFolder(def string) (string, bool) {
	out, err := exec.Command("osascript",
		"-e", "on run argv",
		"-e", `POSIX path of (choose folder with prompt "Where should Cornmeal keep your recipes?" default location (POSIX file (item 1 of argv)))`,
		"-e", "end run",
		def).Output()
	if err != nil { // also when the person presses Cancel
		return "", false
	}
	dir := string(bytes.TrimSpace(out))
	if len(dir) > 1 {
		dir = strings.TrimSuffix(dir, "/")
	}
	return dir, dir != ""
}

// canBrowse: this system has a folder window setup can show.
const canBrowse = true
