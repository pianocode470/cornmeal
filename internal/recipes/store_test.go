package recipes

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/pianocode470/cornmeal/internal/db"
)

func setup(t *testing.T) (*Store, *db.DB, int64, int64) {
	t.Helper()
	d, err := db.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	var ids [2]int64
	for i, name := range []string{"Home", "Neighbors"} {
		res, err := d.Exec(`INSERT INTO households (name, password_hash, created_at) VALUES (?, 'x', 'now')`, name)
		if err != nil {
			t.Fatal(err)
		}
		ids[i], _ = res.LastInsertId()
	}
	return NewStore(d.DB), d, ids[0], ids[1]
}

var soup = Recipe{
	Title: "Soup", Servings: "4", SourceURL: "https://example.com/soup", Method: MethodPDFText,
	Ingredients: []string{"1 onion", "2 cups stock"}, Steps: []string{"Chop.", "Simmer."},
}

func TestCreateAndGet(t *testing.T) {
	s, _, home, _ := setup(t)
	ctx := context.Background()
	id, err := s.Create(ctx, home, soup)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, home, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != soup.Title || !reflect.DeepEqual(got.Ingredients, soup.Ingredients) ||
		!reflect.DeepEqual(got.Steps, soup.Steps) || got.AI {
		t.Fatalf("got %+v", got)
	}
	list, _ := s.List(ctx, home, ListOptions{})
	if len(list) != 1 || list[0].AI {
		t.Fatalf("list %+v", list)
	}
}

func TestAIBadge(t *testing.T) {
	s, _, home, _ := setup(t)
	ctx := context.Background()
	r := soup
	r.Method = "ai_vision" // from a version that used Claude
	id, err := s.Create(ctx, home, r)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(ctx, home, id)
	if !got.AI {
		t.Fatal("recipe should have the AI badge")
	}
	if list, _ := s.List(ctx, home, ListOptions{}); !list[0].AI {
		t.Fatal("list should flag AI")
	}
}

func TestInvalidRecipe(t *testing.T) {
	s, _, home, _ := setup(t)
	for _, r := range []Recipe{{Title: " ", Ingredients: soup.Ingredients, Steps: soup.Steps}, {Title: "x", Steps: soup.Steps}, {Title: "x", Ingredients: soup.Ingredients}} {
		if _, err := s.Create(context.Background(), home, r); !errors.Is(err, ErrInvalidRecipe) {
			t.Errorf("err = %v", err)
		}
	}
}

func TestOneRecipePerFile(t *testing.T) {
	s, d, home, _ := setup(t)
	ctx := context.Background()
	res, err := d.Exec(`INSERT INTO import_files (household_id, sha256, original_name, kind, size_bytes, pages, status, created_at)
		VALUES (?, x'01', 'a.pdf', 'pdf', 1, 1, 'waiting', 'now')`, home)
	if err != nil {
		t.Fatal(err)
	}
	fileID, _ := res.LastInsertId()
	r := soup
	r.ImportFileID = fileID
	if _, err := s.Create(ctx, home, r); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, home, r); !errors.Is(err, ErrAlreadySaved) {
		t.Fatalf("second create: %v", err)
	}
}

func TestHouseholdsAreIsolated(t *testing.T) {
	s, d, home, other := setup(t)
	ctx := context.Background()
	id, err := s.Create(ctx, home, soup)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, other, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other household read our recipe: %v", err)
	}
	if list, _ := s.List(ctx, other, ListOptions{}); len(list) != 0 {
		t.Fatalf("other household lists our recipes: %+v", list)
	}
	// The database itself refuses a step that claims another household
	// for our recipe.
	if _, err := d.Exec(`INSERT INTO recipe_steps (household_id, recipe_id, position, text) VALUES (?, ?, 9, 'x')`, other, id); err == nil {
		t.Fatal("a step was attached across households")
	}
}

func TestRename(t *testing.T) {
	s, _, home, other := setup(t)
	ctx := context.Background()
	id, _ := s.Create(ctx, home, soup)

	if err := s.Rename(ctx, home, id, "Mom's soup"); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(ctx, home, id)
	if got.Title != "Mom's soup" || got.OriginalTitle != "Soup" {
		t.Fatalf("after rename: %q / %q", got.Title, got.OriginalTitle)
	}
	// A second rename keeps the PDF's title, not the first custom one.
	s.Rename(ctx, home, id, "Winter soup")
	got, _ = s.Get(ctx, home, id)
	if got.Title != "Winter soup" || got.OriginalTitle != "Soup" {
		t.Fatalf("after second rename: %q / %q", got.Title, got.OriginalTitle)
	}
	// An empty title goes back to the original.
	s.Rename(ctx, home, id, "")
	got, _ = s.Get(ctx, home, id)
	if got.Title != "Soup" || got.OriginalTitle != "" {
		t.Fatalf("after reset: %q / %q", got.Title, got.OriginalTitle)
	}
	// Another household can't rename it.
	if err := s.Rename(ctx, other, id, "Stolen"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-household rename: %v", err)
	}
	if got, _ := s.Get(ctx, home, id); got.Title != "Soup" {
		t.Fatal("cross-household rename changed the title")
	}
}

