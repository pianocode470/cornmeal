// Package recipeparse turns the plain text of a recipe (from a PDF's text
// layer) into its parts without AI: title, servings, source, ingredients
// and steps.
//
// It relies on the section headings nearly every recipe has
// ("Ingredients", then "Instructions", "Directions", "Method" or similar).
// When it can't find both with something under each, it says so, and the
// file is listed as unreadable instead of being saved half-read.
package recipeparse

import (
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pianocode470/cornmeal/internal/quantity"
)

// ErrNotFound means the text doesn't look like a recipe this parser can
// read with confidence.
var ErrNotFound = errors.New("no recipe found in the text")

// Recipe is what the parser found. Everything is plain text; quantities
// are parsed later, when scaling needs them.
type Recipe struct {
	Title       string
	Servings    string // as written, such as "4" or "6 to 8"
	SourceURL   string
	Ingredients []string
	Steps       []string
}

// Limits keep a strange file from producing an absurd recipe.
const (
	maxTitle      = 200
	maxLine       = 1000
	maxIngredient = 100
	maxSteps      = 100
)

var (
	ingredientsHeading = regexp.MustCompile(`(?i)^(ingredients?|what you('| wi)ll need|you will need)\s*:?$`)
	stepsHeading       = regexp.MustCompile(`(?i)^(instructions?|directions?|method|preparation|steps|how to make( it)?)\s*:?$`)
	// Headings that end the recipe body: notes, nutrition, comments.
	endHeading = regexp.MustCompile(`(?i)^((?:recipe |cook's |cook’s |chef's |chef’s )?(?:notes?|tips?)|nutrition(al)?( facts| info| information)?|equipment|storage|video|more videos|comments?|reviews?|related (?:articles|recipes|posts)|you (?:may|might) also like|more recipes|email (?:me )?this recipe!?)\s*:?$`)
	// Lines a whole web page has right after the steps: where the recipe
	// first ran, how the site works out costs, the rules for reviews.
	endLine = regexp.MustCompile(`(?i)^(?:originally appeared in\b|see how we calculate\b|check out our community guidelines\b)`)

	// The ½× 1× 2× buttons above an ingredient list: "1/2X1X2X", "0.5X 1X 2X?".
	scaleButtons = regexp.MustCompile(`(?:^|\s)(?:\d+(?:[./]\d+)?X ?){2,}\??(?:\s|$)`)
	// What is left of them after a heading when the rest were read apart.
	headingButtons = regexp.MustCompile(`(?:\s+(?:\d+(?:[./]\d+)?X|\?))+$`)
	// "Original recipe (1X) yields 6 servings", under those buttons.
	yieldsLine = regexp.MustCompile(`(?i)^original recipe \(\d+(?:[./]\d+)?x\) yields\b`)
	// What a site says each ingredient costs: "($0.02)", "(melted, $0.22)".
	priceAlone = regexp.MustCompile(`\s*\(\$\d+(?:\.\d{2})?\**\)`)
	priceAfter = regexp.MustCompile(`,?\s*\$\d+(?:\.\d{2})?\**\)`)

	// The small print under a recipe: who wrote it, the copyright, and the
	// address of the page it came from.
	footerLine = regexp.MustCompile(`(?i)^(?:author\s*:|©|\(c\)\s|copyright\b|https?://\S+$)`)

	// A "Reviews (18)" link, which can sit anywhere on the page.
	reviewCount = regexp.MustCompile(`(?i)^(?:read )?(?:reviews?|comments?) ?\(\d+\)$`)

	servingsRe = regexp.MustCompile(`(?i)\b(?:serves|servings|yield|yields|makes)\s*:?\s*(\d+(?:\s*(?:-|–|to)\s*\d+)?)`)
	// Some sites put the label above the number: "PREP TIME  SERVES" and,
	// on the next line, "15 minutes  6".
	servingsLabel = regexp.MustCompile(`(?i)\b(?:serves|servings|yield|yields|makes)\s*:?$`)
	lastNumber    = regexp.MustCompile(`(\d+(?:\s*(?:-|–|to)\s*\d+)?)$`)
	urlRe         = regexp.MustCompile(`https?://[^\s<>"]+`)

	// A step starts with "1." "1)" "Step 1" and similar, or on some sites
	// with just the number.
	stepStart     = regexp.MustCompile(`(?i)^(?:step\s*(\d{1,2})\s*[.):]?|(\d{1,2})\s*[.):])(?:\s+|$|([^\d\s]))`)
	bareStart     = regexp.MustCompile(`^(\d{1,2})(?:\s+|$)`)
	longDecimal   = regexp.MustCompile(`^(\d+\.\d{4,})\s`)
	footnoteStars = regexp.MustCompile(`(\pL)\*+`)
	// A word, then a second amount that ends the line or goes on with "or",
	// "plus" or a bracket: "milk 298 grams or ...". In "1 can 14 oz
	// tomatoes" the amount describes what follows, so it doesn't count.
	secondAmount = regexp.MustCompile(`(?i)^\S+ .*?(\pL+) [\d¼½¾⅓⅔⅛⅜⅝⅞][\d¼½¾⅓⅔⅛⅜⅝⅞ ./–-]*(?:grams?|g|kg|ml|l|oz|ounces?|lbs?|pounds?|cups?|tbsps?|tablespoons?|tsps?|teaspoons?)(?:$| or | plus | \(| /)`)
	bulletRe     = regexp.MustCompile(`^[•●◦▪■□☐✓✔\-–*·]\s*`)
	// An ingredient line usually starts with an amount: 2, 1½, 1/2, ½, a, an.
	amountStart = regexp.MustCompile(`(?i)^(?:\d|[¼½¾⅓⅔⅛⅜⅝⅞]|a\s|an\s|one\s|two\s|three\s|pinch|dash|handful)`)
)

