package grocery

import (
	"math"
	"strconv"
	"strings"

	"github.com/pianocode470/cornmeal/internal/quantity"
)

// Nobody can buy ½ tsp of fennel seeds. This file turns measured amounts
// into what a store sells ("1 jar fennel seeds"). The measured amount stays
// next to it, so people can check whether they have enough at home.

// pack is how a kind of ingredient is usually sold.
type pack struct {
	word string // "jar"; "" means there is no usual package
	// How much one holds, roughly. It only decides between one and two, and
	// is never shown. Zero g means a weight is already a fine thing to ask
	// for ("1 lb spaghetti"); zero count means whole ones are ("3 onions").
	ml, g, count float64
}

var (
	noPack = pack{}
	spice  = pack{word: "jar", ml: 60, g: 40, count: 20}
	bunch  = pack{word: "bunch", ml: 240, g: 60}
	bottle = pack{word: "bottle", ml: 300, g: 300}
	jar    = pack{word: "jar", ml: 400, g: 400}
	carton = pack{word: "carton", ml: 950, g: 950}
	tub    = pack{word: "tub", ml: 475, g: 450}
	basket = pack{word: "container", ml: 475}
	bag    = pack{word: "bag", ml: 475, g: 225}
	cheese = pack{word: "pack", ml: 475}
)

