package pdftext

import (
	"errors"
	"math"
	"strings"
	"unicode"

	"github.com/ledongthuc/pdf"
)

// This file walks a page's drawing instructions and collects its text. The
// PDF library has a walker of its own, but it reads web fonts wrongly: when a
// font has its own numbering for its letters, as fonts embedded by Chrome
// often do, it ignores the table that says which letter each number means. It
// also skips text inside "forms", which browsers use for faded text, and
// gives no letter widths for most embedded fonts.

// Limits on hostile files. Forms can contain each other, so a small file
// could otherwise ask for endless work.
const (
	maxFormDepth = 8
	maxForms     = 2000    // per page
	maxPieces    = 500_000 // letters per page
	maxSaves     = 1000    // nested graphics states
)

var errTooComplex = errors.New("the page is too complex")

// bullet is what a drawn list bullet is read as.
const bullet = "•"

// matrix is a PDF transform: x' = a·x + c·y + e, y' = b·x + d·y + f.
type matrix struct{ a, b, c, d, e, f float64 }

var identity = matrix{a: 1, d: 1}

// then returns the transform that applies m first and n second.
func (m matrix) then(n matrix) matrix {
	return matrix{
		m.a*n.a + m.b*n.c, m.a*n.b + m.b*n.d,
		m.c*n.a + m.d*n.c, m.c*n.b + m.d*n.d,
		m.e*n.a + m.f*n.c + n.e, m.e*n.b + m.f*n.d + n.f,
	}
}

func (m matrix) apply(x, y float64) (float64, float64) {
	return m.a*x + m.c*y + m.e, m.b*x + m.d*y + m.f
}

// graphics is the part of the PDF graphics state that places text.
type graphics struct {
	ctm                  matrix
	font                 *font
	size                 float64
	charSpace, wordSpace float64
	scale                float64
	leading, rise        float64
}

type walker struct {
	// onImage, when set, is told about each picture and where it is drawn: its
	// corners are the unit square after the transform.
	onImage func(image pdf.Value, at matrix)

	texts []pdf.Text
	forms int
}

// pageTexts returns every letter on the page with its position and width.
func pageTexts(p pdf.Page) []pdf.Text {
	contents := p.V.Key("Contents")
	if contents.IsNull() {
		return nil
	}
	w := &walker{}
	w.walk(contents, p.Resources(), graphics{ctm: identity, scale: 1}, 0)
	return w.texts
}