func TestUpdate(t *testing.T) {
	s, _, home, other := setup(t)
	ctx := context.Background()
	r := soup
	r.Method = MethodAIPage
	id, _ := s.Create(ctx, home, r)

	e := Edit{
		Title: "Onion soup", Servings: "6", SourceURL: "https://example.com/onion",
		Ingredients: []string{"3 onions", "4 cups stock", "1 bay leaf"},
		Steps:       []string{"Slice the onions thinly."},
	}
	if err := s.Update(ctx, home, id, e); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(ctx, home, id)
	if got.Title != "Onion soup" || got.OriginalTitle != "Soup" || got.Servings != "6" || got.SourceURL != e.SourceURL ||
		!reflect.DeepEqual(got.Ingredients, e.Ingredients) || !reflect.DeepEqual(got.Steps, e.Steps) {
		t.Fatalf("after update: %+v", got)
	}
	if !got.AI {
		t.Fatal("editing removed the AI badge")
	}
	// Search sees the new words.
	if list, _ := s.List(ctx, home, ListOptions{Query: "bay leaf"}); len(list) != 1 {
		t.Fatalf("search after edit: %+v", list)
	}
	// Going back to the PDF's title forgets the rename.
	e.Title = "Soup"
	s.Update(ctx, home, id, e)
	if got, _ := s.Get(ctx, home, id); got.OriginalTitle != "" {
		t.Fatalf("original title kept after reset: %q", got.OriginalTitle)
	}

	if err := s.Update(ctx, home, id, Edit{Title: "x", Steps: e.Steps}); !errors.Is(err, ErrInvalidRecipe) {
		t.Fatalf("empty ingredients: %v", err)
	}
	if err := s.Update(ctx, other, id, e); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-household update: %v", err)
	}
}

func TestEditedTag(t *testing.T) {
	s, _, home, other := setup(t)
	ctx := context.Background()
	same := Edit{Title: soup.Title, Servings: soup.Servings, SourceURL: soup.SourceURL, Ingredients: soup.Ingredients, Steps: soup.Steps}
	tests := map[string]struct {
		change func(id int64) error
		want   bool
	}{
		"just imported":          {func(int64) error { return nil }, false},
		"rated":                  {func(id int64) error { return s.Rate(ctx, home, id, 4) }, false},
		"saved without a change": {func(id int64) error { return s.Update(ctx, home, id, same) }, false},
		"renamed":                {func(id int64) error { return s.Rename(ctx, home, id, "Mine") }, true},
		"named back": {func(id int64) error {
			s.Rename(ctx, home, id, "Mine")
			return s.Rename(ctx, home, id, "")
		}, false},
		"servings": {func(id int64) error { e := same; e.Servings = "6"; return s.Update(ctx, home, id, e) }, true},
		"source":   {func(id int64) error { e := same; e.SourceURL = ""; return s.Update(ctx, home, id, e) }, true},
		"ingredients": {func(id int64) error {
			e := same
			e.Ingredients = []string{"2 onions"}
			return s.Update(ctx, home, id, e)
		}, true},
		"steps": {func(id int64) error {
			e := same
			e.Steps = []string{"Simmer.", "Chop."}
			return s.Update(ctx, home, id, e)
		}, true},
		"edited, then saved again": {func(id int64) error {
			e := same
			e.Servings = "6"
			s.Update(ctx, home, id, e)
			return s.Update(ctx, home, id, e)
		}, true},
		"another household tries": {func(id int64) error {
			e := same
			e.Servings = "6"
			if err := s.Update(ctx, other, id, e); !errors.Is(err, ErrNotFound) {
				t.Errorf("cross-household update: %v", err)
			}
			return nil
		}, false},
	}
	for name, tt := range tests {
		r := soup
		r.Ingredients = []string{" 1 onion ", "2 cups stock"} // spaces the edit form drops
		id, err := s.Create(ctx, home, r)
		if err != nil {
			t.Fatal(err)
		}
		if err := tt.change(id); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got, _ := s.Get(ctx, home, id); got.Edited != tt.want {
			t.Errorf("%s: edited = %v, want %v", name, got.Edited, tt.want)
		}
	}
}
