package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNoticesAreCurrent(t *testing.T) {
	t.Parallel()
	const root = "../.."
	modules, added, err := inventory(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, noticesFile))
	if err != nil {
		t.Fatal(err)
	}
	old := strings.ReplaceAll(string(data), "\r\n", "\n")
	text, err := update(root, old, modules, added)
	if err != nil {
		t.Fatal(err)
	}
	if text != old {
		t.Error(noticesFile + " is out of date; run go generate ./tools/licences")
	}
	if !utf8.ValidString(text) {
		t.Error(noticesFile + " is not valid UTF-8")
	}
	_, generated, _ := strings.Cut(text, begin)
	// The published programs have no code under the EPL.
	released, _, _ := strings.Cut(generated, "### 4.3 ")
	for _, m := range modules {
		if slices.Contains([]string{"github.com/d2lang/elk-go", "github.com/goccy/go-graphviz", "github.com/tetratelabs/wazero"}, m.path) {
			t.Errorf("%s is in the default build", m.path)
		}
	}
	if strings.Contains(released, "Eclipse Public License") || strings.Contains(released, "| EPL-") {
		t.Error("the list of the default build has something under the EPL")
	}
	if len(added) == 0 {
		t.Error("the tags add nothing")
	}
	if fences := strings.Count(generated, "````"); fences != 2*strings.Count(generated, "````text\n") {
		t.Error("a licence text contains a fence of four backquotes")
	}
}

func TestRecognise(t *testing.T) {
	t.Parallel()
	const bsd = "Redistribution and use in source and binary forms, with or without\nmodification, are permitted"
	for text, want := range map[string]string{
		"Apache License\n   Version 2.0, January 2004": "Apache-2.0",
		bsd:                                "BSD-2-Clause",
		bsd + " Neither the name of X":     "BSD-3-Clause",
		"# Eclipse Public License - v 2.0": "EPL-2.0",
		"All rights reserved.":             "",
	} {
		if got := strings.Join(recognise(text), " "); got != want {
			t.Errorf("recognise(%q) = %q, want %q", text, got, want)
		}
	}
}

// A module that nobody has looked at must not get into the list by itself.
func TestDescribeRefuses(t *testing.T) {
	t.Parallel()
	const (
		mit    = "Permission is hereby granted, free of charge, to any person obtaining a copy of this software"
		epl    = "Eclipse Public License - v 2.0"
		apache = "Apache License Version 2.0, January 2004"
	)
	for name, c := range map[string]struct {
		files   map[string]string
		reviews map[string]review
		licence string // empty: an error
	}{
		"plain":            {files: map[string]string{"LICENSE": mit}, licence: "MIT"},
		"nested":           {files: map[string]string{"LICENSE": apache, "sub/LICENSE": mit}, licence: "Apache-2.0 AND MIT"},
		"none":             {files: map[string]string{"README.md": "hello"}},
		"unknown":          {files: map[string]string{"LICENSE": "Ask me first."}},
		"not permissive":   {files: map[string]string{"LICENSE": epl}},
		"perhaps a choice": {files: map[string]string{"LICENSE-MIT": mit, "LICENSE-APACHE": apache}},
		"looked at":        {files: map[string]string{"LICENSE": epl}, reviews: map[string]review{"x": {saw: "EPL-2.0", licence: "EPL-2.0"}}, licence: "EPL-2.0"},
		"changed since":    {files: map[string]string{"LICENSE": mit}, reviews: map[string]review{"x": {saw: "EPL-2.0", licence: "EPL-2.0"}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := &module{path: "x", version: "v1.0.0", dir: t.TempDir(), folders: map[string]bool{}}
			for file, text := range c.files {
				file = filepath.Join(m.dir, filepath.FromSlash(file))
				if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
				m.folders[filepath.Dir(file)] = true
			}
			e, err := describe(m, c.reviews)
			if c.licence == "" {
				if err == nil {
					t.Errorf("accepted as %q", e.licence)
				}
				return
			}
			if err != nil || e.licence != c.licence {
				t.Errorf("got %q, %v; want %q", e.licence, err, c.licence)
			}
		})
	}
}

func TestReviewsAreComplete(t *testing.T) {
	t.Parallel()
	for path, r := range reviewed() {
		if r.saw == "" || r.licence == "" || r.facts == "" {
			t.Errorf("%s: incomplete", path)
		}
		if ids := strings.Fields(r.saw); !slices.IsSorted(ids) {
			t.Errorf("%s: saw is not sorted", path)
		}
	}
}
