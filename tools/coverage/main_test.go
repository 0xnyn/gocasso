package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const docFile = "../../project/type-coverage.md"

func TestDocIsCurrent(t *testing.T) {
	t.Parallel()
	providers, err := collect()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(docFile)
	if err != nil {
		t.Fatal(err)
	}
	if page(providers) != string(data) {
		t.Error("project/type-coverage.md is out of date; run go generate ./tools/coverage")
	}
}

// The schema is made up: one type of each kind, and one that nobody knows.
func TestCompare(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	if err := run(&b, "", filepath.Join("testdata", "schema.json")); err != nil {
		t.Fatal(err)
	}
	const want = `registry.terraform.io/hashicorp/aws (aws): 4 resource types, 3 covered (75%)
  own icon 1, box 1, merged into another node 1, hidden 0
  no icon 1
    aws_brand_new_service

registry.terraform.io/hashicorp/random: 1 resource types, none of a cloud with rules

aws: `
	got := b.String()
	if !strings.HasPrefix(got, want) {
		t.Errorf("got\n%.700s", got)
	}
	gone := got[len(want)-len("aws: "):]
	if !strings.Contains(gone, "    aws_lambda_function\n") || strings.Contains(gone, "    aws_instance\n") || strings.Contains(gone, "tv_") {
		t.Errorf("types that the provider does not have:\n%.700s", gone)
	}
}

func TestReadSchemaErrors(t *testing.T) {
	t.Parallel()
	for _, in := range []string{``, `[]`, `{}`, `{"format_version":"1.0"}`} {
		if _, err := readSchema(strings.NewReader(in)); err == nil {
			t.Errorf("%q: no error", in)
		}
	}
	if err := run(&strings.Builder{}, "", ""); err == nil {
		t.Error("no error for nothing to do")
	}
}

func TestStatus(t *testing.T) {
	t.Parallel()
	providers, err := collect()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range providers {
		for _, typ := range p.types {
			if s := p.status(typ); s.icon == "" && !s.special() {
				t.Errorf("%s: %s is listed for no reason", p.name, typ)
			}
		}
	}
}
