// Command coverage says which Terraform resource types the rule and icon tables
// know, and how.
//
//	go generate ./tools/coverage                      # project/type-coverage.md
//	terraform providers schema -json > schema.json    # in a folder with the providers
//	go run ./tools/coverage -schema schema.json       # types without an icon, to stdout
//
// It does not run Terraform itself. A test fails if the page is out of date.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

//go:generate go run . -doc ../../project/type-coverage.md

func main() {
	doc := flag.String("doc", "", "write the page about the tables to this `file`")
	schema := flag.String("schema", "", "compare with this `file`, the output of terraform providers schema -json")
	flag.Parse()
	if err := run(os.Stdout, *doc, *schema); err != nil {
		fmt.Fprintln(os.Stderr, "coverage:", err)
		os.Exit(1)
	}
}

func run(w io.Writer, doc, schema string) error {
	if doc == "" && schema == "" {
		return fmt.Errorf("nothing to do: give -doc or -schema")
	}
	providers, err := collect()
	if err != nil {
		return err
	}
	if doc != "" {
		if err := os.WriteFile(filepath.Clean(doc), []byte(page(providers)), 0o644); err != nil { //nolint:gosec // documentation is for everyone
			return err
		}
	}
	if schema == "" {
		return nil
	}
	file, err := os.Open(filepath.Clean(schema))
	if err != nil {
		return err
	}
	defer file.Close()
	types, err := readSchema(file)
	if err != nil {
		return fmt.Errorf("%s: %w", schema, err)
	}
	_, err = io.WriteString(w, compare(providers, types))
	return err
}
