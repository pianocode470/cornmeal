package quantity

import (
	"math"
	"strings"
)

// unit describes one way of writing a unit.
type unit struct {
	canonical string
	// singular and plural are set for whole words ("cup", "cups") so a
	// scaled line can switch between them; abbreviations leave them empty.
	singular, plural string
	metric           bool
}

// Units that can be converted into each other, with their size in the
// family's smallest unit. Units missing here (cloves, cans, pinches) are
// only ever added to the same unit.
var families = map[string]struct {
	family string
	size   float64
}{
	"tsp": {"us-volume", 1}, "tbsp": {"us-volume", 3}, "cup": {"us-volume", 48},
	"pint": {"us-volume", 96}, "quart": {"us-volume", 192}, "gallon": {"us-volume", 768},
	"ml": {"metric-volume", 1}, "cl": {"metric-volume", 10}, "dl": {"metric-volume", 100}, "l": {"metric-volume", 1000},
	"g": {"metric-weight", 1}, "kg": {"metric-weight", 1000},
	"oz": {"us-weight", 1}, "lb": {"us-weight", 16},
}

var units = map[string]unit{}

// Case-sensitive spellings: in recipes "T" is a tablespoon and "t" a
// teaspoon.
var caseSensitive = map[string]string{"T": "tbsp", "Tbsp": "tbsp", "Tbs": "tbsp", "t": "tsp"}

func init() {
	words := func(canonical, singular, plural string, metric bool) {
		u := unit{canonical: canonical, singular: singular, plural: plural, metric: metric}
		units[singular] = u
		units[plural] = u
	}
	abbr := func(canonical string, metric bool, spellings ...string) {
		for _, s := range spellings {
			units[s] = unit{canonical: canonical, metric: metric}
		}
	}
	words("tsp", "teaspoon", "teaspoons", false)
	words("tbsp", "tablespoon", "tablespoons", false)
	words("cup", "cup", "cups", false)
	words("pint", "pint", "pints", false)
	words("quart", "quart", "quarts", false)
	words("gallon", "gallon", "gallons", false)
	words("ml", "milliliter", "milliliters", true)
	words("ml", "millilitre", "millilitres", true)
	words("l", "liter", "liters", true)
	words("l", "litre", "litres", true)
	words("g", "gram", "grams", true)
	words("kg", "kilogram", "kilograms", true)
	words("kg", "kilo", "kilos", true)
	words("oz", "ounce", "ounces", false)
	words("lb", "pound", "pounds", false)
	abbr("tsp", false, "tsp", "tsps", "tspn")
	abbr("tbsp", false, "tbsp", "tbsps", "tbs", "tbl", "tblsp")
	abbr("cup", false, "c")
	abbr("pint", false, "pt", "pts")
	abbr("quart", false, "qt", "qts")
	abbr("gallon", false, "gal")
	abbr("ml", true, "ml", "mls")
	abbr("cl", true, "cl")
	abbr("dl", true, "dl")
	abbr("l", true, "l")
	abbr("g", true, "g", "gr", "grs")
	abbr("kg", true, "kg", "kgs")
	abbr("oz", false, "oz")
	abbr("lb", false, "lb", "lbs")
	for _, c := range []struct{ one, many string }{
		{"clove", "cloves"}, {"can", "cans"}, {"tin", "tins"}, {"jar", "jars"},
		{"package", "packages"}, {"packet", "packets"}, {"bunch", "bunches"},
		{"pinch", "pinches"}, {"dash", "dashes"}, {"slice", "slices"},
		{"stick", "sticks"}, {"sprig", "sprigs"}, {"head", "heads"},
		{"handful", "handfuls"}, {"bag", "bags"}, {"bottle", "bottles"},
		{"sheet", "sheets"}, {"stalk", "stalks"}, {"knob", "knobs"},
		{"container", "containers"}, {"carton", "cartons"}, {"tub", "tubs"}, {"box", "boxes"},
	} {
		words(c.one, c.one, c.many, false)
	}
	abbr("package", false, "pkg", "pkgs", "pack", "packs")
}

func unitFor(word string) (unit, bool) {
	if word == "" {
		return unit{}, false
	}
	if c, ok := caseSensitive[word]; ok {
		u := units[c]
		u.singular, u.plural = "", ""
		return u, true
	}
	u, ok := units[strings.ToLower(word)]
	return u, ok
}

// Family returns a unit's family ("us-volume") and its size in the
// family's smallest unit, so amounts in teaspoons and cups can be added.
// ok is false for units that only add to themselves, like cloves.
func Family(unit string) (family string, size float64, ok bool) {
	f, ok := families[unit]
	return f.family, f.size, ok
}

// BestUnit picks the unit to show an amount of a family in, given in the
// family's smallest unit: 96 tsp is 2 cups, 1500 g is 1.5 kg.
func BestUnit(family string, base float64) (string, float64) {
	pick := func(steps ...string) (string, float64) {
		for _, u := range steps {
			size := families[u].size
			if base >= size*minShown[u] && (u == steps[len(steps)-1] || readable(u, base/size)) {
				return u, base / size
			}
		}
		u := steps[len(steps)-1]
		return u, base / families[u].size
	}
	switch family {
	case "us-volume":
		return pick("gallon", "quart", "cup", "tbsp", "tsp")
	case "metric-volume":
		return pick("l", "ml")
	case "metric-weight":
		return pick("kg", "g")
	case "us-weight":
		return pick("lb", "oz")
	}
	return "", base
}

// readable reports whether an amount reads well as a fraction or a
// whole number: 9 tbsp is better than 0.56 cup. Metric units always do.
func readable(unit string, v float64) bool {
	if units[unit].metric {
		return true
	}
	for _, d := range []float64{8, 3} {
		if x := v * d; math.Abs(x-math.Round(x)) < 0.02 {
			return true
		}
	}
	return false
}

// minShown is the smallest amount of each unit worth showing it in; below
// it the next smaller unit reads better (¼ cup, but 2 tbsp not ⅛ cup).
var minShown = map[string]float64{
	"gallon": 2, "quart": 2, "cup": 0.25, "tbsp": 1, "tsp": 0,
	"l": 1, "ml": 0, "kg": 1, "g": 0, "lb": 1, "oz": 0,
}

// unitNames are how canonical units are written in a grocery list.
var unitNames = map[string][2]string{
	"cup": {"cup", "cups"}, "pint": {"pint", "pints"}, "quart": {"quart", "quarts"},
	"gallon": {"gallon", "gallons"}, "l": {"L", "L"},
}

// Phrase writes an amount, unit and name as one grocery line:
// "2 cups flour", "3 onions", "1.5 kg potatoes".
func Phrase(amount float64, unit, name string) string {
	if unit == "" {
		name = inflect(name, amount > 1)
	}
	return AmountText(amount, unit) + " " + name
}

// AmountText writes an amount with its unit: "2 cups", "1.5 kg", "3".
func AmountText(amount float64, unit string) string {
	u, known := units[unit]
	n := Format(amount, known && u.metric)
	if unit == "" {
		return n
	}
	word := unit
	if names, ok := unitNames[unit]; ok {
		word = names[0]
		if amount > 1 {
			word = names[1]
		}
	} else if known && u.singular != "" && amount > 1 {
		word = u.plural
	}
	return n + " " + word
}
