// Package quantity reads the amount and unit at the start of an
// ingredient line ("1½ cups flour", "2-3 cloves garlic", "400g tomatoes")
// so recipes can be scaled and grocery lists added up. It never changes
// the rest of the line.
package quantity

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Line is an ingredient line split into its parts.
type Line struct {
	// HasAmount is false for lines like "salt to taste".
	HasAmount bool
	Amount    float64
	// Max is the top of a range ("2-3 cloves"), or 0.
	Max float64
	// Decimal is true when the amount was written as a decimal or the unit
	// is metric, so scaled amounts stay decimals instead of fractions.
	Decimal bool
	// Unit is the canonical unit ("cup", "g"), or "" for a plain count.
	Unit string
	// Name is the ingredient without its amount, unit or preparation
	// notes: "2 cups flour, sifted" has the name "flour".
	Name string

	// Where the amount and unit sit in the original line, so a scaled
	// line can keep everything else exactly as written.
	prefix   string // bullet or space before the amount
	unitText string // the unit as written, including its leading space
	rest     string // everything after the unit
	glued    bool   // "400g": no space between amount and unit
	original float64
}

// A number: mixed "1 1/2" or "1 ½", glyph "1½" or "½", fraction "1/2",
// decimal "1.5" or plain "2".
const num = `(?:\d+\s+\d+/\d+|\d+\s*[¼½¾⅓⅔⅛⅜⅝⅞]|[¼½¾⅓⅔⅛⅜⅝⅞]|\d+/\d+|\d+\.\d+|\.\d+|\d+)`

var (
	amountRe = regexp.MustCompile(`^(\s*(?:[-•●◦▪*·–]\s*)?)(` + num + `)(?:\s*(?:-|–|—|to)\s*(` + num + `))?`)
	glyphs   = map[rune]float64{'¼': 0.25, '½': 0.5, '¾': 0.75, '⅓': 1.0 / 3, '⅔': 2.0 / 3, '⅛': 0.125, '⅜': 0.375, '⅝': 0.625, '⅞': 0.875}
)

// Parse splits an ingredient line. A line without a leading amount comes
// back with HasAmount false and the whole line as its name.
func Parse(s string) Line {
	m := amountRe.FindStringSubmatchIndex(s)
	if m == nil {
		return Line{Name: name(s), rest: s}
	}
	l := Line{prefix: s[:m[3]]}
	text := s[m[4]:m[5]]
	l.Amount = value(text)
	l.Decimal = strings.Contains(text, ".")
	if m[6] >= 0 {
		l.Max = value(s[m[6]:m[7]])
		if l.Max <= l.Amount {
			l.Max = 0
		}
	}
	after := s[m[1]:]
	// "1/2" followed by more digits, or "2nd": not an amount.
	if r, _ := utf8.DecodeRuneInString(after); unicode.IsDigit(r) || l.Amount <= 0 || math.IsInf(l.Amount, 0) {
		return Line{Name: name(s), rest: s}
	}
	l.HasAmount = true
	l.original = l.Amount

	// The unit is the next word, if it is one we know. A size in brackets
	// may come first: "1 (14 oz) can chickpeas".
	skip := 0
	if t := strings.TrimLeft(after, " "); strings.HasPrefix(t, "(") {
		if end := strings.Index(t, ")"); end > 0 {
			skip = len(after) - len(t) + end + 1
		}
	}
	word, n := nextWord(after[skip:])
	n += skip
	if u, ok := unitFor(word); ok {
		l.Unit = u.canonical
		l.unitText = after[:n]
		l.glued = n > 0 && !unicode.IsSpace(rune(after[0]))
		after = after[n:]
		if u.metric {
			l.Decimal = true
		}
	}
	l.rest = after
	l.Name = name(after)
	return l
}

// nextWord returns the letters after optional spaces, a trailing period,
// and how many bytes they took.
func nextWord(s string) (string, int) {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	j := i
	for j < len(s) {
		r, size := utf8.DecodeRuneInString(s[j:])
		if !unicode.IsLetter(r) {
			break
		}
		j += size
	}
	if j == i {
		return "", 0
	}
	word := s[i:j]
	if j < len(s) && s[j] == '.' {
		j++ // "tbsp." or "oz."
	}
	return word, j
}

var halfChoice = regexp.MustCompile(`(?i)\s+or\s+\pL+ed$`)

// name is what a line is about, for adding up a grocery list: without a
// leading "of", notes after a comma, or anything in brackets.
func name(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimLeft(s, "-•●◦▪*·– ")
	if cut, ok := strings.CutPrefix(strings.ToLower(s), "of "); ok {
		s = s[len(s)-len(cut):]
	}
	for _, sep := range []string{",", " (", "(", ";", " - ", " – "} {
		if i := strings.Index(s, sep); i > 0 {
			s = s[:i]
			if sep == "," {
				// "diced tomatoes or peeled, seeded, diced fresh tomatoes":
				// the comma is inside the second choice, so keep the first.
				s = halfChoice.ReplaceAllString(s, "")
			}
		}
	}
	return strings.TrimSpace(s)
}

func value(s string) float64 {
	s = strings.TrimSpace(s)
	total := 0.0
	// Mixed numbers: "1 1/2" or "1 ½" or "1½".
	if f := strings.Fields(s); len(f) == 2 {
		return value(f[0]) + value(f[1])
	}
	for _, r := range s {
		if g, ok := glyphs[r]; ok {
			whole, _ := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(s, string(r))), 64)
			return whole + g
		}
	}
	if a, b, ok := strings.Cut(s, "/"); ok {
		x, err1 := strconv.ParseFloat(a, 64)
		y, err2 := strconv.ParseFloat(b, 64)
		if err1 != nil || err2 != nil || y == 0 {
			return 0
		}
		return x / y
	}
	total, _ = strconv.ParseFloat(s, 64)
	return total
}

