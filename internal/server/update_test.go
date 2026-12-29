package server

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/pianocode470/cornmeal/internal/update"
)

type fakeUpdates struct {
	installs int
	err      error
}

func (f *fakeUpdates) Info() update.Info {
	return update.Info{How: update.BySelf, Current: "v1.0.0", State: update.Idle, Available: "v1.1.0"}
}
func (f *fakeUpdates) Check(context.Context) error { return f.err }
func (f *fakeUpdates) Install() error {
	if f.err == nil {
		f.installs++
	}
	return f.err
}

func TestUpdateFromSettings(t *testing.T) {
	opts := testOptions(t)
	u := &fakeUpdates{}
	opts.Updates = u
	c := newClient(t, New(opts))
	requests := [][2]string{{"GET", "/api/update"}, {"POST", "/api/update/check"}, {"POST", "/api/update/install"}}
	for _, r := range requests {
		if rec, _ := c.do(r[0], r[1], ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s signed out: %d", r[1], rec.Code)
		}
	}
	if u.installs != 0 {
		t.Fatal("someone signed out started an update")
	}
	c.do("POST", "/api/setup", setupBody())
	if rec, info := c.do("GET", "/api/update", ""); rec.Code != http.StatusOK || info["available"] != "v1.1.0" {
		t.Errorf("info %d %v", rec.Code, info)
	}
	if rec, _ := c.do("POST", "/api/update/install", ""); rec.Code != http.StatusAccepted || u.installs != 1 {
		t.Errorf("install %d, %d installs", rec.Code, u.installs)
	}
	u.err = update.Problem("An update is already running.")
	if rec, out := c.do("POST", "/api/update/install", ""); rec.Code != http.StatusConflict || out["error"] != "An update is already running." {
		t.Errorf("busy: %d %v", rec.Code, out)
	}
	u.err = errors.New("secret detail")
	if rec, out := c.do("POST", "/api/update/check", ""); rec.Code != http.StatusInternalServerError || out["error"] == "secret detail" {
		t.Errorf("internal error: %d %v", rec.Code, out)
	}
}
