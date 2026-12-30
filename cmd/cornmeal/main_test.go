package main

import (
	"bytes"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/pianocode470/cornmeal/internal/auth"
	"github.com/pianocode470/cornmeal/internal/db"
)

func TestVersionCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"version"}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if strings.TrimSpace(out.String()) != version {
		t.Fatalf("printed %q", out.String())
	}
}

func TestUnknownCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"bogus"}, &out, &errOut); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
}

func TestResetPasswordCommand(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CORNMEAL_DATA_DIR", dir)
	reset := func() (int, string, string) {
		var out, errOut bytes.Buffer
		code := run([]string{"reset-password"}, &out, &errOut)
		return code, out.String(), errOut.String()
	}

	if code, _, errOut := reset(); code != 1 || !strings.Contains(errOut, "database isn't in the folder") {
		t.Fatalf("wrong folder: exit %d, %q", code, errOut)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("a wrong folder got files: %v", entries)
	}

	// The server keeps the database open meanwhile.
	d, err := db.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if code, _, errOut := reset(); code != 1 || !strings.Contains(errOut, "isn't set up yet") {
		t.Fatalf("before setup: exit %d, %q", code, errOut)
	}
	store := auth.NewStore(d.DB)
	if _, err := store.CreateHousehold(t.Context(), "Home", "the-old-password"); err != nil {
		t.Fatal(err)
	}
	exit, out, errOut := reset()
	if exit != 0 {
		t.Fatalf("exit %d, %q", exit, errOut)
	}
	resetCode := regexp.MustCompile(`[A-Z2-7]{4}-[A-Z2-7]{4}`).FindString(out)
	if _, err := store.ResetPassword(t.Context(), resetCode, "the-new-password", false); err != nil {
		t.Fatalf("code %q from the command: %v", resetCode, err)
	}
}
