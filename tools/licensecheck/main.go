// Command licensecheck enforces the dependency rules in DEPENDENCIES.md.
//
// It fails if any component has a license outside the allowed list, if a Go
// module in the build is missing from the register (or has the wrong
// version), if a shipped component has no license text, or if the generated
// in-app notices are out of date.
//
// Usage, from the repository root:
//
//	go run ./tools/licensecheck          # check only (what CI runs)
//	go run ./tools/licensecheck -write   # also regenerate licenses/ and notices.json
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	registerPath = "DEPENDENCIES.md"
	licensesDir  = "licenses"
	noticesPath  = "internal/licenses/notices.json"
)

// allowed lists the licenses approved for anything the app uses.
var allowed = map[string]bool{
	"MIT":          true,
	"Apache-2.0":   true,
	"BSD-2-Clause": true,
	"BSD-3-Clause": true,
	"ISC":          true,
}

// exceptions are named components allowed a license outside the list.
var exceptions = map[string]string{
	"sqlite": "Public-Domain",
}

var requiredFields = []string{"Name", "Version", "License", "Kind", "Source", "Why", "Why not the standard library"}

// Entry is one component in the register.
type Entry struct {
	ID     string
	Fields map[string]string
	Line   int
}

func (e Entry) get(k string) string { return e.Fields[k] }

// Component is one item in the generated notices.
type Component struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
	License string `json:"license"`
	Kind    string `json:"kind"`
	URL     string `json:"url"`
	PartOf  string `json:"part_of,omitempty"`
	Text    string `json:"text,omitempty"`
	Notices string `json:"notices,omitempty"`
}

// Notices is the generated document the app serves at /api/licenses.
type Notices struct {
	Note       string      `json:"note"`
	Components []Component `json:"components"`
}

// Module is a Go module the build depends on.
type Module struct {
	Path, Version, Dir string
}

func main() {
	write := flag.Bool("write", false, "regenerate license texts and notices.json")
	flag.Parse()

	problems, err := run(*write)
	if err != nil {
		fmt.Fprintln(os.Stderr, "licensecheck:", err)
		os.Exit(1)
	}
	if len(problems) > 0 {
		fmt.Fprintln(os.Stderr, "licensecheck found problems:")
		for _, p := range problems {
			fmt.Fprintln(os.Stderr, "  -", p)
		}
		os.Exit(1)
	}
	fmt.Println("licensecheck: ok")
}

func run(write bool) ([]string, error) {
	f, err := os.Open(registerPath)
	if err != nil {
		return nil, err
	}
	entries, err := parseRegister(f)
	f.Close()
	if err != nil {
		return nil, err
	}

	goVersion, err := goModVersion()
	if err != nil {
		return nil, err
	}
	mods, err := buildModules()
	if err != nil {
		return nil, err
	}

	// licenses/ is generated from the sources: the Go toolchain and the
	// module cache. Write it, or compare it with what is committed.
	want, err := expectedFiles(entries, mods)
	if err != nil {
		return nil, err
	}
	var problems []string
	if write {
		if err := writeLicenses(want); err != nil {
			return nil, err
		}
	} else {
		problems = append(problems, compareLicenses(want)...)
	}
	problems = append(problems, validate(entries, goVersion, mods, readLicense)...)

	notices, err := buildNotices(entries, readLicense, readNotices)
	if err != nil {
		return nil, err
	}
	if write {
		if err := os.WriteFile(noticesPath, notices, 0o644); err != nil {
			return nil, err
		}
	} else {
		current, err := os.ReadFile(noticesPath)
		if err != nil || !bytes.Equal(current, notices) {
			problems = append(problems, noticesPath+" is out of date: run `go run ./tools/licensecheck -write`")
		}
	}
	return problems, nil
}

var headingRE = regexp.MustCompile("^### `?([^`]+?)`?\\s*$")
var fieldRE = regexp.MustCompile(`^- ([^:]+):\s*(.*)$`)

