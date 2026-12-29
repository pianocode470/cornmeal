package grocery

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/pianocode470/cornmeal/internal/db"
)

func texts(items []Item) map[string]Item {
	out := map[string]Item{}
	for _, it := range items {
		out[it.Text] = it
	}
	return out
}

func TestCombine(t *testing.T) {
	items := Combine([]Source{
		{Recipe: "Pancakes", Line: "1 cup milk", Scale: 1},
		{Recipe: "Pancakes", Line: "2 eggs", Scale: 2},
		{Recipe: "Pancakes", Line: "1 tbsp butter, melted", Scale: 1},
		{Recipe: "Soup", Line: "2 tbsp milk", Scale: 1},
		{Recipe: "Soup", Line: "1 onion, diced", Scale: 1},
		{Recipe: "Soup", Line: "Onions (2), sliced", Scale: 1},
		{Recipe: "Soup", Line: "1 egg", Scale: 1},
		{Recipe: "Soup", Line: "200 ml milk", Scale: 1},
		{Recipe: "Soup", Line: "Salt, to taste", Scale: 1},
		{Recipe: "Pasta", Line: "Salt and pepper", Scale: 1},
		{Recipe: "Pasta", Line: "2-3 cloves garlic", Scale: 1},
		{Recipe: "Pasta", Line: "1 clove garlic", Scale: 1},
		{Recipe: "Pasta", Line: "500 g spaghetti", Scale: 3},
		{Recipe: "Pasta", Line: "1 (14-oz) can crushed tomatoes", Scale: 2},
		{Recipe: "Pasta", Line: "12 oz ground beef", Scale: 2},
	})
	got := texts(items)
	want := map[string][]string{
		"1 carton milk":           {"Pancakes", "Soup"},
		"1 carton eggs":           {"Pancakes", "Soup"},
		"1 pack butter":           {"Pancakes"},
		"1 onion, plus more":      {"Soup"},
		"1 container salt":        {"Soup"},
		"salt and pepper":         {"Pasta"},
		"4 garlic cloves":         {"Pasta"},
		"1.5 kg spaghetti":        {"Pasta"},
		"2 cans crushed tomatoes": {"Pasta"},
		"1½ lb ground beef":       {"Pasta"},
	}
	for text, recipes := range want {
		it, ok := got[text]
		if !ok {
			t.Errorf("missing %q", text)
			continue
		}
		if !reflect.DeepEqual(it.Recipes, recipes) {
			t.Errorf("%q recipes = %v, want %v", text, it.Recipes, recipes)
		}
	}
	// "Onions (2), sliced" has no leading amount; it still joins the onion.
	if len(items) != len(want) {
		for _, it := range items {
			t.Logf("%s | %s | %v", it.Section, it.Text, it.Recipes)
		}
		t.Fatalf("%d items, want %d", len(items), len(want))
	}
	// Sections come in store order.
	last := -1
	for _, it := range items {
		i := indexOf(Sections, it.Section)
		if i < last {
			t.Fatalf("%q (%s) is out of section order", it.Text, it.Section)
		}
		last = i
	}
}

func indexOf(list []string, s string) int {
	for i, x := range list {
		if x == s {
			return i
		}
	}
	return -1
}

