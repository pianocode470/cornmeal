package desktop

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRecipesFolderSetSavesAndSwitches(t *testing.T) {
	root := t.TempDir()
	p := Paths{Home: filepath.Join(root, "app"), Recipes: filepath.Join(root, "Documents", "Cornmeal Recipes")}
	os.MkdirAll(p.Home, 0o700)
	(Settings{Port: 8484}).Save(p.Home)
	var moved string
	f := NewRecipesFolder(p, func(dir string) { moved = dir })

	want := filepath.Join(root, "Cooking", "PDFs")
	if err := f.Set(want + string(filepath.Separator)); err != nil {
		t.Fatal(err)
	}
	if f.Current() != want || moved != want || !dirExists(want) {
		t.Errorf("current %q moved %q exists %v", f.Current(), moved, dirExists(want))
	}
	s, _, _ := LoadSettings(p.Home)
	if s.RecipesDir != want || s.Port != 8484 {
		t.Errorf("settings %+v", s)
	}
}

func TestRecipesFolderRefusesRiskyFolders(t *testing.T) {
	root := t.TempDir()
	p := Paths{Home: filepath.Join(root, "app"), Recipes: filepath.Join(root, "Recipes")}
	home, _ := os.UserHomeDir()
	for _, dir := range []string{"", "relative/folder", string(filepath.Separator), home, p.Home, filepath.Join(p.Home, "data")} {
		if _, err := checkRecipesDir(dir, p); err == nil {
			t.Errorf("%q was accepted", dir)
		}
	}
	if _, err := checkRecipesDir(filepath.Join(root, "Recipes"), p); err != nil {
		t.Errorf("a normal folder was refused: %v", err)
	}
}

func TestExistingFindsTheClosestFolder(t *testing.T) {
	root := t.TempDir()
	if got := existing(filepath.Join(root, "Documents", "Cornmeal Recipes")); got != root {
		t.Errorf("got %q, want %q", got, root)
	}
	if got := existing(root); got != root {
		t.Errorf("got %q, want %q", got, root)
	}
}