// Hints are things the PDF reader knows about the page beyond its text.
type Hints struct {
	Headline string // the largest text, usually the title
	PageURL  string // the address the browser printed on the page
}

// Parse reads a recipe from text lines in reading order.
func Parse(lines []string, hints Hints) (Recipe, error) {
	clean := make([]string, 0, len(lines))
	for _, l := range lines {
		l = tidy(scaleButtons.ReplaceAllString(l, " "))
		if m := headingButtons.FindStringIndex(l); m != nil && ingredientsHeading.MatchString(l[:m[0]]) {
			l = l[:m[0]]
		}
		if l != "" && !reviewCount.MatchString(l) {
			clean = append(clean, l)
		}
	}

	// A whole web page can say "Ingredients" more than once: in the story
	// above the recipe and on the recipe card. The heading with the most
	// amounts under it, before its steps start, is the recipe's.
	ing, steps, most := -1, -1, -1
	for i, l := range clean {
		if !ingredientsHeading.MatchString(l) {
			continue
		}
		j := slices.IndexFunc(clean[i+1:], stepsHeading.MatchString)
		if j < 0 {
			continue
		}
		j += i + 1
		if slices.ContainsFunc(clean[i+1:j], ingredientsHeading.MatchString) {
			continue // another list starts before these steps
		}
		n := 0
		for _, x := range clean[i+1 : j] {
			if amountStart.MatchString(bulletRe.ReplaceAllString(x, "")) {
				n++
			}
		}
		if n > most {
			ing, steps, most = i, j, n
		}
	}
	if ing < 0 || steps < 0 {
		return Recipe{}, ErrNotFound
	}

	var r Recipe
	// On a whole web page a video or a box of tools can sit between the
	// ingredients and the steps.
	ingEnd := steps
	for i := ing + 1; i < steps; i++ {
		if endHeading.MatchString(clean[i]) {
			ingEnd = i
			break
		}
	}
	var yields []string
	r.Ingredients, yields = ingredients(clean[ing+1 : ingEnd])
	end := len(clean)
	for i := steps + 1; i < len(clean); i++ {
		if endHeading.MatchString(clean[i]) || endLine.MatchString(clean[i]) || footerLine.MatchString(clean[i]) || ingredientsHeading.MatchString(clean[i]) {
			end = i
			break
		}
	}
	r.Steps = stepsFrom(clean[steps+1 : end])
	if len(r.Ingredients) == 0 || len(r.Steps) == 0 ||
		len(r.Ingredients) > maxIngredient || len(r.Steps) > maxSteps {
		return Recipe{}, ErrNotFound
	}

	header := clean[:ing]
	r.SourceURL = hints.PageURL
	headlineFound := false
	for i, l := range header {
		// The headline only counts when it's above the ingredients, where a
		// recipe's name goes. It may have wrapped over several lines.
		if strings.HasPrefix(tidy(hints.Headline), l) && looksLikeTitle(l) && !headlineFound {
			r.Title = truncate(tidy(hints.Headline), maxTitle)
			headlineFound = true
		}
		if r.Title == "" && looksLikeTitle(l) {
			r.Title = truncate(l, maxTitle)
		}
		if r.SourceURL == "" {
			r.SourceURL = urlRe.FindString(l)
		}
		if r.Servings == "" {
			if m := servingsRe.FindStringSubmatch(l); m != nil {
				r.Servings = strings.Join(strings.Fields(m[1]), " ")
			} else if servingsLabel.MatchString(l) && i+1 < len(header) {
				r.Servings = lastNumber.FindString(header[i+1])
			}
		}
	}
	if r.Title == "" {
		return Recipe{}, ErrNotFound
	}
	r.Title = unshout(r.Title)
	for _, l := range yields {
		if m := servingsRe.FindStringSubmatch(l); r.Servings == "" && m != nil {
			r.Servings = strings.Join(strings.Fields(m[1]), " ")
		}
	}
	r.SourceURL = strings.TrimRight(r.SourceURL, ".,;)")
	// A site's print page often names the recipe's real page at the bottom.
	// That one is better to go back to than the print page.
	for _, l := range clean[end:] {
		if urlRe.FindString(l) == l && hints.PageURL != "" && sameSite(l, hints.PageURL) {
			r.SourceURL = l
			break
		}
	}
	return r, nil
}

