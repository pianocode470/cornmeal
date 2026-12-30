package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const root = "../.."

func read(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Every icon the app's page and manifest name is there, at the size they say.
func TestWebIcons(t *testing.T) {
	var manifest struct {
		Icons []struct{ Src, Sizes string }
	}
	if err := json.Unmarshal(read(t, "web/static/manifest.json"), &manifest); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"/icons/apple-touch.png": "180x180"}
	for _, i := range manifest.Icons {
		want[i.Src] = i.Sizes
	}
	if len(want) != 5 {
		t.Errorf("icons %v", want)
	}
	for src, sizes := range want {
		img, err := png.Decode(bytes.NewReader(read(t, "web/static"+src)))
		if err != nil {
			t.Errorf("%s: %v", src, err)
			continue
		}
		if got := strings.Trim(strings.Split(img.Bounds().String(), "-")[1], "()"); strings.ReplaceAll(got, ",", "x") != sizes {
			t.Errorf("%s is %s, want %s", src, got, sizes)
		}
	}
	page := string(read(t, "web/static/index.html"))
	for _, href := range []string{"/favicon.ico", "/icons/icon-192.png", "/icons/apple-touch.png", "/manifest.json"} {
		if !strings.Contains(page, `href="`+href+`"`) {
			t.Errorf("index.html doesn't use %s", href)
		}
		read(t, "web/static"+href)
	}
}

// The files next to main.go are what gives cornmeal.exe its icon.
func TestWindowsResource(t *testing.T) {
	for arch, machine := range map[string]uint16{"amd64": pe.IMAGE_FILE_MACHINE_AMD64, "arm64": pe.IMAGE_FILE_MACHINE_ARM64} {
		f, err := pe.NewFile(bytes.NewReader(read(t, "cmd/cornmeal/icon_windows_"+arch+".syso")))
		if err != nil {
			t.Fatalf("%s: %v", arch, err)
		}
		s := f.Section(".rsrc")
		if f.Machine != machine || s == nil {
			t.Fatalf("%s: machine %#x, sections %v", arch, f.Machine, f.Sections)
		}
		data, err := s.Data()
		if err != nil {
			t.Fatal(err)
		}
		// Each relocation points at a leaf, which must stay inside the section.
		for _, r := range s.Relocs {
			at := binary.LittleEndian.Uint32(data[r.VirtualAddress:])
			size := binary.LittleEndian.Uint32(data[r.VirtualAddress+4:])
			if size == 0 || int(at+size) > len(data) {
				t.Errorf("%s: data at %d, %d long, is outside the section", arch, at, size)
			}
		}
		if len(s.Relocs) != 9 { // eight sizes and the list of them
			t.Errorf("%s: %d pieces, want 9", arch, len(s.Relocs))
		}
	}
}

func TestMacIcon(t *testing.T) {
	b := read(t, "internal/desktop/cornmeal.icns")
	if string(b[:4]) != "icns" || int(binary.BigEndian.Uint32(b[4:])) != len(b) {
		t.Fatal("not a complete icns file")
	}
	largest := 0
	for rest := b[8:]; len(rest) > 0; {
		n := binary.BigEndian.Uint32(rest[4:])
		img, err := png.Decode(bytes.NewReader(rest[8:n]))
		if err != nil {
			t.Fatalf("%s: %v", rest[:4], err)
		}
		largest = max(largest, img.Bounds().Dx())
		rest = rest[n:]
	}
	if largest != 1024 {
		t.Errorf("largest size %d, want 1024", largest)
	}
}

// Clear pixels must not darken the ones next to them.
func TestShrinkIgnoresTheColorOfClearPixels(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	src.SetNRGBA(0, 0, color.NRGBA{200, 100, 50, 255})
	src.SetNRGBA(1, 0, color.NRGBA{200, 100, 50, 255})
	if got, want := shrink(src, 1).NRGBAAt(0, 0), (color.NRGBA{200, 100, 50, 128}); got != want {
		t.Errorf("got %v, want %v", got, want)
	}
}
