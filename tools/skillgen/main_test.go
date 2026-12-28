package main

import (
	"testing"

	"github.com/0xnyn/gocasso/assets/skill"
)

func TestNodeTypesAreUpToDate(t *testing.T) {
	t.Parallel()
	want, err := nodeTypes()
	if err != nil {
		t.Fatal(err)
	}
	got, err := skill.Read("references/node-types.md")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Error("the list of node types is out of date; run go generate ./tools/skillgen")
	}
}
