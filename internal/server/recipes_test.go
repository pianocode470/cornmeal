package server

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pianocode470/cornmeal/internal/importer"
	"github.com/pianocode470/cornmeal/internal/recipes"
)

// recipeFixture sets up the household through the API, then adds recipes
// straight to the store: one of ours (read with AI) and one belonging to a
// second household that we must never see.
func recipeFixture(t *testing.T) (c *client, mine, theirs int64) {
	t.Helper()
	opts, db := testOptionsDB(t)
	h := New(opts)
	c = newClient(t, h)
	if rec, _ := c.do("POST", "/api/setup", setupBody()); rec.Code != http.StatusOK {
		t.Fatalf("setup: %d", rec.Code)
	}
	ctx := context.Background()
	household, ok, err := opts.Auth.OnlyHousehold(ctx)
	if err != nil || !ok {
		t.Fatal(err)
	}
	r := recipes.Recipe{
		Title: "Soup", Servings: "4", SourceURL: "https://example.com/soup", Method: recipes.MethodAIPage,
		Ingredients: []string{"1 onion"}, Steps: []string{"Simmer."},
	}
	if mine, err = opts.Recipes.Create(ctx, household, r); err != nil {
		t.Fatal(err)
	}
	other := insertHousehold(t, db)
	r.Title, r.Method = "Their secret stew", recipes.MethodPDFText
	if theirs, err = opts.Recipes.Create(ctx, other, r); err != nil {
		t.Fatal(err)
	}
	return c, mine, theirs
}

// insertHousehold adds a second household directly, which setup can't do.
func insertHousehold(t *testing.T, db *sql.DB) int64 {
	t.Helper()
	res, err := db.Exec(`INSERT INTO households (name, password_hash, created_at) VALUES ('Neighbors', 'x', 'now')`)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

func TestRecipesNeedSignIn(t *testing.T) {
	h := New(testOptions(t))
	c := newClient(t, h)
	for _, p := range []string{"/api/recipes", "/api/recipes/1", "/api/imports"} {
		if rec, _ := c.do("GET", p, ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d, want 401", p, rec.Code)
		}
	}
}

func TestRecipesListAndGet(t *testing.T) {
	c, mine, theirs := recipeFixture(t)
	rec, body := c.do("GET", "/api/recipes", "")
	list, _ := body["recipes"].([]any)
	if rec.Code != http.StatusOK || len(list) != 1 {
		t.Fatalf("list: %d %v", rec.Code, body)
	}
	if first := list[0].(map[string]any); first["title"] != "Soup" || first["ai"] != true {
		t.Fatalf("list item %v", first)
	}

	rec, body = c.do("GET", fmt.Sprintf("/api/recipes/%d", mine), "")
	if rec.Code != http.StatusOK || body["title"] != "Soup" || body["ai"] != true {
		t.Fatalf("get: %d %v", rec.Code, body)
	}
	for _, k := range []string{"cost", "price", "method"} {
		if _, ok := body[k]; ok {
			t.Errorf("recipe JSON has %q", k)
		}
	}

	// Another household's recipe looks exactly like one that doesn't exist.
	for _, p := range []string{fmt.Sprintf("/api/recipes/%d", theirs), "/api/recipes/999", "/api/recipes/abc", "/api/recipes/-1"} {
		if rec, _ := c.do("GET", p, ""); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", p, rec.Code)
		}
	}
}

func TestImportsListHidesFinishedFiles(t *testing.T) {
	opts, db := testOptionsDB(t)
	c := newClient(t, New(opts))
	c.do("POST", "/api/setup", setupBody())
	household, _, _ := opts.Auth.OnlyHousehold(context.Background())
	for i, st := range []string{"done", "needs_ai", "rejected"} {
		if _, err := db.Exec(`INSERT INTO import_files (household_id, sha256, original_name, kind, size_bytes, pages, status, reason, created_at)
			VALUES (?, ?, ?, 'pdf', 1, 1, ?, ?, 'now')`, household, []byte{byte(i)}, st+".pdf", st, map[bool]any{true: "Too big.", false: nil}[st == "rejected"]); err != nil {
			t.Fatal(err)
		}
	}
	// Older versions recorded non-PDF files; they must stay hidden.
	if _, err := db.Exec(`INSERT INTO import_files (household_id, sha256, original_name, kind, size_bytes, pages, status, reason, created_at)
		VALUES (?, x'09', 'notes.txt', 'unknown', 1, 0, 'rejected', 'This isn''t a PDF, JPEG or PNG file.', 'now')`, household); err != nil {
		t.Fatal(err)
	}
	_, body := c.do("GET", "/api/imports", "")
	files, _ := body["files"].([]any)
	if len(files) != 2 {
		t.Fatalf("files %v", body)
	}
	for _, f := range files {
		m := f.(map[string]any)
		if m["status"] == "done" {
			t.Fatalf("finished file listed: %v", m)
		}
		if _, ok := m["stored_name"]; ok {
			t.Fatal("stored file name leaked")
		}
	}
}

