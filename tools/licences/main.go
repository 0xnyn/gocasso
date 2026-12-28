// Command licences writes section 4 of THIRD_PARTY_NOTICES.md: every Go module
// that is linked into the binary, with its version, its licence and the texts
// that have to accompany the binary. Run
//
//	go generate ./tools/licences
//
// after go.mod changes. A test fails if the section is out of date.
//
//	go run ./tools/licences -binary dist/gocasso_linux_amd64_v1/gocasso
//
// compares the list with what a built binary says that it contains, for the tags it
// was built with.
//
// The list is that of the default build. A subsection has the modules that a build
// with [optionalTags] adds.
//
// The licence of a module is recognised by its text. Where that is not enough,
// because a module has several licences, contains something else, or is not
// plainly permissive, somebody has to look at it and write down what they saw,
// in reviews.go. The program says so and fails until that is done. It states
// facts and does not judge whether licences go together.
package main

import (
	"bytes"
	"cmp"
	"context"
	"debug/buildinfo"
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

//go:generate go run . -root ../..

const noticesFile = "THIRD_PARTY_NOTICES.md"

// optionalTags add modules that are not in a default build.
const optionalTags = "elk,graphvizwasm"

func main() {
	root := flag.String("root", ".", "root `folder` of the repository")
	binary := flag.String("binary", "", "only compare the modules with those in this `program`")
	flag.Parse()
	if err := run(context.Background(), *root, *binary); err != nil {
		fmt.Fprintln(os.Stderr, "licences:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, root, binary string) error {
	if binary != "" {
		return compare(ctx, root, binary)
	}
	modules, added, err := inventory(ctx, root)
	if err != nil {
		return err
	}
	file := filepath.Join(root, noticesFile)
	old, err := os.ReadFile(filepath.Clean(file))
	if err != nil {
		return err
	}
	text, err := update(root, string(old), modules, added)
	if err != nil {
		return err
	}
	return os.WriteFile(file, []byte(text), 0o644) //nolint:gosec // documentation is for everyone
}

// module is one module in the binary.
type module struct {
	path, version, dir string
	// systems are the operating systems whose binary has it.
	systems map[string]bool
	// folders are those of the linked packages, and dir.
	folders map[string]bool
}

func releaseSystems() []string { return []string{"darwin", "linux", "windows"} }

// inventory returns the modules of the default build, and those that a build with
// optionalTags has besides.
func inventory(ctx context.Context, root string) (modules, added []*module, err error) {
	if modules, err = linked(ctx, root, ""); err != nil {
		return nil, nil, err
	}
	if added, err = linked(ctx, root, optionalTags); err != nil {
		return nil, nil, err
	}
	added = slices.DeleteFunc(added, func(m *module) bool {
		return slices.ContainsFunc(modules, func(o *module) bool { return o.path == m.path })
	})
	return modules, added, nil
}

// linked asks Go which modules binaries built with these tags consist of.
func linked(ctx context.Context, root, tags string) ([]*module, error) {
	const format = "{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{.Dir}}\t{{$.Dir}}{{end}}{{end}}"
	found := map[string]*module{}
	for _, system := range releaseSystems() {
		for _, arch := range []string{"amd64", "arm64"} {
			c := exec.CommandContext(ctx, "go", "list", "-tags", tags, "-deps", "-f", format, "./cmd/gocasso") //nolint:gosec // tags are ours, or those of a program of ours
			c.Dir = root
			c.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+system, "GOARCH="+arch)
			var stderr bytes.Buffer
			c.Stderr = &stderr
			out, err := c.Output()
			if err != nil {
				return nil, fmt.Errorf("go list for %s/%s: %w\n%s", system, arch, err, stderr.String())
			}
			for line := range strings.Lines(string(out)) {
				f := strings.Split(strings.TrimSpace(line), "\t")
				if len(f) != 4 {
					continue // the standard library, or this module
				}
				m := found[f[0]]
				if m == nil {
					m = &module{path: f[0], version: f[1], dir: f[2], systems: map[string]bool{}, folders: map[string]bool{}}
					found[f[0]] = m
				}
				m.systems[system] = true
				// A licence also covers the folders below it.
				for d := f[3]; len(d) >= len(m.dir); d = filepath.Dir(d) {
					m.folders[d] = true
				}
			}
		}
	}
	if len(found) == 0 {
		return nil, errors.New("go list names no modules")
	}
	return slices.SortedFunc(maps.Values(found), func(a, b *module) int { return cmp.Compare(a.path, b.path) }), nil
}

// compare fails if a program has other modules than those listed for its system.
func compare(ctx context.Context, root, binary string) error {
	info, err := buildinfo.ReadFile(binary)
	if err != nil {
		return err
	}
	system, tags := "", ""
	for _, s := range info.Settings {
		switch s.Key {
		case "GOOS":
			system = s.Value
		case "-tags":
			tags = s.Value
		}
	}
	modules, err := linked(ctx, root, tags)
	if err != nil {
		return err
	}
	in := map[string]bool{}
	for _, d := range info.Deps {
		in[d.Path+" "+d.Version] = true
	}
	var wrong []string
	listed := 0
	for _, m := range modules {
		if !m.systems[system] {
			continue
		}
		listed++
		key := m.path + " " + m.version
		if !in[key] {
			wrong = append(wrong, "listed, not in the program: "+key)
		}
		delete(in, key)
	}
	for _, key := range slices.Sorted(maps.Keys(in)) {
		wrong = append(wrong, "in the program, not listed: "+key)
	}
	if len(wrong) > 0 {
		return fmt.Errorf("%s:\n%s", binary, strings.Join(wrong, "\n"))
	}
	fmt.Fprintf(os.Stdout, "%s: %d modules, all listed\n", filepath.Base(binary), listed)
	return nil
}

// document is a licence or notice that is printed in full.
type document struct {
	title, text string
	id          string // of the licence, if the text is one
}

// entry is what the page says about a module.
type entry struct {
	*module
	licence   string // an SPDX expression
	facts     string // what is unusual
	documents []document
}

// describe finds the licence texts of a module.
func describe(m *module, reviews map[string]review) (entry, error) {
	e := entry{module: m}
	fail := func(format string, args ...any) (entry, error) {
		return e, fmt.Errorf("%s %s: %s", m.path, m.version, fmt.Sprintf(format, args...))
	}
	name := regexp.MustCompile(`(?i)^(licen[cs]e|copying|unlicense|notice)([._-].*)?$`)
	r, reviewed := reviews[m.path]
	var names []string
	for _, folder := range slices.Sorted(maps.Keys(m.folders)) {
		files, err := os.ReadDir(folder)
		if err != nil {
			return e, err
		}
		below, err := filepath.Rel(m.dir, folder)
		if err != nil {
			return e, err
		}
		for _, f := range files {
			if !f.IsDir() && name.MatchString(f.Name()) && !strings.HasSuffix(f.Name(), ".go") {
				names = append(names, filepath.ToSlash(filepath.Join(below, f.Name())))
			}
		}
	}
	names = append(names, r.files...)
	var ids []string
	choice := false // two licences in one folder can be a choice
	licensed := map[string]bool{}
	for _, n := range names {
		data, err := os.ReadFile(filepath.Join(m.dir, filepath.FromSlash(n)))
		if err != nil {
			return e, err
		}
		text := strings.ReplaceAll(decode(data), "\r\n", "\n")
		kinds := recognise(text)
		if len(kinds) == 0 && !strings.Contains(strings.ToLower(n), "notice") {
			kinds = []string{"unknown"}
		}
		if len(kinds) > 0 {
			choice = choice || len(kinds) > 1 || licensed[path.Dir(n)]
			licensed[path.Dir(n)] = true
		}
		ids = append(ids, kinds...)
		e.documents = append(e.documents, document{title: m.path + ", " + n, text: text, id: strings.Join(kinds, " ")})
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	saw := strings.Join(ids, " ")
	if !reviewed {
		if len(ids) == 0 || slices.ContainsFunc(ids, func(id string) bool { return !permissive(id) }) || choice {
			return fail("found %q in %q. Look at the module and describe it in tools/licences/reviews.go", saw, names)
		}
		e.licence = strings.Join(ids, " AND ")
		return e, nil
	}
	if saw != r.saw {
		return fail("found %q, but its description in reviews.go is about %q. Look at it again", saw, r.saw)
	}
	for file, want := range r.contains {
		data, err := os.ReadFile(filepath.Join(m.dir, filepath.FromSlash(file)))
		if err != nil {
			return e, err
		}
		if !strings.Contains(string(data), want) {
			return fail("%s no longer has %q. Look at the module again and correct reviews.go", file, want)
		}
	}
	for _, x := range r.extra {
		data, err := texts.ReadFile("texts/" + x.file)
		if err != nil {
			return e, err
		}
		e.documents = append(e.documents, document{title: x.title, text: strings.ReplaceAll(string(data), "\r\n", "\n")})
	}
	e.licence, e.facts = r.licence, r.facts
	return e, nil
}

// decode reads a text that may be in Latin-1, as some old ones are.
func decode(data []byte) string {
	if utf8.Valid(data) {
		return string(data)
	}
	runes := make([]rune, len(data))
	for i, b := range data {
		runes[i] = rune(b)
	}
	return string(runes)
}

func permissive(id string) bool {
	return slices.Contains([]string{"Apache-2.0", "BSD-2-Clause", "BSD-3-Clause", "ISC", "MIT"}, id)
}

// recognise returns the SPDX identifiers of the licences whose text this is.
func recognise(text string) []string {
	text = strings.Join(strings.Fields(text), " ")
	has := func(s string) bool { return strings.Contains(text, s) }
	var ids []string
	add := func(id string, found bool) {
		if found {
			ids = append(ids, id)
		}
	}
	add("Apache-2.0", has("Apache License Version 2.0, January 2004"))
	bsd := has("Redistribution and use in source and binary forms, with or without modification")
	add("BSD-2-Clause", bsd && !has("Neither the name"))
	add("BSD-3-Clause", bsd && has("Neither the name"))
	add("CC-BY-4.0", has("(CC-BY-4.0)"))
	add("EPL-1.0", has("Eclipse Public License - v 1.0"))
	add("EPL-2.0", has("Eclipse Public License - v 2.0"))
	add("FTL", has("The FreeType Project LICENSE"))
	add("GPL", has("GNU GENERAL PUBLIC LICENSE") || has("GNU General Public License (GPL)"))
	add("ISC", has("Permission to use, copy, modify, and/or distribute this software for any purpose"))
	add("MIT", has("Permission is hereby granted, free of charge, to any person obtaining a copy of this software"))
	add("MPL-2.0", has("Mozilla Public License Version 2.0"))
	add("Unlicense", has("This is free and unencumbered software released into the public domain"))
	return ids
}

const (
	begin = "<!-- Generated by tools/licences. Do not edit up to the end marker. -->\n"
	end   = "<!-- End of the generated part. -->\n"
)

// update replaces the generated part of the notices.
func update(root, old string, modules, added []*module) (string, error) {
	before, rest, ok := strings.Cut(old, begin)
	_, after, ok2 := strings.Cut(rest, end)
	if !ok || !ok2 {
		return "", errors.New(noticesFile + ": no markers for the generated part")
	}
	reviews := reviewed()
	describeAll := func(modules []*module) ([]entry, error) {
		var entries []entry
		for _, m := range modules {
			e, err := describe(m, reviews)
			if err != nil {
				return nil, err
			}
			delete(reviews, m.path)
			entries = append(entries, e)
		}
		return entries, nil
	}
	entries, err := describeAll(modules)
	if err != nil {
		return "", err
	}
	more, err := describeAll(added)
	if err != nil {
		return "", err
	}
	if len(reviews) > 0 {
		return "", fmt.Errorf("reviews.go describes modules that are not linked: %q", slices.Sorted(maps.Keys(reviews)))
	}
	std, err := standardLibrary(root)
	if err != nil {
		return "", err
	}
	return before + begin + page(append([]entry{std}, entries...), more) + end + after, nil
}

// standardLibrary describes Go itself, in the version that go.mod pins.
func standardLibrary(root string) (entry, error) {
	mod, err := os.ReadFile(filepath.Clean(filepath.Join(root, "go.mod")))
	if err != nil {
		return entry{}, err
	}
	version := regexp.MustCompile(`(?m)^toolchain go(\S+)`).FindSubmatch(mod)
	if version == nil {
		return entry{}, errors.New("go.mod: no toolchain line")
	}
	text, err := texts.ReadFile("texts/go.txt")
	if err != nil {
		return entry{}, err
	}
	all := map[string]bool{}
	for _, s := range releaseSystems() {
		all[s] = true
	}
	return entry{
		module:    &module{path: "Go standard library and runtime", version: string(version[1]), systems: all},
		licence:   "BSD-3-Clause",
		documents: []document{{title: "Go standard library and runtime", text: strings.ReplaceAll(string(text), "\r\n", "\n"), id: "BSD-3-Clause"}},
	}, nil
}

// page writes the generated part: the modules of the default build, and those that
// optionalTags add.
func page(entries, added []entry) string {
	var b strings.Builder
	count := table(&b, entries, "4.1")
	fmt.Fprintf(&b, "\n%d modules and the standard library. By licence:", len(entries)-1)
	for i, l := range slices.SortedFunc(maps.Keys(count), func(a, b string) int {
		return cmp.Or(cmp.Compare(count[b], count[a]), cmp.Compare(a, b))
	}) {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, " %d %s", count[l], l)
	}
	b.WriteString(".\n\n### 4.1 Modules that are not plainly permissive, or contain more than their licence says\n\nFacts, not advice. Whether these can be distributed in one program under AGPL-3.0-only is for someone qualified.\n")
	facts(&b, entries)
	b.WriteString("\n### 4.2 Licence texts and notices\n")
	documents(&b, entries)
	b.WriteString("\n### 4.3 Only in programs built with the tags `elk` or `graphvizwasm`\n\n" +
		"The default build, which is also what `.goreleaser.yaml` makes, has none of this. `go build -tags " + optionalTags + " ./cmd/gocasso` makes a program that also contains:\n")
	table(&b, added, "below")
	b.WriteString("\nSuch a program combines code under the EPL-2.0 (`elk`) or the EPL-1.0 (`graphvizwasm`) with code under the AGPL-3.0. Facts, not advice, as above.\n")
	facts(&b, added)
	b.WriteString("\n### 4.4 Licence texts and notices for section 4.3\n")
	documents(&b, added)
	b.WriteByte('\n')
	return b.String()
}

// table lists modules and counts their licences.
func table(b *strings.Builder, entries []entry, factsIn string) map[string]int {
	count := map[string]int{}
	b.WriteString("\n| Module | Version | Licence |\n|---|---|---|\n")
	for _, e := range entries {
		name := e.path
		if e.dir != "" {
			name = "`" + name + "`"
			count[e.licence]++
		}
		if len(e.systems) < len(releaseSystems()) {
			name += " (only " + strings.Join(slices.Sorted(maps.Keys(e.systems)), ", ") + ")"
		}
		if e.facts != "" {
			name += " (see " + factsIn + ")"
		}
		fmt.Fprintf(b, "| %s | %s | %s |\n", name, e.version, e.licence)
	}
	return count
}

// facts writes what is unusual about modules.
func facts(b *strings.Builder, entries []entry) {
	for _, e := range entries {
		if e.facts != "" {
			fmt.Fprintf(b, "\n**`%s`**: %s\n", e.path, e.facts)
		}
	}
}

// documents prints all texts, each once.
func documents(b *strings.Builder, entries []entry) {
	for _, t := range group(entries) {
		fmt.Fprintf(b, "\n#### %s\n\n", t.heading)
		if len(t.titles) > 0 {
			b.WriteString("For:\n\n")
			for _, title := range t.titles {
				fmt.Fprintf(b, "- %s\n", title)
			}
			b.WriteByte('\n')
		}
		// No text contains such a fence; a test makes sure.
		fmt.Fprintf(b, "````text\n%s\n````\n", t.text)
	}
}

// block is one text with everything it is for.
type block struct {
	heading string
	titles  []string
	text    string
}

const apacheEnd = "END OF TERMS AND CONDITIONS"

// group joins documents with the same text. The Apache licence is followed by
// instructions for its use, which are left out; a copyright line that somebody
// filled in there is kept.
func group(entries []entry) []block {
	var blocks []*block
	seen := map[string]*block{}
	for _, e := range entries {
		for _, d := range e.documents {
			text, title := d.text, d.title
			if d.id == "Apache-2.0" {
				if terms, appendix, ok := strings.Cut(text, apacheEnd); ok {
					text = terms + apacheEnd
					line := regexp.MustCompile(`(?m)^\s*(Copyright [^\[{\n]+)$`).FindStringSubmatch(appendix)
					if line != nil && !strings.Contains(line[1], "yyyy") {
						title += ": " + line[1]
					}
				}
			}
			var lines []string
			for line := range strings.Lines(text) {
				lines = append(lines, strings.TrimRight(line, " \t\f\n"))
			}
			text = strings.Trim(strings.Join(lines, "\n"), "\n")
			key := strings.Join(strings.Fields(text), " ")
			b := seen[key]
			if b == nil {
				b = &block{text: text}
				seen[key] = b
				blocks = append(blocks, b)
				b.heading = cmp.Or(d.id, "Notice")
			}
			b.titles = append(b.titles, title)
		}
	}
	out := make([]block, 0, len(blocks))
	for _, b := range blocks {
		if len(b.titles) == 1 {
			b.heading, b.titles = b.titles[0], nil
		}
		out = append(out, *b)
	}
	return out
}
