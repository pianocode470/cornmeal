package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"debug/macho"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pianocode470/cornmeal/internal/update"
)

// buildTiny cross-compiles a one-line program, which is much faster than
// building the whole server.
func buildTiny(t *testing.T, goos, goarch string) []byte {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "main.go")
	os.WriteFile(src, []byte("package main\nfunc main() {}\n"), 0o644)
	out := filepath.Join(dir, "prog")
	cmd := exec.Command("go", "build", "-o", out, src)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+goos, "GOARCH="+goarch, "GO111MODULE=off")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, b)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestFatMachOHoldsBothChips(t *testing.T) {
	intel := buildTiny(t, "darwin", "amd64")
	apple := buildTiny(t, "darwin", "arm64")
	fat, err := fatMachO([][]byte{intel, apple})
	if err != nil {
		t.Fatal(err)
	}
	ff, err := macho.NewFatFile(bytes.NewReader(fat))
	if err != nil {
		t.Fatalf("not a valid universal file: %v", err)
	}
	defer ff.Close()
	if len(ff.Arches) != 2 || ff.Arches[0].Cpu != macho.CpuAmd64 || ff.Arches[1].Cpu != macho.CpuArm64 {
		t.Fatalf("arches %+v", ff.Arches)
	}
	for i, want := range [][]byte{intel, apple} {
		a := ff.Arches[i].FatArchHeader
		if a.Offset%(1<<fatAlignLog2) != 0 {
			t.Errorf("slice %d not aligned: %d", i, a.Offset)
		}
		if !bytes.Equal(fat[a.Offset:a.Offset+a.Size], want) {
			t.Errorf("slice %d was changed", i)
		}
	}
}

func TestFatMachORejectsOtherPrograms(t *testing.T) {
	if _, err := fatMachO([][]byte{[]byte("MZ not a mac program")}); err == nil {
		t.Fatal("want an error")
	}
	if _, err := fatMachO(nil); err == nil {
		t.Fatal("want an error")
	}
}

func TestMacZipLayout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mac.zip")
	if err := writeMacZip(path, []byte("program"), "v1.0.0"); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	modes := map[string]os.FileMode{}
	for _, f := range zr.File {
		modes[f.Name] = f.Mode()
	}
	if m := modes["Cornmeal.app/Contents/MacOS/cornmeal"]; m.Perm() != 0o755 {
		t.Errorf("program mode %v, want runnable", m)
	}
	if _, ok := modes["Cornmeal.app/Contents/Info.plist"]; !ok {
		t.Errorf("no Info.plist in %v", modes)
	}
	if _, ok := modes["Cornmeal.app/Contents/Resources/Cornmeal.icns"]; !ok {
		t.Errorf("no icon in %v", modes)
	}
}

func TestLinuxTarballLayout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "linux.tar.gz")
	if err := writeLinuxTarball(path, []byte("program")); err != nil {
		t.Fatal(err)
	}
	f, _ := os.Open(path)
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	found := map[string]int64{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		found[h.Name] = h.Mode
	}
	if found["cornmeal/cornmeal"] != 0o755 {
		t.Errorf("program mode %o", found["cornmeal/cornmeal"])
	}
	if _, ok := found["cornmeal/README.txt"]; !ok {
		t.Error("no README")
	}
}

func TestChecksums(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.exe")
	os.WriteFile(a, []byte("hello"), 0o644)
	sums := filepath.Join(dir, "SHA256SUMS.txt")
	if err := writeChecksums(sums, []string{a}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(sums)
	want := "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824  a.exe\n"
	if string(b) != want {
		t.Errorf("got %q", b)
	}
}

func TestVersionMustBePlain(t *testing.T) {
	for _, v := range []string{"", "v1 -X main.x=y", "v1;rm", "../v1"} {
		err := build(options{version: v, out: t.TempDir()})
		if err == nil || !strings.Contains(err.Error(), "may only use") {
			t.Errorf("version %q: got %v", v, err)
		}
	}
}

func TestReleaseMustFollowThePreviousKey(t *testing.T) {
	first, err := update.SigningKey(strings.Repeat("a", update.MinSecretLen))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	m := update.Manifest{Version: "v1.0.0", Files: []update.File{{OS: "linux", Arch: "amd64", Name: "a", Size: 1, SHA256: strings.Repeat("0", 64)}}}
	if _, err := writeManifest(dir, m, first); err != nil {
		t.Fatal(err)
	}
	if err := checkPrevious(dir, first); err != nil {
		t.Errorf("same secret: %v", err)
	}
	other, _ := update.SigningKey(strings.Repeat("b", update.MinSecretLen))
	if err := checkPrevious(dir, other); err == nil {
		t.Error("a changed secret must stop the release")
	}
}

func TestUpdatesNeedARealVersionAndRepository(t *testing.T) {
	for _, o := range []options{
		{version: "ci", updates: "example/app"},
		{version: "v1.0.0", updates: "example/app -X main.version=evil"},
		{version: "v1.0.0", updates: "not a repo"},
	} {
		o.out = t.TempDir()
		if err := build(o); err == nil {
			t.Errorf("%+v: want an error", o)
		}
	}
}