// ingredients reads one ingredient per line, joining lines that wrapped. It
// also returns the "Original recipe (1X) yields 6 servings" lines it left out.
//
// In a bulleted list, a line without a bullet continues the one before it,
// unless it looks like a group label. Without bullets, a line continues the
// one before when it starts in lowercase or with a bracket and has no amount
// ("1½ lb boneless" + "chicken thighs, cut"), or when the line before ends
// mid-word with a hyphen. "Salt, to taste" starts a new ingredient even with
// no amount.
func ingredients(lines []string) (out, yields []string) {
	// A bullet with nothing after it doesn't make the lines a list.
	list := slices.ContainsFunc(lines, func(l string) bool {
		return bulletRe.MatchString(l) && bulletRe.ReplaceAllString(l, "") != ""
	})
	for i, l := range lines {
		bulleted := bulletRe.MatchString(l)
		l = bulletRe.ReplaceAllString(l, "")
		if yieldsLine.MatchString(l) {
			yields = append(yields, l)
			continue
		}
		if !strings.ContainsFunc(l, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
			continue // a stray bullet or mark
		}
		continues := false
		if len(out) > 0 && !bulleted && !isSubheading(l) && !isSubheading(out[len(out)-1]) {
			prev := out[len(out)-1]
			switch {
			case strings.HasSuffix(prev, "-"), strings.HasPrefix(l, "("):
				continues = true
			case list && unclosed(prev):
				continues = true
			default:
				continues = startsLower(l) && !amountStart.MatchString(l)
			}
		}
		if continues {
			out[len(out)-1] = truncate(joinWrapped(out[len(out)-1], l), maxLine)
			continue
		}
		if !bulleted && i+1 < len(lines) && isGroupLabel(l, lines[i+1], list) {
			l = strings.TrimSuffix(l, ":") + ":"
		}
		out = append(out, truncate(l, maxLine))
	}
	// A label with nothing after it is a button, such as "ADD TO FAVORITES",
	// unless the whole list is in capitals.
	mixed := slices.ContainsFunc(out, func(l string) bool { return strings.ContainsFunc(l, unicode.IsLower) })
	for mixed && len(out) > 0 && shouting(out[len(out)-1]) {
		out = out[:len(out)-1]
	}
	for i := range out {
		out[i] = tidyIngredient(out[i])
	}
	return out, yields
}

