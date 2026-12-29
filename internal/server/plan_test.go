package server

import (
	"fmt"
	"net/http"
	"testing"
)

func TestPlanBoard(t *testing.T) {
	c, mine, theirs := recipeFixture(t)

	rec, item := c.do("POST", "/api/plan", fmt.Sprintf(`{"day":"2026-12-15","recipe_id":%d,"scale":2}`, mine))
	if rec.Code != http.StatusCreated || item["title"] != "Soup" || item["scale"] != float64(2) || item["day"] != "2026-12-15" {
		t.Fatalf("add: %d %v", rec.Code, item)
	}
	id := int64(item["id"].(float64))

	rec, body := c.do("GET", "/api/plan?from=2026-12-14&days=7", "")
	days, _ := body["days"].([]any)
	if rec.Code != http.StatusOK || len(days) != 7 {
		t.Fatalf("week: %d %v", rec.Code, body)
	}
	tue := days[1].(map[string]any)
	if items := tue["items"].([]any); tue["date"] != "2026-12-15" || len(items) != 1 {
		t.Fatalf("tuesday: %v", tue)
	}
	if items := days[0].(map[string]any)["items"].([]any); items == nil || len(items) != 0 {
		t.Fatalf("empty days should have an empty list: %v", days[0])
	}

	path := fmt.Sprintf("/api/plan/%d", id)
	if rec, got := c.do("PATCH", path, `{"day":"2026-12-17","position":0,"scale":0.5}`); rec.Code != http.StatusOK || got["day"] != "2026-12-17" || got["scale"] != 0.5 {
		t.Fatalf("move: %d %v", rec.Code, got)
	}

	bad := map[string]string{
		"no change":   `{}`,
		"bad day":     `{"day":"tomorrow"}`,
		"bad scale":   `{"scale":20}`,
		"extra field": `{"day":"2026-12-17","household_id":2}`,
	}
	for name, b := range bad {
		if rec, _ := c.do("PATCH", path, b); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, rec.Code)
		}
	}
	for _, q := range []string{"", "?from=2026-12-14&days=40", "?from=2026-12-14&days=x", "?from=x"} {
		if rec, _ := c.do("GET", "/api/plan"+q, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("GET /api/plan%s: %d, want 400", q, rec.Code)
		}
	}

	// Another household's recipe can't be planned.
	if rec, _ := c.do("POST", "/api/plan", fmt.Sprintf(`{"day":"2026-12-15","recipe_id":%d}`, theirs)); rec.Code != http.StatusNotFound {
		t.Fatalf("planned their recipe: %d", rec.Code)
	}

	if rec, _ := c.do("DELETE", path, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("remove: %d", rec.Code)
	}
	if rec, _ := c.do("DELETE", path, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("remove twice: %d", rec.Code)
	}
}

func TestPlanNeedsSignIn(t *testing.T) {
	c := newClient(t, New(testOptions(t)))
	for _, r := range [][2]string{{"GET", "/api/plan?from=2026-12-14"}, {"POST", "/api/plan"}, {"PATCH", "/api/plan/1"}, {"DELETE", "/api/plan/anytime"}, {"DELETE", "/api/plan/1"}} {
		if rec, _ := c.do(r[0], r[1], `{}`); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s: %d, want 401", r[0], r[1], rec.Code)
		}
	}
}
