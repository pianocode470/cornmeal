package importer

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/pianocode470/cornmeal/internal/pdftext"
	"github.com/pianocode470/cornmeal/internal/recipepage"
	"github.com/pianocode470/cornmeal/internal/recipeparse"
	"github.com/pianocode470/cornmeal/internal/recipes"
)

// readWaiting reads each waiting file: it takes the PDF's text layer and
// finds the recipe in it. Files that can't be read with confidence are set
// aside with the reason, for a person to act on.
func (w *Watcher) readWaiting(ctx context.Context, household int64) error {
	files, err := w.Store.Waiting(ctx, household)
	if err != nil {
		return err
	}
	for _, f := range files {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		r, bad := w.read(f)
		if bad != nil {
			if err := w.Store.SetAside(ctx, household, f.ID, bad.status, bad.reason); err != nil {
				return err
			}
			w.Log.Info("could not read a recipe from a PDF", "file", f.OriginalName, "status", bad.status)
			continue
		}
		r.ImportFileID = f.ID
		if _, err := w.Recipes.Create(ctx, household, r); err != nil && !errors.Is(err, recipes.ErrAlreadySaved) {
			return err
		}
		if err := w.Store.SetStatus(ctx, household, f.ID, StatusDone); err != nil {
			return err
		}
		w.Log.Info("recipe saved", "file", f.OriginalName, "method", r.Method)
	}
	return nil
}

// readerVersion goes up whenever pdftext or recipeparse gets better at
// reading PDFs, so recipes read by an older version are read again.
const readerVersion = 3 // 3: whole web pages saved with Ctrl+P

// rereadOutdated reads recipes from an older version of the reader
// again, from the app's own copy of the PDF, and keeps what people changed
// (see recipes.Store.Reread).
func (w *Watcher) rereadOutdated(ctx context.Context, household int64) error {
	old, err := w.Recipes.Outdated(ctx, household, readerVersion)
	if err != nil || len(old) == 0 {
		return err
	}
	list, err := w.Store.List(ctx, household)
	if err != nil {
		return err
	}
	files := map[int64]File{}
	for _, f := range list {
		files[f.ID] = f
	}
	for _, o := range old {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		f := files[o.ImportFileID]
		r, bad := w.read(f)
		if bad != nil {
			// The old reading stays; it's the best there is.
			if err := w.Recipes.MarkReread(ctx, household, o.ID, readerVersion); err != nil {
				return err
			}
			continue
		}
		changed, err := w.Recipes.Reread(ctx, household, o.ID, r)
		if errors.Is(err, recipes.ErrNotFound) {
			continue // put in the trash just now
		}
		if err != nil {
			return err
		}
		if changed {
			w.Log.Info("recipe read again with a newer reader", "file", f.OriginalName)
		}
	}
	return nil
}

// unreadable is why a file didn't become a recipe.
type unreadable struct{ status, reason string }

// read finds the recipe in a PDF's text layer. A recipe page is held to its
// layout; anything else is read as the web page or document it is.
func (w *Watcher) read(f File) (recipes.Recipe, *unreadable) {
	if f.Kind != KindPDF || f.StoredName == "" {
		return recipes.Recipe{}, &unreadable{StatusUnread, noRecipeReason}
	}
	data, err := os.ReadFile(filepath.Join(w.DataDir, DirName, f.StoredName))
	if err != nil {
		w.Log.Error("could not read the stored copy", "file", f.OriginalName, "err", err)
		return recipes.Recipe{}, &unreadable{StatusUnread, "The server couldn't open its copy of this PDF."}
	}
	doc, err := pdftext.Read(data)
	if err != nil {
		return recipes.Recipe{}, &unreadable{StatusUnread, noRecipeReason}
	}
	if recipepage.Is(doc.Pages) {
		p, err := recipepage.Parse(doc.Pages)
		if err != nil {
			return recipes.Recipe{}, &unreadable{StatusUnread, err.Error()}
		}
		return recipes.Recipe{
			Title:         p.Title,
			Servings:      p.Servings,
			SourceURL:     p.SourceURL,
			Method:        recipes.MethodAIPage,
			ReaderVersion: readerVersion,
			Ingredients:   p.Ingredients,
			Steps:         p.Steps,
		}, nil
	}
	if doc.PrintedAsPictures() {
		return recipes.Recipe{}, &unreadable{StatusReprint, reprintReason}
	}
	if !doc.Usable() {
		return recipes.Recipe{}, &unreadable{StatusUnread, noTextReason}
	}
	p, err := recipeparse.Parse(doc.Lines(), recipeparse.Hints{Headline: doc.Headline, PageURL: doc.PageURL})
	if err != nil {
		return recipes.Recipe{}, &unreadable{StatusUnread, noRecipeReason}
	}
	return recipes.Recipe{
		Title:         p.Title,
		Servings:      p.Servings,
		SourceURL:     p.SourceURL,
		Method:        recipes.MethodPDFText,
		ReaderVersion: readerVersion,
		Ingredients:   p.Ingredients,
		Steps:         p.Steps,
	}, nil
}
