package main

import (
	"errors"
	"os"
	"strings"
	"testing"
)

const sampleRegister = `# Dependencies

Intro text with a ### that is not a heading.

## Register

### go
- Name: Go standard library and runtime
- Version: 1.27.5
- License: BSD-3-Clause
- Kind: shipped
- Source: https://go.dev
- Why: The language and its standard library.
- Why not the standard library: It is the standard library.

### ` + "`example.com/lib`" + `
- Name: Example lib
- Version: v1.2.3
- License: MIT
- Kind: shipped
- Source: https://example.com/lib
- Why: Testing.
- Why not the standard library: Testing.

## Not the register

### ignored
- Name: Ignored
`

const (
	mitText = "Permission is hereby granted, free of charge, to any person obtaining a copy"
	bsd3    = "Redistribution and use in source and binary forms, with or without modification... Neither the name of Google Inc. nor the names of its contributors"
)

func entries(t *testing.T) []Entry {
	t.Helper()
	e, err := parseRegister(strings.NewReader(sampleRegister))
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func texts(m map[string]string) func(string) (string, error) {
	return func(id string) (string, error) {
		if s, ok := m[id]; ok {
			return s, nil
		}
		return "", errors.New("missing")
	}
}

var goodTexts = map[string]string{"go": bsd3, "example.com/lib": mitText}
var goodMods = []Module{{Path: "example.com/lib", Version: "v1.2.3"}}

func TestParseRegister(t *testing.T) {
	e := entries(t)
	if len(e) != 2 {
		t.Fatalf("got %d entries, want 2", len(e))
	}
	if e[1].ID != "example.com/lib" || e[1].get("License") != "MIT" {
		t.Fatalf("bad second entry: %+v", e[1])
	}
}

func TestValidateOK(t *testing.T) {
	if p := validate(entries(t), "1.27.5", goodMods, texts(goodTexts)); len(p) != 0 {
		t.Fatalf("unexpected problems: %v", p)
	}
}

func TestValidateProblems(t *testing.T) {
	cases := []struct {
		name    string
		edit    func(e []Entry)
		goVer   string
		mods    []Module
		texts   map[string]string
		wantSub string
	}{
		{"disallowed license", func(e []Entry) { e[1].Fields["License"] = "GPL-3.0" }, "1.27.5", goodMods, goodTexts, "not allowed"},
		{"missing module", nil, "1.27.5", append(goodMods, Module{Path: "evil.com/x", Version: "v0.1.0"}), goodTexts, "not in DEPENDENCIES.md"},
		{"wrong version", nil, "1.27.5", []Module{{Path: "example.com/lib", Version: "v1.3.0"}}, goodTexts, "build uses v1.3.0"},
		{"stale entry", nil, "1.27.5", nil, goodTexts, "not in the build"},
		{"go version", nil, "1.28.0", goodMods, goodTexts, "go.mod says 1.28.0"},
		{"no license text", nil, "1.27.5", goodMods, map[string]string{"go": bsd3}, "no license text"},
		{"text mismatch", nil, "1.27.5", goodMods, map[string]string{"go": bsd3, "example.com/lib": "GNU General Public License"}, "looks like"},
		{"missing field", func(e []Entry) { delete(e[1].Fields, "Why") }, "1.27.5", goodMods, goodTexts, `missing "Why"`},
		{"bad kind", func(e []Entry) { e[1].Fields["Kind"] = "maybe" }, "1.27.5", goodMods, goodTexts, "kind must be"},
		{"http source", func(e []Entry) { e[1].Fields["Source"] = "http://example.com" }, "1.27.5", goodMods, goodTexts, "https://"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := entries(t)
			if tc.edit != nil {
				tc.edit(e)
			}
			p := validate(e, tc.goVer, tc.mods, texts(tc.texts))
			if !strings.Contains(strings.Join(p, "\n"), tc.wantSub) {
				t.Fatalf("problems %v do not mention %q", p, tc.wantSub)
			}
		})
	}
}

