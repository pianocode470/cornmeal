package server

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pianocode470/cornmeal/internal/auth"
	"github.com/pianocode470/cornmeal/internal/backup"
)

const (
	cookieName      = "foodsday_session"   // the app's first name; changing it would sign every device out
	cookieMaxAge    = 400 * 24 * time.Hour // browsers cap cookies at 400 days; the server ends idle sessions sooner
	maxNameLen      = 60
	maxAuthBodySize = 16 << 10
)

// authHandlers serves setup, sign-in, password resets, sign-out and the
// device list.
type authHandlers struct {
	opts         Options
	resetLimiter *auth.Limiter
	codeWindow   codeWindow
}

func (a *authHandlers) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/session", a.session)
	mux.HandleFunc("POST /api/setup", a.setup)
	mux.HandleFunc("POST /api/setup/browse", a.browseRecipes)
	mux.HandleFunc("PUT /api/recipes-folder", a.requireSession(a.changeRecipesFolder))
	mux.HandleFunc("POST /api/recipes-folder/browse", a.requireSession(a.browseRecipesAgain))
	mux.HandleFunc("POST /api/signin", a.signIn)
	mux.HandleFunc("POST /api/password-reset/code", a.showResetCode)
	mux.HandleFunc("POST /api/password-reset", a.resetPassword)
	mux.HandleFunc("POST /api/signout", a.signOut)
	mux.HandleFunc("GET /api/devices", a.requireSession(a.devices))
	mux.HandleFunc("DELETE /api/devices/{id}", a.requireSession(a.revokeDevice))
	mux.HandleFunc("GET /api/backups", a.requireSession(a.backups))
}

// backups lists the nightly database backups so Settings can show the
// newest one. Only names, sizes and times are shared, never the files.
func (a *authHandlers) backups(w http.ResponseWriter, r *http.Request, _ auth.Session) {
	list := []backup.Backup{}
	if a.opts.Backups != nil {
		l, err := a.opts.Backups.List()
		if err != nil {
			a.fail(w, err)
			return
		}
		list = append(list, l...)
	}
	writeJSON(w, http.StatusOK, map[string]any{"backups": list})
}

// session tells the app which screen to show.
func (a *authHandlers) session(w http.ResponseWriter, r *http.Request) {
	need, err := a.opts.Auth.SetupNeeded(r.Context())
	if err != nil {
		a.fail(w, err)
		return
	}
	out := map[string]any{"setup_needed": need, "signed_in": false}
	if need && a.opts.RecipesFolder != nil && fromThisComputer(r) {
		// Setup on a computer install asks where recipes live, but only in
		// a browser on that same computer.
		out["recipes_dir"] = a.opts.RecipesFolder.Current()
		out["recipes_browse"] = a.opts.RecipesFolder.CanBrowse()
	}
	if sess, err := a.current(r); err == nil {
		h, err := a.opts.Auth.Household(r.Context(), sess.HouseholdID)
		if err != nil {
			a.fail(w, err)
			return
		}
		out["signed_in"] = true
		out["household_name"] = h.Name
		out["device_name"] = sess.DeviceName
		if a.opts.RecipesFolder != nil {
			out["recipes_dir"] = a.opts.RecipesFolder.Current() // shown in Settings
			// It can only be changed on the computer itself.
			here := fromThisComputer(r)
			out["recipes_change"] = here
			out["recipes_browse"] = here && a.opts.RecipesFolder.CanBrowse()
		}
	} else if !need {
		out["password_reset"] = a.resetWay(r) // where to get a code, for "Forgot the password?"
	}
	writeJSON(w, http.StatusOK, out)
}

type setupRequest struct {
	HouseholdName string `json:"household_name"`
	Password      string `json:"password"`
	DeviceName    string `json:"device_name"`
	RecipesDir    string `json:"recipes_dir"`
}

