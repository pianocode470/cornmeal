//go:build !windows

package desktop

import (
	"fmt"
	"os/exec"
	"strings"
)

func quietCommand(name string, args ...string) *exec.Cmd { return exec.Command(name, args...) }

// runQuiet runs a system tool and includes its output in any error.
func runQuiet(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}
