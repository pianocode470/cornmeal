package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestHealthz(t *testing.T) {
	rec := get(t, "/healthz")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["status"] != "ok" {
		t.Fatalf("body = %q", rec.Body.String())
	}
}

type fakeDB struct{ err error }

func (f fakeDB) PingContext(context.Context) error { return f.err }

func TestHealthzDatabaseDown(t *testing.T) {
	opts := testOptions(t)
	opts.DB = fakeDB{errors.New("disk gone")}
	h := New(opts)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "disk gone") {
		t.Fatal("health check leaked the internal error")
	}
}

func TestVersion(t *testing.T) {
	rec := get(t, "/api/version")
	if !strings.Contains(rec.Body.String(), `"test-version"`) {
		t.Fatalf("body = %q", rec.Body.String())
	}
}

func TestIndexServed(t *testing.T) {
	rec := get(t, "/")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<html") {
		t.Fatalf("status = %d, body starts %q", rec.Code, rec.Body.String()[:min(80, rec.Body.Len())])
	}
}

func TestLicensesEndpoint(t *testing.T) {
	rec := get(t, "/api/licenses")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var doc struct {
		Components []struct {
			Name, License, Text string
		} `json:"components"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range doc.Components {
		if strings.HasPrefix(c.Name, "Go") && c.License == "BSD-3-Clause" && c.Text != "" {
			found = true
		}
	}
	if !found {
		t.Fatal("Go's license is missing from /api/licenses")
	}
}

func TestSecurityHeaders(t *testing.T) {
	rec := get(t, "/")
	for _, h := range []string{"Content-Security-Policy", "X-Content-Type-Options", "Referrer-Policy"} {
		if rec.Header().Get(h) == "" {
			t.Errorf("missing header %s", h)
		}
	}
	if csp := rec.Header().Get("Content-Security-Policy"); strings.Contains(csp, "unsafe") {
		t.Errorf("CSP allows unsafe sources: %s", csp)
	}
}

func TestCrossOriginPostRejected(t *testing.T) {
	h := New(testOptions(t))
	req := httptest.NewRequest(http.MethodPost, "/api/signin", strings.NewReader(`{"password":"x"}`))
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestHealthURL(t *testing.T) {
	cases := map[string]string{
		":8080":          "http://127.0.0.1:8080/healthz",
		"0.0.0.0:9000":   "http://127.0.0.1:9000/healthz",
		"10.0.0.5:8080":  "http://10.0.0.5:8080/healthz",
		"[::]:8080":      "http://127.0.0.1:8080/healthz",
		"not-an-address": "http://127.0.0.1:8080/healthz",
	}
	for in, want := range cases {
		if got := HealthURL(in); got != want {
			t.Errorf("HealthURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func get(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	h := New(testOptions(t))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestScanInterval(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"": 30 * time.Second, "abc": 30 * time.Second, "1": 30 * time.Second,
		"5": 5 * time.Second, "120": 2 * time.Minute, "99999": 30 * time.Second,
	} {
		if got := scanInterval(in); got != want {
			t.Errorf("scanInterval(%q) = %v, want %v", in, got, want)
		}
	}
}

// TestScriptsAreServed checks every script the page loads is embedded and
// served as JavaScript, so a missing file can't break the app silently.
func TestScriptsAreServed(t *testing.T) {
	h := New(testOptions(t))
	page := httptest.NewRecorder()
	h.ServeHTTP(page, httptest.NewRequest("GET", "/", nil))
	scripts := regexp.MustCompile(`<script src="(/[a-z]+\.js)"`).FindAllStringSubmatch(page.Body.String(), -1)
	if len(scripts) < 4 {
		t.Fatalf("found %d scripts in the page", len(scripts))
	}
	for _, m := range scripts {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", m[1], nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "javascript") {
			t.Errorf("%s: %d %s", m[1], rec.Code, rec.Header().Get("Content-Type"))
		}
	}
}
