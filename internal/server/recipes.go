package server

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/pianocode470/cornmeal/internal/auth"
	"github.com/pianocode470/cornmeal/internal/importer"
	"github.com/pianocode470/cornmeal/internal/quantity"
	"github.com/pianocode470/cornmeal/internal/recipes"
)

func (a *authHandlers) registerRecipes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/recipes", a.requireSession(a.listRecipes))
	mux.HandleFunc("GET /api/recipes/{id}", a.requireSession(a.getRecipe))
	mux.HandleFunc("GET /api/recipes/{id}/pdf", a.requireSession(a.recipePDF))
	mux.HandleFunc("PATCH /api/recipes/{id}", a.requireSession(a.renameRecipe))
	mux.HandleFunc("PUT /api/recipes/{id}", a.requireSession(a.editRecipe))
	mux.HandleFunc("PUT /api/recipes/{id}/rating", a.requireSession(a.rateRecipe))
	mux.HandleFunc("PATCH /api/household", a.requireSession(a.renameHousehold))
	mux.HandleFunc("GET /api/imports", a.requireSession(a.listImports))
	mux.HandleFunc("POST /api/imports", a.requireSession(a.uploadImport))
	mux.HandleFunc("POST /api/imports/scan", a.requireSession(a.importNow))
}

// importNow starts a scan of the recipes folder without waiting for the
// next regular one. The app follows it through GET /api/imports.
func (a *authHandlers) importNow(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if a.opts.Uploads == nil {
		writeError(w, http.StatusServiceUnavailable, "Importing isn't available on this server.")
		return
	}
	err := a.opts.Uploads.ImportNow(r.Context(), sess.HouseholdID)
	switch {
	case errors.Is(err, importer.ErrNoFolder):
		writeError(w, http.StatusServiceUnavailable, "The recipes folder isn't available.")
	case err != nil:
		a.fail(w, err)
	default:
		w.WriteHeader(http.StatusAccepted)
	}
}

// maxUploadBytes allows a 50 MB PDF plus the form's own overhead.
const maxUploadBytes = importer.MaxFileBytes + 1<<20

// uploadImport takes a PDF chosen with the app's browse button.
func (a *authHandlers) uploadImport(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if a.opts.Uploads == nil {
		writeError(w, http.StatusServiceUnavailable, "Uploads aren't available on this server.")
		return
	}
	// A big PDF over a slow phone connection needs longer than the
	// server's usual 30-second read limit.
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(5 * time.Minute))
	// The body limit equals the in-memory limit, so the file never spills
	// to a temporary file (the container's root filesystem is read-only).
	if err := r.ParseMultipartForm(maxUploadBytes); err != nil {
		writeError(w, http.StatusBadRequest, "That file is too large or the upload was interrupted. PDFs up to 50 MB work.")
		return
	}
	defer r.MultipartForm.RemoveAll()
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "Choose a PDF to import.")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, importer.MaxFileBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "The upload was interrupted. Please try again.")
		return
	}

	res, err := a.opts.Uploads.Upload(r.Context(), sess.HouseholdID, header.Filename, data)
	var rej importer.Rejection
	switch {
	case errors.As(err, &rej):
		writeError(w, http.StatusUnprocessableEntity, string(rej))
		return
	case errors.Is(err, importer.ErrInTrash):
		writeError(w, http.StatusUnprocessableEntity, "Its recipe is in the trash. Open Trash at the bottom of the Recipes screen to put it back.")
		return
	case errors.Is(err, importer.ErrKnown):
		writeError(w, http.StatusConflict, "You've already imported this PDF.")
		return
	case errors.Is(err, importer.ErrNoFolder):
		a.opts.Log.Error("upload: recipes folder", "err", err)
		writeError(w, http.StatusServiceUnavailable, "The server can't save to the recipes folder. Check that it's mounted and writable.")
		return
	case err != nil && res.File.ID == 0:
		a.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"name":      res.SavedAs,
		"status":    res.File.Status,
		"reason":    res.File.Reason,
		"recipe_id": res.RecipeID,
	})
}