// packs is checked in order, so "peanut butter" is found before "butter".
// Entries match the start of any word in the name; "=salt" matches only
// the whole name.
var packs = []struct {
	pack  pack
	names []string
}{
	// Names that contain another entry's word but are something else.
	{noPack, []string{"butternut", "butter lettuce", "butter bean", "eggplant", "sugar snap", "vanilla bean", "pepper jack",
		"fresh lemon", "fresh lime", "fresh orange", "freshly squeezed", "zest", "salted", "salt pork"}},
	{pack{word: "bag", ml: 900}, []string{"frozen"}},
	{jar, []string{"pesto", "curry paste", "peanut butter", "almond butter", "nut butter", "salsa", "marinara", "pasta sauce",
		"spaghetti sauce", "applesauce", "jam", "jelly", "preserves", "tahini", "miso", "capers", "olives", "pickle", "relish", "ghee"}},
	{pack{word: "can", ml: 300}, []string{"cream of mushroom", "cream of chicken", "cream of celery"}},
	{pack{word: "can", ml: 400, g: 400}, []string{"coconut milk", "coconut cream", "condensed milk", "evaporated milk",
		"canned", "tomato sauce", "crushed tomato", "diced tomato", "tomato puree"}},
	{pack{word: "can", ml: 160, g: 170}, []string{"tomato paste"}},

	// Fresh herbs come in bunches, dried ones in jars. A bare name goes to
	// whichever recipes usually mean.
	{spice, []string{"dried basil", "dried oregano", "dried thyme", "dried rosemary", "dried parsley", "dried cilantro", "dried dill",
		"dried sage", "dried mint", "dried chive", "dried tarragon", "dried marjoram", "parsley flake", "ground coriander", "coriander seed"}},
	{bunch, []string{"fresh basil", "fresh oregano", "fresh thyme", "fresh rosemary", "fresh dill", "fresh sage", "fresh mint",
		"fresh tarragon", "fresh coriander", "basil leaves", "mint leaves", "thyme sprig", "rosemary sprig", "=mint", "cilantro", "parsley",
		"chive", "scallion", "green onion", "spring onion"}},
	{pack{word: "piece", ml: 60, g: 100}, []string{"fresh ginger", "ginger root"}},
	{spice, []string{"fennel seed", "cumin", "coriander", "turmeric", "paprika", "cayenne", "cinnamon", "nutmeg", "mace", "allspice",
		"cardamom", "ground clove", "whole clove", "=cloves", "=clove", "ground ginger", "ginger powder", "powdered ginger", "garam masala",
		"curry powder", "=curry", "chili powder", "chilli powder", "chile powder", "chili flake", "chilli flake", "pepper flake",
		"crushed red pepper", "black pepper", "white pepper", "ground pepper", "peppercorn", "=pepper", "lemon pepper", "garlic powder",
		"garlic salt", "onion powder", "onion salt", "celery salt", "celery seed", "mustard seed", "ground mustard", "dry mustard",
		"mustard powder", "sesame seed", "poppy seed", "caraway", "bay leaf", "bay leaves", "star anise", "anise seed", "saffron", "sumac",
		"seasoning", "spice", "oregano", "thyme", "rosemary", "basil", "sage", "tarragon", "marjoram", "=dill", "dill weed",
		"cream of tartar", "bouillon"}},
	{pack{word: "container", ml: 500, g: 700}, []string{"=salt", "kosher salt", "sea salt", "table salt", "fine salt"}},

	// Baking.
	{pack{word: "box", ml: 450, g: 450}, []string{"baking soda", "bicarbonate"}},
	{pack{word: "can", ml: 230, g: 230}, []string{"baking powder"}},
	{pack{word: "pack", ml: 33, g: 21}, []string{"yeast"}},
	{pack{word: "box", ml: 950, g: 450}, []string{"cornstarch", "corn starch"}},
	{pack{word: "container", ml: 500, g: 225}, []string{"cocoa"}},
	{pack{word: "bottle", ml: 60, g: 60}, []string{"extract", "=vanilla"}},
	{pack{word: "bag", ml: 4000, g: 2250}, []string{"flour"}},
	{pack{word: "bag", ml: 950, g: 900}, []string{"brown sugar", "powdered sugar", "confectioner", "icing sugar"}},
	{pack{word: "bag", ml: 2000, g: 1800}, []string{"sugar"}},
	{pack{word: "bag", ml: 950, g: 900}, []string{"cornmeal"}},
	{pack{word: "container", ml: 1900, g: 1190}, []string{"rolled oat", "quick oat", "old fashioned oat", "old-fashioned oat", "=oats"}},
	{pack{word: "container", ml: 700, g: 425}, []string{"breadcrumb", "bread crumb", "panko"}},
	{bag, []string{"chocolate chip"}},

	// Bottles, jars and cartons.
	{pack{word: "bottle", ml: 475, g: 475}, []string{"vinegar"}},
	{pack{word: "bottle", ml: 500, g: 460}, []string{"oil"}},
	{pack{word: "bottle", ml: 750, g: 750}, []string{"red wine", "white wine", "rice wine", "marsala", "sherry"}},
	{pack{word: "bottle", ml: 350, g: 450}, []string{"honey", "syrup", "molasses"}},
	{jar, []string{"mayo"}},
	{carton, []string{"broth", "stock"}},
	{bottle, []string{"sauce", "ketchup", "mustard", "sriracha", "dressing", "juice"}},

	// Dairy and eggs.
	{pack{word: "container", ml: 950, g: 450}, []string{"milk powder", "powdered milk", "dry milk"}},
	{carton, []string{"buttermilk"}},
	{pack{word: "pack", ml: 240, g: 227}, []string{"cream cheese"}},
	{tub, []string{"sour cream", "ice cream", "creme fraiche", "cottage cheese", "ricotta"}},
	{pack{word: "tub", ml: 900, g: 900}, []string{"yogurt", "yoghurt"}},
	{pack{word: "carton", ml: 475, g: 475}, []string{"heavy cream", "whipping cream", "double cream", "single cream", "light cream", "=cream", "half and half", "half-and-half"}},
	{pack{word: "carton", ml: 1900, g: 1900}, []string{"milk"}},
	{pack{word: "pack", ml: 475, g: 454}, []string{"butter", "margarine", "shortening"}},
	{pack{word: "carton", ml: 600, count: 12}, []string{"=eggs"}},
	{cheese, []string{"cheese", "cheddar", "mozzarella", "parmesan", "feta", "gruyere"}},

	// Dry goods and produce that recipes measure in cups.
	{pack{word: "box", ml: 475, g: 340}, []string{"raisin"}},
	{bag, []string{"almond", "walnut", "pecan", "cashew", "peanut", "pine nut", "pistachio", "hazelnut", "shredded coconut", "coconut flake", "dried"}},
	{pack{word: "box", ml: 950}, []string{"macaroni", "penne", "pasta", "rotini", "fusilli"}},
	{pack{word: "bag", ml: 1000, g: 900}, []string{"rice", "lentil", "quinoa", "couscous", "egg noodle"}},
	{basket, []string{"blueberr", "strawberr", "raspberr", "blackberr", "cherry tomato", "grape tomato"}},
	{pack{word: "bag", ml: 1400}, []string{"spinach", "arugula", "kale", "salad green"}},
	{pack{word: "pack", ml: 700}, []string{"mushroom"}},
}

