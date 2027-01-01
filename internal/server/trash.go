package server

import (
	"errors"
	"net/http"

	"github.com/pianocode470/cornmeal/internal/auth"
	"github.com/pianocode470/cornmeal/internal/recipes"
	"github.com/pianocode470/cornmeal/internal/trash"
)

func (a *authHandlers) registerTrash(mux *http.ServeMux) {
	mux.HandleFunc("DELETE /api/recipes/{id}", a.requireSession(a.trashRecipe))
	mux.HandleFunc("GET /api/trash", a.requireSession(a.listTrash))
	mux.HandleFunc("POST /api/trash/{id}/restore", a.requireSession(a.restoreRecipe))
	mux.HandleFunc("POST /api/trash/delete", a.requireSession(a.deleteForever))
}

// trashRecipe moves a recipe to the trash.
func (a *authHandlers) trashRecipe(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	id, ok := recipeID(w, r)
	if !ok {
		return
	}
	a.trashDone(w, a.opts.Trash.Put(r.Context(), sess.HouseholdID, id), "That recipe doesn't exist.")
}

func (a *authHandlers) restoreRecipe(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	id, ok := recipeID(w, r)
	if !ok {
		return
	}
	a.trashDone(w, a.opts.Trash.Restore(r.Context(), sess.HouseholdID, id), "That recipe isn't in the trash any more.")
}

func (a *authHandlers) trashDone(w http.ResponseWriter, err error, notFound string) {
	switch {
	case errors.Is(err, recipes.ErrNotFound):
		writeError(w, http.StatusNotFound, notFound)
	case err != nil:
		a.fail(w, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *authHandlers) listTrash(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	list, err := a.opts.Trash.List(r.Context(), sess.HouseholdID)
	if err != nil {
		a.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recipes": list, "keep_days": trash.KeepDays})
}

// deleteForever deletes recipes in the trash for good. The app names each
// one, also to empty the trash, so a recipe that someone else put there after
// the warning was shown is never deleted along with the rest.
func (a *authHandlers) deleteForever(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if !decode(w, r, &req) {
		return
	}
	if len(req.IDs) == 0 {
		writeError(w, http.StatusBadRequest, "Choose a recipe to delete.")
		return
	}
	n := 0
	for _, id := range req.IDs {
		err := a.opts.Trash.Delete(r.Context(), sess.HouseholdID, id)
		if errors.Is(err, recipes.ErrNotFound) {
			continue // put back, or already gone
		}
		if err != nil {
			a.fail(w, err)
			return
		}
		n++
	}
	writeJSON(w, http.StatusOK, map[string]int{"deleted": n})
}
