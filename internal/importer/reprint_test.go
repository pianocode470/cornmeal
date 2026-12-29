package importer

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

const microsoftPrint = "../pdftext/testdata/microsoft-print.pdf"

func TestMicrosoftPrintIsExplained(t *testing.T) {
	f := newFixture(t)
	f.drop("pancakes.pdf", mustRead(t, microsoftPrint))
	f.settle()
	if file := f.files()[0]; file.Status != StatusReprint || file.Reason != reprintReason {
		t.Fatalf("file %+v", file)
	}
}

func TestReprintNoteGoesAwayWithTheFile(t *testing.T) {
	f := newFixture(t)
	f.drop("replaced.pdf", mustRead(t, microsoftPrint))
	f.settle()
	f.drop("replaced.pdf", mustRead(t, "../pdftext/testdata/print-stepheads.pdf"))
	f.settle()
	f.settle()
	if got := f.files(); len(got) != 1 || got[0].Status != StatusDone {
		t.Fatalf("after replacing: %+v", got)
	}

	f.drop("deleted.pdf", mustRead(t, microsoftPrint))
	f.drop("scan.pdf", mustRead(t, "../pdftext/testdata/image-only.pdf"))
	f.settle()
	if got := f.files(); len(got) != 3 {
		t.Fatalf("before deleting: %+v", got)
	}
	os.Remove(filepath.Join(f.recipes, "deleted.pdf"))
	os.Remove(filepath.Join(f.recipes, "scan.pdf"))
	os.Remove(filepath.Join(f.recipes, "replaced.pdf"))
	f.settle()
	// Only the note goes; an imported file stays known.
	if got := f.files(); len(got) != 1 || got[0].OriginalName != "replaced.pdf" {
		t.Fatalf("after deleting: %+v", got)
	}
	if copies, _ := os.ReadDir(filepath.Join(f.data, DirName)); len(copies) != 1 {
		t.Fatalf("%d copies kept, want 1", len(copies))
	}
}

func TestRecheckReadsUnreadFilesAgain(t *testing.T) {
	f := newFixture(t)
	f.drop("buns.pdf", mustRead(t, "../pdftext/testdata/print-groups.pdf"))
	f.settle()
	ctx := context.Background()
	// As an older version, which couldn't read this layout, left it.
	if _, err := f.db.Exec(`DELETE FROM recipes`); err != nil {
		t.Fatal(err)
	}
	if err := f.store.SetAside(ctx, f.hh, f.files()[0].ID, StatusUnread, noRecipeReason); err != nil {
		t.Fatal(err)
	}
	if err := f.store.Recheck(ctx); err != nil {
		t.Fatal(err)
	}
	f.settle()
	if got := f.files()[0].Status; got != StatusDone {
		t.Fatalf("status %q, want done", got)
	}
}

// The recipes folder belongs to the person: importing must leave every file
// in it exactly as it was, and take in nothing but PDFs.
func TestFolderIsOnlyRead(t *testing.T) {
	f := newFixture(t)
	files := map[string][]byte{
		"good.pdf":     mustRead(t, "../pdftext/testdata/chromium-print.pdf"),
		"pictures.pdf": mustRead(t, microsoftPrint),
		"fake.pdf":     []byte("MZ this is really a program"),
		"photo.jpg":    []byte("\xff\xd8\xff\xe0 photo"),
		"notes.txt":    []byte("%PDF-1.7 only the name counts first"),
		"program.exe":  []byte("MZ"),
	}
	before := map[string]os.FileInfo{}
	for name, data := range files {
		f.drop(name, data)
		path := filepath.Join(f.recipes, name)
		if err := os.Chmod(path, 0o444); err != nil {
			t.Fatal(err)
		}
		before[name], _ = os.Stat(path)
	}
	f.settle()
	f.settle()

	left, err := os.ReadDir(f.recipes)
	if err != nil || len(left) != len(files) {
		t.Fatalf("folder has %d files, want %d (%v)", len(left), len(files), err)
	}
	for name, data := range files {
		path := filepath.Join(f.recipes, name)
		after, err := os.Stat(path)
		if err != nil || !after.ModTime().Equal(before[name].ModTime()) || after.Mode() != before[name].Mode() ||
			!bytes.Equal(mustRead(t, path), data) {
			t.Errorf("%s was changed", name)
		}
	}
	status := map[string]string{}
	for _, r := range f.files() {
		status[r.OriginalName] = r.Status
	}
	if len(status) != 3 || status["good.pdf"] != StatusDone || status["pictures.pdf"] != StatusReprint || status["fake.pdf"] != StatusRejected {
		t.Fatalf("imported %v", status)
	}
}