// uploadFixture is a signed-in client with a real folder watcher behind
// the upload API.
func uploadFixture(t *testing.T) (*client, string) {
	c, dir, _ := watcherFixture(t)
	return c, dir
}

func watcherFixture(t *testing.T) (*client, string, *importer.Watcher) {
	t.Helper()
	opts := testOptions(t)
	dir := t.TempDir()
	w := &importer.Watcher{
		Dir: dir, DataDir: t.TempDir(), Store: opts.Imports, Recipes: opts.Recipes,
		Log:       slog.New(slog.DiscardHandler),
		Household: opts.Auth.OnlyHousehold,
	}
	opts.Uploads = w
	c := newClient(t, New(opts))
	if rec, _ := c.do("POST", "/api/setup", setupBody()); rec.Code != http.StatusOK {
		t.Fatalf("setup: %d", rec.Code)
	}
	return c, dir, w
}

func (c *client) upload(name string, data []byte) (*httptest.ResponseRecorder, map[string]any) {
	c.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", name)
	fw.Write(data)
	mw.Close()
	req := httptest.NewRequest("POST", "/api/imports", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	var body map[string]any
	json.Unmarshal(rec.Body.Bytes(), &body)
	return rec, body
}

func TestUploadPDF(t *testing.T) {
	c, dir := uploadFixture(t)
	pdfBytes, err := os.ReadFile("../pdftext/testdata/chromium-print.pdf")
	if err != nil {
		t.Fatal(err)
	}
	rec, body := c.upload("Tikka masala.pdf", pdfBytes)
	if rec.Code != http.StatusCreated || body["recipe_id"] == float64(0) || body["name"] != "Tikka masala.pdf" {
		t.Fatalf("upload: %d %v", rec.Code, body)
	}
	if _, err := os.Stat(filepath.Join(dir, "Tikka masala.pdf")); err != nil {
		t.Fatal("copy not saved to the recipes folder")
	}
	if rec, body := c.upload("again.pdf", pdfBytes); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate: %d %v", rec.Code, body)
	}
	if rec, body := c.upload("notes.pdf", []byte("plain text")); rec.Code != http.StatusUnprocessableEntity || body["error"] != "This isn't a PDF file." {
		t.Fatalf("not a pdf: %d %v", rec.Code, body)
	}
	signedOut := newClient(t, c.h)
	if rec, _ := signedOut.upload("x.pdf", pdfBytes); rec.Code != http.StatusUnauthorized {
		t.Fatalf("signed out: %d", rec.Code)
	}
}

func TestUploadAllowsLargePDFButOtherBodiesStayCapped(t *testing.T) {
	c, _ := uploadFixture(t)
	big := append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte("% padding\n"), 300_000)...)
	big = append(big, []byte("\n%%EOF\n")...)
	if rec, body := c.upload("big.pdf", big); rec.Code != http.StatusCreated {
		t.Fatalf("3 MB upload: %d %v", rec.Code, body)
	}
	huge := `{"password":"` + strings.Repeat("x", 2<<20) + `","device_name":"x"}`
	if rec, _ := c.do("POST", "/api/signin", huge); rec.Code == http.StatusOK {
		t.Fatal("a 2 MB sign-in body was accepted")
	}
}

