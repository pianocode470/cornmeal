// Package desktop installs Cornmeal on a person's own Windows, Mac or Linux
// computer without Docker. It copies the program into a per-user folder,
// makes it start at login, and opens the app in the browser. Nothing needs administrator rights.
package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"
)

// Paths are the folders a computer install uses.
type Paths struct {
	// Home holds settings and logs.
	Home string
	// Bin is where the installed program lives.
	Bin string
	// OldBin is where the program lived when the app was called Foods Day.
	OldBin string
	// Data holds the database, PDF copies and backups.
	Data string
	// Recipes is the folder people drop recipe PDFs into. Until first-time
	// setup is finished it is only a suggestion and may not exist.
	Recipes string
}

// DefaultPaths returns the install folders for this computer and user.
func DefaultPaths() (Paths, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Paths{}, fmt.Errorf("cannot find your home folder: %w", err)
	}
	return pathsFor(runtime.GOOS, os.Getenv, home, documentsDir(home), dirExists)
}

// pathsFor works out the folders for an operating system. It takes the
// environment and file checks as arguments so tests can try every system.
// docs is the user's Documents folder, which is not always inside home: on
// Windows, OneDrive often moves it to ...\OneDrive\Documents.
func pathsFor(goos string, getenv func(string) string, home, docs string, exists func(string) bool) (Paths, error) {
	if docs == "" || !exists(docs) {
		docs = home
	}
	// The app used to be called Foods Day. People who installed it then keep
	// the folders that hold their things; only the program itself is renamed.
	keepOld := func(parent, name, oldName string) string {
		dir, old := filepath.Join(parent, name), filepath.Join(parent, oldName)
		if !exists(dir) && exists(old) {
			return old
		}
		return dir
	}
	var p Paths
	switch goos {
	case "windows":
		local := getenv("LOCALAPPDATA")
		if local == "" {
			local = filepath.Join(home, "AppData", "Local")
		}
		p.Home = keepOld(local, "Cornmeal", "Foods Day")
		p.Bin = filepath.Join(p.Home, "cornmeal.exe")
		p.OldBin = filepath.Join(p.Home, "foodsday.exe")
	case "darwin":
		p.Home = keepOld(filepath.Join(home, "Library", "Application Support"), "Cornmeal", "Foods Day")
		p.Bin = filepath.Join(home, "Applications", macAppName, "Contents", "MacOS", "cornmeal")
		p.OldBin = filepath.Join(home, "Applications", oldMacAppName, "Contents", "MacOS", "foodsday")
	case "linux":
		dataHome := getenv("XDG_DATA_HOME")
		if dataHome == "" {
			dataHome = filepath.Join(home, ".local", "share")
		}
		p.Home = keepOld(dataHome, "cornmeal", "foods-day")
		p.Bin = filepath.Join(home, ".local", "bin", "cornmeal")
		p.OldBin = filepath.Join(home, ".local", "bin", "foodsday")
	default:
		return Paths{}, fmt.Errorf("installing is not supported on %s yet; run \"cornmeal serve\" instead", goos)
	}
	p.Data = filepath.Join(p.Home, "data")
	// Many people already have a folder called Recipes, so here the old one
	// wins when both exist: an update must not switch folders by itself.
	p.Recipes = filepath.Join(docs, "Recipes")
	if old := filepath.Join(docs, "Foods Day Recipes"); exists(old) {
		p.Recipes = old
	}
	return p, nil
}

func dirExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// removeIfThere deletes a file; one that is already gone is fine.
func removeIfThere(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Env returns the settings the installed server runs with. The server only
// uses a value when the environment does not already set it, so a person
// can still override any of them.
func (p Paths) Env(s Settings) map[string]string {
	return map[string]string{
		"CORNMEAL_ADDR":        ":" + strconv.Itoa(s.Port),
		"CORNMEAL_DATA_DIR":    p.Data,
		"CORNMEAL_RECIPES_DIR": p.Recipes,
	}
}

// Settings are kept in settings.json in the Home folder, so a reinstall or
// update keeps the same port and phones keep working.
type Settings struct {
	Port int `json:"port"`
	// RecipesDir is the recipes folder the person picked during first-time
	// setup. Empty means setup isn't finished, or was finished by an older
	// version with the default, Paths.Recipes.
	RecipesDir string `json:"recipes_dir,omitempty"`
}

// WithSettings returns the paths with the person's choices applied.
func (p Paths) WithSettings(s Settings) Paths {
	if s.RecipesDir != "" {
		p.Recipes = s.RecipesDir
	}
	return p
}

const settingsFile = "settings.json"

// LoadSettings reads settings.json. A missing file is not an error.
func LoadSettings(home string) (Settings, bool, error) {
	b, err := os.ReadFile(filepath.Join(home, settingsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return Settings{}, false, nil
	}
	if err != nil {
		return Settings{}, false, err
	}
	var s Settings
	if err := json.Unmarshal(b, &s); err != nil || s.Port < 1 || s.Port > 65535 ||
		(s.RecipesDir != "" && !filepath.IsAbs(s.RecipesDir)) {
		return Settings{}, false, fmt.Errorf("%s is damaged; delete it and install again", filepath.Join(home, settingsFile))
	}
	return s, true, nil
}

// Save writes settings.json.
func (s Settings) Save(home string) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(home, settingsFile), append(b, '\n'), 0o600)
}

// portChoices are tried in order. 8080 is the usual one; the rest skip it
// when another program already uses it, as on many a NAS.
var portChoices = []int{8080, 8484, 8485, 8486, 8487, 8488, 8489}

// choosePort returns the first free port from portChoices.
func choosePort(free func(int) bool) (int, error) {
	for _, p := range portChoices {
		if free(p) {
			return p, nil
		}
	}
	return 0, errors.New("ports 8080 and 8484-8489 are all in use; set CORNMEAL_ADDR or free one of them")
}

func portFree(port int) bool {
	l, err := net.Listen("tcp", ":"+strconv.Itoa(port))
	if err != nil {
		return false
	}
	l.Close()
	return true
}

// LocalURL is the address to open the app on this computer.
func LocalURL(port int) string { return "http://localhost:" + strconv.Itoa(port) + "/" }

// PhoneURL is the address to open the app from a phone on the same
// network, or "" when the computer has no network address.
func PhoneURL(port int) string {
	// Dialing UDP sends nothing; it only asks the system which address
	// it would use to reach the internet, which is the one phones see.
	c, err := net.Dial("udp", "192.0.2.1:9")
	if err != nil {
		return ""
	}
	defer c.Close()
	ip := c.LocalAddr().(*net.UDPAddr).IP
	if ip.IsLoopback() || ip.To4() == nil {
		return ""
	}
	return "http://" + net.JoinHostPort(ip.String(), strconv.Itoa(port)) + "/"
}

// healthy reports whether a Cornmeal server answers on the port.
func healthy(port int) bool {
	c := &http.Client{Timeout: 2 * time.Second}
	resp, err := c.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/healthz")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// waitHealthy waits up to d for the server to answer.
func waitHealthy(port int, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for {
		if healthy(port) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// maxLogBytes is when the log file starts over, keeping one older file.
const maxLogBytes = 5 << 20

// OpenLog opens the installed server's log file, logs/cornmeal.log in Home.
func OpenLog(home string) (io.WriteCloser, error) { return openLog(home, "cornmeal.log") }

func openLog(home, name string) (io.WriteCloser, error) {
	dir := filepath.Join(home, "logs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, name)
	if st, err := os.Stat(path); err == nil && st.Size() > maxLogBytes {
		os.Rename(path, path+".1")
	}
	return os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
}

// copyFile copies the running program to dst through a temporary file, so
// a half-copied program is never left in place.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	// Windows can take a moment to let go of a program that was just
	// stopped, so the swap is retried for a few seconds.
	var rerr error
	for i := 0; i < 20; i++ {
		if rerr = os.Rename(tmp, dst); rerr == nil {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	os.Remove(tmp)
	return rerr
}

// samePath reports whether two paths name the same file.
func samePath(a, b string) bool {
	sa, err1 := os.Stat(a)
	sb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(sa, sb)
}

// internetShortcut is a Windows .url file that opens url in the browser,
// showing the icon of the program at icon.
func internetShortcut(url, icon string) string {
	return "[InternetShortcut]\r\nURL=" + url + "\r\nIconFile=" + icon + "\r\nIconIndex=0\r\n"
}
