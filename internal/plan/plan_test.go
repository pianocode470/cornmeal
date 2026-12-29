package plan

import (
	"context"
	"errors"
	"testing"

	"github.com/pianocode470/cornmeal/internal/db"
	"github.com/pianocode470/cornmeal/internal/recipes"
)

type fixture struct {
	s           *Store
	home, other int64
	soup, pasta int64 // our recipes
	theirs      int64 // the other household's recipe
}

func setup(t *testing.T) fixture {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	var f fixture
	for _, h := range []*int64{&f.home, &f.other} {
		res, err := d.Exec(`INSERT INTO households (name, password_hash, created_at) VALUES ('x', 'x', 'now')`)
		if err != nil {
			t.Fatal(err)
		}
		*h, _ = res.LastInsertId()
	}
	rs := recipes.NewStore(d.DB)
	add := func(h int64, title string) int64 {
		id, err := rs.Create(ctx, h, recipes.Recipe{Title: title, Method: recipes.MethodPDFText, Ingredients: []string{"1 egg"}, Steps: []string{"Cook."}})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	f.soup, f.pasta, f.theirs = add(f.home, "Soup"), add(f.home, "Pasta"), add(f.other, "Stew")
	f.s = NewStore(d.DB)
	return f
}

// titles lists a day's recipes in order.
func titles(t *testing.T, f fixture, household int64, day string) []string {
	t.Helper()
	days, err := f.s.Week(context.Background(), household, day, 1)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, it := range days[0].Items {
		out = append(out, it.Title)
	}
	return out
}

func eq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestAddMoveRemove(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	mon, tue := "2026-12-14", "2026-12-15"

	soup, err := f.s.Add(ctx, f.home, mon, f.soup, 1, -1)
	if err != nil {
		t.Fatal(err)
	}
	// Pasta goes in front of the soup.
	pasta, err := f.s.Add(ctx, f.home, mon, f.pasta, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := titles(t, f, f.home, mon); !eq(got, []string{"Pasta", "Soup"}) {
		t.Fatalf("monday: %v", got)
	}
	// Reorder within the day.
	if err := f.s.Move(ctx, f.home, pasta, mon, 5); err != nil {
		t.Fatal(err)
	}
	if got := titles(t, f, f.home, mon); !eq(got, []string{"Soup", "Pasta"}) {
		t.Fatalf("after reorder: %v", got)
	}
	// Move to another day; Monday closes the gap.
	if err := f.s.Move(ctx, f.home, soup, tue, 0); err != nil {
		t.Fatal(err)
	}
	week, err := f.s.Week(ctx, f.home, mon, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(week) != 7 || week[0].Date != mon || len(week[0].Items) != 1 || week[1].Items[0].Title != "Soup" || week[6].Date != "2026-12-20" {
		t.Fatalf("week: %+v", week)
	}
	if week[0].Items[0].Scale != 2 {
		t.Fatalf("scale: %v", week[0].Items[0].Scale)
	}
	if err := f.s.SetScale(ctx, f.home, pasta, 3); err != nil {
		t.Fatal(err)
	}
	if it, _ := f.s.Get(ctx, f.home, pasta); it.Scale != 3 {
		t.Fatalf("after SetScale: %+v", it)
	}
	if err := f.s.Remove(ctx, f.home, pasta); err != nil {
		t.Fatal(err)
	}
	if got := titles(t, f, f.home, mon); len(got) != 0 {
		t.Fatalf("after remove: %v", got)
	}
}

func TestBadInput(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	for _, d := range []string{"", "2026-13-01", "17/12/2026", "2026-12-17T00:00:00Z", "1999-01-01"} {
		if _, err := f.s.Add(ctx, f.home, d, f.soup, 1, -1); !errors.Is(err, ErrBadDay) {
			t.Errorf("day %q: %v", d, err)
		}
	}
	for _, sc := range []float64{0, 0.1, 13, -1} {
		if _, err := f.s.Add(ctx, f.home, "2026-12-17", f.soup, sc, -1); !errors.Is(err, ErrBadScale) {
			t.Errorf("scale %v: %v", sc, err)
		}
	}
	if _, err := f.s.Week(ctx, f.home, "2026-12-17", 32); !errors.Is(err, ErrBadSpan) {
		t.Errorf("32 days: %v", err)
	}
	for i := 0; i < MaxPerDay; i++ {
		if _, err := f.s.Add(ctx, f.home, "2026-12-17", f.soup, 1, -1); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.s.Add(ctx, f.home, "2026-12-17", f.soup, 1, -1); !errors.Is(err, ErrDayFull) {
		t.Errorf("full day: %v", err)
	}
}

func TestHouseholdsAreIsolated(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	day := "2026-12-17"
	// We can't plan their recipe.
	if _, err := f.s.Add(ctx, f.home, day, f.theirs, 1, -1); !errors.Is(err, ErrRecipeNotFound) {
		t.Fatalf("planned another household's recipe: %v", err)
	}
	mine, _ := f.s.Add(ctx, f.home, day, f.soup, 1, -1)
	// They can't see, move, scale or remove ours.
	if got := titles(t, f, f.other, day); len(got) != 0 {
		t.Fatalf("other household sees: %v", got)
	}
	if _, err := f.s.Get(ctx, f.other, mine); !errors.Is(err, ErrNotFound) {
		t.Errorf("get: %v", err)
	}
	if err := f.s.Move(ctx, f.other, mine, "2026-12-18", 0); !errors.Is(err, ErrNotFound) {
		t.Errorf("move: %v", err)
	}
	if err := f.s.SetScale(ctx, f.other, mine, 3); !errors.Is(err, ErrNotFound) {
		t.Errorf("scale: %v", err)
	}
	if err := f.s.Remove(ctx, f.other, mine); !errors.Is(err, ErrNotFound) {
		t.Errorf("remove: %v", err)
	}
	if got := titles(t, f, f.home, day); !eq(got, []string{"Soup"}) {
		t.Fatalf("our board changed: %v", got)
	}
}

// anytime lists the titles of the meals without a date, in order.
func anytime(t *testing.T, f fixture, household int64) []string {
	t.Helper()
	items, err := f.s.Anytime(context.Background(), household)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, it := range items {
		out = append(out, it.Title)
	}
	return out
}

func TestAnytime(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	mon := "2026-12-14"
	soup, err := f.s.Add(ctx, f.home, Anytime, f.soup, 2, -1)
	if err != nil {
		t.Fatal(err)
	}
	pasta, err := f.s.Add(ctx, f.home, Anytime, f.pasta, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := anytime(t, f, f.home); !eq(got, []string{"Pasta", "Soup"}) {
		t.Fatalf("anytime: %v", got)
	}
	// It never shows on a day, and "anytime" isn't a week.
	if got := titles(t, f, f.home, mon); len(got) != 0 {
		t.Fatalf("monday: %v", got)
	}
	if _, err := f.s.Week(ctx, f.home, Anytime, 7); !errors.Is(err, ErrBadDay) {
		t.Fatalf("week from anytime: %v", err)
	}

	// Meals move to a day and back, keeping how much to make.
	if err := f.s.Move(ctx, f.home, soup, mon, -1); err != nil {
		t.Fatal(err)
	}
	if got := titles(t, f, f.home, mon); !eq(got, []string{"Soup"}) {
		t.Fatalf("moved to monday: %v", got)
	}
	if err := f.s.Move(ctx, f.home, soup, Anytime, -1); err != nil {
		t.Fatal(err)
	}
	if it, _ := f.s.Get(ctx, f.home, soup); it.Day != Anytime || it.Scale != 2 {
		t.Fatalf("moved back: %+v", it)
	}
	if err := f.s.Remove(ctx, f.home, pasta); err != nil {
		t.Fatal(err)
	}

	// Other households see nothing, and their Clear leaves ours alone.
	if got := anytime(t, f, f.other); len(got) != 0 {
		t.Fatalf("other household sees: %v", got)
	}
	if _, err := f.s.Add(ctx, f.home, Anytime, f.theirs, 1, -1); !errors.Is(err, ErrRecipeNotFound) {
		t.Fatalf("added another household's recipe: %v", err)
	}
	if err := f.s.ClearAnytime(ctx, f.other); err != nil {
		t.Fatal(err)
	}
	if got := anytime(t, f, f.home); !eq(got, []string{"Soup"}) {
		t.Fatalf("after their clear: %v", got)
	}

	// Our Clear leaves the days alone.
	if _, err := f.s.Add(ctx, f.home, mon, f.pasta, 1, -1); err != nil {
		t.Fatal(err)
	}
	if err := f.s.ClearAnytime(ctx, f.home); err != nil {
		t.Fatal(err)
	}
	if got := anytime(t, f, f.home); len(got) != 0 {
		t.Fatalf("after clear: %v", got)
	}
	if got := titles(t, f, f.home, mon); !eq(got, []string{"Pasta"}) {
		t.Fatalf("clear touched monday: %v", got)
	}

	for i := 0; i < MaxAnytime; i++ {
		if _, err := f.s.Add(ctx, f.home, Anytime, f.soup, 1, -1); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.s.Add(ctx, f.home, Anytime, f.soup, 1, -1); !errors.Is(err, ErrAnytimeFull) {
		t.Errorf("full: %v", err)
	}
}
