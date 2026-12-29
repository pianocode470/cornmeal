// Package docs_test keeps the copies of files shown in INSTALL.md the same
// as the real files, so people never copy an outdated compose file or
// Unraid template from the guide.
package docs_test

import (
	"os"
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