func TestSQLiteException(t *testing.T) {
	e := entries(t)
	e = append(e, Entry{ID: "sqlite", Fields: map[string]string{
		"Name": "SQLite", "Version": "3.50.0", "License": "Public-Domain", "Kind": "shipped",
		"Source": "https://sqlite.org", "Why": "x", "Why not the standard library": "x",
	}})
	tx := map[string]string{"go": bsd3, "example.com/lib": mitText, "sqlite": "The author disclaims copyright to this source code."}
	if p := validate(e, "1.27.5", goodMods, texts(tx)); len(p) != 0 {
		t.Fatalf("unexpected problems: %v", p)
	}
	// The exception is only for SQLite.
	e[1].Fields["License"] = "Public-Domain"
	if p := validate(e, "1.27.5", goodMods, texts(tx)); len(p) == 0 {
		t.Fatal("Public-Domain accepted for a component other than sqlite")
	}
}

func TestClassify(t *testing.T) {
	cases := map[string]string{
		mitText: "MIT",
		bsd3:    "BSD-3-Clause",
		"Redistribution and use in source and binary forms, with or without modification, are permitted":   "BSD-2-Clause",
		"Apache License\n Version 2.0, January 2004":                                                       "Apache-2.0",
		"Permission to use, copy, modify, and/or distribute this software for any purpose with or without": "ISC",
		"GNU GENERAL PUBLIC LICENSE Version 3":                                                             "GPL-family",
		"Mozilla Public License Version 2.0":                                                               "MPL",
		"All rights reserved.":                                                                             "unknown",
	}
	for text, want := range cases {
		if got := classify(text); got != want {
			t.Errorf("classify(%.40q) = %s, want %s", text, got, want)
		}
	}
}

func TestBuildNoticesOrder(t *testing.T) {
	e := entries(t)
	e = append(e, Entry{ID: "tool", Fields: map[string]string{"Name": "A build tool", "Kind": "build"}})
	out, err := buildNotices(e, texts(goodTexts), texts(nil))
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if strings.Index(s, "A build tool") < strings.Index(s, "Go standard library") {
		t.Fatal("build tools should come after shipped components")
	}
}

func TestLicenseFile(t *testing.T) {
	if got := licenseFile("golang.org/x/crypto"); got != "licenses/golang.org_x_crypto.txt" {
		t.Fatalf("got %s", got)
	}
}

func TestPartOf(t *testing.T) {
	e := entries(t)
	e = append(e, Entry{ID: "musl", Fields: map[string]string{
		"Name": "musl", "Version": "-", "License": "MIT", "Kind": "shipped", "Part of": "example.com/lib",
		"Source": "https://musl.libc.org", "Why": "x", "Why not the standard library": "x",
	}})
	// The parent has no notice files yet, so this must fail.
	if p := validate(e, "1.27.5", goodMods, texts(goodTexts)); !strings.Contains(strings.Join(p, "\n"), "Part of") {
		t.Fatalf("expected a Part of problem, got %v", p)
	}
	e[1].Fields["Notice files"] = "LICENSE-3RD-PARTY.md"
	if p := validate(e, "1.27.5", goodMods, texts(goodTexts)); len(p) != 0 {
		t.Fatalf("unexpected problems: %v", p)
	}
}

func TestLicenseFileInRepository(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("font.txt", []byte("the font's license"), 0o600); err != nil {
		t.Fatal(err)
	}
	font := func(file string) []Entry {
		return []Entry{{ID: "font", Fields: map[string]string{"License file": file}}}
	}
	want, err := expectedFiles(font("font.txt"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(want[licenseFile("font")]); got != "the font's license" {
		t.Fatalf("got %q", got)
	}
	for _, bad := range []string{"missing.txt", "../font.txt", "/etc/hostname"} {
		if _, err := expectedFiles(font(bad), nil); err == nil {
			t.Errorf("License file %q accepted", bad)
		}
	}
}