// Scale returns the line with its amount multiplied by factor. Lines
// without an amount are returned unchanged.
func Scale(s string, factor float64) string {
	l := Parse(s)
	if !l.HasAmount || factor == 1 {
		return s
	}
	return l.Scaled(factor).String()
}

// Scaled returns a copy of the line with its amount multiplied by factor.
func (l Line) Scaled(factor float64) Line {
	l.Amount *= factor
	l.Max *= factor
	return l
}

// String writes the line back out, with the unit's singular or plural
// matching the new amount.
func (l Line) String() string {
	if !l.HasAmount {
		return l.rest
	}
	amount := Format(l.Amount, l.Decimal)
	if l.Max > 0 {
		amount += "–" + Format(l.Max, l.Decimal)
	}
	unit, rest := l.unitText, l.rest
	if unit != "" {
		unit = matchNumber(unit, l.Amount, l.Max)
	} else if l.Name != "" {
		// "1 onion" doubled is "2 onions"; "2 eggs" halved is "1 egg".
		was, now := l.original > 1, l.Amount > 1 || l.Max > 1
		if was != now {
			if i := strings.Index(rest, l.Name); i >= 0 {
				rest = rest[:i] + inflect(l.Name, now) + rest[i+len(l.Name):]
			}
		}
	}
	return l.prefix + amount + unit + rest
}

// matchNumber turns "cup" into "cups" and back, as the amount needs.
// Abbreviations like "tbsp" and "g" stay as they are.
func matchNumber(unitText string, amount, max float64) string {
	i := strings.LastIndexAny(unitText, " )") + 1
	word, n := nextWord(unitText[i:])
	n += i
	u, ok := unitFor(word)
	if !ok || u.singular == "" {
		return unitText
	}
	out := u.singular
	if amount > 1 || max > 1 {
		out = u.plural
	}
	if r, _ := utf8.DecodeRuneInString(word); unicode.IsUpper(r) {
		out = strings.ToUpper(out[:1]) + out[1:]
	}
	lead := unitText[:strings.LastIndex(unitText, word)]
	return lead + out + unitText[n:]
}

// Format writes an amount for a cook to read: fractions like 1½ for
// cups and spoons, short decimals for metric amounts.
func Format(v float64, decimal bool) string {
	if v <= 0 {
		return "0"
	}
	if decimal || v >= 20 {
		switch {
		case v >= 100:
			return strconv.FormatFloat(math.Round(v), 'f', -1, 64)
		case v >= 10:
			return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64)
		default:
			return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64)
		}
	}
	whole := math.Floor(v)
	frac := v - whole
	best, bestDiff := "", 1.0
	for _, f := range fractions {
		if d := math.Abs(frac - f.v); d < bestDiff {
			best, bestDiff = f.glyph, d
		}
	}
	if bestDiff > 0.03 {
		return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64)
	}
	switch best {
	case "0":
		return strconv.FormatFloat(whole, 'f', -1, 64)
	case "1":
		return strconv.FormatFloat(whole+1, 'f', -1, 64)
	}
	if whole == 0 {
		return best
	}
	return strconv.FormatFloat(whole, 'f', -1, 64) + best
}

var fractions = []struct {
	v     float64
	glyph string
}{
	{0, "0"}, {0.125, "⅛"}, {0.25, "¼"}, {1.0 / 3, "⅓"}, {0.375, "⅜"}, {0.5, "½"},
	{0.625, "⅝"}, {2.0 / 3, "⅔"}, {0.75, "¾"}, {0.875, "⅞"}, {1, "1"},
}

// Nouns whose plural isn't just an added s.
var irregular = map[string]string{
	"leaf": "leaves", "loaf": "loaves", "half": "halves", "knife": "knives",
	"potato": "potatoes", "tomato": "tomatoes", "mango": "mangoes",
	"radish": "radishes", "peach": "peaches", "squash": "squashes",
	"box": "boxes", "dish": "dishes", "radicchio": "radicchio", "fish": "fish",
}

// inflect makes the last word of a name plural or singular, for whole
// count lines like "1 onion". It leaves words it isn't sure about alone.
func inflect(name string, plural bool) string {
	i := strings.LastIndexByte(name, ' ') + 1
	word := name[i:]
	lower := strings.ToLower(word)
	if lower != word || len(word) < 3 {
		return name // capitals or short words: probably not a plain noun
	}
	if plural {
		if p, ok := irregular[word]; ok {
			return name[:i] + p
		}
		switch {
		case strings.HasSuffix(word, "s"):
			return name
		case strings.HasSuffix(word, "y") && !strings.ContainsRune("aeiou", rune(word[len(word)-2])):
			return name[:i] + word[:len(word)-1] + "ies"
		}
		return name[:i] + word + "s"
	}
	for one, many := range irregular {
		if word == many {
			return name[:i] + one
		}
	}
	switch {
	case strings.HasSuffix(word, "ies"):
		return name[:i] + word[:len(word)-3] + "y"
	case strings.HasSuffix(word, "ss"):
		return name
	case strings.HasSuffix(word, "s"):
		return name[:i] + word[:len(word)-1]
	}
	return name
}