// shouting reports a line in capitals with no amount.
func shouting(l string) bool {
	return !strings.ContainsFunc(l, func(r rune) bool { return unicode.IsLower(r) || unicode.IsDigit(r) })
}

// unshout turns a title set in capitals, "SLIDERS", into "Sliders".
func unshout(t string) string {
	if !shouting(t) {
		return t
	}
	words := strings.Fields(strings.ToLower(t))
	for i, w := range words {
		switch w {
		case "a", "an", "and", "as", "at", "but", "by", "for", "from", "in", "of", "on", "or", "the", "to", "with":
			if i > 0 {
				continue
			}
		}
		r, n := utf8.DecodeRuneInString(w)
		words[i] = string(unicode.ToUpper(r)) + w[n:]
	}
	return strings.Join(words, " ")
}

// tidyIngredient sets off a second amount with a comma. Sites print it in
// gray after the name, "10.5 oz whole milk 298 grams or 1 1/4 cups", which
// runs together as plain text. It also drops footnote stars ("yeast**").
func tidyIngredient(l string) string {
	l = priceAfter.ReplaceAllString(priceAlone.ReplaceAllString(l, ""), ")")
	l = footnoteStars.ReplaceAllString(l, "$1")
	// A site's own arithmetic can leak out, as in "1.6599999666214 cups".
	if m := longDecimal.FindStringSubmatch(l); m != nil {
		f, _ := strconv.ParseFloat(m[1], 64)
		// Cooks measure cups in fractions and grams in decimals.
		family, _, _ := quantity.Family(quantity.Parse(l).Unit)
		l = quantity.Format(f, strings.HasPrefix(family, "metric")) + l[len(m[1]):]
	}
	if !amountStart.MatchString(l) {
		return l
	}
	m := secondAmount.FindStringSubmatchIndex(l)
	if m == nil {
		return l
	}
	switch strings.ToLower(l[m[2]:m[3]]) {
	case "or", "and", "plus", "to", "about", "with", "by", "x", "of", "into", "each", "in", "at", "per", "than", "approximately":
		return l // the amount belongs to the words before it
	}
	return l[:m[3]] + "," + l[m[3]:]
}

// isGroupLabel spots a label above part of the list, such as "Spice blend"
// over bulleted lines or "For the sauce" over amounts. Labels are stored
// with a colon at the end, which is how the rest of the app knows them.
func isGroupLabel(l, next string, list bool) bool {
	if !isPartLabel(l) || amountStart.MatchString(l) {
		return false
	}
	if list {
		return bulletRe.MatchString(next)
	}
	return strings.HasPrefix(l, "For ") && amountStart.MatchString(next)
}

// unclosed reports whether a line ends inside brackets or after a comma, so
// the next one must belong to it.
func unclosed(l string) bool {
	return strings.HasSuffix(l, ",") || strings.Count(l, "(") > strings.Count(l, ")")
}

// stepsFrom reads the steps, joining wrapped lines into the step they belong
// to. Numbered steps start at their numbers, which may start over for each
// part of the recipe. A part's label ("For the dough") goes in front of its
// first step.
func stepsFrom(lines []string) []string {
	start := stepNumber
	if !slices.ContainsFunc(lines, func(l string) bool { _, _, ok := stepNumber(l); return ok }) {
		start = bareNumber
		// Bare numbers are only trusted when they count up from 1 and 2, as
		// "2 cups water" at the start of a line would look the same.
		if !countsUp(lines) {
			return unnumberedSteps(lines)
		}
	}
	var out []string
	label := ""
	last := 0
	for i, l := range lines {
		l = bulletRe.ReplaceAllString(l, "")
		if n, rest, ok := start(l); ok && (last == 0 || n == last+1 || n == 1) {
			last = n
			if label != "" {
				rest = strings.TrimSpace(strings.TrimSuffix(label, ":") + ": " + rest)
				label = ""
			}
			out = append(out, truncate(rest, maxLine))
			continue
		}
		if i+1 < len(lines) && isPartLabel(l) && (len(out) == 0 || endsSentence(out[len(out)-1])) {
			if n, _, ok := start(lines[i+1]); ok && n == 1 {
				label = l
				continue
			}
		}
		if len(out) > 0 {
			out[len(out)-1] = strings.TrimSpace(truncate(joinWrapped(out[len(out)-1], l), maxLine))
		}
	}
	// Drop empty steps, such as a lone "1." line.
	return slices.DeleteFunc(out, func(s string) bool { return s == "" })
}

