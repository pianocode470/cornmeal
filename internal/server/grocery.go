package server

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/pianocode470/cornmeal/internal/auth"
	"github.com/pianocode470/cornmeal/internal/grocery"
	"github.com/pianocode470/cornmeal/internal/plan"
	"github.com/pianocode470/cornmeal/internal/recipes"
)

func (a *authHandlers) registerGrocery(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/grocery", a.requireSession(a.getGrocery))
	mux.HandleFunc("PUT /api/grocery/checks", a.requireSession(a.checkGrocery))
	mux.HandleFunc("DELETE /api/grocery/checks", a.requireSession(a.clearGrocery))
	mux.HandleFunc("GET /api/grocery/sent", a.requireSession(a.getSentList))
	mux.HandleFunc("POST /api/grocery/sent", a.requireSession(a.sendList))
	mux.HandleFunc("POST /api/grocery/sent/{id}/saved", a.requireSession(a.savedSentList))
}

// groceryList is a built list, as the app gets it.
type groceryList struct {
	List     string         `json:"list"`
	Recipes  []string       `json:"recipes"`
	Items    []grocery.Item `json:"items"`
	Sections []string       `json:"sections"`
}

func (a *authHandlers) getGrocery(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if l, ok := a.buildGrocery(w, r, sess); ok {
		writeJSON(w, http.StatusOK, l)
	}
}

// buildGrocery builds a list for the meal board's week (?from=2026-12-14),
// for its meals without a date (?from=anytime) or for one recipe
// (?recipe=5&scale=2). When it can't, it answers the
// request with the reason and returns false.
func (a *authHandlers) buildGrocery(w http.ResponseWriter, r *http.Request, sess auth.Session) (out groceryList, ok bool) {
	q := r.URL.Query()
	ctx := r.Context()
	var sources []grocery.Source
	var list string
	var titles []string

	if v := q.Get("recipe"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusNotFound, "That recipe doesn't exist.")
			return out, false
		}
		scale := 1.0
		if s := q.Get("scale"); s != "" {
			scale, err = strconv.ParseFloat(s, 64)
			if err != nil || !(scale >= minScale && scale <= maxScale) {
				writeError(w, http.StatusBadRequest, "Scale a recipe from ¼ to 12 times.")
				return out, false
			}
		}
		rec, err := a.opts.Recipes.Get(ctx, sess.HouseholdID, id)
		if errors.Is(err, recipes.ErrNotFound) {
			writeError(w, http.StatusNotFound, "That recipe doesn't exist.")
			return out, false
		}
		if err != nil {
			a.fail(w, err)
			return out, false
		}
		for _, line := range rec.Ingredients {
			sources = append(sources, grocery.Source{Recipe: rec.Title, Line: line, Scale: scale})
		}
		list, titles = grocery.RecipeList(id), []string{rec.Title}
	} else {
		from := q.Get("from")
		meals, err := a.plannedMeals(ctx, sess.HouseholdID, from)
		if a.planError(w, err) {
			return out, false
		}
		cache := map[int64]recipes.Recipe{}
		for _, it := range meals {
			rec, cached := cache[it.RecipeID]
			if !cached {
				rec, err = a.opts.Recipes.Get(ctx, sess.HouseholdID, it.RecipeID)
				if err != nil {
					a.fail(w, err)
					return out, false
				}
				cache[it.RecipeID] = rec
				titles = append(titles, rec.Title)
			}
			for _, line := range rec.Ingredients {
				sources = append(sources, grocery.Source{Recipe: rec.Title, Line: line, Scale: it.Scale})
			}
		}
		list = grocery.PlanList(from)
	}

	items := grocery.Combine(sources)
	if err := a.opts.Checks.Mark(ctx, sess.HouseholdID, list, items); err != nil {
		a.fail(w, err)
		return out, false
	}
	if titles == nil {
		titles = []string{}
	}
	return groceryList{List: list, Recipes: titles, Items: items, Sections: grocery.Sections}, true
}

// plannedMeals returns the meals of the week starting at from, or the ones
// without a date when from is "anytime".
func (a *authHandlers) plannedMeals(ctx context.Context, household int64, from string) ([]plan.Item, error) {
	if from == plan.Anytime {
		return a.opts.Plan.Anytime(ctx, household)
	}
	days, err := a.opts.Plan.Week(ctx, household, from, 7)
	if err != nil {
		return nil, err
	}
	var meals []plan.Item
	for _, d := range days {
		meals = append(meals, d.Items...)
	}
	return meals, nil
}

func (a *authHandlers) checkGrocery(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	var req struct {
		List    string `json:"list"`
		Key     string `json:"key"`
		Checked bool   `json:"checked"`
	}
	if !decode(w, r, &req) {
		return
	}
	err := a.opts.Checks.Set(r.Context(), sess.HouseholdID, req.List, req.Key, req.Checked)
	if errors.Is(err, grocery.ErrBadList) {
		writeError(w, http.StatusBadRequest, "That isn't on a grocery list.")
		return
	}
	if err != nil {
		a.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// clearGrocery unticks a whole list (?list=plan:2026-12-14).
func (a *authHandlers) clearGrocery(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	err := a.opts.Checks.Clear(r.Context(), sess.HouseholdID, r.URL.Query().Get("list"))
	if errors.Is(err, grocery.ErrBadList) {
		writeError(w, http.StatusBadRequest, "That isn't a grocery list.")
		return
	}
	if err != nil {
		a.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// maxListTitle fits a recipe's name with some words around it.
const maxListTitle = 300

// sendList leaves a list for a phone to pick up into store mode. The
// query names the list as in getGrocery; the server builds it, so what the
// phone gets includes everyone's ticks.
func (a *authHandlers) sendList(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	var req struct {
		Title string `json:"title"`
	}
	if !decode(w, r, &req) {
		return
	}
	title := strings.TrimSpace(req.Title)
	if title == "" || utf8.RuneCountInString(title) > maxListTitle {
		writeError(w, http.StatusBadRequest, "That list needs a shorter name.")
		return
	}
	l, ok := a.buildGrocery(w, r, sess)
	if !ok {
		return
	}
	if len(l.Items) == 0 {
		writeError(w, http.StatusBadRequest, "There's nothing on that list.")
		return
	}
	id, err := a.opts.Sent.Send(r.Context(), sess.HouseholdID, title, sess.DeviceName, l.Items)
	if err != nil {
		a.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

// getSentList returns the household's last sent list, or null.
func (a *authHandlers) getSentList(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	l, err := a.opts.Sent.Latest(r.Context(), sess.HouseholdID)
	if errors.Is(err, grocery.ErrNotSent) {
		writeJSON(w, http.StatusOK, map[string]any{"list": nil})
		return
	}
	if err != nil {
		a.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"list": l})
}

// savedSentList is how a phone says the list is now on it, so the device
// that sent it can stop saying it's waiting.
func (a *authHandlers) savedSentList(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err == nil {
		err = a.opts.Sent.MarkSaved(r.Context(), sess.HouseholdID, id, sess.DeviceName)
	} else {
		err = grocery.ErrNotSent
	}
	if errors.Is(err, grocery.ErrNotSent) {
		writeError(w, http.StatusNotFound, "That list was replaced by a newer one.")
		return
	}
	if err != nil {
		a.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
