// Command release builds the Cornmeal downloads for people who install it
// on their own computer instead of a NAS:
//
//	Cornmeal-<version>-windows-x64.exe     double-click to install
//	Cornmeal-<version>-windows-arm64.exe
//	Cornmeal-<version>-mac.zip             Cornmeal.app, Intel and Apple chips in one
//	Cornmeal-<version>-linux-x64.tar.gz    ./cornmeal install
//	Cornmeal-<version>-linux-arm64.tar.gz
//	SHA256SUMS.txt
//	update.json, update.json.sig           what installed copies update from
//
// It uses only Go and the standard library, so it runs the same on any
// computer and in CI. Usage, from the repository root:
//
//	go run ./tools/release -version v0.1.0 -out dist
//
// With -updates owner/name, the programs look for new versions in the releases
// of that GitHub repository. That needs the signing secret in
// UPDATE_SIGNING_SECRET, which signs update.json; its public key goes into the
// programs. Without -updates the programs never look for updates.
package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/pianocode470/cornmeal/internal/desktop"
	"github.com/pianocode470/cornmeal/internal/update"
)

// target is one operating system and processor to build for.
type target struct{ goos, goarch string }

var validVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

func main() {
	version := flag.String("version", "dev", "version to stamp into the program, such as v0.1.0")
	out := flag.String("out", "dist", "folder for the downloads")
	updates := flag.String("updates", "", "GitHub repository (owner/name) the programs get updates from")
	only := flag.String("only", "", "build for one system only: windows, darwin or linux")
	printKey := flag.Bool("print-key", false, "print the public update key and stop")
	previous := flag.String("previous", "", "folder with the last release's update.json; stop if this build couldn't follow it")
	checkOnly := flag.Bool("check-only", false, "with -previous: check and stop, without building")
	flag.Parse()
	key, err := signingKey(*updates, *printKey)
	if err == nil {
		switch {
		case *printKey:
			fmt.Println(update.PublicKey(key))
			return
		case *previous != "":
			if err = checkPrevious(*previous, key); err == nil && *checkOnly {
				return
			}
		}
	}
	if err == nil {
		err = build(options{version: *version, out: *out, updates: *updates, only: *only, key: key})
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}

type options struct {
	version, out, updates, only string
	key                         ed25519.PrivateKey // nil when updates is empty
}

// signingKey reads the signing secret when it is needed.
func signingKey(updates string, printKey bool) (ed25519.PrivateKey, error) {
	if updates == "" && !printKey {
		return nil, nil
	}
	key, err := update.SigningKey(strings.TrimSpace(os.Getenv("UPDATE_SIGNING_SECRET")))
	if err != nil {
		return nil, fmt.Errorf("UPDATE_SIGNING_SECRET: %w", err)
	}
	return key, nil
}

// checkPrevious makes sure the last release was signed with the same key.
// If the secret was changed by accident, every installed copy would refuse
// this release, and people would have to download it by hand.
func checkPrevious(dir string, key ed25519.PrivateKey) error {
	manifest, err := os.ReadFile(filepath.Join(dir, update.ManifestName))
	if err != nil {
		return err
	}
	sig, err := os.ReadFile(filepath.Join(dir, update.SignatureName))
	if err != nil {
		return err
	}
	if _, err := update.Open(update.PublicKey(key), manifest, sig); err != nil {
		return fmt.Errorf("installed copies would refuse this release, because the last one was signed with a different UPDATE_SIGNING_SECRET: %w", err)
	}
	return nil
}

func build(o options) error {
	version, out := o.version, o.out
	builds := func(goos string) bool { return o.only == "" || o.only == goos }
	// The version ends up in linker flags, so only plain characters.
	if !validVersion.MatchString(version) {
		return fmt.Errorf("version %q may only use letters, digits, dots, dashes and underscores", version)
	}
	if _, ok := update.ParseVersion(version); o.updates != "" && !ok {
		return fmt.Errorf("version %q must look like v1.2.0 or v1.2.0-test3 for updates to work", version)
	}
	// So does the repository. NewSource also turns down anything odd.
	if o.updates != "" && (strings.ContainsAny(o.updates, " '\"") || update.NewSource(o.updates, "key") == nil) {
		return fmt.Errorf("-updates %q must be a GitHub repository, such as owner/name", o.updates)
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "cornmeal-release-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)

	name := func(suffix string) string { return filepath.Join(out, "Cornmeal-"+version+"-"+suffix) }
	var files []string
	manifest := update.Manifest{Version: version}

	for _, arch := range []struct{ goarch, label string }{{"amd64", "x64"}, {"arm64", "arm64"}} {
		if !builds("windows") {
			break
		}
		exe := name("windows-" + arch.label + ".exe")
		if err := goBuild(target{"windows", arch.goarch}, o, exe); err != nil {
			return err
		}
		files = append(files, exe)
		if err := addFile(&manifest, "windows", arch.goarch, exe, ""); err != nil {
			return err
		}
	}

	if builds("darwin") {
		mac := name("mac.zip")
		if err := buildMac(o, work, mac); err != nil {
			return err
		}
		files = append(files, mac)
		for _, arch := range []string{"amd64", "arm64"} { // one download for both
			if err := addFile(&manifest, "darwin", arch, mac, macProgram); err != nil {
				return err
			}
		}
	}

	for _, arch := range []struct{ goarch, label string }{{"amd64", "x64"}, {"arm64", "arm64"}} {
		if !builds("linux") {
			break
		}
		bin := filepath.Join(work, "cornmeal-linux-"+arch.goarch)
		if err := goBuild(target{"linux", arch.goarch}, o, bin); err != nil {
			return err
		}
		b, err := os.ReadFile(bin)
		if err != nil {
			return err
		}
		tgz := name("linux-" + arch.label + ".tar.gz")
		if err := writeLinuxTarball(tgz, b); err != nil {
			return err
		}
		files = append(files, tgz)
		if err := addFile(&manifest, "linux", arch.goarch, tgz, linuxProgram); err != nil {
			return err
		}
	}

	if o.updates != "" {
		signed, err := writeManifest(out, manifest, o.key)
		if err != nil {
			return err
		}
		files = append(files, signed...)
	}

	return writeChecksums(filepath.Join(out, "SHA256SUMS.txt"), files)
}

// buildMac builds for both kinds of Mac and packs them as one app.
func buildMac(o options, work, zipPath string) error {
	var programs [][]byte
	for _, arch := range []string{"amd64", "arm64"} {
		bin := filepath.Join(work, "cornmeal-darwin-"+arch)
		if err := goBuild(target{"darwin", arch}, o, bin); err != nil {
			return err
		}
		b, err := os.ReadFile(bin)
		if err != nil {
			return err
		}
		programs = append(programs, b)
	}
	universal, err := fatMachO(programs)
	if err != nil {
		return err
	}
	return writeMacZip(zipPath, universal, o.version)
}

// addFile lists a download in update.json. program is where the program is
// inside it, or "" when the download is the program.
func addFile(m *update.Manifest, goos, goarch, path, program string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(b)
	m.Files = append(m.Files, update.File{
		OS: goos, Arch: goarch, Name: filepath.Base(path), Program: program,
		Size: int64(len(b)), SHA256: hex.EncodeToString(sum[:]),
	})
	return nil
}

// writeManifest writes update.json and its signature.
func writeManifest(out string, m update.Manifest, key ed25519.PrivateKey) ([]string, error) {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	b = append(b, '\n')
	sig := update.Sign(key, b)
	// A release the app would refuse must never go out.
	if _, err := update.Open(update.PublicKey(key), b, sig); err != nil {
		return nil, err
	}
	manifest, signature := filepath.Join(out, update.ManifestName), filepath.Join(out, update.SignatureName)
	if err := os.WriteFile(manifest, b, 0o644); err != nil {
		return nil, err
	}
	return []string{manifest, signature}, os.WriteFile(signature, sig, 0o644)
}

// goBuild cross-compiles the server. desktopBuild makes a double-click
// install it. On Windows it is a windowed program, so neither the
// installer nor the server opens a console window.
func goBuild(t target, o options, out string) error {
	ldflags := "-s -w -X main.version=" + o.version + " -X main.desktopBuild=true"
	if o.updates != "" {
		ldflags += " -X main.updateSource=" + o.updates + " -X main.updateKey=" + update.PublicKey(o.key)
	}
	if t.goos == "windows" {
		ldflags += " -H=windowsgui"
	}
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", ldflags, "-o", out, "./cmd/cornmeal")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+t.goos, "GOARCH="+t.goarch)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	fmt.Printf("building %s/%s\n", t.goos, t.goarch)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("build %s/%s: %w", t.goos, t.goarch, err)
	}
	return nil
}

// fixedTime stamps archive entries so the same code gives the same files.
var fixedTime = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// Where the program is inside the Mac and Linux downloads.
const (
	macApp       = "Cornmeal.app/"
	macProgram   = macApp + "Contents/MacOS/cornmeal"
	linuxProgram = "cornmeal/cornmeal"
)

// writeMacZip packs Cornmeal.app. Finder's unzip keeps the Unix modes, so
// the program stays runnable.
func writeMacZip(path string, program []byte, version string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)
	add := func(name string, mode os.FileMode, data []byte) error {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: fixedTime}
		h.SetMode(mode)
		if mode.IsDir() {
			h.Method = zip.Store
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	entries := []struct {
		name string
		mode os.FileMode
		data []byte
	}{
		{macApp, os.ModeDir | 0o755, nil},
		{macApp + "Contents/", os.ModeDir | 0o755, nil},
		{macApp + "Contents/Info.plist", 0o644, []byte(desktop.InfoPlist(version))},
		{macApp + "Contents/MacOS/", os.ModeDir | 0o755, nil},
		{macProgram, 0o755, program},
		{macApp + "Contents/Resources/", os.ModeDir | 0o755, nil},
		{macApp + "Contents/Resources/" + desktop.MacIconFile, 0o644, desktop.MacIcon},
	}
	for _, e := range entries {
		if err := add(e.name, e.mode, e.data); err != nil {
			f.Close()
			return err
		}
	}
	if err := zw.Close(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

const linuxReadme = `Cornmeal for Linux

Install (no root needed; starts by itself when you sign in):

    ./cornmeal install

It prints the address to open. Finish setup there right away.
You choose your recipes folder during setup.

Open the app later:   cornmeal open
Remove it:            cornmeal uninstall   (your recipes and data are kept)

It needs systemd. On a NAS or server, the container image is usually the
better choice: https://github.com/pianocode470/cornmeal
`

// writeLinuxTarball packs cornmeal/cornmeal and a short README.
func writeLinuxTarball(path string, program []byte) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for _, e := range []struct {
		name string
		mode int64
		data []byte
	}{
		{linuxProgram, 0o755, program},
		{"cornmeal/README.txt", 0o644, []byte(linuxReadme)},
	} {
		h := &tar.Header{Name: e.name, Mode: e.mode, Size: int64(len(e.data)), ModTime: fixedTime, Typeflag: tar.TypeReg, Format: tar.FormatPAX}
		if err := tw.WriteHeader(h); err != nil {
			f.Close()
			return err
		}
		if _, err := tw.Write(e.data); err != nil {
			f.Close()
			return err
		}
	}
	for _, c := range []io.Closer{tw, gz, f} {
		if err := c.Close(); err != nil {
			return err
		}
	}
	return nil
}

// writeChecksums lists each download's SHA-256, so people can check what
// they downloaded with sha256sum -c.
func writeChecksums(path string, files []string) error {
	var lines []string
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		lines = append(lines, hex.EncodeToString(sum[:])+"  "+filepath.Base(file))
	}
	slices.Sort(lines)
	return os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}
