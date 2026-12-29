package importer

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

// start runs the watcher with an interval far too long to matter, so only
// ImportNow can import anything.
func (f *fixture) start() {
	f.t.Helper()
	f.w.Interval = time.Hour
	f.w.Settle = 20 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { f.w.Run(ctx); close(done) }()
	f.t.Cleanup(func() { cancel(); <-done })
}

// importNow presses the button and waits for the import to finish.
func (f *fixture) importNow() Progress {
	f.t.Helper()
	if err := f.w.ImportNow(context.Background(), f.hh); err != nil {
		f.t.Fatal(err)
	}
	if !f.w.Progress(f.hh).Scanning {
		// It may only be over already if it really ran; the counts show that.
		return f.w.Progress(f.hh)
	}
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if p := f.w.Progress(f.hh); !p.Scanning {
			return p
		}
	}
	f.t.Fatal("Import now did not finish")
	return Progress{}
}

func TestImportNow(t *testing.T) {
	f := newFixture(t)
	f.start()
	f.drop("Tikka.pdf", mustRead(t, "../pdftext/testdata/chromium-print.pdf"))
	f.drop("scan.pdf", mustRead(t, "../pdftext/testdata/image-only.pdf"))
	f.drop("printed.pdf", mustRead(t, "../pdftext/testdata/microsoft-print.pdf"))
	f.drop("locked.pdf", pdf("trailer << /Encrypt 3 0 R >>"))

	p := f.importNow()
	if p.Added != 1 || p.Rejected != 3 || p.Copying != 0 || p.FolderError {
		t.Fatalf("progress %+v", p)
	}
	if n := len(f.files()); n != 4 {
		t.Fatalf("%d files recorded, want 4", n)
	}
	// A second press finds nothing new and says so, not the old counts.
	if p := f.importNow(); p != (Progress{}) {
		t.Fatalf("second import: %+v", p)
	}
}

func TestImportNowLeavesUnfinishedCopies(t *testing.T) {
	f := newFixture(t)
	f.start()
	whole := mustRead(t, "../pdftext/testdata/chromium-print.pdf")
	// The full size is reserved, but the end hasn't arrived yet.
	half := make([]byte, len(whole))
	copy(half, whole[:len(whole)/2])
	f.drop("Tikka.pdf", half)
	if p := f.importNow(); p.Copying != 1 || p.Added+p.Rejected != 0 {
		t.Fatalf("progress %+v", p)
	}
	if n := len(f.files()); n != 0 {
		t.Fatal("a file that is still being copied was recorded")
	}
	f.drop("Tikka.pdf", whole)
	if p := f.importNow(); p.Added != 1 || p.Copying != 0 {
		t.Fatalf("progress after the copy finished %+v", p)
	}
}

func TestImportNowReportsMissingFolder(t *testing.T) {
	f := newFixture(t)
	f.start()
	os.RemoveAll(f.recipes)
	if p := f.importNow(); !p.FolderError {
		t.Fatalf("progress %+v", p)
	}
}

func TestProgressIsPerHousehold(t *testing.T) {
	f := newFixture(t)
	other := f.household("Neighbors")
	f.w.track.begin(f.hh)
	f.w.track.found(3)
	f.w.track.update(func(p *Progress) { p.File = "Secret stew.pdf" })
	if p := f.w.Progress(other); p != (Progress{}) {
		t.Fatalf("another household sees %+v", p)
	}
	if p := f.w.Progress(f.hh); !p.Scanning || p.Total != 3 || p.File != "Secret stew.pdf" {
		t.Fatalf("our progress %+v", p)
	}
	if err := f.w.ImportNow(context.Background(), other); !errors.Is(err, ErrNoFolder) {
		t.Fatalf("another household started an import: %v", err)
	}
}

func TestQuietScanKeepsLastCounts(t *testing.T) {
	f := newFixture(t)
	f.drop("Tikka.pdf", mustRead(t, "../pdftext/testdata/chromium-print.pdf"))
	f.settle()
	f.settle() // nothing new
	if p := f.w.Progress(f.hh); p.Added != 1 || p.Total != 0 || p.Scanning {
		t.Fatalf("progress %+v", p)
	}
}