// setup creates the household on a fresh install. Whoever gets here first
// chooses the password, so the install guide says to finish setup right away
// and before the server can be reached from the internet.
func (a *authHandlers) setup(w http.ResponseWriter, r *http.Request) {
	need, err := a.opts.Auth.SetupNeeded(r.Context())
	if err != nil {
		a.fail(w, err)
		return
	}
	if !need {
		writeError(w, http.StatusConflict, "This server is already set up. Sign in instead.")
		return
	}
	var req setupRequest
	if !decode(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.HouseholdName)
	if name == "" || utf8.RuneCountInString(name) > maxNameLen {
		writeError(w, http.StatusBadRequest, "Give your household a name of up to 60 characters.")
		return
	}
	if msg := checkPassword(req.Password); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if a.opts.RecipesFolder != nil {
		// The folder is created and saved only now, never by the installer.
		// Setup from another device doesn't offer one, so it gets the default.
		suggested := a.opts.RecipesFolder.Current()
		dir := strings.TrimSpace(req.RecipesDir)
		if dir == "" {
			dir = suggested
		}
		// Setup has no password yet, so another device must not be able to
		// point the app at any folder on this computer.
		if dir != suggested && !fromThisComputer(r) {
			writeError(w, http.StatusForbidden, "The recipes folder can only be chosen on the computer Cornmeal is installed on.")
			return
		}
		if err := a.opts.RecipesFolder.Set(dir); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		a.opts.Log.Info("recipes folder chosen during setup")
	}
	id, err := a.opts.Auth.CreateHousehold(r.Context(), name, req.Password)
	if errors.Is(err, auth.ErrAlreadySetUp) {
		writeError(w, http.StatusConflict, "This server is already set up. Sign in instead.")
		return
	}
	if err != nil {
		a.fail(w, err)
		return
	}
	a.opts.Log.Info("setup complete")
	token, _, err := a.opts.Auth.StartSession(r.Context(), id, deviceName(req.DeviceName))
	if err != nil {
		a.fail(w, err)
		return
	}
	a.setCookie(w, r, token)
	writeJSON(w, http.StatusOK, map[string]bool{"signed_in": true})
}

// browseRecipes shows the computer's own folder window during setup and
// returns the folder picked. Only a browser on the same computer may ask,
// and only before setup is done, since the window opens on that screen.
func (a *authHandlers) browseRecipes(w http.ResponseWriter, r *http.Request) {
	need, err := a.opts.Auth.SetupNeeded(r.Context())
	if err != nil {
		a.fail(w, err)
		return
	}
	if !need {
		writeError(w, http.StatusForbidden, "Setup is done. Change the recipes folder in Settings.")
		return
	}
	a.showFolderWindow(w, r)
}

// browseRecipesAgain is browseRecipes for Settings, for a signed-in browser
// on the same computer.
func (a *authHandlers) browseRecipesAgain(w http.ResponseWriter, r *http.Request, _ auth.Session) {
	a.showFolderWindow(w, r)
}

func (a *authHandlers) showFolderWindow(w http.ResponseWriter, r *http.Request) {
	f := a.opts.RecipesFolder
	if f == nil || !f.CanBrowse() || !fromThisComputer(r) {
		writeError(w, http.StatusForbidden, "Choosing a folder this way only works on the computer Cornmeal is installed on.")
		return
	}
	// The person may take a while to pick; don't let the usual write
	// timeout cut the answer off.
	http.NewResponseController(w).SetWriteDeadline(time.Now().Add(15 * time.Minute))
	dir, ok := f.Browse()
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"picked": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"picked": true, "recipes_dir": dir})
}

type recipesFolderRequest struct {
	RecipesDir string `json:"recipes_dir"`
}

// changeRecipesFolder moves a computer install to another recipes folder
// and starts reading it. Recipes already imported stay, and no file is
// moved. A signed-in phone can't do it: the household password shouldn't
// open any folder on this computer from anywhere on the network.
func (a *authHandlers) changeRecipesFolder(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	f := a.opts.RecipesFolder
	if f == nil {
		writeError(w, http.StatusNotFound, "The recipes folder is set where you run Cornmeal, not in the app.")
		return
	}
	if !fromThisComputer(r) {
		writeError(w, http.StatusForbidden, "The recipes folder can only be changed on the computer Cornmeal is installed on.")
		return
	}
	var req recipesFolderRequest
	if !decode(w, r, &req) {
		return
	}
	if err := f.Set(req.RecipesDir); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	a.opts.Log.Info("recipes folder changed in settings", "by_session", sess.ID)
	if a.opts.Uploads != nil {
		if err := a.opts.Uploads.ImportNow(r.Context(), sess.HouseholdID); err != nil {
			// The change is saved; the regular scan gets there soon.
			a.opts.Log.Error("could not start an import", "err", err)
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"recipes_dir": f.Current()})
}

// fromThisComputer reports whether the request comes from the computer the
// server runs on. RemoteAddr is used, never forwarded headers. The address
// asked for must be local too: that rules out a proxy or tunnel on this
// computer, and websites that point their own name at it.
func fromThisComputer(r *http.Request) bool {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if h := net.ParseIP(strings.Trim(host, "[]")); host != "localhost" && (h == nil || !h.IsLoopback()) {
		return false
	}
	ip := net.ParseIP(clientIP(r))
	return ip != nil && ip.IsLoopback()
}