// parseRegister reads entries from the "## Register" section. Each entry is
// a "### id" heading followed by "- Field: value" lines.
func parseRegister(r io.Reader) ([]Entry, error) {
	var entries []Entry
	inRegister := false
	sc := bufio.NewScanner(r)
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimRight(sc.Text(), " \t")
		if strings.HasPrefix(line, "## ") {
			inRegister = strings.TrimSpace(line[3:]) == "Register"
			continue
		}
		if !inRegister {
			continue
		}
		if m := headingRE.FindStringSubmatch(line); m != nil {
			entries = append(entries, Entry{ID: strings.TrimSpace(m[1]), Fields: map[string]string{}, Line: n})
			continue
		}
		if m := fieldRE.FindStringSubmatch(line); m != nil && len(entries) > 0 {
			entries[len(entries)-1].Fields[strings.TrimSpace(m[1])] = strings.TrimSpace(m[2])
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, errors.New("no entries found under \"## Register\" in " + registerPath)
	}
	return entries, nil
}

// validate applies the register rules. readText returns a component's
// license text from licenses/.
func validate(entries []Entry, goVersion string, mods []Module, readText func(id string) (string, error)) []string {
	var problems []string
	byID := map[string]Entry{}
	for _, e := range entries {
		where := fmt.Sprintf("%s line %d (%s)", registerPath, e.Line, e.ID)
		if _, dup := byID[e.ID]; dup {
			problems = append(problems, where+": listed twice")
		}
		byID[e.ID] = e
		for _, k := range requiredFields {
			if e.get(k) == "" {
				problems = append(problems, fmt.Sprintf("%s: missing %q", where, k))
			}
		}
		lic := e.get("License")
		if !allowed[lic] && exceptions[e.ID] != lic {
			problems = append(problems, fmt.Sprintf("%s: license %q is not allowed", where, lic))
		}
		kind := e.get("Kind")
		if kind != "shipped" && kind != "build" {
			problems = append(problems, fmt.Sprintf("%s: kind must be shipped or build, not %q", where, kind))
		}
		if src := e.get("Source"); src != "" && !strings.HasPrefix(src, "https://") {
			problems = append(problems, where+": source must be an https:// link")
		}
		if parent := e.get("Part of"); parent != "" {
			// Code bundled inside another module, credited through that
			// module's notice files instead of a license file of its own.
			if p, ok := findEntry(entries, parent); !ok || p.get("Notice files") == "" || p.get("Kind") != kind {
				problems = append(problems, fmt.Sprintf("%s: Part of must name a %s entry with Notice files", where, kind))
			}
		} else if kind == "shipped" {
			text, err := readText(e.ID)
			switch {
			case err != nil || strings.TrimSpace(text) == "":
				problems = append(problems, fmt.Sprintf("%s: no license text in %s", where, licenseFile(e.ID)))
			case allowed[lic]:
				if got := classify(text); got != lic {
					problems = append(problems, fmt.Sprintf("%s: declared %s but %s looks like %q", where, lic, licenseFile(e.ID), got))
				}
			}
		}
	}

	if g, ok := byID["go"]; !ok {
		problems = append(problems, "the Go standard library (id go) must be in the register")
	} else if g.get("Version") != goVersion {
		problems = append(problems, fmt.Sprintf("go: register says version %s but go.mod says %s", g.get("Version"), goVersion))
	}

	inBuild := map[string]bool{}
	for _, m := range mods {
		inBuild[m.Path] = true
		e, ok := byID[m.Path]
		switch {
		case !ok:
			problems = append(problems, fmt.Sprintf("Go module %s %s is in the build but not in %s", m.Path, m.Version, registerPath))
		case e.get("Version") != m.Version:
			problems = append(problems, fmt.Sprintf("Go module %s: register says %s but the build uses %s", m.Path, e.get("Version"), m.Version))
		case e.get("Kind") != "shipped":
			problems = append(problems, fmt.Sprintf("Go module %s is compiled into the app, so its kind must be shipped", m.Path))
		}
	}
	for _, e := range entries {
		if e.get("Kind") == "shipped" && looksLikeModule(e.ID) && !inBuild[e.ID] {
			problems = append(problems, fmt.Sprintf("%s is listed as shipped but is not in the build: remove it or mark it build", e.ID))
		}
	}
	return problems
}

