package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/pianocode470/cornmeal/internal/grocery"
	"github.com/pianocode470/cornmeal/internal/recipes"
)

func groceryTexts(body map[string]any) map[string]bool {
	out := map[string]bool{}
	items, _ := body["items"].([]any)
	for _, it := range items {
		m := it.(map[string]any)
		out[m["text"].(string)] = m["checked"].(bool)
	}
	return out
}

func TestGroceryLists(t *testing.T) {
	c, mine, theirs := recipeFixture(t) // our "Soup" has "1 onion"
	c.do("PUT", fmt.Sprintf("/api/recipes/%d", mine), `{"title":"Soup","ingredients":["1 onion","2 cups stock","Salt, to taste"],"steps":["Simmer."]}`)

	// One recipe, doubled.
	rec, body := c.do("GET", fmt.Sprintf("/api/grocery?recipe=%d&scale=2", mine), "")
	got := groceryTexts(body)
	if rec.Code != http.StatusOK || body["list"] != fmt.Sprintf("recipe:%d", mine) || len(got) != 3 {
		t.Fatalf("recipe list: %d %v", rec.Code, body)
	}
	if _, ok := got["2 onions"]; !ok {
		t.Fatalf("doubled onion missing: %v", got)
	}
	if _, ok := got["1 carton stock"]; !ok {
		t.Fatalf("doubled stock missing: %v", got)
	}

	// The week: soup on Monday (1×) and Wednesday (2×) adds up to 3 onions.
	for _, b := range []string{
		fmt.Sprintf(`{"day":"2026-12-14","recipe_id":%d}`, mine),
		fmt.Sprintf(`{"day":"2026-12-16","recipe_id":%d,"scale":2}`, mine),
		fmt.Sprintf(`{"day":"2026-12-21","recipe_id":%d}`, mine), // next week: not included
	} {
		if rec, _ := c.do("POST", "/api/plan", b); rec.Code != http.StatusCreated {
			t.Fatalf("plan: %d", rec.Code)
		}
	}
	rec, body = c.do("GET", "/api/grocery?from=2026-12-14", "")
	got = groceryTexts(body)
	if _, ok := got["3 onions"]; rec.Code != http.StatusOK || !ok {
		t.Fatalf("week list: %d %v", rec.Code, body)
	}
	if _, ok := got["2 cartons stock"]; !ok {
		t.Fatalf("week stock: %v", got)
	}

	// Tick and untick; the tick is shared by the household.
	if rec, _ := c.do("PUT", "/api/grocery/checks", `{"list":"plan:2026-12-14","key":"onion","checked":true}`); rec.Code != http.StatusNoContent {
		t.Fatalf("tick: %d", rec.Code)
	}
	if _, body = c.do("GET", "/api/grocery?from=2026-12-14", ""); !groceryTexts(body)["3 onions"] {
		t.Fatalf("tick not shown: %v", body)
	}
	if rec, _ := c.do("DELETE", "/api/grocery/checks?list="+url.QueryEscape("plan:2026-12-14"), ""); rec.Code != http.StatusNoContent {
		t.Fatalf("clear: %d", rec.Code)
	}
	if _, body = c.do("GET", "/api/grocery?from=2026-12-14", ""); groceryTexts(body)["3 onions"] {
		t.Fatal("clear didn't untick")
	}

	// An empty week is an empty list, not an error.
	if rec, body := c.do("GET", "/api/grocery?from=2027-01-04", ""); rec.Code != http.StatusOK || len(body["items"].([]any)) != 0 {
		t.Fatalf("empty week: %d %v", rec.Code, body)
	}

	// Bad input and another household's recipe.
	for path, want := range map[string]int{
		fmt.Sprintf("/api/grocery?recipe=%d", theirs):        http.StatusNotFound,
		"/api/grocery?recipe=abc":                            http.StatusNotFound,
		fmt.Sprintf("/api/grocery?recipe=%d&scale=50", mine): http.StatusBadRequest,
		"/api/grocery?from=nope":                             http.StatusBadRequest,
		"/api/grocery":                                       http.StatusBadRequest,
	} {
		if rec, _ := c.do("GET", path, ""); rec.Code != want {
			t.Errorf("GET %s: %d, want %d", path, rec.Code, want)
		}
	}
	for _, b := range []string{`{"list":"plan:x","key":"onion","checked":true}`, `{"list":"plan:2026-12-14","key":"","checked":true}`} {
		if rec, _ := c.do("PUT", "/api/grocery/checks", b); rec.Code != http.StatusBadRequest {
			t.Errorf("PUT %s: %d, want 400", b, rec.Code)
		}
	}
}

