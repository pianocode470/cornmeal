// Package pdftext reads the text layer of a digital PDF, line by line, so a
// recipe that was saved or printed to PDF can be read without AI.
//
// Files reach this package only after importer.Check has passed them, so
// they are already known to be unencrypted, script-free and small.
package pdftext

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/ledongthuc/pdf"

	"github.com/pianocode470/cornmeal/internal/recipepage"
)

// ErrUnreadable means the PDF could not be parsed at all.
var ErrUnreadable = errors.New("the PDF could not be read")

// Document is the text of a PDF: for each page, its lines from top to bottom.
type Document struct {
	Pages [][]string

	// Headline is the largest text on the first page, usually the recipe's
	// name. Empty when nothing stands out.
	Headline string

	// PageURL is the web address a browser printed at the edge of the page.
	PageURL string

	// Producer is the program that says it made the PDF.
	Producer string
}

// PrintedAsPictures reports whether the PDF came from Windows' "Microsoft
// Print to PDF" printer with no text in it. Browsers send that printer a
// drawing of each letter, so a web page printed with it looks normal but has
// nothing to read. The same page saved with "Save as PDF" keeps its text.
func (d Document) PrintedAsPictures() bool {
	return !d.Usable() && strings.Contains(strings.ToLower(d.Producer), "microsoft: print to pdf")
}

// Lines returns the lines of all pages, in reading order.
func (d Document) Lines() []string {
	var out []string
	for _, p := range d.Pages {
		out = append(out, p...)
	}
	return out
}

// Text returns all lines joined with newlines, pages separated by a blank line.
func (d Document) Text() string {
	parts := make([]string, len(d.Pages))
	for i, p := range d.Pages {
		parts[i] = strings.Join(p, "\n")
	}
	return strings.Join(parts, "\n\n")
}

// Letters counts the letters in the document.
func (d Document) Letters() int {
	n := 0
	for _, p := range d.Pages {
		for _, l := range p {
			for _, r := range l {
				if unicode.IsLetter(r) {
					n++
				}
			}
		}
	}
	return n
}

// minLetters is about two short lines of text. A scan or photo saved as a
// PDF has none; a real recipe has hundreds.
const minLetters = 80

// Usable reports whether the PDF has a real text layer worth reading. When
// it doesn't (a scan or a photo), there is nothing to read.
// Text full of replacement characters means the fonts have no Unicode map,
// which reads as garbage, so it counts as unusable too.
func (d Document) Usable() bool {
	letters, bad := 0, 0
	for _, p := range d.Pages {
		for _, l := range p {
			for _, r := range l {
				switch {
				case r == unicode.ReplacementChar || (unicode.IsControl(r) && r != '\t'):
					bad++
				case unicode.IsLetter(r):
					letters++
				}
			}
		}
	}
	return letters >= minLetters && bad*20 < letters
}

// Read extracts the text of every page. The parser is third-party code
// working on untrusted input, so a panic inside it is turned into
// ErrUnreadable rather than taking the server down.
func Read(data []byte) (doc Document, err error) {
	defer func() {
		if r := recover(); r != nil {
			doc, err = Document{}, ErrUnreadable
		}
	}()
	r, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return Document{}, fmt.Errorf("%w: %v", ErrUnreadable, err)
	}
	doc.Producer = r.Trailer().Key("Info").Key("Producer").Text()
	var pages [][][]segment
	for i := 1; i <= r.NumPage(); i++ {
		p := r.Page(i)
		if p.V.IsNull() {
			continue
		}
		rows := rowsOf(pageTexts(p))
		rows, url := dropPrintEdges(rows)
		if doc.PageURL == "" {
			doc.PageURL = url
		}
		pages = append(pages, rows)
	}
	// A recipe page has the same few lines on every page it's made of only
	// when it holds several recipes, and that must stay visible.
	if !isRecipePage(pages) {
		dropRepeated(pages)
	}
	if len(pages) > 0 {
		doc.Headline, _ = headline(pages[0])
	}
	for _, rows := range pages {
		doc.Pages = append(doc.Pages, arrange(rows))
	}
	return doc, nil
}

func isRecipePage(pages [][][]segment) bool {
	for _, rows := range pages {
		for _, segs := range rows {
			for _, sg := range segs {
				if recipepage.IsMark(sg.text) {
					return true
				}
			}
		}
	}
	return false
}

