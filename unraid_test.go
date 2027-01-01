package docs_test

import (
	"encoding/xml"
	"os"
	"strings"
	"testing"
)

// Unraid's Community Apps drops the app if its template breaks these rules:
// https://ca.unraid.net/submit/help/repository-xml

// Only the categories we use. Unraid refuses any that aren't on its list.
var unraidCategories = map[string]bool{"Productivity:": true, "Tools:Utilities": true}

const unraidPictures = "https://raw.githubusercontent.com/pianocode470/cornmeal/main/"

// checkPicture wants a picture on a host Unraid accepts, and in this repository.
func checkPicture(t *testing.T, link string) {
	t.Helper()
	name, ok := strings.CutPrefix(link, unraidPictures)
	if !ok {
		t.Errorf("picture %q is not in this repository on raw.githubusercontent.com", link)
		return
	}
	if _, err := os.Stat(name); err != nil {
		t.Errorf("picture %q: %v", link, err)
	}
}

func TestUnraidTemplate(t *testing.T) {
	var app struct {
		XMLName    xml.Name `xml:"Container"`
		Name       string
		Repository string
		Overview   string
		Support    string
		Category   string
		Icon       string
		Screenshot []string
		Config     []struct {
			Attrs []xml.Attr `xml:",any,attr"`
		}
	}
	b, err := os.ReadFile("deploy/unraid/cornmeal.xml")
	if err != nil {
		t.Fatal(err)
	}
	if err := xml.Unmarshal(b, &app); err != nil {
		t.Fatal(err)
	}
	if app.Name == "" || app.Repository == "" || app.Overview == "" || app.Support == "" {
		t.Error("the template needs Name, Repository, Overview and Support")
	}
	categories := strings.Fields(app.Category)
	if len(categories) == 0 {
		t.Error("the template has no category")
	}
	for _, c := range categories {
		if !unraidCategories[c] {
			t.Errorf("category %q is not one we know Unraid accepts", c)
		}
	}
	for _, link := range append(app.Screenshot, app.Icon) {
		checkPicture(t, link)
	}
	if len(app.Config) == 0 {
		t.Error("the template has no Config entries")
	}
	for _, c := range app.Config {
		have := map[string]string{}
		for _, a := range c.Attrs {
			have[a.Name.Local] = a.Value
		}
		for _, want := range []string{"Name", "Target", "Default", "Mode", "Description", "Type", "Display", "Required", "Mask"} {
			if _, ok := have[want]; !ok {
				t.Errorf("Config %q has no %s", have["Name"], want)
			}
		}
	}
}