// expectedFiles returns the contents licenses/ should have: each shipped
// Go module's LICENSE, its extra notice files, and any "License file" an
// entry points to inside a module.
func expectedFiles(entries []Entry, mods []Module) (map[string][]byte, error) {
	want := map[string][]byte{}
	b, err := os.ReadFile(goLicensePath())
	if err != nil {
		return nil, fmt.Errorf("go: %w", err)
	}
	want[licenseFile("go")] = b

	dirs := map[string]string{}
	for _, m := range mods {
		dirs[m.Path] = m.Dir
		src, err := findLicense(m.Dir)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", m.Path, err)
		}
		if want[licenseFile(m.Path)], err = os.ReadFile(src); err != nil {
			return nil, err
		}
	}

	for _, e := range entries {
		if lf := e.get("License file"); lf != "" {
			mod, name, ok := strings.Cut(lf, " ")
			if !ok && filepath.IsLocal(lf) {
				// Not from a module, like a font: its license is in this repository.
				if want[licenseFile(e.ID)], err = os.ReadFile(filepath.FromSlash(lf)); err != nil {
					return nil, fmt.Errorf("%s: %w", e.ID, err)
				}
				continue
			}
			dir, inBuild := dirs[mod]
			if !ok || !inBuild {
				return nil, fmt.Errorf("%s: License file %q must be \"<module in the build> <file>\"", e.ID, lf)
			}
			if want[licenseFile(e.ID)], err = os.ReadFile(filepath.Join(dir, filepath.Base(name))); err != nil {
				return nil, err
			}
		}
		if nf := e.get("Notice files"); nf != "" {
			dir, inBuild := dirs[e.ID]
			if !inBuild {
				return nil, fmt.Errorf("%s: Notice files are only for Go modules in the build", e.ID)
			}
			var buf bytes.Buffer
			for _, name := range strings.Fields(nf) {
				b, err := os.ReadFile(filepath.Join(dir, filepath.Base(name)))
				if err != nil {
					return nil, fmt.Errorf("%s: %w", e.ID, err)
				}
				if buf.Len() > 0 {
					buf.WriteString("\n\n")
				}
				fmt.Fprintf(&buf, "==== %s ====\n\n", filepath.Base(name))
				buf.Write(b)
			}
			want[noticeFile(e.ID)] = buf.Bytes()
		}
	}
	return want, nil
}

