package importer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestUploadSavesToFolderAndReadsRecipe(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	data := mustRead(t, "../pdftext/testdata/chromium-print.pdf")
	res, err := f.w.Upload(ctx, f.hh, `C:\Users\me\Downloads\Tikka.pdf`, data)
	if err != nil {
		t.Fatal(err)
	}
	if res.SavedAs != "Tikka.pdf" || res.RecipeID == 0 || res.File.Status != StatusDone {
		t.Fatalf("result %+v", res)
	}
	if b, err := os.ReadFile(filepath.Join(f.recipes, "Tikka.pdf")); err != nil || len(b) != len(data) {
		t.Fatalf("copy not in recipes folder: %v", err)
	}
	files := f.files()
	if len(files) != 1 || files[0].Status != StatusDone {
		t.Fatalf("files %+v", files)
	}

	// The folder scan finds the saved copy and skips it as known.
	f.settle()
	if n := len(f.files()); n != 1 {
		t.Fatalf("scan imported the uploaded copy again: %d rows", n)
	}
	// Uploading the same PDF again, under any name, is refused.
	if _, err := f.w.Upload(ctx, f.hh, "Other name.pdf", data); !errors.Is(err, ErrKnown) {
		t.Fatalf("second upload: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.recipes, "Other name.pdf")); err == nil {
		t.Fatal("a duplicate was saved to the folder")
	}
}

func TestUploadNeverOverwrites(t *testing.T) {
	f := newFixture(t)
	f.drop("Soup.pdf", []byte("the user's own file"))
	res, err := f.w.Upload(context.Background(), f.hh, "Soup.pdf", pdf(pages(1)))
	if err != nil {
		t.Fatal(err)
	}
	if res.SavedAs != "Soup (2).pdf" {
		t.Fatalf("saved as %q", res.SavedAs)
	}
	if b, _ := os.ReadFile(filepath.Join(f.recipes, "Soup.pdf")); string(b) != "the user's own file" {
		t.Fatal("existing file was overwritten")
	}
}

func TestUploadOfAFileAlreadyInTheFolderMakesNoCopy(t *testing.T) {
	f := newFixture(t)
	data := pdf(pages(1))
	f.drop("Soup.pdf", data)
	res, err := f.w.Upload(context.Background(), f.hh, "Soup.pdf", data)
	if err != nil {
		t.Fatal(err)
	}
	if res.SavedAs != "Soup.pdf" {
		t.Fatalf("saved as %q", res.SavedAs)
	}
	f.settle()
	if n := len(f.files()); n != 1 {
		t.Fatalf("imported %d times", n)
	}
	if _, err := os.Stat(filepath.Join(f.recipes, "Soup (2).pdf")); err == nil {
		t.Fatal("a second copy was saved")
	}
}

func TestUploadRejectsBadFilesWithoutSaving(t *testing.T) {
	f := newFixture(t)
	for _, data := range [][]byte{
		[]byte("<html><script>x</script></html>"),
		pdf("trailer << /Encrypt 3 0 R >>"),
		pdf("<< /S /JavaScript >>"),
	} {
		_, err := f.w.Upload(context.Background(), f.hh, "bad.pdf", data)
		var rej Rejection
		if !errors.As(err, &rej) {
			t.Fatalf("err = %v, want a Rejection", err)
		}
	}
	entries, _ := os.ReadDir(f.recipes)
	if len(entries) != 0 || len(f.files()) != 0 {
		t.Fatalf("rejected uploads left %d files and %d rows", len(entries), len(f.files()))
	}
}

func TestCleanName(t *testing.T) {
	for in, want := range map[string]string{
		"Soup.pdf":                 "Soup.pdf",
		"soup.PDF":                 "soup.pdf",
		"../../etc/passwd":         "passwd.pdf",
		`..\..\Windows\evil.pdf`:   "evil.pdf",
		".hidden.pdf":              "hidden.pdf",
		"":                         "Recipe.pdf",
		"...":                      "Recipe.pdf",
		"a\x00b:c*d?.pdf":          "abcd.pdf",
		"Mom's \"best\" <pie>.pdf": "Mom's best pie.pdf",
	} {
		if got := cleanName(in); got != want {
			t.Errorf("cleanName(%q) = %q, want %q", in, got, want)
		}
	}
}
