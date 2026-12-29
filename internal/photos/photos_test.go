package photos

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/pianocode470/cornmeal/internal/db"
)

var (
	red  = color.RGBA{255, 0, 0, 255}
	blue = color.RGBA{0, 0, 255, 255}
)

func picture(w, h int, c color.Color) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, c)
		}
	}
	return img
}

func jpegOf(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// fixture has two households with one recipe each, read from a PDF.
func fixture(t *testing.T) (s *Store, d *sql.DB, mine, theirs int64) {
	t.Helper()
	dir := t.TempDir()
	database, err := db.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	for _, q := range []string{
		`INSERT INTO households (id, name, password_hash, created_at) VALUES (1, 'Home', 'x', 'now'), (2, 'Neighbors', 'x', 'now')`,
		`INSERT INTO recipes (id, household_id, title, method, created_at, updated_at) VALUES (1, 1, 'Soup', 'pdf_text', 'now', 'now'), (2, 2, 'Secret', 'pdf_text', 'now', 'now')`,
	} {
		if _, err := database.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return NewStore(database.DB, dir), database.DB, 1, 2
}

// shown returns the color in the middle of the photo a recipe shows.
func shown(t *testing.T, s *Store, household, recipe int64) color.RGBA {
	t.Helper()
	f, err := s.Open(context.Background(), household, recipe, false)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := jpeg.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	r, _, b, _ := img.At(img.Bounds().Dx()/2, img.Bounds().Dy()/2).RGBA()
	if r > b {
		return red
	}
	return blue
}

func files(t *testing.T, s *Store) int {
	t.Helper()
	l, err := os.ReadDir(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	return len(l)
}

func TestOwnPhotoWinsAndNothingIsLost(t *testing.T) {
	ctx := context.Background()
	s, _, mine, _ := fixture(t)
	if err := s.Found(ctx, 1, mine, picture(300, 300, red), 1); err != nil {
		t.Fatal(err)
	}
	if shown(t, s, 1, mine) != red {
		t.Fatal("the PDF's photo should show")
	}
	if err := s.AddOwn(ctx, 1, mine, jpegOf(t, picture(300, 300, blue))); err != nil {
		t.Fatal(err)
	}
	if shown(t, s, 1, mine) != blue {
		t.Fatal("the person's photo should win")
	}
	// A better photo finder must not undo a person's pick.
	if err := s.Found(ctx, 1, mine, picture(300, 300, red), 2); err != nil {
		t.Fatal(err)
	}
	if shown(t, s, 1, mine) != blue {
		t.Fatal("the app changed what a person picked")
	}
	if err := s.UseNone(ctx, 1, mine); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open(ctx, 1, mine, false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no photo: %v", err)
	}
	if err := s.UseOwn(ctx, 1, mine); err != nil {
		t.Fatal(err)
	}
	if shown(t, s, 1, mine) != blue {
		t.Fatal("the person's photo should come back")
	}
	if n := files(t, s); n != 2 {
		t.Fatalf("%d files kept, want one of each kind", n)
	}
	// A new photo replaces the last one, file and all.
	if err := s.AddOwn(ctx, 1, mine, jpegOf(t, picture(300, 300, red))); err != nil {
		t.Fatal(err)
	}
	if n := files(t, s); n != 2 || shown(t, s, 1, mine) != red {
		t.Fatalf("%d files after a new photo, want 2", n)
	}
}

func TestOtherHouseholdsPhotosAreOutOfReach(t *testing.T) {
	ctx := context.Background()
	s, _, _, theirs := fixture(t)
	if err := s.AddOwn(ctx, 2, theirs, jpegOf(t, picture(300, 300, red))); err != nil {
		t.Fatal(err)
	}
	for name, try := range map[string]func() error{
		"state": func() error { _, err := s.State(ctx, 1, theirs); return err },
		"open":  func() error { _, err := s.Open(ctx, 1, theirs, false); return err },
		"own":   func() error { _, err := s.Open(ctx, 1, theirs, true); return err },
		"add":   func() error { return s.AddOwn(ctx, 1, theirs, jpegOf(t, picture(10, 10, blue))) },
		"pdf":   func() error { return s.UsePDF(ctx, 1, theirs, picture(10, 10, blue)) },
		"use":   func() error { return s.UseOwn(ctx, 1, theirs) },
		"none":  func() error { return s.UseNone(ctx, 1, theirs) },
		"found": func() error { return s.Found(ctx, 1, theirs, picture(10, 10, blue), 9) },
	} {
		if err := try(); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v, want ErrNotFound", name, err)
		}
	}
	if shown(t, s, 2, theirs) != red || files(t, s) != 1 {
		t.Fatal("their photo changed")
	}
}

func TestToSearch(t *testing.T) {
	ctx := context.Background()
	s, d, mine, _ := fixture(t)
	if _, err := d.Exec(`INSERT INTO import_files (id, household_id, sha256, original_name, kind, size_bytes, pages, status, created_at)
		VALUES (7, 1, x'00', 'a.pdf', 'pdf', 1, 1, 'done', 'now')`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`UPDATE recipes SET import_file_id = 7 WHERE id = ?`, mine); err != nil {
		t.Fatal(err)
	}
	want := func(version, n int) {
		t.Helper()
		got, err := s.ToSearch(ctx, 1, version)
		if err != nil || len(got) != n || (n == 1 && got[mine] != 7) {
			t.Fatalf("version %d: %v %v, want %d", version, got, err, n)
		}
	}
	want(1, 1)
	if err := s.Found(ctx, 1, mine, nil, 1); err != nil {
		t.Fatal(err)
	}
	want(1, 0) // looked, and found nothing
	want(2, 1) // a better finder looks again
	if err := s.UseNone(ctx, 1, mine); err != nil {
		t.Fatal(err)
	}
	want(2, 0) // a person picked
}

func TestUploadsAreShrunkAndChecked(t *testing.T) {
	ctx := context.Background()
	s, _, mine, _ := fixture(t)
	// Phones write where a photo was taken into the file. It must not stay.
	data := jpegOf(t, picture(3000, 2000, red))
	secret := []byte("GPS 41.88 -87.63")
	tagged := append([]byte{0xFF, 0xD8, 0xFF, 0xE1, 0, byte(len(secret) + 2)}, secret...)
	tagged = append(tagged, data[2:]...)
	if err := s.AddOwn(ctx, 1, mine, tagged); err != nil {
		t.Fatal(err)
	}
	f, err := s.Open(ctx, 1, mine, true)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	saved, _ := io.ReadAll(f)
	c, err := jpeg.DecodeConfig(bytes.NewReader(saved))
	if err != nil || c.Width != 1200 || c.Height != 800 {
		t.Fatalf("saved as %dx%d %v", c.Width, c.Height, err)
	}
	if bytes.Contains(saved, secret) {
		t.Fatal("the photo's hidden notes were kept")
	}
	for _, bad := range [][]byte{nil, []byte("<html>"), []byte("%PDF-1.7"), {0xFF, 0xD8, 0xFF}} {
		if err := s.AddOwn(ctx, 1, mine, bad); !errors.Is(err, ErrNotPhoto) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if l, _ := filepath.Glob(filepath.Join(s.dir, "*.partial")); len(l) != 0 {
		t.Fatal("left half-written files")
	}
}