type signInRequest struct {
	Password   string `json:"password"`
	DeviceName string `json:"device_name"`
}

func (a *authHandlers) signIn(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if !a.opts.Limiter.Allow(ip) {
		tooMany(w)
		return
	}
	var req signInRequest
	if !decode(w, r, &req) {
		return
	}
	if len(req.Password) > auth.MaxPasswordLen {
		writeError(w, http.StatusBadRequest, "That password is too long.")
		return
	}
	token, _, err := a.opts.Auth.SignIn(r.Context(), req.Password, deviceName(req.DeviceName))
	if errors.Is(err, auth.ErrWrongPassword) {
		a.opts.Limiter.Fail(ip)
		a.opts.Log.Warn("sign-in failed", "ip", ip)
		writeError(w, http.StatusUnauthorized, "That password isn't right.")
		return
	}
	if err != nil {
		a.fail(w, err)
		return
	}
	a.opts.Limiter.Succeed(ip)
	a.opts.Log.Info("signed in", "ip", ip)
	a.setCookie(w, r, token)
	writeJSON(w, http.StatusOK, map[string]bool{"signed_in": true})
}

func (a *authHandlers) signOut(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		if err := a.opts.Auth.SignOut(r.Context(), c.Value); err != nil {
			a.fail(w, err)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: a.secure(r)})
	writeJSON(w, http.StatusOK, map[string]bool{"signed_in": false})
}

type deviceJSON struct {
	ID         string    `json:"id"`
	DeviceName string    `json:"device_name"`
	CreatedAt  time.Time `json:"created_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
	Current    bool      `json:"current"`
}

func (a *authHandlers) devices(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	list, err := a.opts.Auth.Sessions(r.Context(), sess.HouseholdID)
	if err != nil {
		a.fail(w, err)
		return
	}
	out := make([]deviceJSON, 0, len(list))
	for _, s := range list {
		out = append(out, deviceJSON{s.ID, s.DeviceName, s.CreatedAt, s.LastSeenAt, s.ID == sess.ID})
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": out})
}

func (a *authHandlers) revokeDevice(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	err := a.opts.Auth.RevokeSession(r.Context(), sess.HouseholdID, r.PathValue("id"))
	if errors.Is(err, auth.ErrNotFound) {
		writeError(w, http.StatusNotFound, "That device isn't signed in.")
		return
	}
	if err != nil {
		a.fail(w, err)
		return
	}
	a.opts.Log.Info("device signed out", "by_session", sess.ID)
	w.WriteHeader(http.StatusNoContent)
}

// requireSession runs h only for a signed-in device.
func (a *authHandlers) requireSession(h func(http.ResponseWriter, *http.Request, auth.Session)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess, err := a.current(r)
		if errors.Is(err, auth.ErrNoSession) {
			writeError(w, http.StatusUnauthorized, "Please sign in.")
			return
		}
		if err != nil {
			a.fail(w, err)
			return
		}
		h(w, r, sess)
	}
}

func (a *authHandlers) current(r *http.Request) (auth.Session, error) {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return auth.Session{}, auth.ErrNoSession
	}
	return a.opts.Auth.SessionFromToken(r.Context(), c.Value)
}

func (a *authHandlers) setCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(cookieMaxAge.Seconds()),
		HttpOnly: true,
		Secure:   a.secure(r),
		SameSite: http.SameSiteLaxMode,
	})
}

// secure reports whether the cookie can be marked Secure. Over plain HTTP
// on home Wi-Fi a Secure cookie would be dropped by the browser, so it is
// set when the request came over TLS or the owner says HTTPS is in front.
func (a *authHandlers) secure(r *http.Request) bool {
	return r.TLS != nil || a.opts.HTTPS
}

func (a *authHandlers) fail(w http.ResponseWriter, err error) {
	a.opts.Log.Error("request failed", "err", err)
	writeError(w, http.StatusInternalServerError, "Something went wrong on the server.")
}

func checkPassword(pw string) string {
	switch n := utf8.RuneCountInString(pw); {
	case n < auth.MinPasswordLen:
		return "Use a password of at least 10 characters."
	case len(pw) > auth.MaxPasswordLen:
		return "That password is too long."
	}
	return ""
}

func deviceName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "Unnamed device"
	}
	if utf8.RuneCountInString(s) > maxNameLen {
		s = string([]rune(s)[:maxNameLen])
	}
	return s
}

// decode reads a small JSON body, rejecting unknown fields.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAuthBodySize))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "The request wasn't understood.")
		return false
	}
	return true
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func tooMany(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "900")
	writeError(w, http.StatusTooManyRequests, "Too many tries. Wait 15 minutes and try again.")
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
