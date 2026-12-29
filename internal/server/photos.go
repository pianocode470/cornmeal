package server

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/pianocode470/cornmeal/internal/auth"
	"github.com/pianocode470/cornmeal/internal/importer"
	"github.com/pianocode470/cornmeal/internal/pdftext"
	"github.com/pianocode470/cornmeal/internal/photos"
	"github.com/pianocode470/cornmeal/internal/recipes"
)

func (a *authHandlers) registerPhotos(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/recipes/{id}/photo", a.requireSession(a.getPhoto))
	mux.HandleFunc("POST /api/recipes/{id}/photo", a.requireSession(a.addPhoto))
	mux.HandleFunc("PUT /api/recipes/{id}/photo", a.requireSession(a.choosePhoto))
	mux.HandleFunc("GET /api/recipes/{id}/photo/own", a.requireSession(a.getPhoto))
	mux.HandleFunc("GET /api/recipes/{id}/pdf-photos", a.requireSession(a.listPDFPhotos))
	mux.HandleFunc("GET /api/recipes/{id}/pdf-photos/{n}", a.requireSession(a.getPDFPhoto))
}

// photoError answers for errors that are the request's fault.
func (a *authHandlers) photoError(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, photos.ErrNotFound), errors.Is(err, recipes.ErrNotFound), errors.Is(err, importer.ErrNoOriginal):
		writeError(w, http.StatusNotFound, "That photo doesn't exist.")
	case errors.Is(err, photos.ErrNotPhoto):
		writeError(w, http.StatusUnprocessableEntity, "That file isn't a photo the app can use. Try a JPEG.")
	default:
		a.fail(w, err)
	}
	return true
}

// photoWork lets one request at a time unpack photos from a PDF, so a small
// NAS isn't swamped when the app asks for all of them at once.
var photoWork sync.Mutex

func recipeID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "That recipe doesn't exist.")
		return 0, false
	}
	return id, true
}

// getPhoto sends the photo a recipe shows, or the person's own one.
func (a *authHandlers) getPhoto(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	id, ok := recipeID(w, r)
	if !ok {
		return
	}
	own := r.Pattern == "GET /api/recipes/{id}/photo/own"
	f, err := a.opts.Photos.Open(r.Context(), sess.HouseholdID, id, own)
	if a.photoError(w, err) {
		return
	}
	defer f.Close()
	if r.URL.Query().Has("v") {
		// The app adds the photo's name, which is new for every new photo.
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	}
	w.Header().Set("Content-Type", "image/jpeg")
	http.ServeContent(w, r, "", time.Time{}, f)
}

// addPhoto takes a photo from the phone's camera or gallery. The app sends it
// as a JPEG, already turned the right way up and made smaller.
func (a *authHandlers) addPhoto(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	id, ok := recipeID(w, r)
	if !ok {
		return
	}
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(2 * time.Minute))
	data, err := io.ReadAll(r.Body) // limitBody caps it
	if err != nil {
		writeError(w, http.StatusBadRequest, "That photo is too large or the upload was interrupted. Please try again.")
		return
	}
	if a.photoError(w, a.opts.Photos.AddOwn(r.Context(), sess.HouseholdID, id, data)) {
		return
	}
	a.writePhotoState(w, r, sess, id)
}

// choosePhoto switches to a photo from the PDF, the person's own, or none.
func (a *authHandlers) choosePhoto(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	id, ok := recipeID(w, r)
	if !ok {
		return
	}
	var req struct {
		Use string `json:"use"`
		N   int    `json:"n"`
	}
	if !decode(w, r, &req) {
		return
	}
	var err error
	switch req.Use {
	case photos.Own:
		err = a.opts.Photos.UseOwn(r.Context(), sess.HouseholdID, id)
	case photos.None:
		err = a.opts.Photos.UseNone(r.Context(), sess.HouseholdID, id)
	case photos.PDF:
		photoWork.Lock()
		defer photoWork.Unlock()
		var p pdftext.Photo
		if p, err = a.pdfPhoto(r, sess, id, req.N); err != nil {
			break
		}
		img, derr := p.Decode()
		if derr != nil {
			writeError(w, http.StatusUnprocessableEntity, "That photo can't be read. Pick another one.")
			return
		}
		err = a.opts.Photos.UsePDF(r.Context(), sess.HouseholdID, id, img)
	default:
		writeError(w, http.StatusBadRequest, "Pick a photo from the PDF, your own photo, or no photo.")
		return
	}
	if a.photoError(w, err) {
		return
	}
	a.writePhotoState(w, r, sess, id)
}

func (a *authHandlers) writePhotoState(w http.ResponseWriter, r *http.Request, sess auth.Session, id int64) {
	st, err := a.opts.Photos.State(r.Context(), sess.HouseholdID, id)
	if a.photoError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"photo": st.File(), "showing": st.Showing, "own": st.HasOwn})
}

// listPDFPhotos says how many photos the recipe's PDF has to pick from, and
// what the recipe shows now.
func (a *authHandlers) listPDFPhotos(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	id, ok := recipeID(w, r)
	if !ok {
		return
	}
	st, err := a.opts.Photos.State(r.Context(), sess.HouseholdID, id)
	if a.photoError(w, err) {
		return
	}
	photoWork.Lock()
	defer photoWork.Unlock()
	list, err := a.pdfPhotos(r, sess, id)
	if err != nil && !errors.Is(err, importer.ErrNoOriginal) && !errors.Is(err, pdftext.ErrUnreadable) {
		a.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"count": len(list), "photo": st.File(), "showing": st.Showing, "own": st.HasOwn})
}

func (a *authHandlers) getPDFPhoto(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	id, ok := recipeID(w, r)
	if !ok {
		return
	}
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil {
		n = -1
	}
	photoWork.Lock()
	defer photoWork.Unlock()
	p, err := a.pdfPhoto(r, sess, id, n)
	if a.photoError(w, err) {
		return
	}
	img, err := p.Decode()
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "That photo can't be read.")
		return
	}
	data, err := photos.Thumb(img)
	if err != nil {
		a.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}

func (a *authHandlers) pdfPhoto(r *http.Request, sess auth.Session, id int64, n int) (pdftext.Photo, error) {
	list, err := a.pdfPhotos(r, sess, id)
	if err != nil {
		if errors.Is(err, pdftext.ErrUnreadable) {
			err = photos.ErrNotFound
		}
		return pdftext.Photo{}, err
	}
	if n < 0 || n >= len(list) {
		return pdftext.Photo{}, photos.ErrNotFound
	}
	return list[n], nil
}

func (a *authHandlers) pdfPhotos(r *http.Request, sess auth.Session, id int64) ([]pdftext.Photo, error) {
	rec, err := a.opts.Recipes.Get(r.Context(), sess.HouseholdID, id)
	if err != nil {
		return nil, err
	}
	f, _, err := a.openOriginal(r, sess, rec)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, importer.MaxFileBytes+1))
	if err != nil {
		return nil, err
	}
	found, err := pdftext.FindPhotos(data)
	return found.List, err
}
