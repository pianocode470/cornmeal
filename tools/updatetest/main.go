// Command updatetest checks a real update on a real computer: it builds two
// versions, installs the first, updates it through the app's API from a
// pretend GitHub, and then offers a broken third version to see that the app
// goes back. CI runs it on Windows, macOS and Linux.
//
// It installs the app for the current user, so it only runs when CI is set.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pianocode470/cornmeal/internal/desktop"
	"github.com/pianocode470/cornmeal/internal/update"
)

const (
	repo   = "test/app"
	secret = "only for this test, never for a release"
)

func main() {
	if os.Getenv("CI") == "" {
		fmt.Fprintln(os.Stderr, "updatetest replaces the app installed for this user, so it only runs in CI")
		os.Exit(2)
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "FAILED:", err)
		showLogs()
		os.Exit(1)
	}
	fmt.Println("all good")
}

func run() error {
	work, err := os.MkdirTemp("", "updatetest-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	os.Setenv("UPDATE_SIGNING_SECRET", secret)
	key, err := update.SigningKey(secret)
	if err != nil {
		return err
	}

	hub := &github{dir: work}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	go http.Serve(l, hub)
	address := "http://" + l.Addr().String() + "/" + repo

	for _, v := range []string{"v0.0.1", "v0.0.2"} {
		if err := goRun("run", "./tools/release", "-version", v, "-only", runtime.GOOS, "-updates", address, "-out", filepath.Join(work, v)); err != nil {
			return err
		}
	}
	if err := buildBroken(filepath.Join(work, "v0.0.3"), func(m []byte) []byte { return update.Sign(key, m) }); err != nil {
		return err
	}

	// Install v0.0.1 the way its download would, without the windows.
	hub.publish("v0.0.1")
	src := update.NewSource(address, update.PublicKey(key))
	m, ok, err := src.Latest(context.Background(), false)
	if err != nil || !ok {
		return fmt.Errorf("v0.0.1 is not there: %v", err)
	}
	file, _ := m.For(runtime.GOOS, runtime.GOARCH)
	first := filepath.Join(work, "first.exe")
	if err := src.Fetch(context.Background(), "v0.0.1", file, first, nil); err != nil {
		return err
	}
	paths, err := desktop.DefaultPaths()
	if err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		// Installs from when the app was called Foods Day keep the old
		// database name, so one system tests that. SQLite takes an empty
		// file as a new database.
		if err := os.MkdirAll(paths.Data, 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(paths.Data, "foodsday.db"), nil, 0o600); err != nil {
			return err
		}
	}
	if out, err := exec.Command(first, "install-update").CombinedOutput(); err != nil {
		return fmt.Errorf("install v0.0.1: %w: %s", err, out)
	}
	settings, _, err := desktop.LoadSettings(paths.Home)
	if err != nil {
		return err
	}
	jar, _ := cookiejar.New(nil)
	app := &app{base: "http://localhost:" + strconv.Itoa(settings.Port), client: &http.Client{Jar: jar, Timeout: 40 * time.Second}}
	if _, err := app.call("POST", "/api/setup", map[string]any{"household_name": "Update Kitchen", "password": "correct horse battery", "device_name": "test"}); err != nil {
		return fmt.Errorf("setup: %w", err)
	}

	step("updating v0.0.1 to v0.0.2")
	hub.publish("v0.0.2")
	if err := app.update("v0.0.2", "v0.0.2", true); err != nil {
		return err
	}
	step("offering the broken v0.0.3")
	hub.publish("v0.0.3")
	if err := app.update("v0.0.3", "v0.0.2", false); err != nil {
		return err
	}
	return nil
}

func step(s string) { fmt.Println("==", s) }

type app struct {
	base   string
	client *http.Client
}

