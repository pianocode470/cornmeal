package server

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/pianocode470/cornmeal/internal/auth"
	"github.com/pianocode470/cornmeal/internal/plan"
)

func (a *authHandlers) registerPlan(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/plan", a.requireSession(a.getPlan))
	mux.HandleFunc("POST /api/plan", a.requireSession(a.addToPlan))
	mux.HandleFunc("DELETE /api/plan/anytime", a.requireSession(a.clearAnytime))
	mux.HandleFunc("PATCH /api/plan/{id}", a.requireSession(a.changePlanItem))
	mux.HandleFunc("DELETE /api/plan/{id}", a.requireSession(a.removeFromPlan))
}

// getPlan returns the board for ?from=2026-12-14&days=7, and the meals
// planned without a date.
func (a *authHandlers) getPlan(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	q := r.URL.Query()
	days := 7
	if v := q.Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "Show 1 to 31 days.")
			return
		}
		days = n
	}
	week, err := a.opts.Plan.Week(r.Context(), sess.HouseholdID, q.Get("from"), days)
	if a.planError(w, err) {
		return
	}
	anytime, err := a.opts.Plan.Anytime(r.Context(), sess.HouseholdID)
	if a.planError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"days": week, "anytime": anytime})
}

// clearAnytime takes every meal without a date off the board.
func (a *authHandlers) clearAnytime(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if a.planError(w, a.opts.Plan.ClearAnytime(r.Context(), sess.HouseholdID)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *authHandlers) addToPlan(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	var req struct {
		Day      string   `json:"day"`
		RecipeID int64    `json:"recipe_id"`
		Scale    *float64 `json:"scale"`
		Position *int     `json:"position"`
	}
	if !decode(w, r, &req) {
		return
	}
	scale, pos := 1.0, -1
	if req.Scale != nil {
		scale = *req.Scale
	}
	if req.Position != nil {
		pos = *req.Position
	}
	id, err := a.opts.Plan.Add(r.Context(), sess.HouseholdID, req.Day, req.RecipeID, scale, pos)
	if a.planError(w, err) {
		return
	}
	a.writePlanItem(w, r, sess, id, http.StatusCreated)
}

// changePlanItem moves an item (day and position) or changes its scale.
func (a *authHandlers) changePlanItem(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	id, ok := pathID(w, r, "That meal isn't on the board.")
	if !ok {
		return
	}
	var req struct {
		Day      *string  `json:"day"`
		Position *int     `json:"position"`
		Scale    *float64 `json:"scale"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Day == nil && req.Scale == nil {
		writeError(w, http.StatusBadRequest, "Say which day to move it to, or how much to make.")
		return
	}
	if req.Scale != nil {
		if a.planError(w, a.opts.Plan.SetScale(r.Context(), sess.HouseholdID, id, *req.Scale)) {
			return
		}
	}
	if req.Day != nil {
		pos := -1
		if req.Position != nil {
			pos = *req.Position
		}
		if a.planError(w, a.opts.Plan.Move(r.Context(), sess.HouseholdID, id, *req.Day, pos)) {
			return
		}
	}
	a.writePlanItem(w, r, sess, id, http.StatusOK)
}

func (a *authHandlers) removeFromPlan(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	id, ok := pathID(w, r, "That meal isn't on the board.")
	if !ok {
		return
	}
	if a.planError(w, a.opts.Plan.Remove(r.Context(), sess.HouseholdID, id)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *authHandlers) writePlanItem(w http.ResponseWriter, r *http.Request, sess auth.Session, id int64, status int) {
	it, err := a.opts.Plan.Get(r.Context(), sess.HouseholdID, id)
	if a.planError(w, err) {
		return
	}
	writeJSON(w, status, it)
}

// planError writes the friendly message for a board error. It reports
// whether there was one.
func (a *authHandlers) planError(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, plan.ErrNotFound):
		writeError(w, http.StatusNotFound, "That meal isn't on the board.")
	case errors.Is(err, plan.ErrRecipeNotFound):
		writeError(w, http.StatusNotFound, "That recipe doesn't exist.")
	case errors.Is(err, plan.ErrBadDay):
		writeError(w, http.StatusBadRequest, "That day isn't a date the board understands.")
	case errors.Is(err, plan.ErrBadScale):
		writeError(w, http.StatusBadRequest, "Make ¼ to 12 times the recipe.")
	case errors.Is(err, plan.ErrBadSpan):
		writeError(w, http.StatusBadRequest, "Show 1 to 31 days.")
	case errors.Is(err, plan.ErrDayFull):
		writeError(w, http.StatusConflict, "That day already has 20 recipes. Try another day.")
	case errors.Is(err, plan.ErrAnytimeFull):
		writeError(w, http.StatusConflict, "That card already has 100 recipes. Remove one first.")
	default:
		a.fail(w, err)
	}
	return true
}

// pathID reads the {id} in a path, writing a 404 when it isn't one.
func pathID(w http.ResponseWriter, r *http.Request, notFound string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, notFound)
		return 0, false
	}
	return id, true
}
