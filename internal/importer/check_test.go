package importer

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// pdf builds a tiny PDF-shaped file around body. It is not a valid PDF for
// a viewer, but it has what the checks look at.
func pdf(body string) []byte {
	return []byte("%PDF-1.7\n" + body + "\ntrailer\n<< /Root 1 0 R >>\n%%EOF\n")
}

func pages(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "%d 0 obj << /Type /Page /Parent 2 0 R >> endobj\n", i+10)
	}
	return "2 0 obj << /Type /Pages /Count 1 >> endobj\n" + b.String()
}

func flateStream(s string) string {
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	zw.Write([]byte(s))
	zw.Close()
	return "5 0 obj << /Type /ObjStm /Filter /FlateDecode >>\nstream\r\n" + buf.String() + "\nendstream\nendobj\n"
}

func TestCheck(t *testing.T) {
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0x10, 'J', 'F', 'I', 'F'}
	tests := []struct {
		name  string
		data  []byte
		kind  string
		pages int
		err   error
	}{
		{"pdf with two pages", pdf(pages(2)), KindPDF, 2, nil},
		{"pdf with no page objects found", pdf(""), KindPDF, 1, nil},
		{"pdf with junk before header", append([]byte("junk\n"), pdf(pages(1))...), KindPDF, 1, nil},
		{"photo renamed to .pdf", jpeg, "", 0, RejectUnknown},
		{"text file named like a pdf", []byte("just some text"), "", 0, RejectUnknown},
		{"html", []byte("<!doctype html><script>alert(1)</script>"), "", 0, RejectUnknown},
		{"too big", append(pdf(""), make([]byte, MaxFileBytes)...), "", 0, RejectTooBig},
		{"too many pages", pdf(pages(MaxPages + 1)), KindPDF, 0, RejectTooMany},
		{"truncated pdf", []byte("%PDF-1.7\n1 0 obj << /Type /Page >>"), KindPDF, 0, RejectDamaged},
		{"encrypted", pdf(pages(1) + "trailer << /Encrypt 9 0 R >>"), KindPDF, 0, RejectEncrypted},
		{"javascript", pdf("1 0 obj << /OpenAction << /S /JavaScript /JS (app.alert(1)) >> >> endobj"), KindPDF, 0, RejectScripted},
		{"javascript with escaped name", pdf("1 0 obj << /S /J#61vaScript >> endobj"), KindPDF, 0, RejectScripted},
		{"launch action", pdf("1 0 obj << /S /Launch /F (calc.exe) >> endobj"), KindPDF, 0, RejectScripted},
		{"script hidden in compressed object stream", pdf(flateStream("<< /S /JavaScript /JS (x) >>")), KindPDF, 0, RejectScripted},
		{"pages counted in compressed object stream", pdf(flateStream(pages(3))), KindPDF, 3, nil},
		{"name that only starts like JS", pdf(pages(1) + "<< /JSFont 1 >>"), KindPDF, 1, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kind, n, err := Check(tt.data)
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v, want %v", err, tt.err)
			}
			if err != nil {
				var r Rejection
				if !errors.As(err, &r) {
					t.Fatalf("error %T is not a Rejection", err)
				}
				return
			}
			if kind != tt.kind || n != tt.pages {
				t.Fatalf("got %q %d pages, want %q %d", kind, n, tt.kind, tt.pages)
			}
		})
	}
}

func TestInflateBudget(t *testing.T) {
	// A stream that inflates far beyond the budget must not be read whole.
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	zw.Write(bytes.Repeat([]byte{' '}, maxInflate+(1<<20)))
	zw.Close()
	data := pdf("1 0 obj << /Filter /FlateDecode >>\nstream\n" + buf.String() + "\nendstream\nendobj\n" + flateStream("/JavaScript"))
	if _, _, err := Check(data); err != nil {
		t.Fatalf("Check: %v (the second stream is past the budget and should be skipped)", err)
	}
}