func packFor(name string) pack {
	if first, _, ok := strings.Cut(name, " or "); ok {
		name = first // "roti or steamed rice" isn't a bag of roti
	}
	n := fold(name)
	if strings.Contains(n, " and ") && n != "half and half" {
		return noPack // "salt and pepper" is two things
	}
	for _, p := range packs {
		for _, w := range p.names {
			if whole, ok := strings.CutPrefix(w, "="); ok && n == whole || !ok && strings.Contains(" "+n, " "+w) {
				return p.pack
			}
		}
	}
	return noPack
}

// Units that already say what to buy.
var soldAs = map[string]bool{"can": true, "tin": true, "jar": true, "package": true, "packet": true, "bunch": true, "bag": true, "bottle": true,
	"container": true, "carton": true, "tub": true, "box": true}

// Kitchen measures outside the unit families, in ml.
var smallMeasures = map[string]float64{"pinch": 0.5, "dash": 0.5, "sprig": 10, "stick": 118, "knob": 15, "handful": 120}

const mlPerTsp, gramsPerOz = 4.93, 28.35

// number says how many packs cover the amounts. ok is false when the
// amounts are already something to buy, like 4 cloves or 2 cans.
func (p pack) number(amounts map[string]float64) (n int, ok bool) {
	var share float64
	measured := len(amounts) == 0 // "salt to taste"
	for unit, v := range amounts {
		var size float64
		switch unit {
		case "us-volume":
			v, size = v*mlPerTsp, p.ml
		case "metric-volume":
			size = p.ml
		case "us-weight":
			v, size = v*gramsPerOz, p.g
		case "metric-weight":
			size = p.g
		case "":
			size = p.count
		default:
			if soldAs[unit] {
				share += v
				continue
			}
			ml, small := smallMeasures[unit]
			if !small {
				return 0, false
			}
			v, size = v*ml, p.ml
		}
		if size == 0 {
			return 0, false
		}
		measured = true
		share += v / size
	}
	// A little over is fine: sizes are rough and so are measuring cups.
	return max(1, int(math.Ceil(share-0.05))), measured
}

// cupsOnly reports whether every amount is a volume, which says how much
// to use but never what to pick up.
func cupsOnly(amounts map[string]float64) bool {
	for unit := range amounts {
		if unit != "us-volume" && unit != "metric-volume" && unit != "pinch" && unit != "dash" {
			return false
		}
	}
	return len(amounts) > 0
}

// toBuy turns a name and what recipes need of it into the line to shop
// from. ok is false when the recipe amount itself is the best line.
func toBuy(name string, amounts map[string]float64) (text string, ok bool) {
	p := packFor(name)
	if p == spice && amounts["sprig"] > 0 {
		p = bunch // sprigs are fresh, whatever the name says
	}
	if p.word != "" {
		if n, ok := p.number(amounts); ok {
			word := p.word
			if n > 1 {
				if strings.HasSuffix(word, "x") || strings.HasSuffix(word, "ch") {
					word += "e"
				}
				word += "s"
			}
			if amounts[""] > 0 {
				name = strings.TrimPrefix(quantity.Phrase(2, "", name), "2 ") // "1 jar bay leaves", even for one leaf
			}
			return strconv.Itoa(n) + " " + word + " " + name, true
		}
	}
	return name, cupsOnly(amounts)
}

// densities (g per ml) of things recipes both weigh and measure, matched
// on the end of the name. Liquids are shown in cups, the rest in weight.
var densities = []struct {
	name   string
	g      float64
	liquid bool
}{
	{"whole milk", 1.03, true}, {"skim milk", 1.03, true}, {"2% milk", 1.03, true}, {"=milk", 1.03, true}, {"buttermilk", 1.03, true},
	{"heavy cream", 1, true}, {"whipping cream", 1, true}, {"broth", 1, true}, {"stock", 1, true}, {"oil", 0.92, true}, {"honey", 1.42, true},
	{"=butter", 0.96, false}, {"unsalted butter", 0.96, false}, {"salted butter", 0.96, false}, {"yogurt", 1.03, false},
	{"all-purpose flour", 0.53, false}, {"bread flour", 0.53, false}, {"whole wheat flour", 0.53, false},
	{"=sugar", 0.85, false}, {"brown sugar", 0.93, false},
}

