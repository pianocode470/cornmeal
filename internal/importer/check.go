package importer

import (
	"bytes"
	"compress/zlib"
	"io"
)

// KindPDF is the only kind of file imported (decided Dec 17), decided by its
// magic bytes, never by the file name's extension.
const KindPDF = "pdf"

// Limits for dropped files. Recipes are a few pages; anything far larger is
// more likely a cookbook scan or a mistake, and would cost a lot to extract.
const (
	MaxFileBytes = 50 << 20
	MaxPages     = 50

	// maxInflate caps how much compressed PDF data we unpack while looking
	// for scripts, so a small "zip bomb" PDF cannot exhaust memory.
	maxInflate = 64 << 20
)

// Rejection is a plain-language reason a file can't be imported. It is
// shown to the user, so it never includes file contents.
type Rejection string

func (r Rejection) Error() string { return string(r) }

const (
	RejectUnknown   Rejection = "This isn't a PDF file."
	RejectTooBig    Rejection = "This file is larger than 50 MB."
	RejectTooMany   Rejection = "This PDF has more than 50 pages."
	RejectEncrypted Rejection = "This PDF is password-protected or encrypted. Save an unprotected copy and drop that in instead."
	RejectScripted  Rejection = "This PDF contains scripts or actions, so it was not opened. Print it with \"Save as PDF\" as the printer and drop the new PDF in instead."
	RejectDamaged   Rejection = "This PDF looks damaged or incomplete."
)

// Sniff returns the kind of file from its first bytes, or "" if unsupported.
func Sniff(data []byte) string {
	// The PDF spec lets a header appear a little after the start.
	head := data[:min(len(data), 1024)]
	if bytes.Contains(head, []byte("%PDF-")) {
		return KindPDF
	}
	return ""
}

// Check decides whether a file can be imported and returns its kind and
// page count. A returned error is always a Rejection.
func Check(data []byte) (kind string, pages int, err error) {
	if len(data) > MaxFileBytes {
		return "", 0, RejectTooBig
	}
	kind = Sniff(data)
	if kind == "" {
		return "", 0, RejectUnknown
	}
	pages, err = checkPDF(data)
	return kind, pages, err
}

// checkPDF looks through a PDF's raw bytes and its compressed streams for
// encryption, scripts and the page count. It is deliberately not a full
// parser: it reads every name token (like /JavaScript), which catches the
// keys even inside compressed object streams or written with #xx escapes.
func checkPDF(data []byte) (int, error) {
	if !hasPDFEnd(data) {
		return 0, RejectDamaged
	}

	var f pdfFindings
	f.scan(data)
	budget := maxInflate
	for _, s := range pdfStreams(data) {
		if budget <= 0 {
			break
		}
		zr, err := zlib.NewReader(bytes.NewReader(s))
		if err != nil {
			continue // not Flate data, such as an image
		}
		out, _ := io.ReadAll(io.LimitReader(zr, int64(budget)))
		zr.Close()
		budget -= len(out)
		f.scan(out)
	}

	switch {
	case f.encrypted:
		return 0, RejectEncrypted
	case f.scripted:
		return 0, RejectScripted
	case f.pages > MaxPages:
		return 0, RejectTooMany
	}
	return max(f.pages, 1), nil
}

// hasPDFEnd reports whether data has the marker every whole PDF ends with.
func hasPDFEnd(data []byte) bool {
	return bytes.Contains(data[max(0, len(data)-2048):], []byte("%%EOF"))
}

type pdfFindings struct {
	encrypted bool
	scripted  bool
	pages     int
}

// scriptNames are dictionary keys that make a PDF run code or launch
// something when opened. Recipes never need them.
var scriptNames = map[string]bool{
	"JavaScript": true,
	"JS":         true,
	"Launch":     true,
	"XFA":        true,
	"RichMedia":  true,
}

func (f *pdfFindings) scan(b []byte) {
	prev := ""
	for i := 0; i < len(b); i++ {
		if b[i] != '/' {
			if !isPDFSpace(b[i]) {
				prev = ""
			}
			continue
		}
		name, n := readName(b[i+1:])
		i += n
		switch {
		case name == "Encrypt":
			f.encrypted = true
		case scriptNames[name]:
			f.scripted = true
		case name == "Page" && prev == "Type":
			f.pages++
		}
		prev = name
	}
}

// readName reads a PDF name after its slash, decoding #xx escapes, and
// returns the name and the number of bytes used.
func readName(b []byte) (string, int) {
	var out []byte
	i := 0
	for i < len(b) && !isPDFSpace(b[i]) && !isPDFDelim(b[i]) {
		c := b[i]
		if c == '#' && i+2 < len(b) {
			if h, ok := unhex(b[i+1], b[i+2]); ok {
				out = append(out, h)
				i += 3
				continue
			}
		}
		out = append(out, c)
		i++
	}
	return string(out), i
}

// pdfStreams returns the raw bytes of each stream ... endstream section.
func pdfStreams(data []byte) [][]byte {
	var out [][]byte
	kw, end := []byte("stream"), []byte("endstream")
	pos := 0
	for {
		i := bytes.Index(data[pos:], kw)
		if i < 0 {
			return out
		}
		start := pos + i
		pos = start + len(kw)
		if start >= 3 && string(data[start-3:start]) == "end" {
			continue
		}
		// The keyword is followed by CRLF or LF, then the data.
		if pos < len(data) && data[pos] == '\r' {
			pos++
		}
		if pos >= len(data) || data[pos] != '\n' {
			continue
		}
		pos++
		j := bytes.Index(data[pos:], end)
		if j < 0 {
			return out
		}
		out = append(out, data[pos:pos+j])
		pos += j + len(end)
	}
}

func isPDFSpace(c byte) bool {
	return c == 0 || c == '\t' || c == '\n' || c == '\f' || c == '\r' || c == ' '
}

func isPDFDelim(c byte) bool {
	switch c {
	case '(', ')', '<', '>', '[', ']', '{', '}', '/', '%':
		return true
	}
	return false
}

func unhex(a, b byte) (byte, bool) {
	x, ok1 := hexVal(a)
	y, ok2 := hexVal(b)
	return x<<4 | y, ok1 && ok2
}

func hexVal(c byte) (byte, bool) {
	switch {
	case '0' <= c && c <= '9':
		return c - '0', true
	case 'a' <= c && c <= 'f':
		return c - 'a' + 10, true
	case 'A' <= c && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}