func (a *authHandlers) listRecipes(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	q := r.URL.Query()
	query := q.Get("q")
	if utf8.RuneCountInString(query) > 200 {
		writeError(w, http.StatusBadRequest, "That search is too long.")
		return
	}
	sort := q.Get("sort")
	switch sort {
	case "", recipes.SortNewest, recipes.SortRating, recipes.SortName:
	default:
		writeError(w, http.StatusBadRequest, "Sort by newest, rating or name.")
		return
	}
	list, err := a.opts.Recipes.List(r.Context(), sess.HouseholdID, recipes.ListOptions{Query: query, Sort: sort})
	if err != nil {
		a.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recipes": list})
}

func (a *authHandlers) getRecipe(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "That recipe doesn't exist.")
		return
	}
	scale := 1.0
	if v := r.URL.Query().Get("scale"); v != "" {
		scale, err = strconv.ParseFloat(v, 64)
		if err != nil || !(scale >= minScale && scale <= maxScale) {
			writeError(w, http.StatusBadRequest, "Scale a recipe from ¼ to 12 times.")
			return
		}
	}
	rec, err := a.opts.Recipes.Get(r.Context(), sess.HouseholdID, id)
	if errors.Is(err, recipes.ErrNotFound) {
		writeError(w, http.StatusNotFound, "That recipe doesn't exist.")
		return
	}
	if err != nil {
		a.fail(w, err)
		return
	}
	// Only ingredient amounts and servings are scaled. Amounts written
	// inside the steps stay as the recipe has them; the app says so.
	if scale != 1 {
		for i, line := range rec.Ingredients {
			rec.Ingredients[i] = quantity.Scale(line, scale)
		}
		rec.Servings = quantity.Scale(rec.Servings, scale)
	}
	hasPDF := false
	f, _, err := a.openOriginal(r, sess, rec)
	switch {
	case err == nil:
		f.Close()
		hasPDF = true
	case !errors.Is(err, importer.ErrNoOriginal):
		// The recipe itself is fine, so show it without its PDF.
		a.opts.Log.Error("open the original PDF", "err", err)
	}
	writeJSON(w, http.StatusOK, struct {
		recipes.Recipe
		Scale  float64 `json:"scale"`
		HasPDF bool    `json:"has_pdf"`
	}{rec, scale, hasPDF})
}

// openOriginal opens the PDF a recipe was read from.
func (a *authHandlers) openOriginal(r *http.Request, sess auth.Session, rec recipes.Recipe) (*os.File, string, error) {
	if a.opts.Uploads == nil || rec.ImportFileID == 0 {
		return nil, "", importer.ErrNoOriginal
	}
	return a.opts.Uploads.Original(r.Context(), sess.HouseholdID, rec.ImportFileID)
}

// recipePDF shows the PDF a recipe was read from. PDFs come from outside, so
// the type is fixed and nosniff (set on every response) keeps a browser from
// ever treating one as a web page.
func (a *authHandlers) recipePDF(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "That recipe doesn't exist.")
		return
	}
	rec, err := a.opts.Recipes.Get(r.Context(), sess.HouseholdID, id)
	if errors.Is(err, recipes.ErrNotFound) {
		writeError(w, http.StatusNotFound, "That recipe doesn't exist.")
		return
	}
	if err != nil {
		a.fail(w, err)
		return
	}
	f, name, err := a.openOriginal(r, sess, rec)
	if errors.Is(err, importer.ErrNoOriginal) {
		writeError(w, http.StatusNotFound, "Cornmeal doesn't have the original PDF for this recipe.")
		return
	}
	if err != nil {
		a.fail(w, err)
		return
	}
	defer f.Close()
	// A big PDF over a slow phone connection needs longer than the
	// server's usual 60-second write limit.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(5 * time.Minute))
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": name}))
	http.ServeContent(w, r, "", time.Time{}, f)
}

// Scales the app allows. The buttons offer ½, 1, 2 and 3; the meal board
// may use others.
const (
	minScale = 0.25
	maxScale = 12
)

// Limits on what a person can type into a recipe.
const (
	maxServingsLen   = 40
	maxSourceURLLen  = 2000
	maxIngredientLen = 1000
	maxStepLen       = 4000
	maxRecipeLines   = 100
)

// editRecipe saves a person's changes: name, servings, source, ingredients
// and steps.
func (a *authHandlers) editRecipe(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "That recipe doesn't exist.")
		return
	}
	var req struct {
		Title       string   `json:"title"`
		Servings    string   `json:"servings"`
		SourceURL   string   `json:"source_url"`
		Ingredients []string `json:"ingredients"`
		Steps       []string `json:"steps"`
	}
	if !decode(w, r, &req) {
		return
	}
	var e recipes.Edit
	var ok bool
	if e.Title, ok = cleanText(req.Title, maxTitleLen); !ok || e.Title == "" {
		writeError(w, http.StatusBadRequest, "Give the recipe a name of up to 200 characters.")
		return
	}
	if e.Servings, ok = cleanText(req.Servings, maxServingsLen); !ok {
		writeError(w, http.StatusBadRequest, "Keep servings short, like “4” or “6 to 8”.")
		return
	}
	if e.SourceURL, ok = cleanURL(req.SourceURL); !ok {
		writeError(w, http.StatusBadRequest, "The source should be a web address starting with http:// or https://.")
		return
	}
	if e.Ingredients, ok = cleanLines(req.Ingredients, maxIngredientLen); !ok || len(e.Ingredients) == 0 {
		writeError(w, http.StatusBadRequest, "Add 1 to 100 ingredients, each on its own line.")
		return
	}
	if e.Steps, ok = cleanLines(req.Steps, maxStepLen); !ok || len(e.Steps) == 0 {
		writeError(w, http.StatusBadRequest, "Add 1 to 100 steps, each on its own line.")
		return
	}
	err = a.opts.Recipes.Update(r.Context(), sess.HouseholdID, id, e)
	if errors.Is(err, recipes.ErrNotFound) {
		writeError(w, http.StatusNotFound, "That recipe doesn't exist.")
		return
	}
	if err != nil {
		a.fail(w, err)
		return
	}
	a.getRecipe(w, r, sess)
}

