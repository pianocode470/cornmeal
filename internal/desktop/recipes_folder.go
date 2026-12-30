package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// RecipesFolder lets first-time setup and Settings choose the folder
// Cornmeal reads recipes from. Only computer installs have one: in a container the
// folder is whatever is mounted at /recipes.
type RecipesFolder struct {
	paths    Paths
	onChange func(dir string)

	mu      sync.Mutex
	current string
}

// NewRecipesFolder starts at the folder in use. onChange is told the new
// folder after a change, so the watcher can move to it.
func NewRecipesFolder(p Paths, onChange func(dir string)) *RecipesFolder {
	return &RecipesFolder{paths: p, onChange: onChange, current: p.Recipes}
}

// Current is the folder in use.
func (f *RecipesFolder) Current() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.current
}

// CanBrowse says whether this computer can show a folder window.
func (f *RecipesFolder) CanBrowse() bool { return canBrowse }

// Browse shows the computer's own folder window, opened at the current
// folder, or the closest one above it if that isn't created yet. It returns false if the person cancels.
func (f *RecipesFolder) Browse() (string, bool) {
	if !canBrowse {
		return "", false
	}
	return chooseFolder(existing(f.Current()))
}

// existing returns dir, or the closest folder above it that exists. The Mac
// folder window refuses to open at a missing folder.
func existing(dir string) string {
	for !dirExists(dir) && filepath.Dir(dir) != dir {
		dir = filepath.Dir(dir)
	}
	return dir
}

// Set checks dir, creates it if needed, saves it in settings.json and
// moves the watcher to it. Nothing in the old folder is touched.
func (f *RecipesFolder) Set(dir string) error {
	dir, err := checkRecipesDir(dir, f.paths)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return errors.New("Cornmeal can't create that folder. Pick one you can write to.")
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return errors.New("That isn't a folder. Pick a folder, not a file.")
	}
	if _, err := os.ReadDir(dir); err != nil {
		return errors.New("Cornmeal can't open that folder. Pick one you can read.")
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	s, found, err := LoadSettings(f.paths.Home)
	if err != nil {
		return err
	}
	if !found {
		return errors.New("Cornmeal's settings are missing; install it again")
	}
	s.RecipesDir = dir
	if err := s.Save(f.paths.Home); err != nil {
		return fmt.Errorf("cannot save settings: %w", err)
	}
	f.current = dir
	if f.onChange != nil {
		f.onChange(dir)
	}
	return nil
}

// checkRecipesDir cleans a typed folder and refuses ones that would make
// Cornmeal read far more than recipes: a whole drive, the whole home
// folder, or its own data.
func checkRecipesDir(dir string, p Paths) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" || len(dir) > 1024 {
		return "", errors.New("Type or pick a folder for your recipes.")
	}
	if !filepath.IsAbs(dir) {
		return "", errors.New("Use the folder's full path, such as " + p.Recipes)
	}
	dir = filepath.Clean(dir)
	if filepath.Dir(dir) == dir {
		return "", errors.New("Pick a folder, not a whole drive.")
	}
	if home, err := os.UserHomeDir(); err == nil && samePath(dir, home) {
		return "", errors.New("Pick a folder inside your home folder, not the whole home folder.")
	}
	if within(dir, p.Home) {
		return "", errors.New("That folder holds Cornmeal's own data. Pick another one.")
	}
	return dir, nil
}

// within reports whether dir is parent or inside it.
func within(dir, parent string) bool {
	rel, err := filepath.Rel(parent, dir)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