func (w *walker) walk(stream, resources pdf.Value, g graphics, depth int) {
	var saved []graphics
	fonts := map[string]*font{}
	tm, line := identity, identity
	var path box

	nextLine := func(x, y float64) {
		line = matrix{1, 0, 0, 1, x, y}.then(line)
		tm = line
	}
	show := func(s string) {
		if g.font == nil {
			return
		}
		for _, gl := range g.font.glyphs(s) {
			if len(w.texts) >= maxPieces {
				panic(errTooComplex)
			}
			at := tm.then(g.ctm)
			x, y := at.apply(0, g.rise)
			w.texts = append(w.texts, pdf.Text{
				S: gl.text, X: x, Y: y,
				W:        gl.width * g.size * g.scale * math.Hypot(at.a, at.b),
				FontSize: math.Abs(g.size) * math.Hypot(at.c, at.d),
			})
			if g.font.noWidths {
				// Where the next letter goes isn't known, so the whole run
				// stays at one spot and keeps the order it was written in.
				// Spacing alone could move letters back over earlier ones.
				continue
			}
			advance := gl.width*g.size + g.charSpace
			if gl.space {
				advance += g.wordSpace
			}
			tm = matrix{1, 0, 0, 1, advance * g.scale, 0}.then(tm)
		}
	}

	pdf.Interpret(stream, func(stk *pdf.Stack, op string) {
		args := make([]pdf.Value, stk.Len())
		for i := len(args) - 1; i >= 0; i-- {
			args[i] = stk.Pop()
		}
		num := func(i int) float64 {
			if i < len(args) {
				return args[i].Float64()
			}
			return 0
		}
		switch op {
		case "q":
			if len(saved) >= maxSaves {
				panic(errTooComplex)
			}
			saved = append(saved, g)
		case "Q":
			if n := len(saved); n > 0 {
				g, saved = saved[n-1], saved[:n-1]
			}
		case "cm":
			g.ctm = matrix{num(0), num(1), num(2), num(3), num(4), num(5)}.then(g.ctm)

		case "BT":
			tm, line = identity, identity
		case "Tf":
			if len(args) != 2 {
				return
			}
			name := args[0].Name()
			if fonts[name] == nil {
				fonts[name] = newFont(resources.Key("Font").Key(name))
			}
			g.font, g.size = fonts[name], num(1)
		case "Tc":
			g.charSpace = num(0)
		case "Tw":
			g.wordSpace = num(0)
		case "Tz":
			g.scale = num(0) / 100
		case "TL":
			g.leading = num(0)
		case "Ts":
			g.rise = num(0)
		case "Tm":
			line = matrix{num(0), num(1), num(2), num(3), num(4), num(5)}
			tm = line
		case "Td":
			nextLine(num(0), num(1))
		case "TD":
			g.leading = -num(1)
			nextLine(num(0), num(1))
		case "T*":
			nextLine(0, -g.leading)
		case "Tj", "'", `"`:
			if len(args) == 0 {
				return
			}
			if op == `"` {
				g.wordSpace, g.charSpace = num(0), num(1)
			}
			if op != "Tj" {
				nextLine(0, -g.leading)
			}
			show(args[len(args)-1].RawString())
		case "TJ":
			if len(args) == 0 {
				return
			}
			for i := 0; i < args[0].Len(); i++ {
				v := args[0].Index(i)
				if v.Kind() == pdf.String {
					show(v.RawString())
					continue
				}
				move := -v.Float64() / 1000 * g.size * g.scale
				if move < 0 && g.font != nil && g.font.noWidths {
					continue // see show
				}
				tm = matrix{1, 0, 0, 1, move, 0}.then(tm)
			}

		case "m", "l":
			path.add(g.ctm, num(0), num(1))
		case "c":
			path.add(g.ctm, num(0), num(1))
			path.add(g.ctm, num(2), num(3))
			path.add(g.ctm, num(4), num(5))
			path.curved = true
		case "v", "y":
			path.add(g.ctm, num(0), num(1))
			path.add(g.ctm, num(2), num(3))
			path.curved = true
		case "re":
			path.add(g.ctm, num(0), num(1))
			path.add(g.ctm, num(0)+num(2), num(1)+num(3))
		case "f", "F", "f*":
			if t, ok := path.bullet(); ok && len(w.texts) < maxPieces {
				w.texts = append(w.texts, t)
			}
			path = box{}
		case "S", "s", "B", "B*", "b", "b*", "n":
			path = box{}

		case "Do":
			if len(args) == 0 || depth >= maxFormDepth {
				return
			}
			form := resources.Key("XObject").Key(args[0].Name())
			if w.onImage != nil && form.Key("Subtype").Name() == "Image" {
				w.onImage(form, g.ctm)
			}
			if form.Key("Subtype").Name() != "Form" {
				return
			}
			if w.forms++; w.forms > maxForms {
				panic(errTooComplex)
			}
			inner := g
			if m := form.Key("Matrix"); m.Len() == 6 {
				inner.ctm = matrix{
					m.Index(0).Float64(), m.Index(1).Float64(), m.Index(2).Float64(),
					m.Index(3).Float64(), m.Index(4).Float64(), m.Index(5).Float64(),
				}.then(g.ctm)
			}
			res := form.Key("Resources")
			if res.IsNull() {
				res = resources
			}
			w.walk(form, res, inner, depth+1)
		}
	})
}

// box is the outline of the shape being drawn.
type box struct {
	x0, y0, x1, y1 float64
	started        bool
	curved         bool
}

func (b *box) add(m matrix, x, y float64) {
	x, y = m.apply(x, y)
	if !b.started {
		b.x0, b.x1, b.y0, b.y1, b.started = x, x, y, y, true
		return
	}
	b.x0, b.x1 = min(b.x0, x), max(b.x1, x)
	b.y0, b.y1 = min(b.y0, y), max(b.y1, y)
}

// bullet reports whether the shape is a list bullet: browsers draw those as
// small filled circles rather than as text.
func (b *box) bullet() (pdf.Text, bool) {
	w, h := b.x1-b.x0, b.y1-b.y0
	if !b.curved || w < 1.5 || w > 6 || math.Abs(w-h) > 0.15*w {
		return pdf.Text{}, false
	}
	// A bullet is about a third as wide as the text beside it is tall, and
	// its middle sits one bullet-width above the line the letters stand on.
	return pdf.Text{S: bullet, X: b.x0, Y: (b.y0+b.y1)/2 - w, W: w, FontSize: 3 * w}, true
}

// glyph is one drawn letter. Its width is a share of the font size.
type glyph struct {
	text  string
	width float64
	space bool // the one-byte space, which word spacing widens
}

type font struct {
	lib       pdf.Font
	wide      bool // letters are numbered with two bytes
	legacy    bool // an older East Asian encoding, which the library decodes
	unicode   *unicodeMap
	unit      float64 // what one unit of width is worth
	first     int
	widths    []float64
	cidWidths map[int]float64
	cidWidth  float64

	// standard gives the widths of a font every PDF reader knows, such as
	// Helvetica, when the file leaves them out.
	standard func(code byte) float64
	noWidths bool // the widths aren't known at all
	// symbols says what the codes of a symbol font mean, when the file
	// doesn't.
	symbols func(code byte) string
}