// cleanLines trims each line, drops blank ones and refuses too many lines
// or lines that are too long.
func cleanLines(lines []string, max int) ([]string, bool) {
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		l, ok := cleanText(l, max)
		if !ok {
			return nil, false
		}
		if l != "" {
			out = append(out, l)
		}
	}
	return out, len(out) <= maxRecipeLines
}

// cleanURL accepts an empty source or a plain web address.
func cleanURL(s string) (string, bool) {
	s, ok := cleanText(s, maxSourceURLLen)
	if !ok || s == "" {
		return s, ok
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || strings.ContainsAny(s, " ") {
		return "", false
	}
	return s, true
}

// rateRecipe sets 1 to 5 stars, or 0 to clear the rating.
func (a *authHandlers) rateRecipe(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "That recipe doesn't exist.")
		return
	}
	var req struct {
		Stars *int `json:"stars"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Stars == nil {
		writeError(w, http.StatusBadRequest, "Choose 0 to 5 stars.")
		return
	}
	err = a.opts.Recipes.Rate(r.Context(), sess.HouseholdID, id, *req.Stars)
	switch {
	case errors.Is(err, recipes.ErrBadRating):
		writeError(w, http.StatusBadRequest, "Choose 0 to 5 stars.")
	case errors.Is(err, recipes.ErrNotFound):
		writeError(w, http.StatusNotFound, "That recipe doesn't exist.")
	case err != nil:
		a.fail(w, err)
	default:
		writeJSON(w, http.StatusOK, map[string]int{"rating": *req.Stars})
	}
}

const maxTitleLen = 200

// renameRecipe gives a recipe a custom title. An empty title goes back to
// the one read from the PDF.
func (a *authHandlers) renameRecipe(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "That recipe doesn't exist.")
		return
	}
	var req struct {
		Title string `json:"title"`
	}
	if !decode(w, r, &req) {
		return
	}
	title, ok := cleanText(req.Title, maxTitleLen)
	if !ok {
		writeError(w, http.StatusBadRequest, "Use a name of up to 200 characters.")
		return
	}
	err = a.opts.Recipes.Rename(r.Context(), sess.HouseholdID, id, title)
	if errors.Is(err, recipes.ErrNotFound) {
		writeError(w, http.StatusNotFound, "That recipe doesn't exist.")
		return
	}
	if err != nil {
		a.fail(w, err)
		return
	}
	a.getRecipe(w, r, sess)
}

// renameHousehold changes the kitchen's name.
func (a *authHandlers) renameHousehold(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	var req struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &req) {
		return
	}
	name, ok := cleanText(req.Name, maxNameLen)
	if !ok || name == "" {
		writeError(w, http.StatusBadRequest, "Give your kitchen a name of up to 60 characters.")
		return
	}
	if err := a.opts.Auth.RenameHousehold(r.Context(), sess.HouseholdID, name); err != nil {
		a.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"name": name})
}

// cleanText trims a name typed by a person and refuses control characters
// and anything longer than max characters.
func cleanText(s string, max int) (string, bool) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > max || !utf8.ValidString(s) {
		return "", false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return "", false
		}
	}
	return s, true
}

// importJSON is a recipe file as the app shows it. Files that became
// recipes aren't listed; the app shows the recipe instead.
type importJSON struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

func (a *authHandlers) listImports(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	// Read the progress before the files: if an import finishes in between,
	// the app asks once more rather than showing a list that is out of date.
	var progress importer.Progress
	if a.opts.Uploads != nil {
		progress = a.opts.Uploads.Progress(sess.HouseholdID)
	}
	files, err := a.opts.Imports.List(r.Context(), sess.HouseholdID)
	if err != nil {
		a.fail(w, err)
		return
	}
	count, err := a.opts.Recipes.Count(r.Context(), sess.HouseholdID)
	if err != nil {
		a.fail(w, err)
		return
	}
	trashed, err := a.opts.Trash.Count(r.Context(), sess.HouseholdID)
	if err != nil {
		a.fail(w, err)
		return
	}
	out := []importJSON{}
	for _, f := range files {
		// Finished files show as recipes instead, and deleted ones are gone. Only PDFs are listed:
		// older versions also recorded other files, which stay hidden.
		if f.Status == importer.StatusDone || f.Status == importer.StatusDeleted || f.Kind != importer.KindPDF {
			continue
		}
		out = append(out, importJSON{ID: f.ID, Name: f.OriginalName, Status: f.Status, Reason: f.Reason})
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": out, "progress": progress, "recipe_count": count, "trash_count": trashed})
}
