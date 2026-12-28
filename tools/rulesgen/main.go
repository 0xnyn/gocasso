// Command rulesgen writes the provider rule tables and their documentation from
// the dump that tools/oracle/dumpconfig.py makes of the reference.
//
// It reads testdata/rules/reference and writes the tables*_gen.go files under
// internal/rules and internal/icons, and docs/reference/rules.md. Run
//
//	go generate ./internal/rules/...
//
// after the dump or the types in internal/rules/model and internal/icons
// change. The output is committed.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"

	"github.com/0xnyn/gocasso/internal/icons"
	"github.com/0xnyn/gocasso/internal/rules/model"
	"github.com/0xnyn/gocasso/internal/rules/refjson"
)

const referenceDir = "testdata/rules/reference"

func main() {
	root := flag.String("root", ".", "repository root `directory`")
	flag.Parse()
	if err := run(*root); err != nil {
		fmt.Fprintln(os.Stderr, "rulesgen:", err)
		os.Exit(1)
	}
}

func run(root string) error {
	files, err := generate(root)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if old, err := fs.ReadFile(os.DirFS(root), name); err == nil && bytes.Equal(old, files[name]) {
			continue // keep the build cache warm
		}
		if err := os.WriteFile(filepath.Join(root, name), files[name], 0o644); err != nil { //nolint:gosec // G306: source files, readable by everyone
			return err
		}
	}
	return nil
}

// providerData is one provider's part of the dump, as JSON and as Go values.
type providerData struct {
	document *refjson.Node
	rules    *model.Provider
	icons    *icons.Table
}

// reference is the whole dump.
type reference struct {
	manifest  manifest
	providers []providerData
	document  *refjson.Node // common.json
	common    *model.Common
	defaults  *icons.Defaults
}

type manifest struct {
	Reference struct {
		Version string `json:"version"`
		Commit  string `json:"commit"`
	} `json:"reference"`
	Counts map[string]map[string]int `json:"counts"`
	// Sources gives the file and line of the tables in common.json.
	Sources map[string]string `json:"sources"`
}

func load(root string) (*reference, error) {
	dir := os.DirFS(filepath.Join(root, referenceDir))
	r := &reference{}
	data, err := fs.ReadFile(dir, "manifest.json")
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &r.manifest); err != nil {
		return nil, fmt.Errorf("manifest.json: %w", err)
	}
	for _, name := range []string{"aws", "azure", "gcp"} {
		p := providerData{}
		if p.document, err = parse(dir, name+".json"); err != nil {
			return nil, err
		}
		if p.rules, p.icons, err = refjson.DecodeProvider(p.document); err != nil {
			return nil, fmt.Errorf("%s.json: %w", name, err)
		}
		r.providers = append(r.providers, p)
	}
	if r.document, err = parse(dir, "common.json"); err != nil {
		return nil, err
	}
	if r.common, r.defaults, err = refjson.DecodeCommon(r.document); err != nil {
		return nil, fmt.Errorf("common.json: %w", err)
	}
	return r, nil
}

func parse(dir fs.FS, name string) (*refjson.Node, error) {
	data, err := fs.ReadFile(dir, name)
	if err != nil {
		return nil, err
	}
	n, err := refjson.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return n, nil
}

// generate returns the content of every output file by path from the root.
func generate(root string) (map[string][]byte, error) {
	r, err := load(root)
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	add := func(path string, source goFile) error {
		content, err := source.format(r.manifest.Reference.Commit)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		out[path] = content
		return nil
	}

	for _, p := range r.providers {
		name := p.rules.Name
		if err := add("internal/rules/"+name+"/tables_gen.go", goFile{
			pkg:      name,
			function: "Provider",
			comment:  "Provider returns a new copy of the provider's rules. Call it once and keep the\n// result; package rules has Lookup for a provider known by name.",
			value:    reflect.ValueOf(p.rules),
		}); err != nil {
			return nil, err
		}
		if err := add("internal/icons/tables_"+name+"_gen.go", goFile{
			pkg:         "icons",
			constraint:  "!rulesgen",
			function:    name + "Table",
			value:       reflect.ValueOf(p.icons),
			unqualified: reflect.TypeFor[icons.Table]().PkgPath(),
		}); err != nil {
			return nil, err
		}
	}
	if err := add("internal/rules/tables_common_gen.go", goFile{
		pkg:      "rules",
		function: "common",
		value:    reflect.ValueOf(r.common),
	}); err != nil {
		return nil, err
	}
	if err := add("internal/icons/tables_common_gen.go", goFile{
		pkg:         "icons",
		constraint:  "!rulesgen",
		function:    "commonDefaults",
		value:       reflect.ValueOf(r.defaults),
		unqualified: reflect.TypeFor[icons.Table]().PkgPath(),
	}); err != nil {
		return nil, err
	}

	doc, err := document(root, r)
	if err != nil {
		return nil, fmt.Errorf("documentation: %w", err)
	}
	out["docs/reference/rules.md"] = doc
	return out, nil
}