func densityOf(name string) (g float64, liquid, ok bool) {
	n := fold(name)
	for _, d := range densities {
		if whole, exact := strings.CutPrefix(d.name, "="); exact && n == whole || !exact && strings.HasSuffix(" "+n, " "+fold(d.name)) {
			return d.g, d.liquid, true
		}
	}
	return 0, false, false
}

// needText says how much the recipes use: parts, joined, or one rounded
// amount when several units honestly convert.
func needText(name string, amounts map[string]float64, parts []string) string {
	if len(amounts) == 1 && amounts[""] > 0 {
		words := strings.Fields(name)
		return quantity.Phrase(amounts[""], "", words[len(words)-1]) // "1 cube", not a bare "1"
	}
	if len(amounts) > 1 {
		if one, ok := inOneUnit(name, amounts); ok {
			return "about " + one
		}
	}
	return strings.Join(parts, " + ")
}

// inOneUnit adds up amounts written in different units. ok is false when
// that would be a guess, like cups and ounces of something unusual.
func inOneUnit(name string, amounts map[string]float64) (text string, ok bool) {
	var ml, g float64
	for unit, v := range amounts {
		switch unit {
		case "us-volume":
			ml += v * mlPerTsp
		case "metric-volume":
			ml += v
		case "us-weight":
			g += v * gramsPerOz
		case "metric-weight":
			g += v
		case "pinch", "dash":
			ml += v * mlPerTsp / 16
		case "stick":
			ml += v * 24 * mlPerTsp // half a cup of butter
		default:
			return "", false
		}
	}
	volume := g == 0
	if ml > 0 && g > 0 {
		density, liquid, known := densityOf(name)
		if !known {
			return "", false
		}
		volume = liquid
		if liquid {
			ml += g / density
		} else {
			g += ml * density
		}
	}
	// Metric only when no recipe used cups, spoons, ounces or pounds.
	metric := amounts["us-volume"] == 0 && amounts["us-weight"] == 0 && amounts["stick"] == 0
	family, base := "us-weight", g/gramsPerOz
	switch {
	case volume && metric:
		family, base = "metric-volume", ml
	case volume:
		family, base = "us-volume", ml/mlPerTsp
	case metric:
		family, base = "metric-weight", g
	}
	unit, amount := quantity.BestUnit(family, roundUp(family, base))
	return quantity.AmountText(amount, unit), true
}

// roundUp rounds to an amount that is easy to check in a kitchen. A sliver
// over a step is dropped: nobody measures 2 tsp and a pinch at the shelf.
func roundUp(family string, v float64) float64 {
	step := 0.5 // ounces
	switch {
	case family == "us-volume" && v < 3:
		step = 0.25 // teaspoons
	case family == "us-volume" && v < 12:
		step = 1.5 // half tablespoons
	case family == "us-volume" && v < 48:
		step = 3 // tablespoons
	case family == "us-volume":
		step = 12 // quarter cups
	case strings.HasPrefix(family, "metric") && v < 100:
		step = 5
	case strings.HasPrefix(family, "metric"):
		step = 10
	}
	return max(1, math.Ceil(v/step-0.3)) * step
}

// Different ways recipes write the same product.
var sameThing = map[string]string{
	"flour": "all-purpose flour", "all purpose flour": "all-purpose flour", "plain flour": "all-purpose flour",
	"white sugar": "sugar", "granulated sugar": "sugar", "white granulated sugar": "sugar",
	"ground black pepper": "black pepper", "freshly ground black pepper": "black pepper", "fresh ground black pepper": "black pepper",
	"freshly cracked black pepper": "black pepper", "cracked black pepper": "black pepper",
	"cinnamon": "ground cinnamon", "ground cumin": "cumin", "nutmeg": "ground nutmeg", "ground turmeric": "turmeric",
	"egg": "eggs", "large egg": "eggs", "large eggs": "eggs", "medium egg": "eggs", "medium eggs": "eggs",
	"egg yolk": "eggs", "egg yolks": "eggs", "egg white": "eggs", "egg whites": "eggs",
	"large egg yolk": "eggs", "large egg yolks": "eggs", "large egg white": "eggs", "large egg whites": "eggs",
}

// Nobody shops for these.
var fromTheTap = map[string]bool{
	"water": true, "warm water": true, "cold water": true, "hot water": true, "boiling water": true, "ice water": true,
	"lukewarm water": true, "cool water": true, "tap water": true, "very warm water": true,
}