func TestRenameRecipe(t *testing.T) {
	c, mine, theirs := recipeFixture(t)
	path := fmt.Sprintf("/api/recipes/%d", mine)
	rec, body := c.do("PATCH", path, `{"title":"  Mom's soup  "}`)
	if rec.Code != http.StatusOK || body["title"] != "Mom's soup" || body["original_title"] != "Soup" {
		t.Fatalf("rename: %d %v", rec.Code, body)
	}
	if rec, _ := c.do("PATCH", path, `{"title":"`+strings.Repeat("x", 201)+`"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("long title: %d", rec.Code)
	}
	if rec, _ := c.do("PATCH", path, `{"title":"a\u0000b"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("control char: %d", rec.Code)
	}
	if rec, _ := c.do("PATCH", path, `{"title":"x","extra":1}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field: %d", rec.Code)
	}
	if rec, _ := c.do("PATCH", fmt.Sprintf("/api/recipes/%d", theirs), `{"title":"Mine now"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("other household: %d", rec.Code)
	}
	rec, body = c.do("PATCH", path, `{"title":""}`)
	if rec.Code != http.StatusOK || body["title"] != "Soup" || body["original_title"] != nil {
		t.Fatalf("reset: %d %v", rec.Code, body)
	}
}

func TestRenameKitchen(t *testing.T) {
	c, _, _ := recipeFixture(t)
	if rec, body := c.do("PATCH", "/api/household", `{"name":"Casa Smith"}`); rec.Code != http.StatusOK || body["name"] != "Casa Smith" {
		t.Fatalf("rename: %d %v", rec.Code, body)
	}
	if _, body := c.do("GET", "/api/session", ""); body["household_name"] != "Casa Smith" {
		t.Fatalf("session: %v", body)
	}
	for _, bad := range []string{`{"name":""}`, `{"name":"   "}`, `{"name":"` + strings.Repeat("x", 61) + `"}`} {
		if rec, _ := c.do("PATCH", "/api/household", bad); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, rec.Code)
		}
	}
	if rec, _ := newClient(t, c.h).do("PATCH", "/api/household", `{"name":"x"}`); rec.Code != http.StatusUnauthorized {
		t.Fatalf("signed out: %d", rec.Code)
	}
}

func TestUnreadablePDFSaysWhy(t *testing.T) {
	c, _, _ := watcherFixture(t)
	scan, err := os.ReadFile("../pdftext/testdata/image-only.pdf")
	if err != nil {
		t.Fatal(err)
	}
	rec, body := c.upload("scan.pdf", scan)
	reason, _ := body["reason"].(string)
	if rec.Code != http.StatusCreated || body["status"] != "unread" || !strings.Contains(reason, "picture") {
		t.Fatalf("upload: %d %v", rec.Code, body)
	}
	_, list := c.do("GET", "/api/imports", "")
	file := list["files"].([]any)[0].(map[string]any)
	if file["status"] != "unread" || file["reason"] != reason {
		t.Fatalf("file = %v", file)
	}
}

func TestRateRecipe(t *testing.T) {
	c, mine, theirs := recipeFixture(t)
	path := fmt.Sprintf("/api/recipes/%d/rating", mine)
	if rec, body := c.do("PUT", path, `{"stars":4}`); rec.Code != http.StatusOK || body["rating"] != float64(4) {
		t.Fatalf("rate: %d %v", rec.Code, body)
	}
	if _, body := c.do("GET", fmt.Sprintf("/api/recipes/%d", mine), ""); body["rating"] != float64(4) {
		t.Fatalf("get: %v", body)
	}
	for _, bad := range []string{`{"stars":6}`, `{"stars":-1}`, `{}`, `{"stars":"5"}`} {
		if rec, _ := c.do("PUT", path, bad); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d", bad, rec.Code)
		}
	}
	if rec, _ := c.do("PUT", fmt.Sprintf("/api/recipes/%d/rating", theirs), `{"stars":5}`); rec.Code != http.StatusNotFound {
		t.Fatalf("other household: %d", rec.Code)
	}
	if rec, _ := newClient(t, c.h).do("PUT", path, `{"stars":5}`); rec.Code != http.StatusUnauthorized {
		t.Fatalf("signed out: %d", rec.Code)
	}
}

