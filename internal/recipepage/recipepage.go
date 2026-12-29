// Package recipepage reads "recipe pages": PDFs laid out in one fixed way so
// they can be imported exactly, with nothing guessed. People get them by
// giving their own AI a photo or scan and the Cornmeal recipe prompt.
//
// The layout, as lines of text:
//
//	RECIPE FOR IMPORT
//	Title: Lentil Soup
//	Serves: 4                      (optional)
//	Source: https://example.com    (optional, a web address)
//	Ingredients
//	- 2 cups lentils
//	- For the topping:             (a group label ends with a colon)
//	- 1/2 cup yogurt
//	Instructions
//	1. Rinse the lentils.
//	2. Simmer for 30 minutes.
//	END OF RECIPE
//
// Lines may wrap, and an AI's formatting around them (bold, other bullets,
// page numbers) doesn't matter. Anything that could make the recipe wrong
// does: a page that is cut off, skips a step or lost characters is refused
// with a Problem saying why, never imported half-right.
//
// The prompt that asks for this layout is not part of this repository. A change here has to keep reading pages made with it.
package recipepage

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	startMark = "RECIPE FOR IMPORT"
	endMark   = "END OF RECIPE"
)

// Recipe is what a page says, as plain text.
type Recipe struct {
	Title       string
	Servings    string
	SourceURL   string
	Ingredients []string
	Steps       []string
}

// Problem says, in words for the person, why a recipe page can't be used.
type Problem string

func (p Problem) Error() string { return string(p) }

func problem(what string) Problem {
	return Problem("This recipe page can't be imported because " + what + ". Ask your AI to make the PDF again, then add the new one.")
}

// Limits keep a strange file from producing an absurd recipe. Going over one
// is a Problem, since cutting text short could drop part of a step.
const (
	maxTitle       = 200
	maxServings    = 60
	maxURL         = 2000
	maxIngredients = 200
	maxIngredient  = 500
	maxSteps       = 100
	maxStep        = 3000
	maxLabel       = 60
)

var (
	field = regexp.MustCompile(`(?i)^[*_#\s]*(title|serves|servings|source)\s*[*_]*\s*:\s*[*_]*\s*(.*)$`)
	// Details an AI may add on its own. They aren't kept, and must not be
	// taken for the rest of a title or serving size that wrapped.
	extraField = regexp.MustCompile(`(?i)^(?:prep|cook|total|active|rest|yield|author|by|category|course|cuisine|description|difficulty|calories|notes?)\b[^:]{0,20}:`)
	bullet     = regexp.MustCompile(`^(?:[-–—−*•●○◦▪‣·]|o\s)\s*`)
	// "1. Mix", or "1.Mix" from PDF tools that draw the number separately,
	// but not "1.5 cups".
	number     = regexp.MustCompile(`^(\d{1,3})\s*[.)](?:\s+(.*)|(\D.*)|)$`)
	pageNumber = regexp.MustCompile(`(?i)^page \d+(?: ?(?:of|/) ?\d+)?$`)
	loneNumber = regexp.MustCompile(`^[-–— ]*(\d+)[-–— ]*$`)
)

// IsMark reports whether a line is one of the two that frame a recipe page.
func IsMark(line string) bool { return is(line, startMark) || is(line, endMark) }

// Is reports whether the PDF is meant to be a recipe page, well made or not.
func Is(pages [][]string) bool {
	end, title := false, false
	for _, page := range pages {
		for _, l := range page {
			if is(l, startMark) {
				return true
			}
			end = end || is(l, endMark)
			m := field.FindStringSubmatch(l)
			title = title || (m != nil && strings.EqualFold(m[1], "title"))
		}
	}
	return end && title
}

