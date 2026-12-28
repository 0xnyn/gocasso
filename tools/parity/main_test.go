package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The tables in project/parity.md are what a full run gives now.
// With -short it is skipped: it repeats the work of package paritytest.
func TestDocIsCurrent(t *testing.T) {
	if testing.Short() {
		t.Skip("runs every step on every golden case")
	}
	found, err := collect(t.Context(), config{})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "project", "parity.md"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := replaceTables(string(data), tables(found))
	if err != nil {
		t.Fatal(err)
	}
	if want != string(data) {
		t.Error(`project/parity.md is out of date; run "mise run parity"`)
	}
}

func TestDocNeedsMarkersAndAFullRun(t *testing.T) {
	t.Parallel()
	if _, err := replaceTables("no markers", ""); err == nil {
		t.Error("a document without markers is accepted")
	}
	got, err := replaceTables("a\n"+docBegin+"old\n"+docEnd+"b\n", "new\n")
	if err != nil || !strings.Contains(got, "new\n") || strings.Contains(got, "old") || !strings.HasSuffix(got, "b\n") {
		t.Errorf("%q, %v", got, err)
	}
	if err := run(t.Context(), io.Discard, config{step: "add_relations", doc: "x.md"}); err == nil {
		t.Error("the tables of one step are written")
	}
}
