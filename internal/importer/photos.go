package importer

import (
	"context"
	"errors"
	"image"
	"io"
	"maps"
	"slices"

	"github.com/pianocode470/cornmeal/internal/pdftext"
	"github.com/pianocode470/cornmeal/internal/photos"
)

// photoFinderVersion goes up whenever pdftext gets better at picking the
// photo of the finished dish, so PDFs are looked at again. Photos a person
// picked are never changed.
const photoFinderVersion = 2 // 2: a lone smaller photo on the first page

// findPhotos looks for a photo of the dish in the app's copy of each PDF it
// has not looked at yet. Nothing here uses AI.
func (w *Watcher) findPhotos(ctx context.Context, household int64) error {
	if w.Photos == nil {
		return nil
	}
	todo, err := w.Photos.ToSearch(ctx, household, photoFinderVersion)
	if err != nil {
		return err
	}
	for _, recipe := range slices.Sorted(maps.Keys(todo)) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		img, err := w.photoIn(ctx, household, todo[recipe])
		if err != nil {
			w.Log.Warn("could not look for a photo in a PDF", "recipe", recipe, "err", err)
		}
		err = w.Photos.Found(ctx, household, recipe, img, photoFinderVersion)
		if err != nil && !errors.Is(err, photos.ErrNotFound) {
			return err
		}
	}
	return nil
}

// photoIn returns the photo of the dish in a PDF, or nil when none stands out.
func (w *Watcher) photoIn(ctx context.Context, household, file int64) (image.Image, error) {
	f, _, err := w.Original(ctx, household, file)
	if errors.Is(err, ErrNoOriginal) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	if err != nil {
		return nil, err
	}
	found, err := pdftext.FindPhotos(data)
	if err != nil || found.Best < 0 {
		return nil, err
	}
	return found.List[found.Best].Decode()
}
