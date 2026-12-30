package pdftext

import (
	"bytes"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
)

func findPhotos(t testing.TB, name string) Photos {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	p, err := FindPhotos(data)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// near reports whether a pixel is about the color; JPEGs change it slightly.
func near(img image.Image, x, y int, want color.RGBA) bool {
	r, g, b, _ := img.At(x, y).RGBA()
	d := func(a uint32, b uint8) bool { return absInt(int(a>>8)-int(b)) < 40 }
	return d(r, want.R) && d(g, want.G) && d(b, want.B)
}

// photo-clear.pdf was printed by Chromium: a small logo, a large JPEG under
// the title, and a smaller PNG with round corners at the end.
func TestLargePhotoByTitleWins(t *testing.T) {
	p := findPhotos(t, "photo-clear.pdf")
	if len(p.List) != 2 || p.Best != 0 {
		t.Fatalf("%d photos, best %d; want the logo left out and the first photo picked", len(p.List), p.Best)
	}
	dish, err := p.List[0].Decode()
	if err != nil {
		t.Fatal(err)
	}
	if b := dish.Bounds(); b.Dx() != 600 || b.Dy() != 400 {
		t.Fatalf("size %v", b)
	}
	if !near(dish, 300, 200, color.RGBA{255, 0, 0, 255}) || !near(dish, 5, 5, color.RGBA{0, 0, 255, 255}) {
		t.Fatal("wrong colors in the JPEG")
	}
	other, err := p.List[1].Decode()
	if err != nil {
		t.Fatal(err)
	}
	if !near(other, 150, 150, color.RGBA{0, 255, 0, 255}) {
		t.Fatal("wrong colors in the picture without JPEG packing")
	}
}

func TestNoGuessBetweenEqualPhotos(t *testing.T) {
	if p := findPhotos(t, "photo-unclear.pdf"); len(p.List) != 2 || p.Best != -1 {
		t.Fatalf("%d photos, best %d; want 2 and no pick", len(p.List), p.Best)
	}
}

func TestNoPhotos(t *testing.T) {
	// image-only.pdf is a scan of a whole page, which is not a photo of a dish.
	for _, f := range []string{"chromium-print.pdf", "image-only.pdf"} {
		if p := findPhotos(t, f); len(p.List) != 0 || p.Best != -1 {
			t.Errorf("%s: %d photos, best %d", f, len(p.List), p.Best)
		}
	}
}

func TestBest(t *testing.T) {
	at := func(page int, x, y, w, h float64) Photo {
		return Photo{Page: page, x0: x, y0: y, x1: x + w, y1: y + h}
	}
	for _, tc := range []struct {
		name string
		list []Photo
		want int
	}{
		{"none", nil, -1},
		// A recipe card printed by Chrome: a 400 pixel photo drawn 112.5
		// points wide at the top right, by the title.
		{"one small one by the title", []Photo{at(0, 429.75, 515.25, 112.5, 112.5)}, 0},
		{"only small ones", []Photo{at(0, 0, 500, 100, 100), at(0, 300, 500, 100, 100)}, -1},
		{"one small one on the second page", []Photo{at(1, 0, 500, 100, 100)}, -1},
		{"one small one, a large one next page", []Photo{at(0, 0, 500, 100, 100), at(1, 0, 450, 300, 220)}, 0},
		{"one large", []Photo{at(0, 0, 500, 100, 100), at(0, 0, 100, 400, 300)}, 1},
		{"same size, one by the title", []Photo{at(0, 0, 450, 300, 220), at(0, 0, 50, 300, 220)}, 0},
		{"same size, side by side", []Photo{at(0, 0, 450, 280, 220), at(0, 300, 450, 280, 220)}, -1},
		{"on the second page", []Photo{at(1, 0, 450, 300, 220)}, 0},
		{"too far in", []Photo{at(4, 0, 450, 300, 220)}, -1},
	} {
		if got := best(tc.list, 612, 792, 700, true); got != tc.want {
			t.Errorf("%s: %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestUndoPNG(t *testing.T) {
	// One row for each PNG filter, two gray pixels wide.
	in := []byte{0, 10, 20, 1, 5, 5, 2, 1, 1, 3, 1, 1, 4, 1, 1}
	want := []byte{10, 20, 5, 10, 6, 11, 4, 8, 5, 9}
	got, err := undoPNG(in, 1, 2)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("%v %v, want %v", got, err, want)
	}
	if _, err := undoPNG([]byte{9, 1, 1}, 1, 2); err == nil {
		t.Fatal("unknown filter accepted")
	}
}

func FuzzFindPhotos(f *testing.F) {
	for _, name := range []string{"photo-clear.pdf", "photo-unclear.pdf"} {
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		p, err := FindPhotos(data)
		if err != nil {
			return
		}
		for _, ph := range p.List {
			ph.Decode() // must not panic
		}
	})
}
