// Package grocery turns recipes' ingredient lines into one shopping list:
// the same ingredient from several recipes is added up ("1 cup milk" and
// "2 tbsp milk" make "1⅛ cups milk"), and items are sorted into store
// sections. Measured amounts become what a store sells ("1 carton milk").
// It works on text alone, with no AI.
package grocery

import (
	"sort"
	"strings"
	"unicode"

	"github.com/pianocode470/cornmeal/internal/quantity"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Source is one ingredient line from one recipe, and how much of that
// recipe is being made.
type Source struct {
	Recipe string
	Line   string
	Scale  float64
}

// Item is one thing to buy.
type Item struct {
	// Key identifies the item across reloads so its tick can be saved.
	Key string `json:"key"`
	// Text is what to pick up at the store: "3 onions", "1 carton milk".
	Text string `json:"text"`
	// Need is how much the recipes use when Text doesn't say: "1½ cups".
	Need     string   `json:"need"`
	Section  string   `json:"section"`
	Recipes  []string `json:"recipes"`
	Checked  bool     `json:"checked"`
	position int
}

// Store sections, in the order a list shows them.
var Sections = []string{"Produce", "Meat & fish", "Dairy & eggs", "Bakery", "Pantry", "Spices & herbs", "Other"}

type group struct {
	name    string
	amounts map[string]float64 // family or unit -> amount ("" is a plain count)
	order   []string           // amount keys in first-seen order
	recipes []string
	first   int
	unsure  bool // a line had no amount to add up, like "Onions (2)"
}

// add counts an amount toward the group.
func (g *group) add(l quantity.Line) {
	// Buy enough for the top of a range.
	amount := l.Amount
	if l.Max > amount {
		amount = l.Max
	}
	unit := l.Unit
	if fam, size, ok := quantity.Family(l.Unit); ok {
		unit, amount = fam, amount*size
	}
	if _, seen := g.amounts[unit]; !seen {
		g.order = append(g.order, unit)
	}
	g.amounts[unit] += amount
}

// Combine builds the list from every recipe's lines.
func Combine(sources []Source) []Item {
	groups := map[string]*group{}
	var keys []string
	for i, s := range sources {
		if t := strings.TrimSpace(s.Line); strings.HasSuffix(t, ":") && !quantity.Parse(t).HasAmount {
			continue // a label like "For the sauce:", not something to buy
		}
		name, lines := readLine(s.Line)
		if name == "" || fromTheTap[fold(name)] {
			continue
		}
		key := Key(name)
		g := groups[key]
		if g == nil {
			g = &group{name: name, amounts: map[string]float64{}, first: i}
			groups[key] = g
			keys = append(keys, key)
		}
		if !contains(g.recipes, s.Recipe) {
			g.recipes = append(g.recipes, s.Recipe)
		}
		if len(lines) == 0 {
			g.unsure = true // "salt to taste": listed, nothing to add up
			continue
		}
		for _, l := range lines {
			if s.Scale > 0 && s.Scale != 1 {
				l = l.Scaled(s.Scale)
			}
			g.add(l)
		}
	}

	items := make([]Item, 0, len(keys))
	for _, key := range keys {
		g := groups[key]
		var parts []string
		var amount float64
		var unit string
		for _, u := range g.order {
			amount, unit = g.amounts[u], u
			if strings.Contains(u, "-") { // a family like "us-volume"
				unit, amount = quantity.BestUnit(u, amount)
			}
			parts = append(parts, quantity.AmountText(amount, unit))
		}
		more := ""
		if g.unsure {
			more = ", plus more" // another recipe wants some without saying how much
		}
		text, ok := toBuy(g.name, g.amounts)
		need := ""
		switch {
		case ok && len(parts) == 0:
			need = "a little"
		case ok:
			need = needText(g.name, g.amounts, parts) + more
		case len(parts) == 1:
			text = quantity.Phrase(amount, unit, g.name) + more
		case len(parts) > 1:
			// Amounts that can't be added up: "2 cans + 200 g tuna".
			text = strings.Join(parts, " + ") + " " + g.name + more
		}
		section := Section(key)
		switch {
		case strings.Contains(text, " can ") || strings.Contains(text, " cans "):
			section = "Pantry" // diced tomatoes in a can aren't with the fresh ones
		case strings.Contains(text, " bunch ") || strings.Contains(text, " bunches "):
			section = "Produce" // and fresh herbs aren't with the spices
		}
		items = append(items, Item{Key: key, Text: text, Need: need, Section: section, Recipes: g.recipes, position: g.first})
	}
	order := map[string]int{}
	for i, s := range Sections {
		order[s] = i
	}
	sort.SliceStable(items, func(i, j int) bool {
		if a, b := order[items[i].Section], order[items[j].Section]; a != b {
			return a < b
		}
		return items[i].position < items[j].position
	})
	return items
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func lowerFirst(s string) string {
	r := []rune(s)
	if len(r) > 1 && unicode.IsUpper(r[0]) && !unicode.IsUpper(r[1]) {
		r[0] = unicode.ToLower(r[0])
	}
	return string(r)
}

// Key makes names that mean the same thing match: case, accents and
// plurals don't matter ("Onions" and "onion" are one item).
func Key(name string) string {
	words := strings.Fields(fold(name))
	if n := len(words); n > 0 {
		words[n-1] = singular(words[n-1])
	}
	return strings.Join(words, " ")
}

// fold drops case, accents and punctuation.
func fold(name string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	folded, _, err := transform.String(t, strings.ToLower(name))
	if err != nil {
		folded = strings.ToLower(name)
	}
	words := strings.FieldsFunc(folded, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' })
	return strings.Join(words, " ")
}

func singular(w string) string {
	switch {
	case strings.HasSuffix(w, "ves") && len(w) > 4:
		return w[:len(w)-3] + "f" // leaves -> leaf, halves -> half
	case strings.HasSuffix(w, "ies") && len(w) > 4:
		return w[:len(w)-3] + "y"
	case strings.HasSuffix(w, "oes") || strings.HasSuffix(w, "ches") || strings.HasSuffix(w, "shes"):
		return w[:len(w)-2]
	case strings.HasSuffix(w, "ss") || strings.HasSuffix(w, "us"):
		return w
	case strings.HasSuffix(w, "s") && len(w) > 3:
		return w[:len(w)-1]
	}
	return w
}
