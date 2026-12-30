package recipeparse

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/pianocode470/cornmeal/internal/pdftext"
)

var tikka = Recipe{
	Title:     "Weeknight Chicken Tikka Masala",
	Servings:  "4",
	SourceURL: "https://example.com/tikka-masala",
	Ingredients: []string{
		"1½ lb boneless chicken thighs, cut into 1-inch pieces",
		"1 cup plain whole-milk yogurt",
		"2 tbsp garam masala, divided",
		"1 (14-oz) can crushed tomatoes",
		"½ cup heavy cream",
		"Salt, to taste",
	},
	Steps: []string{
		"Toss the chicken with the yogurt and 1 tbsp garam masala. Marinate 15 minutes.",
		"Broil the chicken until charred in spots, about 8 minutes.",
		"Simmer the tomatoes with the remaining garam masala for 10 minutes, then stir in the cream.",
		"Add the chicken and simmer 5 minutes more. Season with salt and serve with rice.",
	},
}

// The real PDFs from internal/pdftext, end to end: both must give the
// same recipe even though one wraps ingredients in a narrow column and the
// other has the reader's stray-letter quirk.
func TestPDFs(t *testing.T) {
	for _, name := range []string{"chromium-print.pdf", "libreoffice.pdf"} {
		t.Run(name, func(t *testing.T) {
			b, err := os.ReadFile("../pdftext/testdata/" + name)
			if err != nil {
				t.Fatal(err)
			}
			doc, err := pdftext.Read(b)
			if err != nil {
				t.Fatal(err)
			}
			got, err := Parse(doc.Lines(), Hints{Headline: doc.Headline, PageURL: doc.PageURL})
			if err != nil {
				t.Fatalf("Parse: %v\n%s", err, doc.Text())
			}
			if !reflect.DeepEqual(got, tikka) {
				t.Fatalf("got  %#v\nwant %#v", got, tikka)
			}
		})
	}
}

