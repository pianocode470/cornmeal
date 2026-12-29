package pdftext

import (
	"encoding/hex"
	"io"
	"regexp"
	"strings"
	"unicode/utf16"

	"github.com/ledongthuc/pdf"
)

// maxUnicodeMap caps how much of a font's letter table is read. Real ones
// are a few kilobytes.
const maxUnicodeMap = 4 << 20

// unicodeMap is a font's own table (its ToUnicode CMap) of which letter each
// of its numbers stands for.
type unicodeMap struct {
	chars  map[int]string
	ranges []unicodeRange
}

type unicodeRange struct {
	lo, hi int
	first  []uint16 // the letter for lo; the last unit counts up from there
}

var unicodeMapToken = regexp.MustCompile(`<[0-9A-Fa-f\s]*>|\[|\]|\b(?:begin|end)bf(?:char|range)\b`)

func readUnicodeMap(v pdf.Value) *unicodeMap {
	rd := v.Reader()
	defer rd.Close()
	b, err := io.ReadAll(io.LimitReader(rd, maxUnicodeMap))
	if err != nil {
		return nil
	}
	return parseUnicodeMap(string(b))
}

// parseUnicodeMap reads the two kinds of entries a table has:
//
//	beginbfchar  <code> <letter>
//	beginbfrange <from> <to> <letter for from>, or <from> <to> [<letter> ...]
func parseUnicodeMap(s string) *unicodeMap {
	m := &unicodeMap{chars: map[int]string{}}
	section := ""
	var row []string // hex strings of the entry being read
	inList := false
	for _, tok := range unicodeMapToken.FindAllString(s, -1) {
		switch tok[0] {
		case 'b', 'e':
			section, row, inList = strings.TrimPrefix(tok, "beginbf"), nil, false
			continue
		case '[':
			inList = true
			continue
		case ']':
			if inList && section == "range" && len(row) >= 2 {
				lo := code(row[0])
				for i, letter := range row[2:] {
					m.chars[lo+i] = string(utf16.Decode(units(letter)))
				}
			}
			row, inList = nil, false
			continue
		}
		row = append(row, tok)
		switch {
		case section == "char" && len(row) == 2:
			m.chars[code(row[0])] = string(utf16.Decode(units(row[1])))
			row = nil
		case section == "range" && !inList && len(row) == 3:
			if first := units(row[2]); len(first) > 0 {
				m.ranges = append(m.ranges, unicodeRange{code(row[0]), code(row[1]), first})
			}
			row = nil
		}
	}
	if len(m.chars) == 0 && len(m.ranges) == 0 {
		return nil
	}
	return m
}

func (m *unicodeMap) lookup(c int) (string, bool) {
	if m == nil {
		return "", false
	}
	if s, ok := m.chars[c]; ok {
		return s, true
	}
	for _, r := range m.ranges {
		if r.lo <= c && c <= r.hi {
			u := append([]uint16(nil), r.first...)
			u[len(u)-1] += uint16(c - r.lo)
			s := string(utf16.Decode(u))
			m.chars[c] = s // remembered, since pages repeat their letters
			return s, true
		}
	}
	return "", false
}

func hexBytes(tok string) []byte {
	digits := strings.Join(strings.Fields(strings.Trim(tok, "<>")), "")
	if len(digits)%2 == 1 {
		digits += "0"
	}
	b, _ := hex.DecodeString(digits)
	return b
}

func code(tok string) int {
	n := 0
	for _, c := range hexBytes(tok) {
		n = (n<<8 | int(c)) & 0xFFFFFF
	}
	return n
}

func units(tok string) []uint16 {
	b := hexBytes(tok)
	if len(b) == 1 {
		return []uint16{uint16(b[0])}
	}
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
	}
	return u
}
