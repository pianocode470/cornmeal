package importer

import (
	"context"
	"strings"
	"testing"

	"github.com/pianocode470/cornmeal/internal/recipes"
)

func TestRecipePageIsImportedOrExplained(t *testing.T) {
	f := newFixture(t)
	f.drop("good.pdf", mustRead(t, "../recipepage/testdata/reportlab.pdf"))
	f.drop("bad.pdf", mustRead(t, "../recipepage/testdata/lost-fraction.pdf"))
	f.settle()
	for _, file := range f.files() {
		switch file.OriginalName {
		case "good.pdf":
			if file.Status != StatusDone {
				t.Errorf("good page: %+v", file)
			}
		case "bad.pdf":
			if file.Status != StatusUnread || !strings.Contains(file.Reason, "1/2") {
				t.Errorf("bad page: %+v", file)
			}
		}
	}
	list, err := f.w.Recipes.List(context.Background(), f.hh, recipes.ListOptions{})
	if err != nil || len(list) != 1 || !list[0].AI {
		t.Fatalf("recipes %+v, %v", list, err)
	}
}
