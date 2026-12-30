package server

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

var codeInText = regexp.MustCompile(`[A-Z2-7]{4}-[A-Z2-7]{4}`)

// screen stands in for the computer's screen: each window stays open until
// close is called.
type screen struct {
	texts chan string
	close chan struct{}
}

func newScreen() *screen { return &screen{make(chan string, 10), make(chan struct{})} }

func (s *screen) show(text string) {
	s.texts <- text
	<-s.close
}

func (s *screen) code(t *testing.T) string {
	t.Helper()
	select {
	case text := <-s.texts:
		return codeInText.FindString(text)
	case <-time.After(5 * time.Second):
		t.Fatal("no window was shown")
		return ""
	}
}

func resetBody(code, extra string) string {
	return `{"code":"` + code + `","password":"brand-new-pw","device_name":"PC"` + extra + `}`
}

func TestResetPasswordOnTheComputer(t *testing.T) {
	opts := testOptions(t)
	scr := newScreen()
	opts.ShowOnScreen = scr.show
	h := New(opts)
	phone := newClient(t, h)
	phone.ip = "192.168.1.30"
	phone.do("POST", "/api/setup", setupBody())

	pc := newClient(t, h)
	pc.ip = "127.0.0.1"
	if _, s := pc.do("GET", "/api/session", ""); s["password_reset"] != "here" {
		t.Fatalf("session = %v", s)
	}
	// Failed sign-ins must not block the reset that follows them.
	for range 6 {
		pc.do("POST", "/api/signin", `{"password":"what-was-it-again"}`)
	}
	rec, _ := pc.do("POST", "/api/password-reset/code", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("show code: status %d", rec.Code)
	}
	code := scr.code(t)
	if code == "" || strings.Contains(rec.Body.String(), code) {
		t.Fatalf("code %q, answer %s", code, rec.Body)
	}
	// Pressing the button again keeps the window that is open.
	pc.do("POST", "/api/password-reset/code", "")
	select {
	case <-scr.texts:
		t.Fatal("a second window opened")
	case <-time.After(50 * time.Millisecond):
	}
	// A weak password doesn't use up the code.
	if rec, _ := pc.do("POST", "/api/password-reset", `{"code":"`+code+`","password":"short"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("weak password: status %d", rec.Code)
	}
	if rec, _ := pc.do("POST", "/api/password-reset", resetBody(code, "")); rec.Code != http.StatusOK || pc.cookie == nil {
		t.Fatalf("reset: status %d", rec.Code)
	}
	if rec, _ := phone.do("GET", "/api/devices", ""); rec.Code != http.StatusOK {
		t.Fatal("the phone was signed out without being asked to")
	}
	// The used code's window may still be open; asking again shows a new one.
	pc.do("POST", "/api/password-reset/code", "")
	second := scr.code(t)
	if rec, _ := pc.do("POST", "/api/password-reset", resetBody(second, `,"sign_out_all":true`)); rec.Code != http.StatusOK {
		t.Fatalf("second reset: status %d", rec.Code)
	}
	if rec, _ := phone.do("GET", "/api/devices", ""); rec.Code != http.StatusUnauthorized {
		t.Fatal("the phone should be signed out")
	}
	if rec, _ := pc.do("GET", "/api/devices", ""); rec.Code != http.StatusOK {
		t.Fatal("the device that reset the password should be signed in")
	}
	close(scr.close)
}

func TestResetCodeNotForOtherDevices(t *testing.T) {
	opts := testOptions(t)
	opts.ShowOnScreen = func(string) { t.Error("a window opened for another device") }
	h := New(opts)
	newClient(t, h).do("POST", "/api/setup", setupBody())

	phone := newClient(t, h)
	phone.ip = "192.168.1.30"
	if _, s := phone.do("GET", "/api/session", ""); s["password_reset"] != "computer" {
		t.Fatalf("session = %v", s)
	}
	if rec, _ := phone.do("POST", "/api/password-reset/code", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("status %d, want 403", rec.Code)
	}
	// Claiming to be local in headers doesn't help.
	req := httptest.NewRequest("POST", "/api/password-reset/code", nil)
	req.RemoteAddr, req.Host = "192.168.1.30:999", "localhost:8080"
	req.Header.Set("X-Forwarded-For", "127.0.0.1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("faked address: status %d, want 403", rec.Code)
	}
	// Nor does another website open in the computer's own browser.
	req = httptest.NewRequest("POST", "/api/password-reset/code", nil)
	req.RemoteAddr, req.Host = "127.0.0.1:999", "localhost:8080"
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("other website: status %d, want 403", rec.Code)
	}
}

func TestResetCodeFromTheCommand(t *testing.T) {
	opts := testOptions(t)
	opts.Container = true
	h := New(opts)
	owner := newClient(t, h)
	if _, s := owner.do("GET", "/api/session", ""); s["password_reset"] != nil {
		t.Fatalf("reset offered before setup: %v", s)
	}
	owner.do("POST", "/api/setup", setupBody())
	if _, s := owner.do("GET", "/api/session", ""); s["password_reset"] != nil {
		t.Fatalf("reset offered while signed in: %v", s)
	}
	phone := newClient(t, h)
	phone.ip = "192.168.1.30"
	if _, s := phone.do("GET", "/api/session", ""); s["password_reset"] != "container" {
		t.Fatalf("session = %v", s)
	}
	if rec, _ := phone.do("POST", "/api/password-reset/code", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("status %d, want 403", rec.Code)
	}
	code, err := opts.Auth.NewResetCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if rec, _ := phone.do("POST", "/api/password-reset", resetBody(code, "")); rec.Code != http.StatusOK || phone.cookie == nil {
		t.Fatalf("reset: status %d", rec.Code)
	}
}

func TestResetGuessesRateLimited(t *testing.T) {
	opts := testOptions(t)
	h := New(opts)
	newClient(t, h).do("POST", "/api/setup", setupBody())
	code, err := opts.Auth.NewResetCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	attacker := newClient(t, h)
	attacker.ip = "192.168.1.66"
	for range 5 {
		if rec, _ := attacker.do("POST", "/api/password-reset", resetBody("AAAA-AAAA", "")); rec.Code != http.StatusUnauthorized {
			t.Fatalf("wrong code: status %d", rec.Code)
		}
	}
	if rec, _ := attacker.do("POST", "/api/password-reset", resetBody(code, "")); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status %d, want 429", rec.Code)
	}
}