func TestSearchAndSortRecipes(t *testing.T) {
	c, mine, _ := recipeFixture(t)
	c.do("PUT", fmt.Sprintf("/api/recipes/%d/rating", mine), `{"stars":5}`)
	_, body := c.do("GET", "/api/recipes?q=onio&sort=rating", "")
	list := body["recipes"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["rating"] != float64(5) {
		t.Fatalf("search: %v", body)
	}
	if _, body := c.do("GET", "/api/recipes?q=nothing-like-this", ""); len(body["recipes"].([]any)) != 0 {
		t.Fatalf("no match: %v", body)
	}
	if rec, _ := c.do("GET", "/api/recipes?sort=title", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad sort: %d", rec.Code)
	}
	if rec, _ := c.do("GET", "/api/recipes?q="+strings.Repeat("a", 201), ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("long query: %d", rec.Code)
	}
}

func TestEditRecipe(t *testing.T) {
	c, mine, theirs := recipeFixture(t)
	path := fmt.Sprintf("/api/recipes/%d", mine)
	body := `{"title":"Onion soup","servings":"6","source_url":"https://example.com/onion",
		"ingredients":["2 onions","  ","4 cups stock"],"steps":["Slice.","Simmer 20 minutes."]}`
	rec, got := c.do("PUT", path, body)
	if rec.Code != http.StatusOK || got["title"] != "Onion soup" || got["original_title"] != "Soup" || got["servings"] != "6" || got["edited"] != true {
		t.Fatalf("edit: %d %v", rec.Code, got)
	}
	if ing, _ := got["ingredients"].([]any); len(ing) != 2 || ing[1] != "4 cups stock" {
		t.Fatalf("blank lines should be dropped: %v", got["ingredients"])
	}
	if got["ai"] != true {
		t.Fatal("edit removed the AI badge")
	}

	bad := map[string]string{
		"no name":        `{"title":" ","ingredients":["1 egg"],"steps":["Cook."]}`,
		"no ingredients": `{"title":"x","ingredients":[" "],"steps":["Cook."]}`,
		"no steps":       `{"title":"x","ingredients":["1 egg"],"steps":[]}`,
		"script source":  `{"title":"x","source_url":"javascript:alert(1)","ingredients":["1 egg"],"steps":["Cook."]}`,
		"control chars":  `{"title":"x","ingredients":["1 egg\u0000"],"steps":["Cook."]}`,
		"unknown field":  `{"title":"x","ingredients":["1 egg"],"steps":["Cook."],"ai_model":"x"}`,
		"too long":       `{"title":"x","ingredients":["` + strings.Repeat("a", 1001) + `"],"steps":["Cook."]}`,
	}
	for name, b := range bad {
		if rec, _ := c.do("PUT", path, b); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, rec.Code)
		}
	}
	many := `{"title":"x","ingredients":[` + strings.TrimSuffix(strings.Repeat(`"1 egg",`, 101), ",") + `],"steps":["Cook."]}`
	if rec, _ := c.do("PUT", path, many); rec.Code != http.StatusBadRequest {
		t.Errorf("101 ingredients: %d, want 400", rec.Code)
	}

	// Another household's recipe can't be edited, and stays as it was.
	if rec, _ := c.do("PUT", fmt.Sprintf("/api/recipes/%d", theirs), body); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-household edit: %d", rec.Code)
	}
}

func TestScaleRecipe(t *testing.T) {
	c, mine, _ := recipeFixture(t)
	path := fmt.Sprintf("/api/recipes/%d", mine)
	c.do("PUT", path, `{"title":"Soup","servings":"4","ingredients":["1 onion","1½ cups stock","Salt to taste"],"steps":["Add 1 cup water."]}`)

	rec, got := c.do("GET", path+"?scale=2", "")
	ing, _ := got["ingredients"].([]any)
	steps, _ := got["steps"].([]any)
	if rec.Code != http.StatusOK || got["scale"] != float64(2) || got["servings"] != "8" || len(ing) != 3 ||
		ing[0] != "2 onions" || ing[1] != "3 cups stock" || ing[2] != "Salt to taste" || steps[0] != "Add 1 cup water." {
		t.Fatalf("scale 2: %d %v", rec.Code, got)
	}
	if _, got = c.do("GET", path+"?scale=0.5", ""); got["servings"] != "2" {
		t.Fatalf("scale ½: %v", got)
	}
	// The stored recipe is unchanged.
	if _, got = c.do("GET", path, ""); got["servings"] != "4" || got["scale"] != float64(1) {
		t.Fatalf("unscaled: %v", got)
	}
	for _, s := range []string{"0", "-1", "13", "abc", "NaN", "Inf"} {
		if rec, _ := c.do("GET", path+"?scale="+s, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("scale=%s: %d, want 400", s, rec.Code)
		}
	}
}

func TestUploadedMicrosoftPrintExplainsItself(t *testing.T) {
	c, _, _ := watcherFixture(t)
	b, err := os.ReadFile("../pdftext/testdata/microsoft-print.pdf")
	if err != nil {
		t.Fatal(err)
	}
	rec, body := c.upload("pancakes.pdf", b)
	reason, _ := body["reason"].(string)
	if rec.Code != http.StatusCreated || body["status"] != "reprint" || !strings.Contains(reason, "Save as PDF") {
		t.Fatalf("upload: %d %v", rec.Code, body)
	}
}

