package server

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeFolder stands in for a computer install's recipes folder.
type fakeFolder struct {
	current string
	browse  bool
	picked  string
	browsed int
	set     []string // folders created and saved
}

func (f *fakeFolder) Current() string { return f.current }
func (f *fakeFolder) CanBrowse() bool { return f.browse }
func (f *fakeFolder) Browse() (string, bool) {
	f.browsed++
	return f.picked, f.picked != ""
}
func (f *fakeFolder) Set(dir string) error {
	if !strings.HasPrefix(dir, "/") {
		return errors.New("Use the folder's full path.")
	}
	f.current = dir
	f.set = append(f.set, dir)
	return nil
}

func setupWithFolder(dir string) string {
	return `{"household_name":"The Kitchen","password":"long-enough-pw","device_name":"PC","recipes_dir":"` + dir + `"}`
}

func TestSetupOffersRecipesFolderOnComputerInstalls(t *testing.T) {
	opts := testOptions(t)
	folder := &fakeFolder{current: "/home/jo/Documents/Recipes", browse: true}
	opts.RecipesFolder = folder
	h := New(opts)

	local := newClient(t, h)
	local.ip = "127.0.0.1"
	_, s := local.do("GET", "/api/session", "")
	if s["recipes_dir"] != folder.current || s["recipes_browse"] != true {
		t.Fatalf("session on the computer = %v", s)
	}
	phone := newClient(t, h)
	phone.ip = "192.168.1.20"
	_, s = phone.do("GET", "/api/session", "")
	if _, ok := s["recipes_dir"]; ok {
		t.Fatalf("a phone should not see the folder: %v", s)
	}
	if rec, _ := phone.do("POST", "/api/setup", setupWithFolder("/home/jo/Private")); rec.Code != http.StatusForbidden || folder.current == "/home/jo/Private" {
		t.Fatalf("a phone chose a folder: status %d, folder %q", rec.Code, folder.current)
	}

	if rec, _ := local.do("POST", "/api/setup", setupWithFolder("relative")); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad folder: status %d", rec.Code)
	}
	if rec, _ := local.do("POST", "/api/setup", setupWithFolder("/srv/recipes")); rec.Code != http.StatusOK {
		t.Fatalf("setup: status %d", rec.Code)
	}
	if folder.current != "/srv/recipes" {
		t.Errorf("folder is %q", folder.current)
	}
	// Once set up, the folder is no longer shared with signed-out visitors.
	_, s = phone.do("GET", "/api/session", "")
	if _, ok := s["recipes_dir"]; ok {
		t.Errorf("session after setup still shows the folder: %v", s)
	}
}

func TestContainerSetupHasNoRecipesFolder(t *testing.T) {
	h := New(testOptions(t))
	c := newClient(t, h)
	_, s := c.do("GET", "/api/session", "")
	if _, ok := s["recipes_dir"]; ok {
		t.Fatalf("container session shows a folder: %v", s)
	}
	// A folder sent anyway is ignored, not an error.
	if rec, _ := c.do("POST", "/api/setup", setupWithFolder("/srv/recipes")); rec.Code != http.StatusOK {
		t.Fatalf("setup: status %d", rec.Code)
	}
}

func TestBrowseOnlyFromThisComputerDuringSetup(t *testing.T) {
	opts := testOptions(t)
	folder := &fakeFolder{current: "/home/jo/Recipes", browse: true, picked: "/home/jo/Cooking"}
	opts.RecipesFolder = folder
	h := New(opts)

	phone := newClient(t, h)
	phone.ip = "192.168.1.20"
	if rec, _ := phone.do("POST", "/api/setup/browse", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("browse from a phone: status %d", rec.Code)
	}
	local := newClient(t, h)
	local.ip = "127.0.0.1"
	rec, out := local.do("POST", "/api/setup/browse", "")
	if rec.Code != http.StatusOK || out["picked"] != true || out["recipes_dir"] != "/home/jo/Cooking" {
		t.Fatalf("browse: %d %v", rec.Code, out)
	}
	local.do("POST", "/api/setup", setupBody())
	if rec, _ := local.do("POST", "/api/setup/browse", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("browse after setup: status %d", rec.Code)
	}
	if folder.browsed != 1 {
		t.Errorf("folder window opened %d times", folder.browsed)
	}
}