// rowsOf groups a page's text pieces into rows by their height on the page,
// and cuts each row into segments wherever there is a wide gap.
func rowsOf(texts []pdf.Text) [][]segment {
	pieces := slices.Clone(texts)
	// Top of the page first (PDF y grows upward), then left to right.
	slices.SortStableFunc(pieces, func(a, b pdf.Text) int {
		if c := cmpFloat(b.Y, a.Y); c != 0 {
			return c
		}
		return cmpFloat(a.X, b.X)
	})

	var rows [][]pdf.Text
	for _, t := range pieces {
		if n := len(rows); n > 0 && sameLine(rows[n-1][0], t) {
			rows[n-1] = append(rows[n-1], t)
			continue
		}
		rows = append(rows, []pdf.Text{t})
	}

	var out [][]segment
	for _, row := range rows {
		if segs := segments(row); len(segs) > 0 {
			out = append(out, segs)
		}
	}
	return out
}

var (
	printDate  = regexp.MustCompile(`^\d{1,4}[/.-]\d{1,2}[/.-]\d{1,4},? +\d{1,2}[:.]?\d{2}`)
	printCount = regexp.MustCompile(`^\d+ ?(?:/|of) ?\d+$`)
	printURL   = regexp.MustCompile(`^(?:https?|file)://[^\s…]+$`)
)

// dropPrintEdges removes the lines browsers print at the top and bottom of
// each page (date and title, address and page number), so they don't end up
// as the recipe's title or in the middle of a step. It returns the page's
// web address if one was there.
func dropPrintEdges(rows [][]segment) (kept [][]segment, url string) {
	for i, segs := range rows {
		if i >= 2 && i < len(rows)-2 {
			kept = append(kept, segs)
			continue
		}
		date, count, addr := false, false, ""
		for _, sg := range segs {
			switch {
			case printDate.MatchString(sg.text):
				date = true
			case printCount.MatchString(sg.text):
				count = true
			case printURL.MatchString(sg.text):
				addr = sg.text
			}
		}
		if date || (count && addr != "") {
			if strings.HasPrefix(addr, "http") {
				url = addr
			}
			continue
		}
		kept = append(kept, segs)
	}
	return kept, url
}

// dropRepeated removes text that sits at the very same spot on more than one
// page: page headers, and boxes that a website keeps on screen while you
// scroll, which browsers print on every page.
func dropRepeated(pages [][][]segment) {
	type spot struct {
		text string
		x, y int
	}
	at := func(sg segment) spot {
		return spot{sg.text, int(math.Round(sg.x)), int(math.Round(sg.y))}
	}
	seen := map[spot]int{}
	for _, rows := range pages {
		for _, segs := range rows {
			for _, sg := range segs {
				seen[at(sg)]++
			}
		}
	}
	for _, rows := range pages {
		for i, segs := range rows {
			rows[i] = slices.DeleteFunc(segs, func(sg segment) bool {
				// Short bits like step numbers can line up by chance.
				return seen[at(sg)] > 1 && countLetters(sg.text) >= 3
			})
		}
	}
}

// headline returns the largest text on a page and its height on the page, if
// it is clearly larger than most of the page. A title that wraps gives several rows of the same size.
func headline(rows [][]segment) (text string, y float64) {
	var sizes []float64
	largest := 0.0
	for _, segs := range rows {
		for _, sg := range segs {
			if countLetters(sg.text) >= 3 {
				sizes = append(sizes, sg.size)
				largest = max(largest, sg.size)
			}
		}
	}
	if len(sizes) == 0 {
		return "", 0
	}
	slices.Sort(sizes)
	if largest < 1.25*sizes[len(sizes)/2] {
		return "", 0
	}
	var parts []string
	for _, segs := range rows {
		big := len(segs) > 0 && segs[0].size > 0.98*largest && countLetters(segs[0].text) >= 3
		if big {
			if len(parts) == 0 {
				y = segs[0].y
			}
			parts = append(parts, segs[0].text)
		} else if len(parts) > 0 {
			break
		}
	}
	return strings.Join(parts, " "), y
}

func countLetters(s string) int {
	n := 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			n++
		}
	}
	return n
}