func parse(t *testing.T, text string) Recipe {
	t.Helper()
	r, err := Parse(strings.Split(strings.TrimSpace(text), "\n"), Hints{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return r
}

func TestUnnumberedStepsAndOtherHeadings(t *testing.T) {
	r := parse(t, `
Printed from Some Blog
Easy Pancakes
Makes 8 pancakes · Total 20 min
What you'll need:
1 cup flour
2 tsp baking powder
1 egg
Directions:
Whisk everything together.
Cook on a hot griddle.
Notes
Freezes well.`)
	if r.Title != "Easy Pancakes" || r.Servings != "8" {
		t.Fatalf("title %q servings %q", r.Title, r.Servings)
	}
	if len(r.Ingredients) != 3 || len(r.Steps) != 2 || r.Steps[1] != "Cook on a hot griddle." {
		t.Fatalf("got %q / %q", r.Ingredients, r.Steps)
	}
}

func TestSubheadingsAndRangeServings(t *testing.T) {
	r := parse(t, `
Lasagna
Serves 6 to 8
Ingredients
For the sauce:
2 cans tomatoes
pinch of salt
For the filling:
1 lb ricotta
Method
Step 1: Make the sauce.
Step 2: Layer and bake.`)
	want := []string{"For the sauce:", "2 cans tomatoes", "pinch of salt", "For the filling:", "1 lb ricotta"}
	if !reflect.DeepEqual(r.Ingredients, want) || r.Servings != "6 to 8" {
		t.Fatalf("got %q servings %q", r.Ingredients, r.Servings)
	}
	if !reflect.DeepEqual(r.Steps, []string{"Make the sauce.", "Layer and bake."}) {
		t.Fatalf("steps %q", r.Steps)
	}
}

func TestNotARecipe(t *testing.T) {
	for name, text := range map[string]string{
		"no headings":       "Dear John,\nThanks for dinner.\nSee you soon.",
		"no steps heading":  "Soup\nIngredients\n1 onion",
		"steps before list": "Soup\nInstructions\nCook it.\nIngredients\n1 onion",
		"empty sections":    "Soup\nIngredients\nInstructions\n",
		"no title":          "Ingredients\n1 onion\nInstructions\nCook it.",
	} {
		if _, err := Parse(strings.Split(text, "\n"), Hints{}); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: err = %v, want ErrNotFound", name, err)
		}
	}
}

func TestLongLinesAreCapped(t *testing.T) {
	long := strings.Repeat("x", 5000)
	r := parse(t, "Title\nIngredients\n1 "+long+"\nInstructions\n1. "+long)
	if len(r.Ingredients[0]) > maxLine || len(r.Steps[0]) > maxLine {
		t.Fatal("lines not capped")
	}
}

// Pages printed by Chrome with "Save as PDF", laid out like three popular
// recipe sites (testdata/print-*.html, with recipes made up for the tests).
// Each has the date, title, address and page number Chrome prints around
// the page, and letters from web fonts.
func TestPrintedWebPages(t *testing.T) {
	want := map[string]Recipe{
		// "Step 1" on a line of its own, and a list without bullets.
		"print-stepheads.pdf": {
			Title: "Lemon Oat Pancakes", Servings: "4",
			SourceURL:   "https://example.com/recipe/101/lemon-oat-pancakes/?print=",
			Ingredients: []string{"1 cup rolled oats", "2 large eggs", "½ cup buttermilk", "1 teaspoon lemon zest"},
			Steps: []string{
				"Grind the oats in a blender until they look like coarse flour.",
				"Whisk the eggs, buttermilk and lemon zest in a bowl, then stir in the ground oats and let the batter rest until it thickens, about 5 minutes.",
				"Cook spoonfuls on a lightly oiled griddle over medium heat until the edges look dry, then flip and cook 2 minutes more. Repeat with the rest of the batter.",
			},
		},
		// A narrow column, step numbers without a dot, and a video box that
		// repeats on every page.
		"print-sidebar.pdf": {
			Title: "Coconut Lentil Stew", Servings: "6",
			SourceURL: "https://example.com/coconut-lentil-stew-101",
			Ingredients: []string{
				"1 tablespoon fresh thyme leaves (from about 10 sprigs)", "1 small red onion, coarsely chopped",
				"2 tablespoons plus 1 teaspoon curry powder, such as Sample Brand, divided",
				"1/2 teaspoon ground white pepper", "2 cups red lentils", "1 (13-ounce) can coconut milk", "4 cups water",
				"2 medium carrots, peeled and diced", "1 cup frozen peas", "3 cloves garlic, minced",
				"2 tablespoons vegetable oil", "1 tablespoon tomato paste", "Kosher salt", "Flatbread or steamed rice, for serving",
			},
			Steps: []string{
				"Heat the oil in a large pot over medium heat. Add the onion and garlic and cook, stirring often, until soft, about 6 minutes.",
				"Stir in the curry powder, thyme, white pepper and tomato paste. Cook until fragrant, about 1 minute.",
				"Add the lentils, carrots, coconut milk and 4 cups water. Bring to a boil, then simmer until the lentils fall apart, 30 to 35 minutes.",
				"Stir in the peas and season with salt. Serve with flatbread or rice.",
			},
		},
		// Parts with their own lists and step numbers, over two pages.
		"print-groups.pdf": {
			Title: "Cardamom Date Buns", Servings: "12",
			SourceURL: "https://example.com/cardamom-date-buns/",
			Ingredients: []string{
				"For the Dates:", "7 oz dates, 198 grams or about 1 1/2 cups", `water to cover by 1/2"`,
				"For the Dough:", "10 oz whole milk, 284 grams or 1 1/4 cups", "16 oz bread flour, 454 grams or about 3 1/2 cups",
				"1 ½ teaspoons yeast, 7 grams (for a faster first rise, you may use a little more, up to 2 or even 2 1/2 teaspoons)",
				"1 teaspoon ground cardamom", "pinch salt",
				"To Shape and Bake:", "2 Tablespoons butter melted",
			},
			Steps: []string{
				"For the Dates: Cover the dates with hot water in a heat-proof bowl and let them sit until soft, 10 to 15 minutes, then drain well.",
				"Mash the dates with a fork until spreadable.",
				"For the Dough: Warm the milk until steaming, then let it cool until it is just warm to the touch.",
				"Mix in the flour, yeast, cardamom and salt, and knead until smooth and springy, about 10 minutes.",
				"Cover and let rise until doubled, about 2 hours. Every kitchen is different, so go by the size of the dough and not by the clock.",
				"To Shape and Bake: Roll the dough into a rectangle, spread with the dates, roll it up and cut into 12 buns.",
				"Let rise 45 minutes. Brush with butter and bake at 375F until golden, about 25 minutes.",
			},
		},
	}
	for name, want := range want {
		b, err := os.ReadFile("../pdftext/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		doc, err := pdftext.Read(b)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Parse(doc.Lines(), Hints{Headline: doc.Headline, PageURL: doc.PageURL})
		if err != nil {
			t.Fatalf("%s: %v\n%s", name, err, doc.Text())
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\ngot  %#v\nwant %#v", name, got, want)
		}
	}
}

func TestWrappedStepsWithoutNumbers(t *testing.T) {
	r := parse(t, `
Soup
Ingredients
1 onion
Directions
Chop the onion as finely as you can and put it
into a warm pan with butter.
Simmer.
2.5 cups of water go in next, a little at a time.`)
	want := []string{"Chop the onion as finely as you can and put it into a warm pan with butter.", "Simmer.",
		"2.5 cups of water go in next, a little at a time."}
	if !reflect.DeepEqual(r.Steps, want) {
		t.Fatalf("got %q", r.Steps)
	}
}

func TestSmallPrintAfterSteps(t *testing.T) {
	r, err := Parse([]string{"Stew", "Ingredients", "1 onion", "Instructions", "1. Chop.", "2. Simmer.",
		"Author: Sample Cook", "© 2026 Sample Kitchen", "https://other.example/ad", "https://example.com/stew/"},
		Hints{PageURL: "https://example.com/print/stew"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Chop.", "Simmer."}; !reflect.DeepEqual(r.Steps, want) || r.SourceURL != "https://example.com/stew/" {
		t.Fatalf("steps %q, source %q", r.Steps, r.SourceURL)
	}
}

func TestReviewCountIsNotAStepLabel(t *testing.T) {
	r := parse(t, "Curry\nIngredients\n1 onion\nInstructions\nREVIEWS (18)\n1 Chop the onion.\n2 Simmer.")
	if want := []string{"Chop the onion.", "Simmer."}; !reflect.DeepEqual(r.Steps, want) {
		t.Fatalf("steps %q", r.Steps)
	}
}

func TestGroupLabelsGetAColon(t *testing.T) {
	for text, want := range map[string][]string{
		"Spice blend\n• 1 tsp cumin\nCurry\n• 2 Tbsp oil\n• Salt": {"Spice blend:", "1 tsp cumin", "Curry:", "2 Tbsp oil", "Salt"},
		"For the sauce\n1 cup cream\nSalt\n2 eggs":                {"For the sauce:", "1 cup cream", "Salt", "2 eggs"},
	} {
		r := parse(t, "Dish\nIngredients\n"+text+"\nMethod\nCook it.")
		if !reflect.DeepEqual(r.Ingredients, want) {
			t.Errorf("got %q, want %q", r.Ingredients, want)
		}
	}
}

func TestSecondAmounts(t *testing.T) {
	for in, want := range map[string]string{
		"1.6599999666214 cups milk":                      "1⅔ cups milk",
		"165.99999 g sugar":                              "166 g sugar",
		"2 teaspoons salt 9 grams":                       "2 teaspoons salt, 9 grams",
		"10.5 oz whole milk 298 grams or 1 1/4 cups":     "10.5 oz whole milk, 298 grams or 1 1/4 cups",
		"1 ½ teaspoons yeast** 7 grams (or a bit more)":  "1 ½ teaspoons yeast, 7 grams (or a bit more)",
		"1 can 14 oz tomatoes":                           "1 can 14 oz tomatoes",
		"1 tsp cornstarch mixed with 2 tsp water":        "1 tsp cornstarch mixed with 2 tsp water",
		"2 tablespoons plus 1 teaspoon curry powder":     "2 tablespoons plus 1 teaspoon curry powder",
		"1 cup sugar or 200 grams":                       "1 cup sugar or 200 grams",
		"1 1/2 lbs chicken, diced into 1 1/4-inch cubes": "1 1/2 lbs chicken, diced into 1 1/4-inch cubes",
		"1 1/2 cups milk":                                "1 1/2 cups milk",
	} {
		if got := tidyIngredient(in); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// Whole web pages saved with Ctrl+P instead of the site's Print button, laid
// out like three popular recipe sites, with recipes made up for the tests.
func TestWholeWebPages(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       Recipe
	}{{
		// ½× 1× 2× buttons, "Original recipe (1X) yields", a stray bullet, a
		// sub-recipe named without an amount, and reviews after the steps.
		name: "magazine",
		text: `
Garlic Butter Sliders
Active Time: Total Time: Servings:
g
10 mins 35 mins 6
Ingredients
1/2X1X2X
Original recipe (1X) yields 6 servings
1 (12-ounce) package slider rolls
6 tablespoons butter, softened
•
1/8 teaspoon black pepper
Caramelized Onions
Directions
Step 1
Preheat oven to 350°F.
Step 2
Spread the butter over the rolls and bake 20 minutes.
Originally appeared in Sample Magazine, May 2024
Cook this recipe and more in the Sample app. Get the App
Reviews (2)
Check out our Community Guidelines about reviews.
So good!`,
		want: Recipe{
			Title: "Garlic Butter Sliders", Servings: "6",
			Ingredients: []string{"1 (12-ounce) package slider rolls", "6 tablespoons butter, softened", "1/8 teaspoon black pepper", "Caramelized Onions"},
			Steps:       []string{"Preheat oven to 350°F.", "Spread the butter over the rolls and bake 20 minutes."},
		},
	}, {
		// A title in capitals, prices after each ingredient, buttons and a
		// video between the list and the steps, and an email box after them.
		name: "budget",
		text: `
BEEF SLIDERS
PREP 10 mins COOK 25 mins SERVINGS 6
INGREDIENTS
nonstick cooking spray ($0.01)
12 slider rolls ($2.68)
½ onion (minced, (about ½ cup, 120g) $0.20)
½ tsp black pepper (freshly cracked, $0.08)
2 Tbsp mayonnaise (40g, $0.14*)
ADD TO GOOGLE FAVORITES
VIDEO
Watch how we make them.
INSTRUCTIONS
1 Gather the ingredients and preheat the oven to 350°F.
2 Bake for 12-15 minutes, until golden brown.
See how we calculate recipe costs here.
EMAIL ME THIS RECIPE
Get this sent to your inbox!
NOTES
Use any cheese.`,
		want: Recipe{
			Title: "Beef Sliders", Servings: "6",
			Ingredients: []string{"nonstick cooking spray", "12 slider rolls", "½ onion (minced, (about ½ cup, 120g))",
				"½ tsp black pepper (freshly cracked)", "2 Tbsp mayonnaise (40g)"},
			Steps: []string{"Gather the ingredients and preheat the oven to 350°F.", "Bake for 12-15 minutes, until golden brown."},
		},
	}, {
		// The story above the recipe has its own ingredient notes, and the
		// buttons share a line with the card's "Ingredients" heading.
		name: "blog",
		text: `
Veggie Egg Bites
Ingredients for Egg Bites:
Eggs – large eggs
Veggies – whatever is in the fridge.
How to make Egg Bites:
Mix: Whisk everything together.
Email This Recipe!
Equipment
Muffin Pan
Ingredients 0.5X1X2X?
12 large eggs
1 cup cottage cheese
Instructions
1. Preheat oven to 325 degrees F.
2. Bake for 23-28 minutes, until set.
Notes
Use a metal pan.`,
		want: Recipe{
			Title:       "Veggie Egg Bites",
			Ingredients: []string{"12 large eggs", "1 cup cottage cheese"},
			Steps:       []string{"Preheat oven to 325 degrees F.", "Bake for 23-28 minutes, until set."},
		},
	}} {
		if got := parse(t, tc.text); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s:\ngot  %#v\nwant %#v", tc.name, got, tc.want)
		}
	}
}

func TestStoryIngredientsAboveTheCard(t *testing.T) {
	r := parse(t, `
Tomato Soup
Ingredients
Tomatoes – ripe ones are best.
Instructions
Roast them first for more flavor.
Tomato Soup
Ingredients
2 lb tomatoes
1 onion
Instructions
1. Roast the tomatoes and onion.
2. Blend.`)
	if want := []string{"2 lb tomatoes", "1 onion"}; !reflect.DeepEqual(r.Ingredients, want) {
		t.Fatalf("ingredients %q", r.Ingredients)
	}
	if want := []string{"Roast the tomatoes and onion.", "Blend."}; !reflect.DeepEqual(r.Steps, want) {
		t.Fatalf("steps %q", r.Steps)
	}
}

func TestCapitalListKeepsItsLastLine(t *testing.T) {
	r := parse(t, "Stew\nIngredients\n2 CUPS BEANS\nSALT AND PEPPER\nMethod\nCook it.")
	if want := []string{"2 CUPS BEANS", "SALT AND PEPPER"}; !reflect.DeepEqual(r.Ingredients, want) {
		t.Fatalf("got %q", r.Ingredients)
	}
}

func TestOneScaleButtonOnTheHeading(t *testing.T) {
	r := parse(t, "Egg Bites\nIngredients 0.5X\n12 large eggs\n1X 2X ?\nInstructions\n1. Bake.")
	if want := []string{"12 large eggs"}; !reflect.DeepEqual(r.Ingredients, want) {
		t.Fatalf("got %q", r.Ingredients)
	}
}
