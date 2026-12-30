package server

import (
	"errors"
	"net/http"
	"sync"

	"github.com/pianocode470/cornmeal/internal/auth"
)

// Where a person gets a password reset code, as told to the sign-in page.
// Each way needs the computer or NAS itself, not just its network.
const (
	resetHere      = "here"      // this browser is on the computer, which can show a code in a window
	resetComputer  = "computer"  // the same, but the browser is on another device
	resetContainer = "container" // run "cornmeal reset-password" in the container
	resetTerminal  = "terminal"  // run it in a terminal
)

func (a *authHandlers) resetWay(r *http.Request) string {
	switch {
	case a.opts.ShowOnScreen != nil && fromThisComputer(r):
		return resetHere
	case a.opts.ShowOnScreen != nil:
		return resetComputer
	case a.opts.Container:
		return resetContainer
	}
	return resetTerminal
}

// codeWindow remembers the code in the window on the computer's screen, so
// pressing the button again doesn't stack up windows.
type codeWindow struct {
	mu   sync.Mutex
	code string // "" when no window is open
}

// showResetCode shows a reset code in a window on the computer's own screen.
// The answer never holds the code. A request that only looks local, such as
// one passed on by a proxy on this computer, therefore gains nothing: the
// person still has to see the screen.
func (a *authHandlers) showResetCode(w http.ResponseWriter, r *http.Request) {
	if a.resetWay(r) != resetHere {
		writeError(w, http.StatusForbidden, "A reset code can only be shown on the computer Cornmeal is installed on.")
		return
	}
	a.codeWindow.mu.Lock()
	defer a.codeWindow.mu.Unlock()
	if a.codeWindow.code != "" {
		_, err := a.opts.Auth.CheckResetCode(r.Context(), a.codeWindow.code)
		if err == nil {
			writeJSON(w, http.StatusOK, map[string]bool{"shown": true})
			return
		}
		if !errors.Is(err, auth.ErrBadResetCode) {
			a.fail(w, err)
			return
		}
	}
	code, err := a.opts.Auth.NewResetCode(r.Context())
	if errors.Is(err, auth.ErrNotSetUp) {
		writeError(w, http.StatusConflict, "Cornmeal isn't set up yet, so there is no password to reset.")
		return
	}
	if err != nil {
		a.fail(w, err)
		return
	}
	a.opts.Log.Info("showing a password reset code on this computer")
	a.codeWindow.code = code
	go func() {
		a.opts.ShowOnScreen(ResetCodeMessage(code)) // returns when the window is closed
		a.codeWindow.mu.Lock()
		defer a.codeWindow.mu.Unlock()
		if a.codeWindow.code == code {
			a.codeWindow.code = ""
		}
	}()
	writeJSON(w, http.StatusOK, map[string]bool{"shown": true})
}

// ResetCodeMessage is what the person at the computer reads.
func ResetCodeMessage(code string) string {
	return "Your code for choosing a new household password:\n\n" + code +
		"\n\nType it on Cornmeal's \"Forgot the password?\" page. It works once, for 15 minutes.\n\n" +
		"Didn't ask for this? Then ignore it, and don't give the code to anyone. Nothing has changed."
}

type resetRequest struct {
	Code       string `json:"code"`
	Password   string `json:"password"`
	DeviceName string `json:"device_name"`
	SignOutAll bool   `json:"sign_out_all"`
}

// resetPassword sets a new household password for someone with a code, and
// signs their device in.
func (a *authHandlers) resetPassword(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	// Counted apart from sign-in: whoever forgot the password has usually
	// just used up their sign-in tries.
	if !a.resetLimiter.Allow(ip) {
		tooMany(w)
		return
	}
	var req resetRequest
	if !decode(w, r, &req) {
		return
	}
	// Checked first, so a password that's too short doesn't use up the code.
	if msg := checkPassword(req.Password); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	id, err := a.opts.Auth.ResetPassword(r.Context(), req.Code, req.Password, req.SignOutAll)
	if errors.Is(err, auth.ErrBadResetCode) {
		a.resetLimiter.Fail(ip)
		a.opts.Log.Warn("password reset failed: wrong or expired code", "ip", ip)
		writeError(w, http.StatusUnauthorized, "That code isn't right, or it's too old. Check it, or get a new one.")
		return
	}
	if err != nil {
		a.fail(w, err)
		return
	}
	a.resetLimiter.Succeed(ip)
	a.opts.Limiter.Succeed(ip)
	a.opts.Log.Info("household password reset", "ip", ip, "signed_out_all", req.SignOutAll)
	token, _, err := a.opts.Auth.StartSession(r.Context(), id, deviceName(req.DeviceName))
	if err != nil {
		a.fail(w, err)
		return
	}
	a.setCookie(w, r, token)
	writeJSON(w, http.StatusOK, map[string]bool{"signed_in": true})
}
