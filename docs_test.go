// Package docs_test keeps the copies of files shown in INSTALL.md the same
// as the real files, so people never copy an outdated compose file or
// Unraid template from the guide.
package docs_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestInstallGuideCopiesMatch(t *testing.T) {
	guide, err := os.ReadFile("INSTALL.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"compose.yaml", "deploy/unraid/cornmeal.xml"} {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(guide), string(b)) {
			t.Errorf("INSTALL.md does not contain the current %s; paste the file into the guide again", name)
		}
	}
}

var (
	pageLink = regexp.MustCompile(`\]\(([^)\s]+)\)`)
	pageImg  = regexp.MustCompile(`<img src="([^"]+)"`)
	heading  = regexp.MustCompile(`(?m)^#+ (.+)$`)
	notInID  = regexp.MustCompile(`[^a-z0-9 _-]`)
)

// README.md is the project's front page, so a link or picture that leads
// nowhere is the first thing a visitor would see.
func TestReadmeLinksWork(t *testing.T) {
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	links := pageLink.FindAllStringSubmatch(string(readme), -1)
	links = append(links, pageImg.FindAllStringSubmatch(string(readme), -1)...)
	for _, m := range links {
		if strings.HasPrefix(m[1], "https://") {
			continue
		}
		name, id, _ := strings.Cut(m[1], "#")
		if name == "" {
			name = "README.md"
		}
		b, err := os.ReadFile(name)
		if err != nil {
			t.Errorf("README.md links to %s, which can't be read: %v", m[1], err)
			continue
		}
		if id != "" && !hasHeading(string(b), id) {
			t.Errorf("README.md links to %s, but %s has no such heading", m[1], name)
		}
	}
}

// hasHeading says whether a page has the heading GitHub names id.
func hasHeading(page, id string) bool {
	for _, h := range heading.FindAllStringSubmatch(page, -1) {
		text := notInID.ReplaceAllString(strings.ToLower(h[1]), "")
		if strings.ReplaceAll(text, " ", "-") == id {
			return true
		}
	}
	return false
}
