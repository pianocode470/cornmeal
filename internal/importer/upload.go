package importer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// ErrNoFolder means an upload arrived but no recipes folder is set up.
var ErrNoFolder = errors.New("the recipes folder is not available")

// UploadResult says what became of an uploaded PDF.
type UploadResult struct {
	File     File
	RecipeID int64 // set when the recipe was read right away
	SavedAs  string
}

// Upload imports a PDF chosen in the app. It goes through the same checks
// and fingerprint as a dropped file, so the same PDF is never imported
// twice however it arrives. An accepted PDF is also saved
// into the recipes folder, so the folder stays the one place that holds
// every recipe file; the next scan sees it there and skips it as known.
//
// The one exception is a PDF whose recipe was deleted for good: picking it
// again is how a person gets that recipe back.
//
// A rejected file is not saved to the folder, and the Rejection is
// returned so the app can say why.
func (w *Watcher) Upload(ctx context.Context, household int64, name string, data []byte) (UploadResult, error) {
	if _, _, err := Check(data); err != nil {
		return UploadResult{}, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.move()

	sum := sha256Sum(data)
	again := false // its recipe was deleted for good
	saved := ""
	if known, err := w.Store.Known(ctx, household, sum); err != nil {
		return UploadResult{}, err
	} else if known {
		old, inTrash, deleted, err := w.Store.past(ctx, household, sum)
		switch {
		case err != nil:
			return UploadResult{}, err
		case inTrash:
			return UploadResult{}, ErrInTrash
		case !deleted:
			return UploadResult{}, ErrKnown
		}
		again = true
		if w.Dir != "" && sameFile(filepath.Join(w.Dir, filepath.FromSlash(old)), data) {
			saved = old // still in the folder, so a second copy isn't needed
		}
	}

	if saved == "" {
		var err error
		if saved, err = w.saveToFolder(cleanName(name), data); err != nil {
			return UploadResult{}, err
		}
	}
	if again {
		if err := w.Store.forgetDeleted(ctx, household, sum); err != nil {
			return UploadResult{}, err
		}
	}
	f, err := w.record(ctx, household, saved, data)
	if err != nil {
		return UploadResult{}, err
	}
	res := UploadResult{File: f, SavedAs: saved}
	if err := w.readWaiting(ctx, household); err != nil {
		return res, err
	}
	if err := w.findPhotos(ctx, household); err != nil {
		w.Log.Error("could not look for a photo", "file", saved, "err", err)
	}
	if r, err := w.Recipes.ByImportFile(ctx, household, f.ID); err == nil {
		res.RecipeID = r
		res.File.Status = StatusDone
	} else if files, err := w.Store.List(ctx, household); err == nil {
		// It couldn't be read; say why.
		for _, g := range files {
			if g.ID == f.ID {
				res.File = g
			}
		}
	}
	return res, nil
}

// saveToFolder writes data into the top of the recipes folder under name,
// adding " (2)", " (3)" and so on rather than ever replacing a file.
func (w *Watcher) saveToFolder(name string, data []byte) (string, error) {
	if w.Dir == "" {
		return "", ErrNoFolder
	}
	base := strings.TrimSuffix(name, filepath.Ext(name))
	for i := 1; i < 1000; i++ {
		candidate := base + ".pdf"
		if i > 1 {
			candidate = fmt.Sprintf("%s (%d).pdf", base, i)
		}
		path := filepath.Join(w.Dir, candidate)
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			// The person picked a PDF that is already in the folder but not
			// imported yet: use it instead of saving a second copy.
			if sameFile(path, data) {
				return candidate, nil
			}
			continue
		}
		if err != nil {
			return "", fmt.Errorf("%w: %v", ErrNoFolder, err)
		}
		_, werr := f.Write(data)
		cerr := f.Close()
		if werr != nil || cerr != nil {
			os.Remove(path)
			return "", errors.Join(werr, cerr)
		}
		return candidate, nil
	}
	return "", errors.New("too many files with the same name")
}

// sameFile reports whether the file at path holds exactly data.
func sameFile(path string, data []byte) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(data)) {
		return false
	}
	b, err := os.ReadFile(path)
	return err == nil && bytes.Equal(b, data)
}

// cleanName turns a name from the browser into a safe, plain file name:
// no folders, no control characters, no leading dots, a sensible length.
func cleanName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r), strings.ContainsRune(`/\:*?"<>|`, r):
			return -1
		}
		return r
	}, name)
	name = strings.TrimLeft(strings.TrimSpace(name), ".")
	base := strings.TrimSpace(strings.TrimSuffix(name, filepath.Ext(name)))
	if r := []rune(base); len(r) > 100 {
		base = strings.TrimSpace(string(r[:100]))
	}
	if base == "" {
		base = "Recipe"
	}
	return base + ".pdf"
}
