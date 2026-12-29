// Command broken is a pretend new version that says the right version but
// damages the database and never starts. tools/updatetest uses it to check
// that the app goes back to the old version.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/pianocode470/cornmeal/internal/db"
	"github.com/pianocode470/cornmeal/internal/desktop"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "version" {
		fmt.Println("v0.0.3")
		return
	}
	paths, err := desktop.DefaultPaths()
	if err == nil {
		err = replace(paths.Bin)
	}
	if err == nil {
		err = os.WriteFile(db.File(paths.Data), []byte("not a database"), 0o600)
	}
	fmt.Println("broken on purpose", err)
	os.Exit(1)
}

// replace puts this program where the app is installed.
func replace(bin string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	in, err := os.Open(self)
	if err != nil {
		return err
	}
	defer in.Close()
	os.Remove(bin)
	out, err := os.OpenFile(bin, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}
