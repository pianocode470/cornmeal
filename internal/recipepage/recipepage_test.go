package recipepage_test

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/pianocode470/cornmeal/internal/pdftext"
	"github.com/pianocode470/cornmeal/internal/recipepage"
)

const page = `RECIPE FOR IMPORT
Title: Lentil Soup
with Yogurt
Serves: 4
Source: https://www.example.com/lentil-
soup
Ingredients
- 2 cups red lentils, rinsed
in cold water
- 1 1/2 cups all-
purpose flour
- For the topping:
- 1/2 cup yogurt
Instructions
1. Heat the oven to
350. Then rinse the lentils for
2 minutes.
2. Simmer.
END OF RECIPE`

func parse(text string) (recipepage.Recipe, error) {
	var pages [][]string
	for _, p := range strings.Split(text, "\f") {
		pages = append(pages, strings.Split(p, "\n"))
	}
	return recipepage.Parse(pages)
}

func TestParse(t *testing.T) {
	want := recipepage.Recipe{
		Title: "Lentil Soup with Yogurt", Servings: "4", SourceURL: "https://www.example.com/lentil-soup",
		Ingredients: []string{"2 cups red lentils, rinsed in cold water", "1 1/2 cups all-purpose flour", "For the topping:", "1/2 cup yogurt"},
		Steps:       []string{"Heat the oven to 350. Then rinse the lentils for 2 minutes.", "Simmer."},
	}
	r := strings.NewReplacer
	for name, text := range map[string]string{
		"as asked":       page,
		"markdown":       r("RECIPE FOR IMPORT", "# RECIPE FOR IMPORT", "Title:", "**Title:**", "Ingredients", "**Ingredients:**", "Instructions", "## Instructions", "END OF RECIPE", "**END OF RECIPE**").Replace(page),
		"dots":           r("\n- ", "\n• ").Replace(page),
		"chat around it": "Here is your recipe!\n" + page + "\nLet me know if you need anything else.",
		"page numbers":   r("\nInstructions", "\n1\fInstructions", "\n2. Simmer", "\nPage 2 of 3\f2. Simmer").Replace(page) + "\n3",
		"extra details":  r("\nSource", "\nPrep time: 10 minutes\nSource").Replace(page),
	} {
		got, err := parse(text)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v\n got %q\nwant %q", name, err, got, want)
		}
	}
}

func TestNumbersMayStartOver(t *testing.T) {
	got, err := parse("RECIPE FOR IMPORT\nTitle: Pie\nIngredients\n- 1 egg\nInstructions\n1. Mix.\n2. Rest.\nFor the filling:\n1. Whisk.\n2. Pour.\nEND OF RECIPE")
	want := []string{"Mix.", "Rest.", "For the filling: Whisk.", "Pour."}
	if err != nil || !reflect.DeepEqual(got.Steps, want) {
		t.Fatalf("%v %q", err, got.Steps)
	}
}

// A page that could give a wrong recipe is refused, and says why.
func TestProblems(t *testing.T) {
	r := func(old, new string) string { return strings.Replace(page, old, new, 1) }
	for want, text := range map[string]string{
		"END OF RECIPE":             r("END OF RECIPE", ""),
		`no "Title:"`:               r("Title: Lentil Soup\nwith Yogurt\n", ""),
		`no "Ingredients"`:          r("Ingredients", "What you need"),
		`no "Instructions"`:         r("Instructions", "Cooking it"),
		"dash":                      strings.ReplaceAll(page, "\n- ", "\n"),
		"numbered":                  r("1. Heat", "Heat"),
		"step 2 is missing":         r("\n2. Simmer.", "\n3. Simmer."),
		"like 1/2":                  r("1/2 cup yogurt", "■ cup yogurt"),
		"write them like 1/2":       r("- 1/2 cup yogurt", "• • cup yogurt"),
		"more than one recipe":      page + "\f" + page,
		"step 2 is missing.":        strings.Replace(r("\n2. Simmer.", "\n3. Simmer."), "2 minutes.", "2 minutes", 1),
		"far too long":              r("Simmer.", strings.Repeat("Simmer ", 600)),
		"one of its ingredients is": r("- 1/2 cup yogurt", "- "),
	} {
		_, err := parse(text)
		var p recipepage.Problem
		if !errors.As(err, &p) || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
}

func TestIs(t *testing.T) {
	for text, want := range map[string]bool{
		page: true,
		strings.Replace(page, "RECIPE FOR IMPORT\n", "", 1): true,
		"Lentil Soup\nIngredients\n1 egg\nDirections\nMix.": false,
		"The end of recipe writing\nEnd of recipe":          false,
	} {
		if got := recipepage.Is([][]string{strings.Split(text, "\n")}); got != want {
			t.Errorf("%.40q: %v", text, got)
		}
	}
}

func TestUnsafeSourceIsDropped(t *testing.T) {
	for _, src := range []string{"javascript:alert(1)", "Grandma's box", "https://user:pw@example.com/"} {
		got, err := parse(strings.Replace(page, "https://www.example.com/lentil-\nsoup", src, 1))
		if err != nil || got.SourceURL != "" {
			t.Errorf("%s: %q %v", src, got.SourceURL, err)
		}
	}
}

// The same two-page recipe, made with tools that AIs use to write PDFs.
func TestRealPDFs(t *testing.T) {
	var want struct {
		T    string
		I, S []string
	}
	b, err := os.ReadFile("testdata/want.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"reportlab", "reportlab-dots", "pdfkit-justified", "browser-header", "word"} {
		got, err := recipepage.Parse(read(t, name))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got.Title != want.T || got.Servings != "6 to 8" || !strings.HasSuffix(got.SourceURL, "-lemon-and-gravy") {
			t.Errorf("%s: %q, %q, %q", name, got.Title, got.Servings, got.SourceURL)
		}
		if !reflect.DeepEqual(got.Ingredients, want.I) {
			t.Errorf("%s: ingredients %q", name, got.Ingredients)
		}
		if !reflect.DeepEqual(got.Steps, want.S) {
			t.Errorf("%s: steps %q", name, got.Steps)
		}
	}
	// Here a font without ⅓ drew a box, using a letter of a picture font.
	if _, err := recipepage.Parse(read(t, "lost-fraction")); err == nil || !strings.Contains(err.Error(), "1/2") {
		t.Errorf("lost fraction: %v", err)
	}
}

func read(t *testing.T, name string) [][]string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name + ".pdf")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := pdftext.Read(b)
	if err != nil {
		t.Fatal(err)
	}
	return doc.Pages
}