// Parse reads a recipe page from its pages of text lines. Every error it
// returns is a Problem.
func Parse(pages [][]string) (Recipe, error) {
	lines, err := body(pages)
	if err != nil {
		return Recipe{}, err
	}
	ing, steps := -1, -1
	for i, l := range lines {
		switch {
		case ing < 0 && is(l, "INGREDIENTS"):
			ing = i
		case ing >= 0 && steps < 0 && (is(l, "INSTRUCTIONS") || is(l, "DIRECTIONS")):
			steps = i
		}
	}
	if ing < 0 {
		return Recipe{}, problem(`it has no "Ingredients" heading on a line of its own`)
	}
	if steps < 0 {
		return Recipe{}, problem(`it has no "Instructions" heading on a line of its own`)
	}
	r, err := header(lines[:ing])
	if err != nil {
		return Recipe{}, err
	}
	if r.Ingredients, err = ingredients(lines[ing+1 : steps]); err != nil {
		return Recipe{}, err
	}
	if r.Steps, err = instructions(lines[steps+1:]); err != nil {
		return Recipe{}, err
	}
	return r, nil
}

// body returns the lines between the marks, without page numbers.
func body(pages [][]string) ([]string, error) {
	var out []string
	titles, ended := 0, false
	for p, page := range pages {
		for i, l := range page {
			l = clean(l)
			edge := i == 0 || i == len(page)-1
			m := loneNumber.FindStringSubmatch(l)
			switch {
			case l == "", pageNumber.MatchString(l):
				continue
			case edge && len(pages) > 1 && m != nil && m[1] == strconv.Itoa(p+1):
				continue // a bare page number at the top or bottom
			case is(l, startMark):
				if titles == 0 {
					out = nil // anything above the recipe is chat
				}
				continue
			case is(l, endMark):
				ended = true
				continue
			}
			if f := field.FindStringSubmatch(l); f != nil && strings.EqualFold(f[1], "title") {
				titles++
			}
			if titles > 1 {
				return nil, Problem("This PDF holds more than one recipe, and each needs a PDF of its own. Ask your AI for one PDF per recipe, then add the new ones.")
			}
			if ended {
				continue
			}
			// A "•" is fine as the mark in front of an ingredient, but further
			// in it is what some tools draw for a letter they lack.
			if lostCharacters(bullet.ReplaceAllString(l, "")) {
				return nil, problem(`some characters, often fractions like ½, came out as boxes. Tell your AI to write them like 1/2`)
			}
			out = append(out, l)
		}
	}
	if !ended {
		return nil, problem(`its last line, "END OF RECIPE", is missing, so part of the recipe may be cut off`)
	}
	return out, nil
}

func header(lines []string) (Recipe, error) {
	var r Recipe
	var source string
	var into *string // the field that a wrapped line goes on with
	for _, l := range lines {
		if m := field.FindStringSubmatch(l); m != nil {
			switch strings.ToLower(m[1]) {
			case "title":
				into = &r.Title
			case "source":
				into = &source
			default:
				into = &r.Servings
			}
			*into = plain(m[2])
			continue
		}
		switch {
		case extraField.MatchString(l):
			into = nil
		case into == &source:
			source += l // an address wraps without a space
		case into != nil:
			*into = join(*into, plain(l))
		}
	}
	if r.Title == "" {
		return Recipe{}, problem(`it has no "Title:" line`)
	}
	if long(r.Title, maxTitle) || long(r.Servings, maxServings) {
		return Recipe{}, problem("its title or serving size is far too long")
	}
	r.SourceURL = webAddress(source)
	return r, nil
}

// ingredients reads the dashed list. A line without a dash goes on from the
// one before, unless it is a group label.
func ingredients(lines []string) ([]string, error) {
	var out []string
	dashes := 0
	for _, l := range lines {
		rest := bullet.ReplaceAllString(l, "")
		label := strings.HasSuffix(plain(l), ":") && !long(l, maxLabel) && startsUpper(plain(l))
		switch {
		case rest != l:
			dashes++
			out = append(out, plain(rest))
		case label:
			out = append(out, plain(l))
		case len(out) == 0:
			return nil, problem("its ingredients aren't a list with a dash in front of each one")
		default:
			out[len(out)-1] = join(out[len(out)-1], plain(l))
		}
	}
	if dashes == 0 {
		return nil, problem("its ingredients aren't a list with a dash in front of each one")
	}
	if len(out) > maxIngredients {
		return nil, problem("it has far too many ingredients")
	}
	for _, l := range out {
		if l == "" {
			return nil, problem("one of its ingredients is empty")
		}
		if long(l, maxIngredient) {
			return nil, problem("one of its ingredients is far too long")
		}
	}
	return out, nil
}