// TestWhatToBuy checks single lines: what to pick up, what the recipe
// needs of it, and where it is in the store.
func TestWhatToBuy(t *testing.T) {
	for _, tc := range []struct{ line, text, need, section string }{
		// Whole things and store-sized amounts stay as they are.
		{"4 garlic cloves, minced (1 1/2 Tbsp)", "4 garlic cloves", "", "Produce"},
		{"1 small yellow onion, chopped (1 cup)", "1 small yellow onion", "", "Produce"},
		{"1 small habanero or scotch bonnet pepper, trimmed", "1 small habanero or scotch bonnet pepper", "", "Produce"},
		{"1 1/2 lbs chicken breasts, diced", "1½ lb chicken breasts", "", "Meat & fish"},
		{"1 lb minced beef", "1 lb minced beef", "", "Meat & fish"},
		{"2 cans chopped tomatoes", "2 cans chopped tomatoes", "", "Pantry"},
		{"2 (8 ounce) containers plain yogurt", "2 containers plain yogurt", "", "Dairy & eggs"},
		// Measured amounts become a package.
		{"1/2 tsp fennel seeds, crushed", "1 jar fennel seeds", "½ tsp", "Spices & herbs"},
		{"1/2 tsp freshly ground black pepper", "1 jar black pepper", "½ tsp", "Spices & herbs"},
		{"2 Tbsp olive oil", "1 bottle olive oil", "2 tbsp", "Pantry"},
		{"16 oz bread flour, 454 grams", "1 bag bread flour", "1 lb", "Pantry"},
		{"2.5 oz melted butter", "1 pack butter", "2½ oz", "Dairy & eggs"},
		{"2 eggs", "1 carton eggs", "2 eggs", "Dairy & eggs"},
		{"1 chicken bouillon cube", "1 jar chicken bouillon cubes", "1 cube", "Pantry"},
		{"Cayenne pepper, to taste", "1 jar cayenne pepper", "a little", "Spices & herbs"},
		{"pinch salt", "1 container salt", "1 pinch", "Spices & herbs"},
		{"3/4 cup drained canned diced tomatoes or diced fresh tomatoes", "1 can diced tomatoes", "¾ cup", "Pantry"},
		{"2 Tbsp chopped cilantro", "1 bunch cilantro", "2 tbsp", "Produce"},
		{"3 sprigs thyme", "1 bunch thyme", "3 sprigs", "Produce"},
		{"1 Tbsp peeled and minced fresh ginger", "1 piece fresh ginger", "1 tbsp", "Produce"},
		// More than one package.
		{"10 cups milk", "2 cartons milk", "2½ quarts", "Dairy & eggs"},
		{"14 eggs", "2 cartons eggs", "14 eggs", "Dairy & eggs"},
		// Two amounts in one line.
		{"2 tablespoons plus 1 teaspoon Jamaican curry powder", "1 jar Jamaican curry powder", "2⅓ tbsp", "Spices & herbs"},
		{"1 cup (2 sticks) unsalted butter", "1 pack unsalted butter", "1 cup", "Dairy & eggs"},
		{"3 cups/400g flour", "1 bag all-purpose flour", "3 cups", "Pantry"},
		// No usual package: just the name.
		{"1 cup chopped onion", "onion", "1 cup", "Produce"},
		{"1 cup eggplant, cubed", "eggplant", "1 cup", "Produce"},
		{"Roti or steamed rice, for serving", "roti or steamed rice", "", "Pantry"},
		{"Salt and pepper to taste", "salt and pepper", "", "Spices & herbs"},
	} {
		items := Combine([]Source{{Recipe: "R", Line: tc.line, Scale: 1}})
		if len(items) != 1 {
			t.Errorf("%q: %+v", tc.line, items)
			continue
		}
		if it := items[0]; it.Text != tc.text || it.Need != tc.need || it.Section != tc.section {
			t.Errorf("%q = %q, need %q, in %s; want %q, need %q, in %s", tc.line, it.Text, it.Need, it.Section, tc.text, tc.need, tc.section)
		}
	}
	for _, line := range []string{"2 cups water", `water to cover by 1/2"`} {
		if items := Combine([]Source{{Recipe: "R", Line: line}}); len(items) != 0 {
			t.Errorf("%q is something to buy: %+v", line, items)
		}
	}
}

func TestNeedAddsUp(t *testing.T) {
	items := Combine([]Source{
		{Recipe: "Curry", Line: "4 garlic cloves", Scale: 1},
		{Recipe: "Stew", Line: "2 cloves garlic", Scale: 1},
		{Recipe: "Curry", Line: "1 cup milk", Scale: 2},
		{Recipe: "Stew", Line: "200 ml milk", Scale: 1},
		{Recipe: "Curry", Line: "1 tsp salt", Scale: 2},
		{Recipe: "Stew", Line: "Salt", Scale: 1},
	})
	got := texts(items)
	for text, need := range map[string]string{
		"6 garlic cloves": "", "1 carton milk": "about 3 cups", "1 container salt": "2 tsp, plus more",
	} {
		if it, ok := got[text]; !ok || it.Need != need || len(it.Recipes) != 2 {
			t.Errorf("%q: %+v, want need %q", text, it, need)
		}
	}
	if len(items) != 3 {
		t.Errorf("%d items: %+v", len(items), items)
	}
}

// TestNeedInOneUnit adds up amounts recipes wrote in different units.
func TestNeedInOneUnit(t *testing.T) {
	for want, lines := range map[string][]string{
		"about 1½ cups":    {"10.5 oz whole milk, 298 grams", "3 Tablespoons whole milk"},
		"about 3½ oz":      {"2.5 oz melted butter", "2 Tablespoons butter melted"},
		"about 2½ oz":      {"1 ½ oz sugar", "2 Tablespoons sugar"},
		"about 16½ oz":     {"16 oz bread flour", "2 Tablespoons bread flour"},
		"about 2 tsp":      {"2 teaspoons salt", "pinch salt"},
		"about 6½ oz":      {"1 stick butter", "2.5 oz butter"},
		"about 310 g":      {"300 g Greek yogurt", "10 ml Greek yogurt"},
		"1 cube":           {"1 chicken bouillon cube"},
		"2 leaves":         {"2 bay leaves"},
		"6 berries":        {"6 allspice berries"},
		"7 oz + 1 cup":     {"7 oz raisins", "1 cup raisins"}, // no honest conversion
		"3 sprigs + 1 tsp": {"3 sprigs thyme", "1 tsp thyme"},
	} {
		var sources []Source
		for _, l := range lines {
			sources = append(sources, Source{Recipe: "R", Line: l, Scale: 1})
		}
		if items := Combine(sources); len(items) != 1 || items[0].Need != want {
			t.Errorf("%q: %+v, want need %q", lines, items, want)
		}
	}
}