// stepNumber splits "1. Mix" or "Step 1: Mix" into its number and text.
func stepNumber(l string) (n int, rest string, ok bool) {
	m := stepStart.FindStringSubmatch(l)
	if m == nil {
		return 0, "", false
	}
	n, _ = strconv.Atoi(m[1] + m[2])
	return n, m[3] + l[len(m[0]):], true
}

// bareNumber splits "1 Mix" into its number and text. A step starts with a
// capital, or the number sits alone on its line.
func bareNumber(l string) (n int, rest string, ok bool) {
	m := bareStart.FindStringSubmatch(l)
	if m == nil {
		return 0, "", false
	}
	rest = l[len(m[0]):]
	if r, _ := utf8.DecodeRuneInString(rest); rest != "" && !unicode.IsUpper(r) {
		return 0, "", false
	}
	n, _ = strconv.Atoi(m[1])
	return n, rest, true
}

func countsUp(lines []string) bool {
	next := 1
	for _, l := range lines {
		if n, _, ok := bareNumber(l); ok && n == next {
			next++
		}
	}
	return next > 2
}

// unnumberedSteps makes each paragraph a step. The text doesn't say where
// paragraphs end, so a line continues the one before when that one stopped
// mid-sentence. A short line before a capital is taken as a label or a short
// step of its own.
func unnumberedSteps(lines []string) []string {
	var out []string
	for _, l := range lines {
		bulleted := bulletRe.MatchString(l)
		l = bulletRe.ReplaceAllString(l, "")
		if l == "" {
			continue
		}
		if n := len(out) - 1; n >= 0 && !bulleted && !endsSentence(out[n]) &&
			(startsLower(l) || utf8.RuneCountInString(out[n]) > maxLabel) {
			out[n] = truncate(joinWrapped(out[n], l), maxLine)
			continue
		}
		out = append(out, truncate(l, maxLine))
	}
	return out
}

// maxLabel is the longest a label like "For the sauce" gets, in letters.
const maxLabel = 40

func isPartLabel(l string) bool {
	r, _ := utf8.DecodeRuneInString(l)
	return unicode.IsUpper(r) && utf8.RuneCountInString(l) <= maxLabel && !strings.HasSuffix(l, ".")
}

func endsSentence(l string) bool {
	l = strings.TrimRight(l, `)"'”’`)
	return l == "" || strings.ContainsRune(".!?:", rune(l[len(l)-1]))
}

func sameSite(a, b string) bool {
	x, errX := url.Parse(a)
	y, errY := url.Parse(b)
	return errX == nil && errY == nil && x.Host != "" && strings.EqualFold(x.Host, y.Host)
}

func startsLower(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsLower(r)
}

// isSubheading spots group labels inside a list, like "For the sauce:".
func isSubheading(l string) bool {
	return strings.HasSuffix(l, ":") && utf8.RuneCountInString(l) <= maxLabel
}

// joinWrapped joins a line to the next, without a space when a word was
// hyphenated across the break ("whole-" + "milk yogurt").
func joinWrapped(a, b string) string {
	if strings.HasSuffix(a, "-") {
		return a + b
	}
	return a + " " + b
}

// looksLikeTitle skips header lines that are clearly not the title: web
// addresses, dates and print headers, servings and times, and page numbers.
func looksLikeTitle(l string) bool {
	if urlRe.MatchString(l) || servingsRe.MatchString(l) {
		return false
	}
	lower := strings.ToLower(l)
	for _, p := range []string{"prep ", "cook ", "total ", "print", "jump to", "from "} {
		if strings.HasPrefix(lower, p) {
			return false
		}
	}
	letters := 0
	for _, r := range l {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	return letters >= 3
}

// tidy collapses runs of spaces.
func tidy(l string) string {
	return strings.Join(strings.Fields(l), " ")
}

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}