func TestImportNow(t *testing.T) {
	c, dir, w := watcherFixture(t)
	w.Interval, w.Settle = time.Hour, 20*time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	data, err := os.ReadFile("../pdftext/testdata/chromium-print.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Tikka.pdf"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if rec, _ := newClient(t, c.h).do("POST", "/api/imports/scan", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("signed out: %d", rec.Code)
	}
	if rec, body := c.do("POST", "/api/imports/scan", ""); rec.Code != http.StatusAccepted {
		t.Fatalf("scan: %d %v", rec.Code, body)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		_, body := c.do("GET", "/api/imports", "")
		p, _ := body["progress"].(map[string]any)
		if p["scanning"] == false {
			if p["added"] != float64(1) || body["recipe_count"] != float64(1) {
				t.Fatalf("after import: %v", body)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("still importing: %v", body)
		}
	}
}

func TestRecipeCountIsPerHousehold(t *testing.T) {
	c, _, _ := recipeFixture(t) // one recipe is ours, one is the neighbors'
	if _, body := c.do("GET", "/api/imports", ""); body["recipe_count"] != float64(1) {
		t.Fatalf("count: %v", body)
	}
}

func TestRecipePDF(t *testing.T) {
	opts, db := testOptionsDB(t)
	dataDir := t.TempDir()
	opts.Uploads = &importer.Watcher{
		Dir: t.TempDir(), DataDir: dataDir, Store: opts.Imports, Recipes: opts.Recipes,
		Log: slog.New(slog.DiscardHandler), Household: opts.Auth.OnlyHousehold,
	}
	c := newClient(t, New(opts))
	c.do("POST", "/api/setup", setupBody())
	pdfBytes, err := os.ReadFile("../pdftext/testdata/chromium-print.pdf")
	if err != nil {
		t.Fatal(err)
	}
	_, body := c.upload("Crème \"brûlée\".pdf", pdfBytes)
	recipe := fmt.Sprintf("/api/recipes/%v", body["recipe_id"])
	if _, body := c.do("GET", recipe, ""); body["has_pdf"] != true {
		t.Fatalf("has_pdf: %v", body)
	}
	rec, _ := c.do("GET", recipe+"/pdf", "")
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), pdfBytes) {
		t.Fatalf("pdf: %d, %d bytes", rec.Code, rec.Body.Len())
	}
	for k, want := range map[string]string{
		"Content-Type": "application/pdf", "X-Content-Type-Options": "nosniff", "Cache-Control": "no-store",
	} {
		if got := rec.Header().Get(k); got != want {
			t.Errorf("%s: %q, want %q", k, got, want)
		}
	}
	disp, params, err := mime.ParseMediaType(rec.Header().Get("Content-Disposition"))
	if err != nil || disp != "inline" || !strings.HasPrefix(params["filename"], "Crème") {
		t.Errorf("disposition %q %v %v", disp, params, err)
	}
	if rec, _ := newClient(t, c.h).do("GET", recipe+"/pdf", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("signed out: %d", rec.Code)
	}

	// Another household's PDF is out of reach, both through its recipe and
	// through one of our recipes pointing at its file.
	ctx := context.Background()
	other := insertHousehold(t, db)
	if err := os.WriteFile(filepath.Join(dataDir, importer.DirName, "theirs.pdf"), pdfBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	fileID, err := opts.Imports.Add(ctx, other, importer.File{SHA256: []byte{1}, OriginalName: "theirs.pdf",
		Kind: importer.KindPDF, StoredName: "theirs.pdf", Status: importer.StatusDone})
	if err != nil {
		t.Fatal(err)
	}
	r := recipes.Recipe{ImportFileID: fileID, Title: "Stew", Method: recipes.MethodPDFText, Ingredients: []string{"1 onion"}, Steps: []string{"Simmer."}}
	theirs, err := opts.Recipes.Create(ctx, other, r)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{fmt.Sprintf("/api/recipes/%d/pdf", theirs), "/api/recipes/999/pdf", "/api/recipes/abc/pdf"} {
		if rec, _ := c.do("GET", p, ""); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", p, rec.Code)
		}
	}
	household, _, _ := opts.Auth.OnlyHousehold(ctx)
	if _, _, err := opts.Uploads.Original(ctx, household, fileID); !errors.Is(err, importer.ErrNoOriginal) {
		t.Fatalf("another household's file: %v", err)
	}

	// Without the copies (a restored database, say) the recipe still works.
	if err := os.RemoveAll(filepath.Join(dataDir, importer.DirName)); err != nil {
		t.Fatal(err)
	}
	if rec, body := c.do("GET", recipe, ""); rec.Code != http.StatusOK || body["has_pdf"] != false {
		t.Fatalf("recipe without its copy: %d %v", rec.Code, body)
	}
	if rec, _ := c.do("GET", recipe+"/pdf", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("missing copy: %d", rec.Code)
	}
}
