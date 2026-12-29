package server

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/pianocode470/cornmeal/internal/importer"
	"github.com/pianocode470/cornmeal/internal/recipes"
)

func TestRecipePhotos(t *testing.T) {
	opts, db := testOptionsDB(t)
	opts.Uploads = &importer.Watcher{
		Dir: t.TempDir(), DataDir: t.TempDir(), Store: opts.Imports, Recipes: opts.Recipes, Photos: opts.Photos,
		Log: slog.New(slog.DiscardHandler), Household: opts.Auth.OnlyHousehold,
	}
	c := newClient(t, New(opts))
	c.do("POST", "/api/setup", setupBody())
	pdf, err := os.ReadFile("../pdftext/testdata/photo-clear.pdf")
	if err != nil {
		t.Fatal(err)
	}
	_, body := c.upload("stew.pdf", pdf)
	recipe := fmt.Sprintf("/api/recipes/%v", body["recipe_id"])

	// The photo in the PDF shows by itself, everywhere the recipe is listed.
	_, got := c.do("GET", recipe, "")
	first, _ := got["photo"].(string)
	if first == "" {
		t.Fatalf("no photo found: %v", got)
	}
	_, list := c.do("GET", "/api/recipes", "")
	if p := list["recipes"].([]any)[0].(map[string]any)["photo"]; p != first {
		t.Fatalf("list shows %v, want %s", p, first)
	}
	c.do("POST", "/api/plan", fmt.Sprintf(`{"day":"2026-12-23","recipe_id":%v}`, body["recipe_id"]))
	_, plan := c.do("GET", "/api/plan?from=2026-12-23&days=1", "")
	if p := plan["days"].([]any)[0].(map[string]any)["items"].([]any)[0].(map[string]any)["photo"]; p != first {
		t.Fatalf("plan shows %v, want %s", p, first)
	}
	rec, _ := c.do("GET", recipe+"/photo?v="+first, "")
	if _, err := jpeg.Decode(rec.Body); err != nil || rec.Header().Get("Content-Type") != "image/jpeg" ||
		!strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("photo: %d %v %v", rec.Code, rec.Header(), err)
	}

	// Picking another photo from the PDF, then none.
	if _, s := c.do("GET", recipe+"/pdf-photos", ""); s["count"] != float64(2) || s["showing"] != "pdf" || s["own"] != false {
		t.Fatalf("choices: %v", s)
	}
	if rec, _ := c.do("GET", recipe+"/pdf-photos/1", ""); rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("a choice: %d", rec.Code)
	}
	if _, s := c.do("PUT", recipe+"/photo", `{"use":"pdf","n":1}`); s["photo"] == first || s["photo"] == "" {
		t.Fatalf("after picking: %v", s)
	}
	if _, s := c.do("PUT", recipe+"/photo", `{"use":"none"}`); s["photo"] != "" {
		t.Fatalf("after no photo: %v", s)
	}
	for _, tc := range []struct {
		method, path, body string
		want               int
	}{
		{"GET", "/photo", "", 404},
		{"GET", "/photo/own", "", 404},
		{"GET", "/pdf-photos/2", "", 404},
		{"GET", "/pdf-photos/-1", "", 404},
		{"GET", "/pdf-photos/x", "", 404},
		{"PUT", "/photo", `{"use":"own"}`, 404},
		{"PUT", "/photo", `{"use":"pdf","n":99}`, 404},
		{"PUT", "/photo", `{"use":"../../etc"}`, 400},
		{"POST", "/photo", "<script>", 422},
	} {
		if rec, _ := c.do(tc.method, recipe+tc.path, tc.body); rec.Code != tc.want {
			t.Errorf("%s %s %s: %d, want %d", tc.method, tc.path, tc.body, rec.Code, tc.want)
		}
	}

	// The person's own photo. It may be larger than other requests.
	var photo bytes.Buffer
	if err := jpeg.Encode(&photo, image.NewGray(image.Rect(0, 0, 500, 500)), nil); err != nil {
		t.Fatal(err)
	}
	big := photo.String() + strings.Repeat("\x00", 2*maxBodyBytes)
	if rec, s := c.do("POST", recipe+"/photo", big); rec.Code != http.StatusOK || s["showing"] != "own" || s["own"] != true {
		t.Fatalf("own photo: %d %v", rec.Code, s)
	}

	// Signed out, and another household's recipe.
	other := insertHousehold(t, db)
	theirs, err := opts.Recipes.Create(context.Background(), other, recipes.Recipe{Title: "Stew", Method: recipes.MethodPDFText,
		Ingredients: []string{"1 onion"}, Steps: []string{"Simmer."}})
	if err != nil {
		t.Fatal(err)
	}
	if err := opts.Photos.AddOwn(context.Background(), other, theirs, photo.Bytes()); err != nil {
		t.Fatal(err)
	}
	for _, r := range [][3]string{
		{"GET", "/photo", ""}, {"GET", "/photo/own", ""}, {"GET", "/pdf-photos", ""}, {"GET", "/pdf-photos/0", ""},
		{"PUT", "/photo", `{"use":"none"}`}, {"POST", "/photo", photo.String()},
	} {
		if rec, _ := newClient(t, c.h).do(r[0], recipe+r[1], r[2]); rec.Code != http.StatusUnauthorized {
			t.Errorf("signed out %s %s: %d", r[0], r[1], rec.Code)
		}
		if rec, _ := c.do(r[0], fmt.Sprintf("/api/recipes/%d%s", theirs, r[1]), r[2]); rec.Code != http.StatusNotFound {
			t.Errorf("another household's %s %s: %d", r[0], r[1], rec.Code)
		}
	}
}

func TestPhotoFromAnotherSiteIsRefused(t *testing.T) {
	c, mine, _ := recipeFixture(t)
	req := httptest.NewRequest("POST", fmt.Sprintf("/api/recipes/%d/photo", mine), strings.NewReader("x"))
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	req.AddCookie(c.cookie)
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("%d, want 403", rec.Code)
	}
}
