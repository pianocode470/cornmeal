package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestVersionOrder(t *testing.T) {
	order := []string{"v0.1.0-rc1", "v0.1.0-test1", "v0.1.0-test9", "v0.1.0-test10", "v0.1.0-test10.1", "v0.1.0", "v0.1.1-test1", "v0.1.1", "v0.2.0", "v0.10.0", "v1.0.0"}
	for i, a := range order {
		for j, b := range order {
			va, ok1 := ParseVersion(a)
			vb, ok2 := ParseVersion(b)
			if !ok1 || !ok2 {
				t.Fatalf("%s or %s did not parse", a, b)
			}
			want := 0
			if i < j {
				want = -1
			} else if i > j {
				want = 1
			}
			if got := va.Compare(vb); got != want {
				t.Errorf("%s vs %s: %d, want %d", a, b, got, want)
			}
		}
	}
	for _, s := range []string{"", "dev", "ci", "106a29a", "0.1.0", "v1", "v1.2", "v1.2.3-", "v1.2.3 ", "v1.2.3/../x"} {
		if _, ok := ParseVersion(s); ok {
			t.Errorf("%q should not be a version", s)
		}
	}
}

func testKey(t *testing.T, letter string) ed25519.PrivateKey {
	t.Helper()
	k, err := SigningKey(strings.Repeat(letter, MinSecretLen))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// Installed copies hold the public key, so the way it is worked out from
// the secret must never change.
func TestSigningKeyNeverChanges(t *testing.T) {
	const want = "1oXeNHHpMIyc/0GVvENhZmeZy/vunIWS5JesncOq3aw="
	if got := PublicKey(testKey(t, "a")); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if _, err := SigningKey("short"); err == nil {
		t.Error("a short secret should be refused")
	}
}

// pretendGitHub serves releases the way GitHub does.
type pretendGitHub struct {
	t        *testing.T
	key      ed25519.PrivateKey
	releases []map[string]any
	files    map[string][]byte // "<tag>/<name>"
	hits     atomic.Int64
	srv      *httptest.Server
}

func newGitHub(t *testing.T) *pretendGitHub {
	g := &pretendGitHub{t: t, key: testKey(t, "a"), files: map[string][]byte{}}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.hits.Add(1)
		if r.URL.Path == "/repos/example/app/releases" {
			json.NewEncoder(w).Encode(g.releases)
			return
		}
		b, ok := g.files[strings.TrimPrefix(r.URL.Path, "/example/app/releases/download/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *pretendGitHub) source() *Source {
	return NewSource(g.srv.URL+"/example/app", PublicKey(testKey(g.t, "a")))
}

// publish adds a release whose program is a script that prints says.
func (g *pretendGitHub) publish(tag, says string, pre bool) {
	program := []byte("#!/bin/sh\necho " + says + "\n")
	sum := sha256.Sum256(program)
	m := Manifest{Version: tag, Files: []File{{OS: runtime.GOOS, Arch: runtime.GOARCH, Name: "app", Size: int64(len(program)), SHA256: hex.EncodeToString(sum[:])}}}
	b, _ := json.Marshal(m)
	g.files[tag+"/app"] = program
	g.files[tag+"/"+ManifestName] = b
	g.files[tag+"/"+SignatureName] = Sign(g.key, b)
	g.releases = append(g.releases, map[string]any{"tag_name": tag, "draft": false, "prerelease": pre,
		"assets": []map[string]any{{"name": "app"}, {"name": ManifestName}, {"name": SignatureName}}})
}

func TestTestBuildsAreOnlyOfferedToTestBuilds(t *testing.T) {
	g := newGitHub(t)
	g.publish("v1.0.0", "v1.0.0", false)
	g.publish("v1.1.0-test1", "v1.1.0-test1", true)
	g.releases = append(g.releases, map[string]any{"tag_name": "v9.0.0", "assets": []any{}}) // still being built
	for _, c := range []struct {
		tests bool
		want  string
	}{{false, "v1.0.0"}, {true, "v1.1.0-test1"}} {
		m, ok, err := g.source().Latest(context.Background(), c.tests)
		if err != nil || !ok || m.Version != c.want {
			t.Errorf("tests=%v: got %q %v %v, want %s", c.tests, m.Version, ok, err, c.want)
		}
	}
}

func TestOnlySignedReleasesAreTrusted(t *testing.T) {
	latest := func(g *pretendGitHub) error {
		_, _, err := g.source().Latest(context.Background(), false)
		return err
	}
	g := newGitHub(t)
	g.key = testKey(t, "b") // someone else's key
	g.publish("v1.0.0", "v1.0.0", false)
	if err := latest(g); err != errSignature {
		t.Errorf("wrong key: %v", err)
	}

	g = newGitHub(t)
	g.publish("v1.0.0", "v1.0.0", false)
	name := "v1.0.0/" + ManifestName
	g.files[name] = bytes.Replace(g.files[name], []byte("v1.0.0"), []byte("v2.0.0"), 1)
	if err := latest(g); err != errSignature {
		t.Errorf("changed list: %v", err)
	}

	// An old, properly signed release passed off as a new one.
	g = newGitHub(t)
	g.publish("v1.0.0", "v1.0.0", false)
	g.releases[0]["tag_name"] = "v3.0.0"
	for _, n := range []string{ManifestName, SignatureName} {
		g.files["v3.0.0/"+n] = g.files["v1.0.0/"+n]
	}
	if err := latest(g); err == nil {
		t.Error("an old release under a new name should be refused")
	}
}

// fakeInstaller stands in for internal/desktop.
type fakeInstaller struct {
	dir     string
	started chan string
}

func (f *fakeInstaller) ProgramPath() (string, error) { return filepath.Join(f.dir, "new"), nil }
func (f *fakeInstaller) Start(from, to string) error  { f.started <- from + ">" + to; return nil }
func (f *fakeInstaller) Last() (Result, bool)         { return Result{}, false }
func (f *fakeInstaller) Running() bool                { return false }

func testManager(t *testing.T, g *pretendGitHub, current string) (*Manager, *fakeInstaller, *atomic.Int64) {
	inst := &fakeInstaller{dir: t.TempDir(), started: make(chan string, 1)}
	var backups atomic.Int64
	return NewManager(Options{
		Current: current, Source: g.source(), Installer: inst, Log: slog.New(slog.DiscardHandler),
		Backup: func(context.Context) error { backups.Add(1); return nil },
	}), inst, &backups
}

// settle waits until a background update has ended.
func settle(t *testing.T, m *Manager) Info {
	t.Helper()
	for range 500 {
		if info := m.Info(); info.State == Idle {
			return info
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the update never ended")
	return Info{}
}

func TestInstallDownloadsChecksAndHandsOver(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the pretend program is a shell script; tools/updatetest covers Windows")
	}
	g := newGitHub(t)
	g.publish("v1.1.0", "v1.1.0", false)
	m, inst, backups := testManager(t, g, "v1.0.0")
	if err := m.Install(); err == nil {
		t.Error("nothing was found yet, so there is nothing to install")
	}
	if err := m.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if info := m.Info(); info.Available != "v1.1.0" || info.How != BySelf || !strings.HasSuffix(info.Page, "/example/app/releases/tag/v1.1.0") {
		t.Fatalf("info %+v", info)
	}
	if err := m.Install(); err != nil {
		t.Fatal(err)
	}
	if info := settle(t, m); info.Problem != "" {
		t.Fatalf("problem: %s", info.Problem)
	}
	if got := <-inst.started; got != "v1.0.0>v1.1.0" {
		t.Errorf("started %q", got)
	}
	if backups.Load() != 1 {
		t.Error("want a backup before the update")
	}
}

func TestBadDownloadsChangeNothing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the pretend program is a shell script")
	}
	for name, spoil := range map[string]func(*pretendGitHub){
		"changed":       func(g *pretendGitHub) { g.files["v1.1.0/app"][12] ^= 1 },
		"longer":        func(g *pretendGitHub) { g.files["v1.1.0/app"] = append(g.files["v1.1.0/app"], '\n') },
		"cut short":     func(g *pretendGitHub) { g.files["v1.1.0/app"] = g.files["v1.1.0/app"][:5] },
		"missing":       func(g *pretendGitHub) { delete(g.files, "v1.1.0/app") },
		"wrong version": func(g *pretendGitHub) { g.releases = nil; g.publish("v1.1.0", "v0.5.0", false) },
	} {
		g := newGitHub(t)
		g.publish("v1.1.0", "v1.1.0", false)
		spoil(g)
		m, inst, backups := testManager(t, g, "v1.0.0")
		if err := m.Check(context.Background()); err != nil {
			t.Fatal(name, err)
		}
		if err := m.Install(); err != nil {
			t.Fatal(name, err)
		}
		if info := settle(t, m); !strings.Contains(info.Problem, "othing was changed") {
			t.Errorf("%s: problem %q", name, info.Problem)
		}
		if len(inst.started) != 0 || backups.Load() != 0 {
			t.Errorf("%s: the update went ahead", name)
		}
	}
}

func TestOlderAndEqualVersionsAreNotOffered(t *testing.T) {
	g := newGitHub(t)
	g.publish("v1.0.0", "v1.0.0", false)
	for _, current := range []string{"v1.0.0", "v1.0.1", "v1.1.0-test1"} {
		m, _, _ := testManager(t, g, current)
		if err := m.Check(context.Background()); err != nil {
			t.Fatal(err)
		}
		if info := m.Info(); info.Available != "" || info.CheckedAt == nil {
			t.Errorf("%s: %+v", current, info)
		}
	}
}

func TestHowEachKindOfInstallUpdates(t *testing.T) {
	g := newGitHub(t)
	g.publish("v1.1.0", "v1.1.0", false)
	m := NewManager(Options{Current: "v1.0.0", Source: g.source(), Container: true, Log: slog.New(slog.DiscardHandler)})
	m.Check(context.Background())
	if info := m.Info(); info.How != ByContainer || info.Available != "v1.1.0" {
		t.Errorf("container: %+v", info)
	}
	if err := m.Install(); err == nil {
		t.Error("a container can't update itself")
	}
	if m := NewManager(Options{Current: "v1.0.0", Source: g.source()}); m.Info().How != ByHand {
		t.Error("a program run directly is updated by hand")
	}

	before := g.hits.Load()
	for _, o := range []Options{{Current: "dev", Source: g.source()}, {Current: "v1.0.0", Source: NewSource("", "")}} {
		m := NewManager(o)
		if m.Info().How != Off {
			t.Errorf("%q: %+v", o.Current, m.Info())
		}
		m.Check(context.Background())
		m.Run(context.Background())
	}
	if g.hits.Load() != before {
		t.Error("a copy without updates must not contact anyone")
	}
}

func TestUnpackTakesOnlyTheProgram(t *testing.T) {
	dir := t.TempDir()
	var z bytes.Buffer
	zw := zip.NewWriter(&z)
	for _, n := range []string{"My App.app/Contents/Info.plist", "My App.app/Contents/MacOS/app"} {
		w, _ := zw.Create(n)
		w.Write([]byte("in " + n))
	}
	zw.Close()
	var g bytes.Buffer
	gz := gzip.NewWriter(&g)
	tw := tar.NewWriter(gz)
	for _, n := range []string{"../evil", "app/app"} {
		tw.WriteHeader(&tar.Header{Name: n, Mode: 0o755, Size: int64(len("in " + n)), Typeflag: tar.TypeReg})
		tw.Write([]byte("in " + n))
	}
	tw.Close()
	gz.Close()
	for _, c := range []struct {
		name, program string
		data          []byte
	}{{"a.zip", "My App.app/Contents/MacOS/app", z.Bytes()}, {"a.tar.gz", "app/app", g.Bytes()}} {
		src, dst := filepath.Join(dir, c.name), filepath.Join(dir, "out")
		os.WriteFile(src, c.data, 0o600)
		if err := unpack(src, File{Name: c.name, Program: c.program}, dst); err != nil {
			t.Fatal(c.name, err)
		}
		if b, _ := os.ReadFile(dst); string(b) != "in "+c.program {
			t.Errorf("%s: got %q", c.name, b)
		}
		if err := unpack(src, File{Name: c.name, Program: "nope"}, dst); err == nil {
			t.Errorf("%s: a missing program should be an error", c.name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "..", "evil")); err == nil {
		t.Error("another file was unpacked")
	}
}
