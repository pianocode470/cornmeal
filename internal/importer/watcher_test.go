package importer

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pianocode470/cornmeal/internal/db"
	"github.com/pianocode470/cornmeal/internal/photos"
	"github.com/pianocode470/cornmeal/internal/recipes"
)

type fixture struct {
	t       *testing.T
	db      *db.DB
	store   *Store
	recipes string
	data    string
	w       *Watcher
	hh      int64
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	data := t.TempDir()
	d, err := db.Open(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	f := &fixture{t: t, db: d, store: NewStore(d.DB), recipes: t.TempDir(), data: data}
	f.hh = f.household("Home")
	f.w = &Watcher{
		Dir: f.recipes, DataDir: data, Store: f.store, Recipes: recipes.NewStore(d.DB), Photos: photos.NewStore(d.DB, data), Log: slog.New(slog.DiscardHandler),
		Household: func(context.Context) (int64, bool, error) { return f.hh, true, nil },
	}
	return f
}

func (f *fixture) household(name string) int64 {
	res, err := f.db.Exec(`INSERT INTO households (name, password_hash, created_at) VALUES (?, 'x', 'now')`, name)
	if err != nil {
		f.t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

func (f *fixture) drop(name string, data []byte) {
	f.t.Helper()
	p := filepath.Join(f.recipes, name)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		f.t.Fatal(err)
	}
}

// settle runs two scans, the first sees files and the second reads them.
func (f *fixture) settle() {
	f.t.Helper()
	for range 2 {
		if err := f.w.Scan(context.Background()); err != nil {
			f.t.Fatal(err)
		}
	}
}

func (f *fixture) files() []File {
	f.t.Helper()
	l, err := f.store.List(context.Background(), f.hh)
	if err != nil {
		f.t.Fatal(err)
	}
	return l
}

func TestImportsOnceFileSettles(t *testing.T) {
	f := newFixture(t)
	f.drop("Soup.pdf", pdf(pages(2)))
	if err := f.w.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := len(f.files()); n != 0 {
		t.Fatalf("imported %d files on first sight; want to wait a scan", n)
	}
	f.settle()
	files := f.files()
	if len(files) != 1 {
		t.Fatalf("got %d files, want 1", len(files))
	}
	got := files[0]
	if got.Status == StatusRejected || got.Kind != KindPDF || got.Pages != 2 || got.OriginalName != "Soup.pdf" {
		t.Fatalf("unexpected row %+v", got)
	}
	copyPath := filepath.Join(f.data, DirName, got.StoredName)
	b, err := os.ReadFile(copyPath)
	if err != nil || !bytes.Equal(b, pdf(pages(2))) {
		t.Fatalf("copy not kept at %s: %v", copyPath, err)
	}
	if got.StoredName == "Soup.pdf" || filepath.Base(got.StoredName) != got.StoredName {
		t.Fatalf("stored name %q should be random and plain", got.StoredName)
	}
}

func TestWaitsWhileFileIsStillCopying(t *testing.T) {
	f := newFixture(t)
	f.drop("Pie.pdf", []byte("%PDF-1.7\n1 0 obj"))
	f.w.Scan(context.Background())
	f.drop("Pie.pdf", pdf(pages(1))) // the copy finished between scans
	f.w.Scan(context.Background())
	if n := len(f.files()); n != 0 {
		t.Fatalf("imported a file that changed since the last scan")
	}
	f.w.Scan(context.Background())
	files := f.files()
	if len(files) != 1 || files[0].Status == StatusRejected {
		t.Fatalf("want the finished file imported, got %+v", files)
	}
}

func TestSameFileTwiceIsImportedOnce(t *testing.T) {
	f := newFixture(t)
	f.drop("Soup.pdf", pdf(pages(1)))
	f.settle()
	// Renamed, copied into a subfolder, and dropped again after a restart
	// (a fresh watcher with no memory of paths).
	f.drop("again/Soup (1).pdf", pdf(pages(1)))
	f.w = &Watcher{Dir: f.w.Dir, DataDir: f.w.DataDir, Store: f.store, Recipes: f.w.Recipes, Log: f.w.Log, Household: f.w.Household}
	f.settle()
	if n := len(f.files()); n != 1 {
		t.Fatalf("got %d rows, want 1", n)
	}
	copies, _ := os.ReadDir(filepath.Join(f.data, DirName))
	if len(copies) != 1 {
		t.Fatalf("got %d stored copies, want 1", len(copies))
	}
}

func TestRejectedFilesAreRecordedWithoutCopy(t *testing.T) {
	f := newFixture(t)
	f.drop("notes.pdf", []byte("not really a pdf"))
	f.drop("notes.txt", []byte("not a pdf and not named like one"))
	f.drop("photo.JPG", []byte{0xFF, 0xD8, 0xFF, 0xE0})
	f.drop("locked.pdf", pdf("trailer << /Encrypt 3 0 R >>"))
	f.settle()
	files := f.files()
	if len(files) != 2 {
		t.Fatalf("got %d rows, want 2", len(files))
	}
	for _, r := range files {
		if r.Status != StatusRejected || r.Reason == "" || r.StoredName != "" {
			t.Fatalf("want rejected with a reason and no copy, got %+v", r)
		}
	}
	if _, err := os.Stat(filepath.Join(f.data, DirName)); err == nil {
		copies, _ := os.ReadDir(filepath.Join(f.data, DirName))
		if len(copies) != 0 {
			t.Fatalf("rejected files were copied")
		}
	}
}

func TestSkipsSystemFiles(t *testing.T) {
	f := newFixture(t)
	f.drop(".hidden.pdf", pdf(""))
	f.drop("@eaDir/thumb.pdf", pdf(""))
	f.drop("#recycle/old.pdf", pdf(""))
	f.drop("~$draft.pdf", pdf(""))
	f.drop("Thumbs.db", []byte("x"))
	f.settle()
	if n := len(f.files()); n != 0 {
		t.Fatalf("imported %d system files", n)
	}
}

func TestIgnoresSymlinks(t *testing.T) {
	f := newFixture(t)
	secret := filepath.Join(t.TempDir(), "secret.pdf")
	os.WriteFile(secret, pdf(""), 0o600)
	if err := os.Symlink(secret, filepath.Join(f.recipes, "link.pdf")); err != nil {
		t.Skip("symlinks not supported:", err)
	}
	f.settle()
	if n := len(f.files()); n != 0 {
		t.Fatalf("followed a symlink out of the recipes folder")
	}
}

func TestNothingImportedBeforeSetup(t *testing.T) {
	f := newFixture(t)
	f.w.Household = func(context.Context) (int64, bool, error) { return 0, false, nil }
	f.drop("Soup.pdf", pdf(""))
	f.settle()
	if n := len(f.files()); n != 0 {
		t.Fatalf("imported before setup")
	}
}

func TestHouseholdsAreIsolated(t *testing.T) {
	f := newFixture(t)
	f.drop("Soup.pdf", pdf(pages(1)))
	f.settle()
	other := f.household("Neighbors")
	ctx := context.Background()
	theirs, err := f.store.List(ctx, other)
	if err != nil || len(theirs) != 0 {
		t.Fatalf("another household can list our files: %v %+v", err, theirs)
	}
	mine := f.files()
	known, err := f.store.Known(ctx, other, mine[0].SHA256)
	if err != nil || known {
		t.Fatalf("another household sees our fingerprint: %v %v", err, known)
	}
	// The same file is a new import for the other household.
	if _, err := f.store.Add(ctx, other, File{SHA256: mine[0].SHA256, OriginalName: "x", Kind: KindPDF, Status: StatusWaiting}); err != nil {
		t.Fatalf("other household could not add the same file: %v", err)
	}
}

func TestRunStopsWithContext(t *testing.T) {
	f := newFixture(t)
	f.w.Interval = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { f.w.Run(ctx); close(done) }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop")
	}
}

func TestTextPDFBecomesRecipeWithoutAI(t *testing.T) {
	f := newFixture(t)
	b, err := os.ReadFile("../pdftext/testdata/chromium-print.pdf")
	if err != nil {
		t.Fatal(err)
	}
	f.drop("Tikka.pdf", b)
	f.drop("scan.pdf", mustRead(t, "../pdftext/testdata/image-only.pdf"))
	f.settle()

	status := map[string]string{}
	for _, r := range f.files() {
		status[r.OriginalName] = r.Status
	}
	want := map[string]string{"Tikka.pdf": StatusDone, "scan.pdf": StatusUnread}
	for name, s := range want {
		if status[name] != s {
			t.Errorf("%s: status %q, want %q", name, status[name], s)
		}
	}

	list, err := f.w.Recipes.List(context.Background(), f.hh, recipes.ListOptions{})
	if err != nil || len(list) != 1 {
		t.Fatalf("recipes: %v %+v", err, list)
	}
	r, err := f.w.Recipes.Get(context.Background(), f.hh, list[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if r.Title != "Weeknight Chicken Tikka Masala" || len(r.Ingredients) != 6 || len(r.Steps) != 4 {
		t.Fatalf("unexpected recipe %+v", r)
	}
	if r.AI || r.Method != recipes.MethodPDFText {
		t.Fatalf("a text PDF must not be marked as AI: %+v", r)
	}

	// Later scans leave finished files alone.
	f.settle()
	if list, _ := f.w.Recipes.List(context.Background(), f.hh, recipes.ListOptions{}); len(list) != 1 {
		t.Fatalf("recipe saved again: %d", len(list))
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSetDirScansTheNewFolder(t *testing.T) {
	f := newFixture(t)
	f.recipes = t.TempDir()
	f.w.SetDir(f.recipes)
	f.drop("soup.pdf", pdf(pages(1)))
	f.settle()
	if got := f.files(); len(got) != 1 || got[0].OriginalName != "soup.pdf" {
		t.Fatalf("files %+v", got)
	}
}

// Changing the folder keeps what was imported, leaves the old folder's
// files alone, and doesn't import the same PDF again from the new one.
func TestSetDirKeepsRecipesAndOldFiles(t *testing.T) {
	f := newFixture(t)
	soup := pdf(pages(1))
	f.drop("soup.pdf", soup)
	f.settle()
	old := filepath.Join(f.recipes, "soup.pdf")

	f.recipes = t.TempDir()
	f.w.SetDir(f.recipes)
	f.drop("same soup.pdf", soup)
	f.drop("stew.pdf", pdf(pages(2)))
	f.settle()

	if got := f.files(); len(got) != 2 {
		t.Fatalf("want soup and stew once each, got %+v", got)
	}
	if b, err := os.ReadFile(old); err != nil || !bytes.Equal(b, soup) {
		t.Errorf("the old folder's file changed: %v", err)
	}
}

// Changing the folder must answer at once, even in the middle of a long
// import, which then moves on to the new folder.
func TestSetDirDuringAScan(t *testing.T) {
	f := newFixture(t)
	f.drop("a.pdf", pdf(pages(1)))
	f.drop("b.pdf", pdf(pages(2)))
	if err := f.w.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	next := t.TempDir()
	household, calls := f.w.Household, 0
	f.w.Household = func(ctx context.Context) (int64, bool, error) {
		if calls++; calls == 1 {
			f.w.SetDir(next) // the scan holds the lock here
		}
		return household(ctx)
	}
	if err := f.w.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := f.files(); len(got) != 0 {
		t.Errorf("the old folder was still imported: %+v", got)
	}
	if f.w.Dir != next {
		t.Errorf("watching %q, want %q", f.w.Dir, next)
	}
}
