package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/pianocode470/cornmeal/internal/auth"
	"github.com/pianocode470/cornmeal/internal/update"
)

// Updates checks for new versions of the app and installs them.
type Updates interface {
	Info() update.Info
	Check(ctx context.Context) error
	Install() error
}

func (a *authHandlers) registerUpdate(mux *http.ServeMux) {
	if a.opts.Updates == nil {
		return
	}
	mux.HandleFunc("GET /api/update", a.requireSession(a.updateInfo))
	mux.HandleFunc("POST /api/update/check", a.requireSession(a.checkUpdate))
	mux.HandleFunc("POST /api/update/install", a.requireSession(a.installUpdate))
}

// updateInfo describes the program, not a household, so it is the same for
// everyone signed in.
func (a *authHandlers) updateInfo(w http.ResponseWriter, r *http.Request, _ auth.Session) {
	writeJSON(w, http.StatusOK, a.opts.Updates.Info())
}

func (a *authHandlers) checkUpdate(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if err := a.opts.Updates.Check(r.Context()); err != nil {
		a.updateError(w, err)
		return
	}
	a.updateInfo(w, r, sess)
}

// installUpdate takes no version or address: it only ever installs the
// signed release the server found itself.
func (a *authHandlers) installUpdate(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if err := a.opts.Updates.Install(); err != nil {
		a.updateError(w, err)
		return
	}
	a.opts.Log.Info("update started in Settings", "by_session", sess.ID)
	writeJSON(w, http.StatusAccepted, a.opts.Updates.Info())
}

func (a *authHandlers) updateError(w http.ResponseWriter, err error) {
	var p update.Problem
	if errors.As(err, &p) {
		writeError(w, http.StatusConflict, p.Error())
		return
	}
	a.fail(w, err)
}
