package pdftext

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/ledongthuc/pdf"
)

func read(t *testing.T, name string) Document {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	d, err := Read(b)
	if err != nil {
		t.Fatalf("Read %s: %v", name, err)
	}
	return d
}

// wantInOrder checks that each line appears, in this order, in the text.
func wantInOrder(t *testing.T, d Document, want ...string) {
	t.Helper()
	text := d.Text()
	pos := 0
	for _, w := range want {
		i := strings.Index(text[pos:], w)
		if i < 0 {
			t.Fatalf("missing or out of order: %q\n--- text ---\n%s", w, text)
		}
		pos += i + len(w)
	}
}

// Both fixtures are the same recipe page (testdata/recipe.html), printed to
// PDF by Chromium and exported by LibreOffice, the two common ways people
// save a recipe from the web.
func TestChromiumPrintToPDF(t *testing.T) {
	d := read(t, "chromium-print.pdf")
	if !d.Usable() || len(d.Pages) != 1 {
		t.Fatalf("usable=%v pages=%d", d.Usable(), len(d.Pages))
	}
	// Ingredients sit beside the steps in two columns; the whole left
	// column must come before the right one.
	wantInOrder(t, d,
		"Weeknight Chicken Tikka Masala",
		"Serves 4 · Prep 15 min · Cook 30 min",
		"Ingredients",
		"1½ lb boneless",
		"Salt, to taste",
		"Instructions",
		"1. Toss the chicken with the yogurt",
		"4. Add the chicken and simmer 5 minutes more.",
	)
}

func TestLibreOfficeExport(t *testing.T) {
	d := read(t, "libreoffice.pdf")
	if !d.Usable() {
		t.Fatal("not usable")
	}
	wantInOrder(t, d,
		"Weeknight Chicken Tikka Masala",
		"Ingredients",
		"1½ lb boneless chicken thighs, cut into 1-inch pieces",
		"½ cup heavy cream",
		"Instructions",
		"2. Broil the chicken until charred in spots",
	)
}

func TestImageOnlyPDFIsNotUsable(t *testing.T) {
	d := read(t, "image-only.pdf")
	if d.Usable() {
		t.Fatalf("a scan should need vision, got text %q", d.Text())
	}
}

func TestGarbageIsUnreadable(t *testing.T) {
	for _, in := range [][]byte{nil, []byte("%PDF-1.7\nnot really\n%%EOF"), []byte("hello")} {
		if _, err := Read(in); !errors.Is(err, ErrUnreadable) {
			t.Errorf("Read(%q) err = %v, want ErrUnreadable", in, err)
		}
	}
}

func TestUsable(t *testing.T) {
	long := strings.Repeat("Simmer the sauce gently. ", 10)
	tests := []struct {
		name string
		text string
		want bool
	}{
		{"real text", long, true},
		{"too little", "Page 1", false},
		{"fonts without a unicode map", long + strings.Repeat("\uFFFD", 40), false},
	}
	for _, tt := range tests {
		d := Document{Pages: [][]string{{tt.text}}}
		if got := d.Usable(); got != tt.want {
			t.Errorf("%s: Usable = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// piece makes one text piece with a width, like most PDF writers produce.
func piece(s string, x, y float64) pdf.Text {
	return pdf.Text{S: s, X: x, Y: y, W: float64(len(s)) * 6, FontSize: 12}
}

func TestAmountsTableStaysRowByRow(t *testing.T) {
	// Amounts lined up beside names, an inch apart: a table, not columns.
	var texts []pdf.Text
	for i, row := range [][2]string{{"2 cups", "flour"}, {"1 tsp", "salt"}, {"3", "eggs"}, {"1 cup", "milk"}} {
		y := 700 - float64(i)*15
		texts = append(texts, piece(row[0], 72, y), piece(row[1], 144, y))
	}
	got := arrange(rowsOf(texts))
	want := []string{"2 cups flour", "1 tsp salt", "3 eggs", "1 cup milk"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestWordGapsBecomeSpaces(t *testing.T) {
	// Words placed separately with no space character between them.
	got := arrange(rowsOf([]pdf.Text{piece("Preheat", 72, 700), piece("the", 72+7*6+3, 700), piece("oven", 72+10*6+6, 700)}))
	if want := []string{"Preheat the oven"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// FuzzRead checks that damaged PDFs never crash or hang the reader. Plain
// `go test` runs the seeds; `go test -fuzz FuzzRead ./internal/pdftext`
// explores further.
func FuzzRead(f *testing.F) {
	for _, name := range []string{"chromium-print.pdf", "libreoffice.pdf", "image-only.pdf", "print-groups.pdf"} {
		b, err := os.ReadFile("testdata/" + name)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
		f.Add(b[:len(b)/2])
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		d, err := Read(data)
		if err == nil {
			_ = d.Text()
			_ = d.Usable()
		}
	})
}

func TestUnicodeMap(t *testing.T) {
	m := parseUnicodeMap(`1 begincodespacerange <00> <FF> endcodespacerange
2 beginbfchar <26> <004D> <8F> <00660069> endbfchar
2 beginbfrange <44> <46> <0030> <50> <51> [<0061> <0062>] endbfrange`)
	for code, want := range map[int]string{0x26: "M", 0x8F: "fi", 0x44: "0", 0x46: "2", 0x51: "b"} {
		if got, ok := m.lookup(code); !ok || got != want {
			t.Errorf("lookup(%#x) = %q, %v, want %q", code, got, ok, want)
		}
	}
	if _, ok := m.lookup(0x99); ok {
		t.Error("found a letter that isn't in the table")
	}
}

func TestPrintedAsPictures(t *testing.T) {
	words := [][]string{{strings.Repeat("Simmer the sauce gently. ", 10)}}
	const windows = "Microsoft: Print To PDF"
	for _, tt := range []struct {
		name string
		doc  Document
		want bool
	}{
		{"web page printed with it", Document{Producer: windows}, true},
		{"text printed with it", Document{Producer: windows, Pages: words}, false},
		{"a scan", Document{Producer: "Scanner"}, false},
	} {
		if got := tt.doc.PrintedAsPictures(); got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}

// Forms that draw themselves must not run forever.
func TestSelfDrawingFormStops(t *testing.T) {
	var b strings.Builder
	var offsets []int
	b.WriteString("%PDF-1.4\n")
	obj := func(s string) {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(offsets), s)
	}
	draw := strings.Repeat("/F Do ", 50)
	obj("<</Type/Catalog/Pages 2 0 R>>")
	obj("<</Type/Pages/Kids[3 0 R]/Count 1>>")
	obj("<</Type/Page/Parent 2 0 R/Contents 4 0 R/Resources<</XObject<</F 5 0 R>>>>>>")
	obj(fmt.Sprintf("<</Length %d>>stream\n%s\nendstream", len(draw), draw))
	obj(fmt.Sprintf("<</Type/XObject/Subtype/Form/BBox[0 0 9 9]/Resources<</XObject<</F 5 0 R>>>>/Length %d>>stream\n%s\nendstream", len(draw), draw))
	xref := b.Len()
	b.WriteString("xref\n0 6\n0000000000 65535 f \n")
	for _, o := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer<</Size 6/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF", xref)
	if _, err := Read([]byte(b.String())); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("err = %v, want ErrUnreadable", err)
	}
}
