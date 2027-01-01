package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pianocode470/cornmeal/internal/auth"
	"github.com/pianocode470/cornmeal/internal/backup"
	"github.com/pianocode470/cornmeal/internal/db"
	"github.com/pianocode470/cornmeal/internal/grocery"
	"github.com/pianocode470/cornmeal/internal/importer"
	"github.com/pianocode470/cornmeal/internal/photos"
	"github.com/pianocode470/cornmeal/internal/plan"
	"github.com/pianocode470/cornmeal/internal/recipes"
	"github.com/pianocode470/cornmeal/internal/trash"
)

func testOptions(t *testing.T) Options {
	t.Helper()
	opts, _ := testOptionsDB(t)
	return opts
}

// testOptionsDB also returns the database, for tests that add rows directly.
func testOptionsDB(t *testing.T) (Options, *sql.DB) {
	t.Helper()
	dir := t.TempDir()
	d, err := db.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return Options{
		Version: "test-version",
		Auth:    auth.NewStore(d.DB),
		Limiter: auth.NewLimiter(5, 50, 15*time.Minute),
		Recipes: recipes.NewStore(d.DB),
		Photos:  photos.NewStore(d.DB, t.TempDir()),
		Trash:   trash.NewStore(d.DB, t.TempDir(), slog.New(slog.DiscardHandler)),
		Imports: importer.NewStore(d.DB),
		Plan:    plan.NewStore(d.DB),
		Checks:  grocery.NewChecks(d.DB),
		Sent:    grocery.NewSent(d.DB),
	}, d.DB
}

// client sends requests to h and keeps the session cookie, like a browser.
type client struct {
	t      *testing.T
	h      http.Handler
	cookie *http.Cookie
	ip     string
}

func (c *client) do(method, path, body string) (*httptest.ResponseRecorder, map[string]any) {
	c.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if c.ip != "" {
		req.RemoteAddr = c.ip + ":1234"
		req.Host = c.ip + ":8080"
	}
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == cookieName {
			if ck.MaxAge < 0 {
				c.cookie = nil
			} else {
				c.cookie = ck
			}
		}
	}
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func newClient(t *testing.T, h http.Handler) *client { return &client{t: t, h: h} }

func setupBody() string {
	return `{"household_name":"The Kitchen","password":"long-enough-pw","device_name":"Kitchen phone"}`
}

func TestSetupFlow(t *testing.T) {
	h := New(testOptions(t))
	c := newClient(t, h)

	_, s := c.do("GET", "/api/session", "")
	if s["setup_needed"] != true || s["signed_in"] != false {
		t.Fatalf("fresh install session = %v", s)
	}
	weak := `{"household_name":"x","password":"short","device_name":""}`
	if rec, _ := c.do("POST", "/api/setup", weak); rec.Code != http.StatusBadRequest {
		t.Fatalf("weak password: status %d", rec.Code)
	}
	rec, _ := c.do("POST", "/api/setup", setupBody())
	if rec.Code != http.StatusOK || c.cookie == nil {
		t.Fatalf("setup: status %d, cookie %v", rec.Code, c.cookie)
	}
	if !c.cookie.HttpOnly || c.cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookie flags: %+v", c.cookie)
	}
	_, s = c.do("GET", "/api/session", "")
	if s["signed_in"] != true || s["household_name"] != "The Kitchen" || s["setup_needed"] != false {
		t.Fatalf("after setup session = %v", s)
	}
	// A second setup is refused.
	other := newClient(t, h)
	if rec, _ := other.do("POST", "/api/setup", setupBody()); rec.Code != http.StatusConflict {
		t.Fatalf("second setup: status %d", rec.Code)
	}
}