// Where a name stops being the ingredient and starts saying how to use it.
var useNotes = []string{" or more to taste", " or to taste", " to taste", " or as needed", " as needed", " to cover", " mixed with ", " for frying",
	" for greasing", " for dusting", " for serving", " for garnish", " for the ", " for brushing"}

// Kitchen work that a store hasn't done. The first list says nothing about
// what to buy; words in the second can ("minced beef", "chopped tomatoes"
// in a can), so they only go when the amount is in cups or spoons.
var (
	prepAlways   = map[string]bool{"melted": true, "softened": true, "divided": true}
	prepMeasured = map[string]bool{"peeled": true, "minced": true, "chopped": true, "grated": true, "drained": true, "packed": true,
		"finely": true, "coarsely": true, "roughly": true, "thinly": true, "freshly": true, "lightly": true, "firmly": true, "and": true}
)

// withoutPrep drops prep words from both ends of a name.
func withoutPrep(name string, measured bool) string {
	words := strings.Fields(name)
	prep := func(w string) bool {
		w = strings.ToLower(w)
		return prepAlways[w] || measured && prepMeasured[w]
	}
	for len(words) > 1 && prep(words[0]) {
		words = words[1:]
	}
	for len(words) > 1 && prep(words[len(words)-1]) {
		words = words[:len(words)-1]
	}
	out := strings.Join(words, " ")
	if out == "ginger" && out != name {
		return "fresh ginger" // ground ginger isn't grated or minced
	}
	return out
}

// readLine reads an ingredient line for shopping: what it is, and how much
// of it. A line can hold more than one amount ("1 tbsp plus 1 tsp oil").
func readLine(line string) (name string, amounts []quantity.Line) {
	line = strings.TrimSpace(line)
	if low := strings.ToLower(line); strings.HasPrefix(low, "pinch ") || strings.HasPrefix(low, "dash ") {
		line = "1 " + line
	} else if strings.HasPrefix(low, "a pinch ") || strings.HasPrefix(low, "a dash ") {
		line = "1 " + line[2:]
	}
	l := quantity.Parse(line)
	for {
		name = strings.TrimSpace(l.Name)
		if !l.HasAmount {
			name = lowerFirst(name) // it starts the line, so the capital means nothing
			break
		}
		amounts = append(amounts, l)
		if l.Unit == "" {
			break
		}
		// "1 cup (2 sticks) butter" and "3 cups/400 g flour" say the same
		// amount twice.
		if strings.HasPrefix(name, "(") {
			if _, after, ok := strings.Cut(name, ")"); ok && strings.TrimSpace(after) != "" {
				name = strings.TrimSpace(after)
			}
		} else if after, ok := strings.CutPrefix(name, "/"); ok {
			name = strings.TrimSpace(quantity.Parse(after).Name)
		}
		rest, ok := strings.CutPrefix(name, "plus ")
		if !ok {
			rest, ok = strings.CutPrefix(name, "+")
		}
		next := quantity.Parse(strings.TrimSpace(rest))
		if !ok || !next.HasAmount {
			break
		}
		l = next
	}

	for _, note := range useNotes {
		if i := strings.Index(name, note); i > 0 {
			name = name[:i]
		}
	}
	measured := len(amounts) == 0 // "chopped parsley, for garnish"
	for _, a := range amounts {
		fam, _, _ := quantity.Family(a.Unit)
		measured = measured || strings.HasSuffix(fam, "-volume")
	}
	name = withoutPrep(name, measured)
	// "canned tomatoes or fresh ones": shop for the first if we know how
	// it's sold.
	if first, _, ok := strings.Cut(name, " or "); ok && packFor(first).word != "" {
		name = first
	}
	switch packFor(name).word {
	case "can":
		name = strings.TrimPrefix(name, "canned ")
	case "bunch":
		name = strings.TrimSuffix(name, " leaves")
	}
	// "2 cloves garlic" and "4 garlic cloves" add up.
	if n := len(amounts); n > 0 && amounts[n-1].Unit == "clove" && fold(name) == "garlic" {
		name, amounts[n-1].Unit = "garlic cloves", ""
	}
	if same, ok := sameThing[fold(name)]; ok {
		name = same
	}
	return name, amounts
}