// arrange turns a page's rows into lines in reading order.
//
// When many rows have a segment starting at the same spot, the page is laid
// out in two columns (ingredients beside the steps is common), so the left
// column is read first and then the right.
func arrange(segRows [][]segment) []string {
	split, ok := columnStart(segRows)
	leftEdge := split
	for _, segs := range segRows {
		if len(segs) > 0 {
			leftEdge = min(leftEdge, segs[0].x)
		}
	}
	// A real column is at least two inches wide. Anything narrower is a
	// table, such as amounts lined up beside ingredient names, and must
	// stay row by row.
	if split-leftEdge < minColumnWidth {
		ok = false
	}
	// A segment belongs to the right column when it starts past the middle
	// of the left one, so a heading set a little left of the column's text
	// (like "Instructions" above numbered steps) still goes with it.
	threshold := min(split-columnSlack, (leftEdge+split)/2)
	// A real column holds a fair share of the page's words. A few short
	// labels side by side, like a "Prep / Cook / Servings" box on a whole
	// web page, are not one, and reading them as a column would also carry
	// off whatever else starts right of the middle.
	if ok {
		right, all := 0, 0
		for _, segs := range segRows {
			for _, sg := range segs {
				n := countLetters(sg.text)
				all += n
				if sg.x >= threshold {
					right += n
				}
			}
		}
		ok = right*minColumnShare >= all
	}
	if !ok {
		var out []string
		for _, segs := range segRows {
			out = appendLine(out, segs)
		}
		return out
	}
	var left, right []string
	for _, segs := range segRows {
		var l, r []segment
		for _, sg := range segs {
			if sg.x >= threshold {
				r = append(r, sg)
			} else {
				l = append(l, sg)
			}
		}
		left = appendLine(left, l)
		right = appendLine(right, r)
	}
	return append(left, right...)
}

// segment is a run of text on one row with no wide gap inside it.
type segment struct {
	x, y float64
	size float64 // of the largest letter
	text string
}

const (
	columnSlack    = 3   // points of wobble allowed in a column's left edge
	minColumnWidth = 144 // two inches, in points
	minColumnShare = 10  // a right column holds at least 1/10 of a page's letters
)

// segments joins a row's pieces into text, adding spaces at word gaps and
// cutting a new segment at gaps wider than one and a half letters.
//
// Nearly every font gives its letters' widths. A few give none: a whole run
// of text shares one starting position and relies on real space characters. For those, a run's end is estimated at half a
// letter-height per character, which is enough to tell a word that merely
// restarts after kerning from a second column far to the right.
func segments(row []pdf.Text) []segment {
	slices.SortStableFunc(row, func(a, b pdf.Text) int { return cmpFloat(a.X, b.X) })
	var out []segment
	var b strings.Builder
	var start, startY, runX, prevEnd, size, largest float64
	runChars := 0
	flush := func() {
		if s := strings.Join(strings.Fields(b.String()), " "); s != "" {
			out = append(out, segment{x: start, y: startY, size: largest, text: s})
		}
		b.Reset()
		largest = 0
	}
	for i, t := range row {
		size = math.Max(t.FontSize, 1)
		if i > 0 && t.X != runX {
			end := prevEnd
			if end <= runX { // no widths: estimate where the run ended
				end = runX + float64(runChars)*0.5*size
			}
			gap := t.X - end
			switch {
			case gap > 0 && strings.TrimSpace(b.String()) == bullet:
				b.WriteByte(' ') // a bullet stays with its line
			case gap > 1.5*size:
				flush()
			case gap > 0.2*size && prevEnd > runX:
				b.WriteByte(' ')
			}
		}
		if t.X != runX || i == 0 {
			runX, runChars = t.X, 0
		}
		if b.Len() == 0 {
			start, startY = t.X, t.Y
		}
		b.WriteString(t.S)
		if t.S != bullet && strings.TrimSpace(t.S) != "" {
			largest = math.Max(largest, t.FontSize)
		}
		runChars += len([]rune(t.S))
		prevEnd = t.X + t.W
	}
	flush()
	return out
}

// columnStart finds the left edge of a right-hand column: a position where
// a second segment starts on at least three rows.
func columnStart(rows [][]segment) (float64, bool) {
	counts := map[int]int{}
	for _, segs := range rows {
		for _, sg := range segs[min(1, len(segs)):] {
			counts[int(math.Round(sg.x))]++
		}
	}
	best, bestN := 0, 0
	for x := range counts {
		// Nearby positions count together, since edges wobble slightly.
		total := 0
		for d := -columnSlack; d <= columnSlack; d++ {
			total += counts[x+d]
		}
		if total > bestN || (total == bestN && x < best) {
			best, bestN = x, total
		}
	}
	return float64(best), bestN >= 3
}

func appendLine(out []string, segs []segment) []string {
	if len(segs) == 0 {
		return out
	}
	parts := make([]string, len(segs))
	for i, sg := range segs {
		parts[i] = sg.text
	}
	return append(out, strings.Join(parts, " "))
}

// sameLine allows a little vertical wobble, such as superscripts or mixed
// fonts, within one line.
func sameLine(a, b pdf.Text) bool {
	tol := math.Max(2, 0.3*math.Max(a.FontSize, b.FontSize))
	return math.Abs(a.Y-b.Y) <= tol
}

func cmpFloat(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
