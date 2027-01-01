package trash

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pianocode470/cornmeal/internal/db"
	"github.com/pianocode470/cornmeal/internal/grocery"
	"github.com/pianocode470/cornmeal/internal/importer"
	"github.com/pianocode470/cornmeal/internal/photos"
	"github.com/pianocode470/cornmeal/internal/plan"
	"github.com/pianocode470/cornmeal/internal/recipes"
)

const day = "2027-01-04"

// fixture is a household whose recipes folder holds one PDF, already
// imported, with a photo, a rating and a place on the meal board.
type fixture struct {
	t           *testing.T
	db          *db.DB
	s           *Store
	w           *importer.Watcher
	plan        *plan.Store
	home, other int64
	id          int64
	folder      string
	data        string
	pdf         []byte
}

var ctx = context.Background()

func setup(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, folder: t.TempDir(), data: t.TempDir()}
	var err error
	if f.db, err = db.Open(ctx, f.data); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.db.Close() })
	for _, h := range []*int64{&f.home, &f.other} {
		res, err := f.db.Exec(`INSERT INTO households (name, password_hash, created_at) VALUES ('x', 'x', 'now')`)
		if err != nil {
			t.Fatal(err)
		}
		*h, _ = res.LastInsertId()
	}
	log := slog.New(slog.DiscardHandler)
	f.s, f.plan = NewStore(f.db.DB, f.data, log), plan.NewStore(f.db.DB)
	f.w = &importer.Watcher{
		Dir: f.folder, DataDir: f.data, Log: log, Store: importer.NewStore(f.db.DB),
		Recipes: recipes.NewStore(f.db.DB), Photos: photos.NewStore(f.db.DB, f.data),
		Household: func(context.Context) (int64, bool, error) { return f.home, true, nil },
	}
	if f.pdf, err = os.ReadFile("../pdftext/testdata/chromium-print.pdf"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.folder, "Tikka.pdf"), f.pdf, 0o644); err != nil {
		t.Fatal(err)
	}
	f.scan()
	list := f.recipes()
	if len(list) != 1 {
		t.Fatalf("imported %d recipes, want 1", len(list))
	}
	f.id = list[0].ID
	var jpg bytes.Buffer
	jpeg.Encode(&jpg, image.NewGray(image.Rect(0, 0, 8, 8)), nil)
	if err := f.w.Photos.AddOwn(ctx, f.home, f.id, jpg.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := f.w.Recipes.Rate(ctx, f.home, f.id, 4); err != nil {
		t.Fatal(err)
	}
	if _, err := f.plan.Add(ctx, f.home, day, f.id, 2, 0); err != nil {
		t.Fatal(err)
	}
	return f
}

// scan runs two scans: the first sees files and the second reads them.
func (f *fixture) scan() {
	f.t.Helper()
	for range 2 {
		if err := f.w.Scan(ctx); err != nil {
			f.t.Fatal(err)
		}
	}
}

func (f *fixture) recipes() []recipes.Summary {
	f.t.Helper()
	list, err := f.w.Recipes.List(ctx, f.home, recipes.ListOptions{})
	if err != nil {
		f.t.Fatal(err)
	}
	return list
}

func (f *fixture) planned() []plan.Item {
	f.t.Helper()
	days, err := f.plan.Week(ctx, f.home, day, 1)
	if err != nil {
		f.t.Fatal(err)
	}
	return days[0].Items
}

func (f *fixture) put() {
	f.t.Helper()
	if err := f.s.Put(ctx, f.home, f.id); err != nil {
		f.t.Fatal(err)
	}
}

// kept counts the app's own files in one of its folders.
func (f *fixture) kept(dir string) int {
	entries, _ := os.ReadDir(filepath.Join(f.data, dir))
	return len(entries)
}

func (f *fixture) checkFolder() {
	f.t.Helper()
	entries, _ := os.ReadDir(f.folder)
	b, err := os.ReadFile(filepath.Join(f.folder, "Tikka.pdf"))
	if err != nil || !bytes.Equal(b, f.pdf) || len(entries) != 1 {
		f.t.Fatalf("the recipes folder changed: %d files, %v", len(entries), err)
	}
}

