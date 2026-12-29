// Package photos keeps the photo each recipe shows: one a person took, or one
// from the recipe's PDF. Every method takes the household id, so one household
// can never see or change another's photos.
package photos

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// DirName is the folder inside the data folder that holds the photos, under
// random names and outside the web root.
const DirName = "photos"

const (
	// MaxUpload is the largest photo accepted. The app shrinks photos before
	// sending them, so real ones are far smaller.
	MaxUpload = 12 << 20

	maxPixels = 40_000_000
	maxEdge   = 1200 // of a saved photo
	thumbEdge = 400  // of a photo offered in the app
	quality   = 82
)

// Errors returned by the store.
var (
	ErrNotFound = errors.New("photo not found")
	ErrNotPhoto = errors.New("not a JPEG photo")
)

// What a recipe shows.
const (
	None = "none"
	Own  = "own"
	PDF  = "pdf"
)

// Store saves photos and remembers which one each recipe shows.
type Store struct {
	db  *sql.DB
	dir string
}

// NewStore returns a Store that keeps its files in dataDir/photos.
func NewStore(db *sql.DB, dataDir string) *Store {
	return &Store{db: db, dir: filepath.Join(dataDir, DirName)}
}

// State is what a recipe shows and has.
type State struct {
	Showing string
	HasOwn  bool

	own, pdf string
	chosen   bool
}

// File is the name of the photo the recipe shows, or "" for none. A new photo
// always has a new name.
func (s State) File() string {
	switch s.Showing {
	case Own:
		return s.own
	case PDF:
		return s.pdf
	}
	return ""
}

// State returns ErrNotFound if the household has no such recipe.
func (s *Store) State(ctx context.Context, household, recipe int64) (State, error) {
	return state(ctx, s.db, household, recipe)
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func state(ctx context.Context, q querier, household, recipe int64) (State, error) {
	var st State
	err := q.QueryRowContext(ctx, `SELECT COALESCE(p.showing, 'none'), COALESCE(p.own_file, ''), COALESCE(p.pdf_file, ''), COALESCE(p.chosen, 0)
		FROM recipes r LEFT JOIN recipe_photos p ON p.household_id = r.household_id AND p.recipe_id = r.id
		WHERE r.household_id = ? AND r.id = ?`, household, recipe).Scan(&st.Showing, &st.own, &st.pdf, &st.chosen)
	if errors.Is(err, sql.ErrNoRows) {
		return State{}, ErrNotFound
	}
	st.HasOwn = st.own != ""
	return st, err
}

// Open opens the photo a recipe shows, or with own set the person's own photo
// even when another one is showing. The caller closes it.
func (s *Store) Open(ctx context.Context, household, recipe int64, own bool) (*os.File, error) {
	st, err := s.State(ctx, household, recipe)
	if err != nil {
		return nil, err
	}
	name := st.File()
	if own {
		name = st.own
	}
	if name == "" {
		return nil, ErrNotFound
	}
	f, err := os.OpenInRoot(s.dir, name+".jpg")
	if errors.Is(err, fs.ErrNotExist) {
		// Restoring only a database backup leaves the photos behind.
		return nil, ErrNotFound
	}
	return f, err
}

// AddOwn saves a photo a person took and shows it. It replaces their last one.
func (s *Store) AddOwn(ctx context.Context, household, recipe int64, data []byte) error {
	img, err := decodeUpload(data)
	if err != nil {
		return err
	}
	return s.save(ctx, household, recipe, img, func(st *State, name string) {
		st.own, st.Showing, st.chosen = name, Own, true
	})
}

// UsePDF shows a photo a person picked from the recipe's PDF.
func (s *Store) UsePDF(ctx context.Context, household, recipe int64, img image.Image) error {
	return s.save(ctx, household, recipe, img, func(st *State, name string) {
		st.pdf, st.Showing, st.chosen = name, PDF, true
	})
}

// UseOwn goes back to the photo the person took.
func (s *Store) UseOwn(ctx context.Context, household, recipe int64) error {
	return s.change(ctx, household, recipe, 0, func(st *State) error {
		if st.own == "" {
			return ErrNotFound
		}
		st.Showing, st.chosen = Own, true
		return nil
	})
}

// UseNone shows no photo. Nothing is thrown away.
func (s *Store) UseNone(ctx context.Context, household, recipe int64) error {
	return s.change(ctx, household, recipe, 0, func(st *State) error {
		st.Showing, st.chosen = None, true
		return nil
	})
}

// Found records what the app found in a recipe's PDF by itself; img is nil
// when there was no clear photo. It never changes what a person picked.
func (s *Store) Found(ctx context.Context, household, recipe int64, img image.Image, version int) error {
	name := ""
	if img != nil {
		var err error
		if name, err = s.write(img); err != nil {
			return err
		}
	}
	used := false
	err := s.change(ctx, household, recipe, version, func(st *State) error {
		if st.chosen {
			return nil
		}
		used = name != ""
		st.pdf, st.Showing = name, None
		if used {
			st.Showing = PDF
		}
		return nil
	})
	if name != "" && (err != nil || !used) {
		s.remove(name)
	}
	return err
}

// ToSearch returns recipes whose PDF this version of the photo finder has not
// looked at yet, as recipe id to import file id. Ones where a person already
// picked are left out.
func (s *Store) ToSearch(ctx context.Context, household int64, version int) (map[int64]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.id, r.import_file_id
		FROM recipes r LEFT JOIN recipe_photos p ON p.household_id = r.household_id AND p.recipe_id = r.id
		WHERE r.household_id = ? AND r.import_file_id IS NOT NULL
		AND COALESCE(p.chosen, 0) = 0 AND COALESCE(p.finder_version, 0) < ?`, household, version)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int64{}
	for rows.Next() {
		var recipe, file int64
		if err := rows.Scan(&recipe, &file); err != nil {
			return nil, err
		}
		out[recipe] = file
	}
	return out, rows.Err()
}

func (s *Store) save(ctx context.Context, household, recipe int64, img image.Image, set func(*State, string)) error {
	if _, err := s.State(ctx, household, recipe); err != nil {
		return err
	}
	name, err := s.write(img)
	if err != nil {
		return err
	}
	err = s.change(ctx, household, recipe, 0, func(st *State) error {
		set(st, name)
		return nil
	})
	if err != nil {
		s.remove(name)
	}
	return err
}

// change updates a recipe's row and then removes files it no longer names.
// version 0 leaves the finder's version alone.
func (s *Store) change(ctx context.Context, household, recipe int64, version int, edit func(*State) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	st, err := state(ctx, tx, household, recipe)
	if err != nil {
		return err
	}
	old := st
	if err := edit(&st); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO recipe_photos (recipe_id, household_id, own_file, pdf_file, showing, chosen, finder_version)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (recipe_id) DO UPDATE SET own_file = excluded.own_file, pdf_file = excluded.pdf_file,
			showing = excluded.showing, chosen = excluded.chosen, finder_version = MAX(finder_version, excluded.finder_version)`,
		recipe, household, st.own, st.pdf, st.Showing, st.chosen, version); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if old.own != st.own {
		s.remove(old.own)
	}
	if old.pdf != st.pdf {
		s.remove(old.pdf)
	}
	return nil
}

