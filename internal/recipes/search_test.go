package recipes

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func titles(list []Summary) string {
	var t []string
	for _, r := range list {
		t = append(t, r.Title)
	}
	return strings.Join(t, ", ")
}

func TestSearchFindsAnyPartOfARecipe(t *testing.T) {
	s, _, home, other := setup(t)
	ctx := context.Background()
	brulee := Recipe{Title: "Crème Brûlée", Method: MethodPDFText,
		Ingredients: []string{"2 cups heavy cream", "5 egg yolks"}, Steps: []string{"Bake in a water bath."}}
	stew := Recipe{Title: "Beef Stew", Method: MethodPDFText,
		Ingredients: []string{"2 lb beef chuck", "3 carrots"}, Steps: []string{"Simmer 2 hours."}}
	s.Create(ctx, home, brulee)
	st, _ := s.Create(ctx, home, stew)
	if _, err := s.Create(ctx, other, Recipe{Title: "Neighbor Stew", Method: MethodPDFText,
		Ingredients: []string{"beef"}, Steps: []string{"Cook."}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Rename(ctx, home, st, "Sunday dinner"); err != nil {
		t.Fatal(err)
	}

	cases := map[string]string{
		"":             "Sunday dinner, Crème Brûlée",
		"creme brulee": "Crème Brûlée",  // accents don't matter
		"BRÛL":         "Crème Brûlée",  // part of a word, any case
		"water bath":   "Crème Brûlée",  // a step
		"carrot":       "Sunday dinner", // an ingredient
		"sunday":       "Sunday dinner", // the custom name
		"beef stew":    "Sunday dinner", // the PDF's name, both words
		"beef cream":   "",              // every word must match
		"neighbor":     "",              // never another household's
		"100%":         "",              // wildcards are literal
		"_":            "",
	}
	for q, want := range cases {
		list, err := s.List(ctx, home, ListOptions{Query: q})
		if err != nil {
			t.Fatal(err)
		}
		if got := titles(list); got != want {
			t.Errorf("search %q = %q, want %q", q, got, want)
		}
	}
}

func TestRatingAndSort(t *testing.T) {
	s, _, home, other := setup(t)
	ctx := context.Background()
	ids := map[string]int64{}
	for _, name := range []string{"Apple Pie", "Chili", "Bread"} {
		r := soup
		r.Title = name
		ids[name], _ = s.Create(ctx, home, r)
	}
	if err := s.Rate(ctx, home, ids["Bread"], 5); err != nil {
		t.Fatal(err)
	}
	if err := s.Rate(ctx, home, ids["Apple Pie"], 3); err != nil {
		t.Fatal(err)
	}
	sorts := map[string]string{
		SortNewest: "Bread, Chili, Apple Pie",
		SortRating: "Bread, Apple Pie, Chili",
		SortName:   "Apple Pie, Bread, Chili",
	}
	for sort, want := range sorts {
		list, _ := s.List(ctx, home, ListOptions{Sort: sort})
		if got := titles(list); got != want {
			t.Errorf("sort %s = %q, want %q", sort, got, want)
		}
	}
	if r, _ := s.Get(ctx, home, ids["Bread"]); r.Rating != 5 {
		t.Fatalf("rating = %d", r.Rating)
	}
	if err := s.Rate(ctx, home, ids["Bread"], 0); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.Get(ctx, home, ids["Bread"]); r.Rating != 0 {
		t.Fatal("rating not cleared")
	}
	for _, bad := range []int{-1, 6} {
		if err := s.Rate(ctx, home, ids["Chili"], bad); !errors.Is(err, ErrBadRating) {
			t.Fatalf("rate %d: %v", bad, err)
		}
	}
	if err := s.Rate(ctx, other, ids["Chili"], 4); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rated another household's recipe: %v", err)
	}
}

func TestIndexMissingFillsOlderRecipes(t *testing.T) {
	s, d, home, _ := setup(t)
	ctx := context.Background()
	id, _ := s.Create(ctx, home, soup)
	d.Exec(`UPDATE recipes SET search_text = '' WHERE id = ?`, id)
	if list, _ := s.List(ctx, home, ListOptions{Query: "onion"}); len(list) != 0 {
		t.Fatal("expected no match before indexing")
	}
	if n, err := s.IndexMissing(ctx); err != nil || n != 1 {
		t.Fatalf("IndexMissing = %d, %v", n, err)
	}
	if list, _ := s.List(ctx, home, ListOptions{Query: "onion"}); len(list) != 1 {
		t.Fatal("not found after indexing")
	}
}