func TestKey(t *testing.T) {
	same := [][]string{
		{"Onions", "onion"},
		{"Bay leaves", "bay leaf"},
		{"tomatoes", "Tomato"},
		{"Crème fraîche", "creme fraiche"},
		{"berries", "berry"},
	}
	for _, s := range same {
		if Key(s[0]) != Key(s[1]) {
			t.Errorf("Key(%q)=%q, Key(%q)=%q", s[0], Key(s[0]), s[1], Key(s[1]))
		}
	}
	if Key("glass") != "glass" || Key("asparagus") != "asparagus" {
		t.Errorf("words ending in s: %q %q", Key("glass"), Key("asparagus"))
	}
}

func TestSection(t *testing.T) {
	for name, want := range map[string]string{
		"crushed tomatoes": "Pantry", "tomatoes": "Produce", "ground cumin": "Spices & herbs",
		"ground beef": "Meat & fish", "eggplant": "Produce", "eggs": "Dairy & eggs",
		"red pepper flakes": "Spices & herbs", "red bell pepper": "Produce", "olive oil": "Pantry",
		"chicken stock": "Pantry", "corn tortillas": "Bakery", "sourdough bread": "Bakery",
		"fennel seeds, crushed": "Spices & herbs", "fennel": "Produce", "ground mustard": "Spices & herbs",
		"ground cloves": "Spices & herbs", "garlic cloves": "Produce", "garlic powder": "Spices & herbs",
		"freshly ground black pepper": "Spices & herbs", "chicken bouillon cube": "Pantry",
		"garlic": "Produce", "dish soap": "Other",
	} {
		if got := Section(Key(name)); got != want {
			t.Errorf("Section(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestLabelsAreNotBought(t *testing.T) {
	got := Combine([]Source{{Recipe: "Curry", Line: "Spice blend:"}, {Recipe: "Curry", Line: "1 tsp cumin"}})
	if len(got) != 1 || got[0].Key != "cumin" {
		t.Fatalf("got %+v", got)
	}
}

func TestChecks(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	var home, other int64
	for _, h := range []*int64{&home, &other} {
		res, err := d.Exec(`INSERT INTO households (name, password_hash, created_at) VALUES ('x', 'x', 'now')`)
		if err != nil {
			t.Fatal(err)
		}
		*h, _ = res.LastInsertId()
	}
	c := NewChecks(d.DB)
	list := PlanList("2026-12-14")
	if err := c.Set(ctx, home, list, "milk", true); err != nil {
		t.Fatal(err)
	}
	c.Set(ctx, home, list, "milk", true) // twice is fine
	items := []Item{{Key: "milk"}, {Key: "egg"}}
	c.Mark(ctx, home, list, items)
	if !items[0].Checked || items[1].Checked {
		t.Fatalf("marked %+v", items)
	}
	// Another household and another list don't see the tick.
	for _, tc := range []struct {
		h    int64
		list string
	}{{other, list}, {home, RecipeList(3)}} {
		items := []Item{{Key: "milk"}}
		c.Mark(ctx, tc.h, tc.list, items)
		if items[0].Checked {
			t.Fatalf("tick leaked to %d %s", tc.h, tc.list)
		}
	}
	if err := c.Clear(ctx, other, list); err != nil {
		t.Fatal(err)
	}
	c.Mark(ctx, home, list, items)
	if !items[0].Checked {
		t.Fatal("another household cleared our ticks")
	}
	c.Set(ctx, home, list, "milk", false)
	c.Mark(ctx, home, list, items)
	if items[0].Checked {
		t.Fatal("untick didn't stick")
	}
	for _, bad := range [][2]string{{"plan:x", "milk"}, {"recipe:0", "milk"}, {"other", "milk"}, {list, ""}} {
		if err := c.Set(ctx, home, bad[0], bad[1], true); !errors.Is(err, ErrBadList) {
			t.Errorf("Set(%q, %q): %v", bad[0], bad[1], err)
		}
	}
}
