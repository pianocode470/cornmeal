package server

import (
	"fmt"
	"net/http"
	"testing"
)

func TestTrash(t *testing.T) {
	c, mine, theirs := recipeFixture(t)
	path := fmt.Sprintf("/api/recipes/%d", mine)
	inTrash := func() int {
		t.Helper()
		_, body := c.do("GET", "/api/trash", "")
		list, _ := body["recipes"].([]any)
		_, imports := c.do("GET", "/api/imports", "")
		if imports["trash_count"] != float64(len(list)) {
			t.Errorf("trash_count is %v, want %d", imports["trash_count"], len(list))
		}
		return len(list)
	}

	// Deleting forever never works in one step.
	forever := fmt.Sprintf(`{"ids":[%d,%d]}`, mine, theirs)
	if rec, body := c.do("POST", "/api/trash/delete", forever); rec.Code != http.StatusOK || body["deleted"] != 0.0 {
		t.Fatalf("delete forever outside the trash: %d %v", rec.Code, body)
	}
	if rec, _ := c.do("DELETE", path, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec, _ := c.do("GET", path, ""); rec.Code != http.StatusNotFound || inTrash() != 1 {
		t.Fatalf("after delete: %d", rec.Code)
	}
	if rec, _ := c.do("POST", fmt.Sprintf("/api/trash/%d/restore", mine), ""); rec.Code != http.StatusNoContent {
		t.Fatalf("restore: %d", rec.Code)
	}
	if rec, _ := c.do("GET", path, ""); rec.Code != http.StatusOK || inTrash() != 0 {
		t.Fatalf("after restore: %d", rec.Code)
	}
	c.do("DELETE", path, "")
	if rec, body := c.do("POST", "/api/trash/delete", forever); rec.Code != http.StatusOK || body["deleted"] != 1.0 || inTrash() != 0 {
		t.Fatalf("delete forever: %d %v", rec.Code, body)
	}

	// Another household's recipe looks exactly like one that doesn't exist.
	for _, id := range []int64{mine, theirs, 999} {
		if rec, _ := c.do("DELETE", fmt.Sprintf("/api/recipes/%d", id), ""); rec.Code != http.StatusNotFound {
			t.Errorf("delete %d: %d, want 404", id, rec.Code)
		}
		if rec, _ := c.do("POST", fmt.Sprintf("/api/trash/%d/restore", id), ""); rec.Code != http.StatusNotFound {
			t.Errorf("restore %d: %d, want 404", id, rec.Code)
		}
	}
	if rec, _ := c.do("POST", "/api/trash/delete", `{"ids":[]}`); rec.Code != http.StatusBadRequest {
		t.Errorf("nothing to delete: %d, want 400", rec.Code)
	}

	c.cookie = nil
	for _, r := range [][2]string{{"DELETE", path}, {"GET", "/api/trash"}, {"POST", "/api/trash/1/restore"}, {"POST", "/api/trash/delete"}} {
		if rec, _ := c.do(r[0], r[1], ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s signed out: %d, want 401", r[0], r[1], rec.Code)
		}
	}
}