func TestSignInDevicesAndSignOut(t *testing.T) {
	h := New(testOptions(t))
	owner := newClient(t, h)
	owner.do("POST", "/api/setup", setupBody())

	phone := newClient(t, h)
	if rec, _ := phone.do("GET", "/api/devices", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("devices without sign-in: status %d", rec.Code)
	}
	if rec, _ := phone.do("POST", "/api/signin", `{"password":"not-the-password","device_name":"phone"}`); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password: status %d", rec.Code)
	}
	if rec, _ := phone.do("POST", "/api/signin", `{"password":"long-enough-pw","device_name":"Kitchen tablet"}`); rec.Code != http.StatusOK {
		t.Fatalf("sign-in: status %d", rec.Code)
	}

	_, list := owner.do("GET", "/api/devices", "")
	devices := list["devices"].([]any)
	if len(devices) != 2 {
		t.Fatalf("want 2 devices, got %v", devices)
	}
	var tabletID string
	for _, d := range devices {
		m := d.(map[string]any)
		if m["device_name"] == "Kitchen tablet" {
			tabletID = m["id"].(string)
			if m["current"] == true {
				t.Fatal("the tablet should not be the owner's current device")
			}
		}
	}

	// The owner signs the tablet out remotely.
	if rec, _ := owner.do("DELETE", "/api/devices/"+tabletID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("revoke: status %d", rec.Code)
	}
	if rec, _ := phone.do("GET", "/api/devices", ""); rec.Code != http.StatusUnauthorized {
		t.Fatal("revoked device still works")
	}
	if rec, _ := owner.do("DELETE", "/api/devices/"+tabletID, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("revoking twice: status %d", rec.Code)
	}

	owner.do("POST", "/api/signout", "")
	if owner.cookie != nil {
		t.Fatal("sign-out did not clear the cookie")
	}
	_, s := owner.do("GET", "/api/session", "")
	if s["signed_in"] != false {
		t.Fatal("still signed in after sign-out")
	}
}

func TestSignInRateLimited(t *testing.T) {
	h := New(testOptions(t))
	newClient(t, h).do("POST", "/api/setup", setupBody())
	attacker := newClient(t, h)
	attacker.ip = "203.0.113.9"
	for range 5 {
		attacker.do("POST", "/api/signin", `{"password":"guess-guess-guess"}`)
	}
	rec, _ := attacker.do("POST", "/api/signin", `{"password":"long-enough-pw"}`)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status %d, want 429 even with the right password", rec.Code)
	}
	// Someone else is not blocked.
	friend := newClient(t, h)
	friend.ip = "198.51.100.7"
	if rec, _ := friend.do("POST", "/api/signin", `{"password":"long-enough-pw"}`); rec.Code != http.StatusOK {
		t.Fatalf("other address: status %d", rec.Code)
	}
}

func TestSecureCookieBehindHTTPS(t *testing.T) {
	opts := testOptions(t)
	opts.HTTPS = true
	c := newClient(t, New(opts))
	c.do("POST", "/api/setup", setupBody())
	if c.cookie == nil || !c.cookie.Secure {
		t.Fatal("cookie should be Secure when HTTPS is on")
	}
}

func TestUnknownFieldsRejected(t *testing.T) {
	c := newClient(t, New(testOptions(t)))
	if rec, _ := c.do("POST", "/api/signin", `{"password":"x","admin":true}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestAPINotCached(t *testing.T) {
	rec, _ := newClient(t, New(testOptions(t))).do("GET", "/api/session", "")
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("API responses must not be cached")
	}
}

type fakeBackups []backup.Backup

func (f fakeBackups) List() ([]backup.Backup, error) { return f, nil }

func TestBackupsNeedSignIn(t *testing.T) {
	opts := testOptions(t)
	opts.Backups = fakeBackups{{Name: "cornmeal-20261217-030000.db", Size: 4096, TakenAt: time.Now()}}
	h := New(opts)
	stranger := newClient(t, h)
	if rec, _ := stranger.do("GET", "/api/backups", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("status %d, want 401", rec.Code)
	}
	owner := newClient(t, h)
	owner.do("POST", "/api/setup", setupBody())
	_, out := owner.do("GET", "/api/backups", "")
	if list, _ := out["backups"].([]any); len(list) != 1 {
		t.Fatalf("backups = %v", out)
	}
}