// instructions reads the numbered list. A line is a new step only when its
// number is the next one, so "350. Then" at the start of a wrapped line stays
// where it belongs. Numbers may start over for another part of the recipe.
func instructions(lines []string) ([]string, error) {
	var out []string
	last := 0
	label := ""
	for i, l := range lines {
		l = strings.TrimLeft(l, "*_# ")
		n, rest := 0, ""
		if m := number.FindStringSubmatch(l); m != nil {
			n, _ = strconv.Atoi(m[1])
			rest = plain(m[2] + m[3])
		}
		done := len(out) == 0 || endsSentence(out[len(out)-1])
		switch {
		case n == last+1, n == 1 && done:
			if label != "" {
				rest = label + " " + rest
				label = ""
			}
			out = append(out, rest)
			last = n
		case n == last+2 && (done || startsUpper(rest)):
			return nil, problem(fmt.Sprintf("step %d is missing", last+1))
		case done && strings.HasSuffix(plain(l), ":") && !long(l, maxLabel) && i+1 < len(lines) && number.MatchString(lines[i+1]):
			label = plain(l) // "For the sauce:" above its first step
		case len(out) == 0:
			return nil, problem("its instructions aren't numbered 1, 2, 3")
		default:
			out[len(out)-1] = join(out[len(out)-1], plain(l))
		}
	}
	if len(out) == 0 {
		return nil, problem("it has no instructions")
	}
	if len(out) > maxSteps {
		return nil, problem("it has far too many steps")
	}
	for i, s := range out {
		if s == "" {
			return nil, problem(fmt.Sprintf("step %d is empty", i+1))
		}
		if long(s, maxStep) {
			return nil, problem(fmt.Sprintf("step %d is far too long", i+1))
		}
	}
	return out, nil
}

// is compares a line to a mark or heading, ignoring case and any decoration
// around it ("**Ingredients:**", "--- END OF RECIPE ---").
func is(line, want string) bool {
	line = strings.TrimFunc(line, func(r rune) bool { return !unicode.IsLetter(r) })
	return strings.EqualFold(strings.Join(strings.Fields(line), " "), want)
}

// plain drops Markdown bold that an AI left in the text.
func plain(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(s, "**", ""))
}

// clean collapses spaces and drops invisible characters, such as ones that
// change the text's direction and could disguise it.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// lostCharacters spots what PDF tools draw for a letter their font lacks.
func lostCharacters(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool {
		return r == '■' || r == '□' || r == '▯' || r == '•' || r == unicode.ReplacementChar || unicode.IsControl(r)
	})
}

// join joins a wrapped line to the one before, without a space when a word
// was split at its hyphen ("all-" + "purpose flour").
func join(a, b string) string {
	if a == "" || b == "" {
		return a + b
	}
	if head, ok := strings.CutSuffix(a, "-"); ok {
		if r, _ := utf8.DecodeLastRuneInString(head); unicode.IsLetter(r) {
			return a + b
		}
	}
	return a + " " + b
}

func long(s string, limit int) bool { return utf8.RuneCountInString(s) > limit }

func startsUpper(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsUpper(r)
}

func endsSentence(s string) bool {
	s = strings.TrimRight(s, `)"'”’`)
	return s == "" || strings.ContainsRune(".!?:", rune(s[len(s)-1]))
}

// webAddress keeps only plain http and https addresses.
func webAddress(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > maxURL || strings.ContainsAny(s, " <>\"") {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return ""
	}
	return u.String()
}
