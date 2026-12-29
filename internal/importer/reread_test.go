package importer

import (
	"context"
	"testing"

	"github.com/pianocode470/cornmeal/internal/recipes"
)

const headerTitle = "12/21/26, 11:08 PM allrecipes.com/recipe/16209/apple-yogurt-pancakes/?print="

// oldReading imports the pancake page, then puts back what a version before
// reader versions existed made of it. It returns the recipe's id.
func (f *fixture) oldReading() int64 {
	f.t.Helper()
	f.drop("pancakes.pdf", mustRead(f.t, "../pdftext/testdata/print-stepheads.pdf"))
	f.settle()
	id, err := f.w.Recipes.ByImportFile(context.Background(), f.hh, f.files()[0].ID)
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE recipes SET title = ?, source_url = '', reader_version = 0,
		created_at = '2026-01-01T00:00:00Z', updated_at = '2026-01-01T00:00:00Z'`, headerTitle); err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE recipe_steps SET text = 'Step 1' WHERE position = 0`); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fixture) recipe(id int64) recipes.Recipe {
	f.t.Helper()
	r, err := f.w.Recipes.Get(context.Background(), f.hh, id)
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

func TestOldReadingIsCorrected(t *testing.T) {
	f := newFixture(t)
	id := f.oldReading()
	f.settle()
	r := f.recipe(id)
	if r.Title != "Lemon Oat Pancakes" || r.SourceURL == "" || len(r.Steps) != 3 || r.Steps[0] == "Step 1" {
		t.Fatalf("not corrected: %+v", r)
	}
	found, err := f.w.Recipes.List(context.Background(), f.hh, recipes.ListOptions{Query: "lemon pancakes"})
	if err != nil || len(found) != 1 {
		t.Fatalf("search finds %d, %v", len(found), err)
	}
}

func TestCorrectingKeepsWhatPeopleChanged(t *testing.T) {
	ctx := context.Background()

	t.Run("renamed", func(t *testing.T) {
		f := newFixture(t)
		id := f.oldReading()
		if err := f.w.Recipes.Rename(ctx, f.hh, id, "Sunday pancakes"); err != nil {
			t.Fatal(err)
		}
		f.settle()
		r := f.recipe(id)
		if r.Title != "Sunday pancakes" || r.OriginalTitle != "Lemon Oat Pancakes" || r.SourceURL == "" {
			t.Fatalf("got %q, originally %q, source %q", r.Title, r.OriginalTitle, r.SourceURL)
		}
	})

	t.Run("edited", func(t *testing.T) {
		f := newFixture(t)
		id := f.oldReading()
		mine := recipes.Edit{Title: headerTitle, Servings: "9", SourceURL: "https://example.com/mine",
			Ingredients: []string{"my flour"}, Steps: []string{"My step."}}
		if err := f.w.Recipes.Update(ctx, f.hh, id, mine); err != nil {
			t.Fatal(err)
		}
		f.settle()
		r := f.recipe(id)
		if r.Title != "Lemon Oat Pancakes" || r.Servings != "9" || r.SourceURL != mine.SourceURL ||
			len(r.Ingredients) != 1 || r.Ingredients[0] != "my flour" || len(r.Steps) != 1 || r.Steps[0] != "My step." {
			t.Fatalf("got %+v", r)
		}
	})

	t.Run("read by Claude in an older version", func(t *testing.T) {
		f := newFixture(t)
		id := f.oldReading()
		if _, err := f.db.Exec(`UPDATE recipes SET method = ?`, "ai_text"); err != nil {
			t.Fatal(err)
		}
		f.settle()
		if r := f.recipe(id); r.Title != headerTitle {
			t.Fatalf("title changed to %q", r.Title)
		}
	})
}

func TestRereadStaysInsideTheHousehold(t *testing.T) {
	f := newFixture(t)
	id := f.oldReading()
	other := f.household("Other")
	ctx := context.Background()
	if old, err := f.w.Recipes.Outdated(ctx, other, readerVersion); err != nil || len(old) != 0 {
		t.Fatalf("another household sees %v, %v", old, err)
	}
	if _, err := f.w.Recipes.Reread(ctx, other, id, recipes.Recipe{Title: "Theirs"}); err == nil {
		t.Fatal("another household changed the recipe")
	}
	if err := f.w.Recipes.MarkReread(ctx, other, id, readerVersion); err != nil {
		t.Fatal(err)
	}
	if old, _ := f.w.Recipes.Outdated(ctx, f.hh, readerVersion); len(old) != 1 {
		t.Fatal("another household marked the recipe")
	}
}