func TestTrashHidesARecipeAndPutsItBack(t *testing.T) {
	f := setup(t)
	before, _ := f.w.Recipes.Get(ctx, f.home, f.id)
	f.put()
	f.scan() // the PDF is still in the folder

	if n, _ := f.w.Recipes.Count(ctx, f.home); n != 0 || len(f.recipes()) != 0 || len(f.planned()) != 0 {
		t.Fatal("a recipe in the trash still shows")
	}
	r := f.w.Recipes
	edit := recipes.Edit{Title: "x", Ingredients: []string{"x"}, Steps: []string{"x"}}
	_, getErr := r.Get(ctx, f.home, f.id)
	_, rereadErr := r.Reread(ctx, f.home, f.id, before)
	for name, err := range map[string]error{
		"get": getErr, "reread": rereadErr, "rename": r.Rename(ctx, f.home, f.id, "x"),
		"rate": r.Rate(ctx, f.home, f.id, 1), "update": r.Update(ctx, f.home, f.id, edit), "trash again": f.s.Put(ctx, f.home, f.id),
	} {
		if !errors.Is(err, recipes.ErrNotFound) {
			t.Errorf("%s in the trash: %v", name, err)
		}
	}
	if _, err := f.plan.Add(ctx, f.home, day, f.id, 1, 0); !errors.Is(err, plan.ErrRecipeNotFound) {
		t.Errorf("planned from the trash: %v", err)
	}
	if _, err := f.w.Upload(ctx, f.home, "Tikka.pdf", f.pdf); !errors.Is(err, importer.ErrInTrash) {
		t.Errorf("upload of a PDF whose recipe is in the trash: %v", err)
	}
	list, err := f.s.List(ctx, f.home)
	if err != nil || len(list) != 1 || list[0].Title != before.Title || list[0].Photo == "" || list[0].ExpiresAt.Sub(list[0].DeletedAt) != 30*24*time.Hour {
		t.Fatalf("trash %+v, %v", list, err)
	}

	if err := f.s.Restore(ctx, f.home, f.id); err != nil {
		t.Fatal(err)
	}
	after, err := f.w.Recipes.Get(ctx, f.home, f.id)
	if err != nil || after.Rating != 4 || after.Photo != before.Photo || len(after.Steps) != len(before.Steps) {
		t.Fatalf("put back as %+v, %v", after, err)
	}
	if p := f.planned(); len(p) != 1 || p[0].Scale != 2 {
		t.Fatalf("meal board after putting it back: %+v", p)
	}
	if n, _ := f.s.Count(ctx, f.home); n != 0 {
		t.Fatalf("%d left in the trash", n)
	}
}

func TestDeleteForever(t *testing.T) {
	f := setup(t)
	if err := f.s.Delete(ctx, f.home, f.id); !errors.Is(err, recipes.ErrNotFound) {
		t.Fatalf("deleted a recipe that wasn't in the trash: %v", err)
	}
	checks := grocery.NewChecks(f.db.DB)
	if err := checks.Set(ctx, f.home, grocery.RecipeList(f.id), "onion", true); err != nil {
		t.Fatal(err)
	}
	if f.kept(importer.DirName) != 1 || f.kept(photos.DirName) == 0 {
		t.Fatal("the fixture has no files to delete")
	}
	f.put()
	if err := f.s.Delete(ctx, f.home, f.id); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"recipes", "recipe_ingredients", "recipe_steps", "recipe_photos", "meal_plan", "grocery_checks"} {
		var n int
		if err := f.db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil || n != 0 {
			t.Errorf("%d rows left in %s, %v", n, table, err)
		}
	}
	if f.kept(importer.DirName) != 0 || f.kept(photos.DirName) != 0 {
		t.Error("the app's copy of the PDF or the photo is still there")
	}
	f.checkFolder()

	// The PDF in the folder doesn't come back by itself, also after a restart.
	f.w.SetDir(f.folder)
	f.scan()
	if n := len(f.recipes()); n != 0 {
		t.Fatal("the scan imported a deleted recipe again")
	}
	// Picking the PDF in the app does bring it back, without a second copy.
	res, err := f.w.Upload(ctx, f.home, "Another name.pdf", f.pdf)
	if err != nil || res.RecipeID == 0 || res.SavedAs != "Tikka.pdf" {
		t.Fatalf("picked again: %+v, %v", res, err)
	}
	if res.RecipeID <= f.id {
		t.Errorf("the deleted recipe's id %d was used again", f.id)
	}
	f.checkFolder()
}

func TestExpire(t *testing.T) {
	f := setup(t)
	now := time.Now()
	f.put()
	for _, c := range []struct {
		after time.Duration
		want  int
	}{{29 * 24 * time.Hour, 0}, {30*24*time.Hour + time.Minute, 1}} {
		f.s.now = func() time.Time { return now.Add(c.after) }
		if n, err := f.s.Expire(ctx); err != nil || n != c.want {
			t.Fatalf("after %v: deleted %d, %v; want %d", c.after, n, err, c.want)
		}
		if n, _ := f.s.Count(ctx, f.home); n != 1-c.want {
			t.Fatalf("after %v: %d in the trash", c.after, n)
		}
	}
	f.checkFolder()
}

func TestExpireLeavesOtherRecipesAlone(t *testing.T) {
	f := setup(t)
	f.s.now = func() time.Time { return time.Now().AddDate(1, 0, 0) }
	if n, err := f.s.Expire(ctx); err != nil || n != 0 || len(f.recipes()) != 1 {
		t.Fatalf("deleted %d recipes that weren't in the trash, %v", n, err)
	}
}

func TestOtherHouseholdsAreOutOfReach(t *testing.T) {
	f := setup(t)
	if err := f.s.Put(ctx, f.other, f.id); !errors.Is(err, recipes.ErrNotFound) {
		t.Errorf("put: %v", err)
	}
	f.put()
	for name, err := range map[string]error{"restore": f.s.Restore(ctx, f.other, f.id), "delete": f.s.Delete(ctx, f.other, f.id)} {
		if !errors.Is(err, recipes.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if list, _ := f.s.List(ctx, f.other); len(list) != 0 {
		t.Errorf("another household sees %+v", list)
	}
	if n, _ := f.s.Count(ctx, f.home); n != 1 {
		t.Errorf("%d in our trash, want 1", n)
	}
}