func writeLicenses(want map[string][]byte) error {
	if err := os.MkdirAll(licensesDir, 0o755); err != nil {
		return err
	}
	old, _ := filepath.Glob(filepath.Join(licensesDir, "*.txt"))
	for _, p := range old {
		if _, keep := want[p]; !keep {
			if err := os.Remove(p); err != nil {
				return err
			}
		}
	}
	for p, b := range want {
		if err := os.WriteFile(p, b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func compareLicenses(want map[string][]byte) []string {
	var problems []string
	fix := ": run `go run ./tools/licensecheck -write`"
	for p, b := range want {
		got, err := os.ReadFile(p)
		if err != nil {
			problems = append(problems, p+" is missing"+fix)
		} else if !bytes.Equal(got, b) {
			problems = append(problems, p+" does not match its source"+fix)
		}
	}
	present, _ := filepath.Glob(filepath.Join(licensesDir, "*.txt"))
	for _, p := range present {
		if _, ok := want[p]; !ok {
			problems = append(problems, p+" is not generated from anything"+fix)
		}
	}
	slices.Sort(problems)
	return problems
}

// classify names the license a text most likely is. It is deliberately
// simple: it only has to tell the allowed licenses apart and reject others.
func classify(text string) string {
	t := strings.Join(strings.Fields(strings.ToLower(text)), " ")
	has := func(s string) bool { return strings.Contains(t, s) }
	switch {
	case has("gnu general public license"), has("gnu lesser general public"), has("gnu affero"):
		return "GPL-family"
	case has("mozilla public license"):
		return "MPL"
	case has("apache license") && has("version 2.0"):
		return "Apache-2.0"
	case has("permission is hereby granted, free of charge"):
		return "MIT"
	case has("permission to use, copy, modify, and/or distribute this software for any purpose"),
		has("permission to use, copy, modify, and distribute this software for any purpose"):
		return "ISC"
	case has("redistribution and use in source and binary forms"):
		if has("neither the name") || has("names of its contributors") {
			return "BSD-3-Clause"
		}
		return "BSD-2-Clause"
	}
	return "unknown"
}

func buildNotices(entries []Entry, readText, readNoticeText func(id string) (string, error)) ([]byte, error) {
	doc := Notices{Note: "Generated from DEPENDENCIES.md by tools/licensecheck. Do not edit."}
	for _, e := range entries {
		c := Component{
			ID: e.ID, Name: e.get("Name"), Version: e.get("Version"),
			License: e.get("License"), Kind: e.get("Kind"), URL: e.get("Source"),
		}
		c.PartOf = e.get("Part of")
		if text, err := readText(e.ID); err == nil {
			c.Text = text
		}
		if text, err := readNoticeText(e.ID); err == nil {
			c.Notices = text
		}
		doc.Components = append(doc.Components, c)
	}
	slices.SortStableFunc(doc.Components, func(a, b Component) int {
		if a.Kind != b.Kind {
			if a.Kind == "shipped" {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

// goLicensePath is the license file of the Go toolchain running the check.
func goLicensePath() string {
	out, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		return "GOROOT/LICENSE"
	}
	return filepath.Join(strings.TrimSpace(string(out)), "LICENSE")
}

func goModVersion() (string, error) {
	out, err := exec.Command("go", "list", "-m", "-f", "{{.GoVersion}}").Output()
	if err != nil {
		return "", fmt.Errorf("go list -m: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// buildModules lists the Go modules compiled into any package in the repo.
func buildModules() ([]Module, error) {
	cmd := exec.Command("go", "list", "-deps", "-f",
		"{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{.Dir}}{{end}}{{end}}", "./...")
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list -deps: %w", err)
	}
	seen := map[string]bool{}
	var mods []Module
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		parts := strings.Split(line, "\t")
		if len(parts) != 3 || seen[parts[0]] {
			continue
		}
		seen[parts[0]] = true
		mods = append(mods, Module{Path: parts[0], Version: parts[1], Dir: parts[2]})
	}
	return mods, nil
}

func findLicense(dir string) (string, error) {
	for _, name := range []string{"LICENSE", "LICENSE.txt", "LICENSE.md", "COPYING", "LICENCE"} {
		p := filepath.Join(dir, name)
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", errors.New("no LICENSE file found in " + dir)
}

func looksLikeModule(id string) bool {
	first, _, ok := strings.Cut(id, "/")
	return ok && strings.Contains(first, ".")
}

func licenseFile(id string) string {
	return filepath.Join(licensesDir, strings.NewReplacer("/", "_", "@", "_").Replace(id)+".txt")
}

func readLicense(id string) (string, error) {
	b, err := os.ReadFile(licenseFile(id))
	return string(b), err
}

func noticeFile(id string) string {
	return strings.TrimSuffix(licenseFile(id), ".txt") + ".notices.txt"
}

func readNotices(id string) (string, error) {
	b, err := os.ReadFile(noticeFile(id))
	return string(b), err
}

func findEntry(entries []Entry, id string) (Entry, bool) {
	for _, e := range entries {
		if e.ID == id {
			return e, true
		}
	}
	return Entry{}, false
}
