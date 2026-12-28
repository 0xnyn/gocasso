package build_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/build"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/dot"
	"github.com/0xnyn/gocasso/internal/ingest/plan"
)

const corrections = "../../testdata/corrections"

// Corrections of the base graph have a plan and Terraform's graph as input.
// upstream.json is the reference's base graph of them, written with
// tools/fixtures/run ingest/reference.py base; the rest is as in
// internal/enrich/steps/pipeline.
func TestCorrections(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(corrections, "*", "plan.json"))
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	for _, file := range files {
		dir := filepath.Dir(file)
		t.Run(filepath.Base(dir), func(t *testing.T) {
			id, err := enrich.ParseCorrection(filepath.Base(dir))
			if err != nil {
				t.Fatal(err)
			}
			run := func(set enrich.Corrections) (*enrich.State, string) {
				p, err := plan.Decode(read(t, file))
				if err != nil {
					t.Fatal(err)
				}
				g, err := dot.Read(read(t, filepath.Join(dir, "graph.dot")))
				if err != nil {
					t.Fatal(err)
				}
				st, err := build.New(build.Input{Plan: p, Graph: g, Corrections: set})
				if err == nil {
					err = build.MakeGraph(st)
				}
				if err != nil {
					t.Fatal(err)
				}
				return st, string(graph.EncodeJSON(st.Graph.ToValue(), graph.JSONFormat{Indent: 4, SortKeys: true})) + "\n"
			}
			var facts struct {
				Links         [][2]string `json:"links"`
				NoLinks       [][2]string `json:"no_links"`
				UpstreamLinks [][2]string `json:"upstream_links"`
			}
			if err := json.Unmarshal(read(t, filepath.Join(dir, "case.json")), &facts); err != nil {
				t.Fatal(err)
			}
			has := func(st *enrich.State, l [2]string) bool { return st.Graph.Get(l[0]).Contains(l[1]) }

			compat, text := run(enrich.CompatCorrections())
			if text != string(read(t, filepath.Join(dir, "upstream.json"))) {
				t.Errorf("compat: not the reference's graph:\n%s", text)
			}
			for _, l := range facts.UpstreamLinks {
				if !has(compat, l) {
					t.Errorf("the reference has no link %v", l)
				}
			}
			st, text := run(enrich.DefaultCorrections())
			for _, l := range facts.Links {
				if !has(st, l) {
					t.Errorf("corrected: no link %v", l)
				}
			}
			for _, l := range facts.NoLinks {
				if has(st, l) {
					t.Errorf("corrected: has the link %v", l)
				}
			}
			if !slices.Contains(st.CorrectionReport().Changed, id) {
				t.Error("the report does not name it")
			}
			want := filepath.Join(dir, "corrected.json")
			if os.Getenv("GOCASSO_WRITE_CORRECTED") != "" {
				if err := os.WriteFile(want, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if text != string(read(t, want)) {
				t.Errorf("not the corrected graph:\n%s", text)
			}
			if _, without := run(enrich.DefaultCorrections().Without(id)); without == text {
				t.Error("the graph is the same without this correction")
			}
		})
	}
}

// What the corrections change in the base graph of the golden cases. The table in
// project/internals/corrections.md starts from recorded base graphs and cannot show
// it.
func TestGoldenBaseChanges(t *testing.T) {
	cases, err := paritytest.Cases()
	if err != nil {
		t.Fatal(err)
	}
	var changed []string
	for _, c := range cases {
		run := func(set enrich.Corrections) *enrich.State {
			st, err := build.New(build.Input{Plan: decode(t, c, "plan.json"), Graph: decode(t, c, "tfgraph.json"), Corrections: set})
			if err == nil {
				err = build.MakeGraph(st)
			}
			if err != nil {
				t.Fatal(err)
			}
			return st
		}
		before, after := run(enrich.CompatCorrections()), run(enrich.DefaultCorrections())
		if d := paritytest.CompareGraphs(before.Graph, after.Graph, nil); !d.Empty() {
			changed = append(changed, c.Name+"\n"+d.String())
		}
	}
	const file = corrections + "/base-changes.txt"
	text := strings.Join(changed, "\n\n") + "\n"
	if os.Getenv("GOCASSO_WRITE_CORRECTED") != "" {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if text != string(read(t, file)) {
		t.Errorf("%s is out of date; run with GOCASSO_WRITE_CORRECTED=1 and review:\n%s", file, text)
	}
}