func newFont(v pdf.Value) *font {
	f := &font{lib: pdf.Font{V: v}, unit: 0.001}
	if t := v.Key("ToUnicode"); t.Kind() == pdf.Stream {
		f.unicode = readUnicodeMap(t)
	}
	switch v.Key("Subtype").Name() {
	case "Type0":
		switch v.Key("Encoding").Name() {
		case "Identity-H", "Identity-V":
			f.wide = true
			f.readCIDWidths(v.Key("DescendantFonts").Index(0))
		default:
			f.legacy = true
		}
		return f
	case "Type3":
		if m := v.Key("FontMatrix"); m.Len() == 6 {
			f.unit = math.Abs(m.Index(0).Float64())
		}
	}
	f.first, f.widths = f.lib.FirstChar(), f.lib.Widths()
	name := v.Key("BaseFont").Name()
	if len(f.widths) == 0 {
		f.standard = standardWidths(name)
		f.noWidths = f.standard == nil
	}
	if f.unicode == nil {
		switch {
		case strings.HasSuffix(name, "ZapfDingbats"):
			f.symbols = dingbat
		case name == "Symbol":
			f.symbols = symbol
		}
	}
	return f
}

// dingbat reads the ZapfDingbats font, whose letters are all pictures. Read
// as plain letters they'd be wrong in a way nobody would notice: a tool whose
// main font lacks ⅓ may draw a box with this font's "n", and "⅓ cup" would
// become "n cup".
func dingbat(code byte) string {
	switch code {
	case ' ':
		return " "
	case 'l', 'm':
		return bullet
	case 'n':
		return "■"
	case 'o', 'p', 'q', 'r':
		return "□"
	}
	return ""
}

// symbol reads the few signs of the Symbol font that recipes use. The rest
// are mostly Greek, and are marked as unknown.
func symbol(code byte) string {
	switch {
	case code == ' ', code >= '0' && code <= '9', strings.IndexByte("()+,-./:;=%", code) >= 0:
		return string(rune(code))
	case code == 0xb7:
		return bullet
	case code == 0xa4:
		return "/"
	case code == 0xb0:
		return "°"
	case code == 0xb4:
		return "×"
	}
	return string(unicode.ReplacementChar)
}

// readCIDWidths reads the two layouts a PDF may use for the widths of a
// two-byte font: "first [w w w]" and "first last w".
func (f *font) readCIDWidths(d pdf.Value) {
	f.cidWidth = 1000
	if dw := d.Key("DW"); !dw.IsNull() {
		f.cidWidth = dw.Float64()
	}
	f.cidWidths = map[int]float64{}
	w := d.Key("W")
	for i := 0; i+1 < w.Len(); {
		first := int(w.Index(i).Int64())
		if list := w.Index(i + 1); list.Kind() == pdf.Array {
			for j := 0; j < list.Len(); j++ {
				f.cidWidths[first+j] = list.Index(j).Float64()
			}
			i += 2
			continue
		}
		last := min(int(w.Index(i+1).Int64()), 0xFFFF)
		for c := max(first, 0); c <= last; c++ {
			f.cidWidths[c] = w.Index(i + 2).Float64()
		}
		i += 3
	}
}

func (f *font) glyphs(s string) []glyph {
	var out []glyph
	if f.legacy {
		for _, r := range f.decode(s) {
			out = append(out, glyph{text: printable(string(r)), width: 1})
		}
		return out
	}
	if f.wide {
		for ; len(s) >= 2; s = s[2:] {
			code := int(s[0])<<8 | int(s[1])
			width, ok := f.cidWidths[code]
			if !ok {
				width = f.cidWidth
			}
			text, ok := f.unicode.lookup(code)
			if !ok {
				text = string(unicode.ReplacementChar)
			}
			out = append(out, glyph{text: printable(text), width: width * f.unit})
		}
		return out
	}
	for i := 0; i < len(s); i++ {
		code := int(s[i])
		text, ok := f.unicode.lookup(code)
		if !ok {
			if f.symbols != nil {
				text = f.symbols(s[i])
			} else {
				text = f.decode(s[i : i+1])
			}
		}
		var width float64
		if j := code - f.first; j >= 0 && j < len(f.widths) {
			width = f.widths[j] * f.unit
		} else if f.standard != nil {
			width = f.standard(s[i])
		}
		out = append(out, glyph{text: printable(text), width: width, space: code == ' '})
	}
	return out
}

// decode uses the library's tables for the standard PDF encodings.
func (f *font) decode(s string) string {
	if enc := f.lib.Encoder(); enc != nil {
		return enc.Decode(s)
	}
	return s
}

// joined are letters some fonts draw as one. Search and the grocery list need
// them apart, or "flour" isn't found in "ﬂour".
var joined = strings.NewReplacer("ﬀ", "ff", "ﬁ", "fi", "ﬂ", "fl", "ﬃ", "ffi", "ﬄ", "ffl")

// printable drops the private code points that icon fonts use: they mean
// nothing outside the font. Two codes are kept as the bullets they are, since
// they mark where a list item starts: the one Word draws with its Symbol font,
// and 0x7F, which the PDF format shows as a bullet and some tools rely on.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\uf0b7' || r == 0x7f {
			return '•'
		}
		if unicode.Is(unicode.Co, r) {
			return -1
		}
		return r
	}, joined.Replace(s))
}