// write saves a photo under a new random name. Writing to a temporary name
// first means a crash never leaves half a photo under a real name.
func (s *Store) write(img image.Image) (string, error) {
	var buf bytes.Buffer
	if err := encode(&buf, img, maxEdge); err != nil {
		return "", err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", err
	}
	name := strings.ToLower(rand.Text())
	final := filepath.Join(s.dir, name+".jpg")
	tmp := final + ".partial"
	err := os.WriteFile(tmp, buf.Bytes(), 0o600)
	if err == nil {
		err = os.Rename(tmp, final)
	}
	if err != nil {
		os.Remove(tmp)
		return "", err
	}
	return name, nil
}

func (s *Store) remove(name string) {
	if name != "" {
		os.Remove(filepath.Join(s.dir, name+".jpg"))
	}
}

// one keeps a small NAS from unpacking several large photos at once.
var one sync.Mutex

// decodeUpload reads a photo sent by the app. Saving it again as a new JPEG
// also drops everything else in the file, such as where it was taken.
func decodeUpload(data []byte) (image.Image, error) {
	one.Lock()
	defer one.Unlock()
	c, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || c.Width <= 0 || c.Height <= 0 || c.Width > maxPixels/c.Height {
		return nil, ErrNotPhoto
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrNotPhoto
	}
	return img, nil
}

// Thumb returns a small JPEG of a photo, to pick from.
func Thumb(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	err := encode(&buf, img, thumbEdge)
	return buf.Bytes(), err
}

func encode(buf *bytes.Buffer, img image.Image, edge int) error {
	return jpeg.Encode(buf, shrink(img, edge), &jpeg.Options{Quality: quality})
}

// shrink makes a photo fit in edge by edge pixels. Each new pixel is the
// average of the ones it covers, which keeps the photo smooth.
func shrink(img image.Image, edge int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= edge && h <= edge {
		return img
	}
	nw, nh := edge, max(1, h*edge/w)
	if h > w {
		nw, nh = max(1, w*edge/h), edge
	}
	at := func(x, y int) (r, g, b uint32) {
		r, g, b, _ = img.At(x, y).RGBA()
		return r >> 8, g >> 8, b >> 8
	}
	if yc, ok := img.(*image.YCbCr); ok { // nearly every photo, and much faster
		at = func(x, y int) (uint32, uint32, uint32) {
			c := yc.YCbCrAt(x, y)
			r, g, b := color.YCbCrToRGB(c.Y, c.Cb, c.Cr)
			return uint32(r), uint32(g), uint32(b)
		}
	}
	out := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := range nh {
		y0, y1 := y*h/nh, max((y+1)*h/nh, y*h/nh+1)
		for x := range nw {
			x0, x1 := x*w/nw, max((x+1)*w/nw, x*w/nw+1)
			var r, g, bl, n uint32
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					pr, pg, pb := at(b.Min.X+sx, b.Min.Y+sy)
					r, g, bl, n = r+pr, g+pg, bl+pb, n+1
				}
			}
			out.SetRGBA(x, y, color.RGBA{uint8(r / n), uint8(g / n), uint8(bl / n), 255})
		}
	}
	return out
}