func TestGroceryNeedsSignIn(t *testing.T) {
	c := newClient(t, New(testOptions(t)))
	for _, r := range [][2]string{{"GET", "/api/grocery?from=2026-12-14"}, {"PUT", "/api/grocery/checks"}, {"DELETE", "/api/grocery/checks?list=recipe:1"},
		{"GET", "/api/grocery/sent"}, {"POST", "/api/grocery/sent?recipe=1"}, {"POST", "/api/grocery/sent/1/saved"}} {
		if rec, _ := c.do(r[0], r[1], `{}`); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s: %d, want 401", r[0], r[1], rec.Code)
		}
	}
}

func TestSendListToPhone(t *testing.T) {
	opts, db := testOptionsDB(t)
	c := newClient(t, New(opts))
	if rec, _ := c.do("POST", "/api/setup", setupBody()); rec.Code != http.StatusOK {
		t.Fatalf("setup: %d", rec.Code)
	}
	ctx := context.Background()
	household, _, err := opts.Auth.OnlyHousehold(ctx)
	if err != nil {
		t.Fatal(err)
	}
	soup, err := opts.Recipes.Create(ctx, household, recipes.Recipe{Title: "Soup", Method: recipes.MethodPDFText, Ingredients: []string{"1 onion", "2 cups stock"}, Steps: []string{"Simmer."}})
	if err != nil {
		t.Fatal(err)
	}
	if rec, body := c.do("GET", "/api/grocery/sent", ""); rec.Code != http.StatusOK || body["list"] != nil {
		t.Fatalf("nothing sent yet: %d %v", rec.Code, body)
	}

	// What's ticked on the computer arrives ticked on the phone.
	c.do("PUT", "/api/grocery/checks", fmt.Sprintf(`{"list":"recipe:%d","key":"onion","checked":true}`, soup))
	send := fmt.Sprintf("/api/grocery/sent?recipe=%d&scale=2", soup)
	rec, body := c.do("POST", send, `{"title":"Groceries for Soup"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("send: %d %v", rec.Code, body)
	}
	first := body["id"].(float64)
	_, body = c.do("GET", "/api/grocery/sent", "")
	list := body["list"].(map[string]any)
	got := groceryTexts(list)
	if ticked, ok := got["2 onions"]; !ok || !ticked || got["1 carton stock"] || len(got) != 2 {
		t.Fatalf("sent items: %v", got)
	}
	if list["title"] != "Groceries for Soup" || list["saved_on"] != "" || list["sent_from"] == "" {
		t.Fatalf("sent list: %v", list)
	}

	// Another household neither sees it nor can mark it saved.
	other := insertHousehold(t, db)
	if _, err := opts.Sent.Latest(ctx, other); !errors.Is(err, grocery.ErrNotSent) {
		t.Fatalf("other household read the list: %v", err)
	}
	if err := opts.Sent.MarkSaved(ctx, other, int64(first), "x"); !errors.Is(err, grocery.ErrNotSent) {
		t.Fatalf("other household marked the list: %v", err)
	}

	saved := func(id float64) int {
		rec, _ := c.do("POST", fmt.Sprintf("/api/grocery/sent/%.0f/saved", id), "")
		return rec.Code
	}
	if code := saved(first); code != http.StatusNoContent {
		t.Fatalf("saved: %d", code)
	}
	if _, body = c.do("GET", "/api/grocery/sent", ""); body["list"].(map[string]any)["saved_on"] == "" {
		t.Fatalf("not marked saved: %v", body)
	}

	// Sending again replaces it: a new id, waiting again.
	_, body = c.do("POST", send, `{"title":"Again"}`)
	second := body["id"].(float64)
	if second == first {
		t.Fatal("a new list must get a new id")
	}
	if code := saved(first); code != http.StatusNotFound {
		t.Fatalf("saved the replaced list: %d", code)
	}
	if _, body = c.do("GET", "/api/grocery/sent", ""); body["list"].(map[string]any)["saved_on"] != "" {
		t.Fatalf("new list should wait: %v", body)
	}

	// A list nobody picked up for over a week is no longer offered.
	if _, err := db.Exec(`UPDATE sent_lists SET sent_at = '2020-01-01T00:00:00Z'`); err != nil {
		t.Fatal(err)
	}
	if _, body = c.do("GET", "/api/grocery/sent", ""); body["list"] != nil {
		t.Fatalf("old list still offered: %v", body)
	}

	for path, want := range map[string]int{
		"/api/grocery/sent?from=2027-01-04": http.StatusBadRequest, // empty week
		"/api/grocery/sent":                 http.StatusBadRequest,
		"/api/grocery/sent?recipe=999":      http.StatusNotFound,
	} {
		if rec, _ := c.do("POST", path, `{"title":"x"}`); rec.Code != want {
			t.Errorf("POST %s: %d, want %d", path, rec.Code, want)
		}
	}
	if rec, _ := c.do("POST", send, `{"title":" "}`); rec.Code != http.StatusBadRequest {
		t.Errorf("no title: %d", rec.Code)
	}
}

func TestAnytimeGroceries(t *testing.T) {
	c, mine, _ := recipeFixture(t) // our "Soup" has "1 onion"
	add := func(day string, scale int) {
		t.Helper()
		if rec, _ := c.do("POST", "/api/plan", fmt.Sprintf(`{"day":%q,"recipe_id":%d,"scale":%d}`, day, mine, scale)); rec.Code != http.StatusCreated {
			t.Fatalf("add to %s: %d", day, rec.Code)
		}
	}
	list := func(from string) map[string]bool {
		t.Helper()
		rec, body := c.do("GET", "/api/grocery?from="+from, "")
		if rec.Code != http.StatusOK || body["list"] != "plan:"+from {
			t.Fatalf("list %s: %d %v", from, rec.Code, body)
		}
		return groceryTexts(body)
	}
	if got := list("anytime"); len(got) != 0 {
		t.Fatalf("empty: %v", got)
	}

	// Anytime meals add up on their own, apart from the week's.
	add("anytime", 1)
	add("anytime", 3)
	add("2026-12-14", 2)
	if _, ok := list("anytime")["4 onions"]; !ok {
		t.Fatalf("anytime list: %v", list("anytime"))
	}
	if _, ok := list("2026-12-14")["2 onions"]; !ok {
		t.Fatalf("week list: %v", list("2026-12-14"))
	}
	if _, body := c.do("GET", "/api/plan?from=2026-12-14", ""); len(body["anytime"].([]any)) != 2 {
		t.Fatalf("board: %v", body)
	}

	// Ticks and sending to a phone work as for a week.
	if rec, _ := c.do("PUT", "/api/grocery/checks", `{"list":"plan:anytime","key":"onion","checked":true}`); rec.Code != http.StatusNoContent {
		t.Fatalf("tick: %d", rec.Code)
	}
	if !list("anytime")["4 onions"] || list("2026-12-14")["2 onions"] {
		t.Fatal("the tick should be on the anytime list only")
	}
	if rec, _ := c.do("POST", "/api/grocery/sent?from=anytime", `{"title":"Anytime"}`); rec.Code != http.StatusCreated {
		t.Fatalf("send: %d", rec.Code)
	}

	// Emptying the card and starting again must not bring old ticks back.
	if rec, _ := c.do("DELETE", "/api/plan/anytime", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("clear: %d", rec.Code)
	}
	add("anytime", 4)
	if list("anytime")["4 onions"] {
		t.Fatal("an old tick came back")
	}
	if _, ok := list("2026-12-14")["2 onions"]; !ok {
		t.Fatal("clearing anytime meals changed the week")
	}
}