func (a *app) call(method, path string, body any) (map[string]any, error) {
	b, _ := json.Marshal(body)
	req, err := http.NewRequest(method, a.base+path, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var out map[string]any
	json.NewDecoder(res.Body).Decode(&out)
	if res.StatusCode >= 300 {
		return out, fmt.Errorf("%s %s: %s %v", method, path, res.Status, out)
	}
	return out, nil
}

// update presses the button and waits until version runs is running, still
// signed in and with the same kitchen.
func (a *app) update(offered, runs string, ok bool) error {
	var info map[string]any
	var err error
	// The app also checks by itself, and a press during that gets no answer yet.
	for range 20 {
		if info, err = a.call("POST", "/api/update/check", nil); err != nil {
			return err
		}
		if info["available"] == offered {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if info["how"] != update.BySelf || info["available"] != offered {
		return fmt.Errorf("want %s offered, got %v", offered, info)
	}
	if _, err := a.call("POST", "/api/update/install", nil); err != nil {
		return err
	}
	start := time.Now()
	for {
		if time.Since(start) > 4*time.Minute {
			return fmt.Errorf("the update to %s never ended: %v %v", offered, info, err)
		}
		time.Sleep(500 * time.Millisecond)
		if info, err = a.call("GET", "/api/update", nil); err != nil {
			continue // restarting
		}
		if info["state"] != update.Idle {
			continue
		}
		if p, _ := info["problem"].(string); p != "" {
			return errors.New(p)
		}
		if last, _ := info["last"].(map[string]any); last["to"] == offered {
			if last["ok"] != ok || info["current"] != runs {
				return fmt.Errorf("want %s running and ok=%v, got %v", runs, ok, info)
			}
			break
		}
	}
	session, err := a.call("GET", "/api/session", nil)
	if err != nil {
		return err
	}
	if session["signed_in"] != true || session["household_name"] != "Update Kitchen" {
		return fmt.Errorf("data was not kept: %v", session)
	}
	fmt.Printf("   %s runs, data kept, took %s\n", runs, time.Since(start).Round(time.Second))
	return nil
}

// buildBroken makes a properly signed release of tools/updatetest/broken.
func buildBroken(dir string, sign func([]byte) []byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	program := filepath.Join(dir, "broken.exe")
	if err := goRun("build", "-o", program, "./tools/updatetest/broken"); err != nil {
		return err
	}
	b, err := os.ReadFile(program)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(b)
	manifest, err := json.Marshal(update.Manifest{Version: "v0.0.3", Files: []update.File{{
		OS: runtime.GOOS, Arch: runtime.GOARCH, Name: "broken.exe", Size: int64(len(b)), SHA256: hex.EncodeToString(sum[:]),
	}}})
	if err != nil {
		return err
	}
	return errors.Join(
		os.WriteFile(filepath.Join(dir, update.ManifestName), manifest, 0o644),
		os.WriteFile(filepath.Join(dir, update.SignatureName), sign(manifest), 0o644))
}

func goRun(args ...string) error {
	cmd := exec.Command("go", args...)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

// github answers like GitHub's releases, from folders named after versions.
type github struct {
	dir  string
	mu   sync.Mutex
	tags []string
}

func (g *github) publish(tag string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.tags = append(g.tags, tag)
}

func (g *github) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if r.URL.Path == "/repos/"+repo+"/releases" {
		var list []map[string]any
		for _, tag := range g.tags {
			list = append(list, map[string]any{"tag_name": tag, "assets": []map[string]string{{"name": update.ManifestName}, {"name": update.SignatureName}}})
		}
		json.NewEncoder(w).Encode(list)
		return
	}
	tag, name, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"+repo+"/releases/download/"), "/")
	if !ok || !slices.Contains(g.tags, tag) || filepath.Base(name) != name {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, filepath.Join(g.dir, tag, name))
}

// showLogs prints the app's logs, to see what went wrong.
func showLogs() {
	paths, err := desktop.DefaultPaths()
	if err != nil {
		return
	}
	files, _ := filepath.Glob(filepath.Join(paths.Home, "logs", "*"))
	more, _ := filepath.Glob(filepath.Join(paths.Home, "updates", "*.json"))
	for _, f := range append(files, more...) {
		b, _ := os.ReadFile(f)
		fmt.Printf("---- %s\n%.6000s\n", f, b)
	}
}
