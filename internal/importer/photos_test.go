package importer

import (
	"context"
	"os"
	"testing"

	"github.com/pianocode470/cornmeal/internal/recipes"
)

// Recipes imported before the app knew about photos get theirs too, and a
// PDF with no clear photo is looked at once and left alone.
func TestPhotosForOlderRecipes(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	store := f.w.Photos
	f.w.Photos = nil // as before this version
	for _, name := range []string{"photo-clear.pdf", "photo-unclear.pdf"} {
		data, err := os.ReadFile("../pdftext/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		f.drop(name, data)
	}
	f.settle()

	f.w.Photos = store
	if err := f.w.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	list, err := f.w.Recipes.List(ctx, f.hh, recipes.ListOptions{Sort: recipes.SortName})
	if err != nil || len(list) != 2 {
		t.Fatalf("%v %v", list, err)
	}
	for _, r := range list {
		if has, want := r.Photo != "", r.Title == "Beef Stew"; has != want {
			t.Errorf("%s: has a photo %v, want %v", r.Title, has, want)
		}
	}
	todo, err := store.ToSearch(ctx, f.hh, photoFinderVersion)
	if err != nil || len(todo) != 0 {
		t.Fatalf("would look again: %v %v", todo, err)
	}
}
