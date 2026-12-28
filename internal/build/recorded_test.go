package build_test

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/build"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/dot"
	"github.com/0xnyn/gocasso/internal/ingest/plan"
)

const recorded = "../../testdata/terraform"

func read(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestRecorded builds the base graph from plans and graphs that Terraform 1.17.3
// and OpenTofu 1.13.13 made of our own fixtures, and compares with what the
// reference made of them (see testdata/terraform/README.md).
func TestRecorded(t *testing.T) {
	lines := bufio.NewScanner(bytes.NewReader(read(t, filepath.Join(recorded, "base.jsonl"))))
	lines.Buffer(nil, 16<<20)
	cases := 0
	for lines.Scan() {
		v, err := graph.DecodeJSON(lines.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		want := v.(*graph.Dict)
		full, _ := want.GetStr("name")
		cases++
		t.Run(full, func(t *testing.T) {
			name, engine, _ := strings.Cut(full, "/")
			folder := filepath.Join(recorded, name, "recorded")
			reduced, err := dot.ResourceGraph(read(t, filepath.Join(folder, engine+"-full.dot")))
			if err != nil {
				t.Fatal(err)
			}
			if own := read(t, filepath.Join(folder, "graph.dot")); !bytes.Equal(reduced, own) {
				t.Errorf("the full graph does not reduce to that of plain terraform graph:\n%s\nwant\n%s", reduced, own)
			}
			g, err := dot.Read(reduced)
			if err != nil {
				t.Fatal(err)
			}
			p, err := plan.LoadFile(filepath.Join(folder, engine+"-plan.json"), engine, nil)
			if err != nil {
				t.Fatal(err)
			}
			st, err := build.New(build.Input{Plan: p, Graph: g})
			if err == nil {
				err = build.MakeGraph(st)
			}
			if problem, ok := want.GetStr("error"); ok {
				if _, message, _ := strings.Cut(problem, ": "); err == nil || !strings.Contains(err.Error(), message) {
					t.Errorf("%v, the reference has %s", err, problem)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got := base(st)
			got["original_graphdict"], got["original_metadata"], got["tfgraph"] = st.OriginalGraph.ToValue(), st.OriginalMeta, st.TFGraph
			for key, v := range got {
				if text(v) != text(want.Get(key)) {
					t.Errorf("%s: %s", key, firstDifference(v, want.Get(key)))
				}
			}
		})
	}
	if err := lines.Err(); err != nil || cases != 14 {
		t.Errorf("%d cases, %v", cases, err)
	}
}