// A proxy on the same computer, or a website whose name points at it, also
// connects from 127.0.0.1. The address asked for tells them apart.
func TestFromThisComputerNeedsLocalAddress(t *testing.T) {
	for _, c := range []struct {
		remote, host string
		want         bool
	}{
		{"127.0.0.1:5000", "localhost:8080", true},
		{"127.0.0.1:5000", "127.0.0.1:8080", true},
		{"[::1]:5000", "[::1]:8080", true},
		{"[::1]:5000", "[::1]", true},
		{"127.0.0.1:5000", "localhost", true},
		{"127.0.0.1:5000", "evil.example:8080", false},
		{"127.0.0.1:5000", "192.168.1.5:8080", false},
		{"192.168.1.20:5000", "localhost:8080", false},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr, r.Host = c.remote, c.host
		if got := fromThisComputer(r); got != c.want {
			t.Errorf("from %s to %s = %v, want %v", c.remote, c.host, got, c.want)
		}
	}
}

func TestSetupFromAPhoneUsesTheSuggestedFolder(t *testing.T) {
	opts := testOptions(t)
	folder := &fakeFolder{current: "/home/jo/Documents/Recipes"}
	opts.RecipesFolder = folder
	phone := newClient(t, New(opts))
	phone.ip = "192.168.1.20"

	phone.do("GET", "/api/session", "")
	phone.do("POST", "/api/setup", `{"household_name":"K","password":"short","device_name":"phone"}`)
	if len(folder.set) != 0 {
		t.Fatalf("a folder was saved before setup finished: %v", folder.set)
	}
	if rec, _ := phone.do("POST", "/api/setup", setupBody()); rec.Code != http.StatusOK {
		t.Fatalf("setup: status %d", rec.Code)
	}
	if len(folder.set) != 1 || folder.set[0] != "/home/jo/Documents/Recipes" {
		t.Fatalf("saved folders %v", folder.set)
	}
	// Signed in, Settings can show where it is.
	if _, s := phone.do("GET", "/api/session", ""); s["recipes_dir"] != folder.current {
		t.Errorf("session after setup = %v", s)
	}
}

func TestChangeRecipesFolderInSettings(t *testing.T) {
	opts := testOptions(t)
	folder := &fakeFolder{current: "/home/jo/Recipes", browse: true, picked: "/home/jo/Cooking"}
	opts.RecipesFolder = folder
	h := New(opts)
	local := newClient(t, h)
	local.ip = "127.0.0.1"
	const change = `{"recipes_dir":"/home/jo/Cooking"}`

	// Signed out, nobody can, not even on the computer itself.
	if rec, _ := local.do("PUT", "/api/recipes-folder", change); rec.Code != http.StatusUnauthorized {
		t.Fatalf("change before sign-in: status %d", rec.Code)
	}
	if rec, _ := local.do("POST", "/api/recipes-folder/browse", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("browse before sign-in: status %d", rec.Code)
	}
	local.do("POST", "/api/setup", setupBody())
	folder.set = nil

	// A signed-in phone sees the folder but can't change it.
	phone := newClient(t, h)
	phone.ip = "192.168.1.20"
	phone.cookie = local.cookie
	if _, s := phone.do("GET", "/api/session", ""); s["recipes_dir"] != "/home/jo/Recipes" || s["recipes_change"] != false || s["recipes_browse"] != false {
		t.Fatalf("session on a phone = %v", s)
	}
	if rec, _ := phone.do("PUT", "/api/recipes-folder", change); rec.Code != http.StatusForbidden {
		t.Fatalf("change from a phone: status %d", rec.Code)
	}
	if rec, _ := phone.do("POST", "/api/recipes-folder/browse", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("browse from a phone: status %d", rec.Code)
	}
	if len(folder.set) != 0 || folder.browsed != 0 {
		t.Fatalf("a phone reached the folder: %+v", folder)
	}

	if _, s := local.do("GET", "/api/session", ""); s["recipes_change"] != true || s["recipes_browse"] != true {
		t.Fatalf("session on the computer = %v", s)
	}
	if rec, out := local.do("POST", "/api/recipes-folder/browse", ""); rec.Code != http.StatusOK || out["recipes_dir"] != "/home/jo/Cooking" {
		t.Fatalf("browse: %d %v", rec.Code, out)
	}
	if rec, out := local.do("PUT", "/api/recipes-folder", `{"recipes_dir":"relative"}`); rec.Code != http.StatusBadRequest || out["error"] == "" {
		t.Fatalf("bad folder: %d %v", rec.Code, out)
	}
	if rec, out := local.do("PUT", "/api/recipes-folder", change); rec.Code != http.StatusOK || out["recipes_dir"] != "/home/jo/Cooking" {
		t.Fatalf("change: %d %v", rec.Code, out)
	}
	if folder.current != "/home/jo/Cooking" {
		t.Errorf("folder is %q", folder.current)
	}
}

func TestContainerFolderCannotBeChanged(t *testing.T) {
	c := newClient(t, New(testOptions(t)))
	c.ip = "127.0.0.1"
	c.do("POST", "/api/setup", setupBody())
	if rec, _ := c.do("PUT", "/api/recipes-folder", `{"recipes_dir":"/srv"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("status %d", rec.Code)
	}
}
