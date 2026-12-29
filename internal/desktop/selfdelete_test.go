package desktop

import (
	"strings"
	"testing"
)

// The uninstaller's own program can only be deleted after it exits, and it
// stays running while its "Cornmeal is removed" window is open. The command
// must keep trying rather than delete once after a fixed wait.
func TestSelfDeleteCommandWaitsForExit(t *testing.T) {
	bin := `C:\Users\Jo Smith\AppData\Local\Cornmeal\cornmeal.exe`
	got := selfDeleteCommand(bin)
	q := `"` + bin + `"`
	// Keeps trying for up to an hour, about two seconds apart, quotes the
	// path (it has spaces) and stops once the file is gone.
	for _, want := range []string{
		`cmd.exe /c for /l %i in (1,1,1800) do @(`,
		`ping -n 3 127.0.0.1 >nul`,
		`del /f /q ` + q + ` 2>nul`,
		`if not exist ` + q + ` exit)`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("command lacks %q:\n%s", want, got)
		}
	}
	if strings.Count(got, "(") != strings.Count(got, ")") {
		t.Errorf("unbalanced parentheses:\n%s", got)
	}
}
