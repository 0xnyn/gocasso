package build_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/build"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/graph"
)

func decode(t *testing.T, c *paritytest.Case, name string) *graph.Dict {
	t.Helper()
	data, err := c.File(name)
	if err != nil {
		t.Fatal(err)
	}
	v, err := graph.DecodeJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	d, ok := v.(*graph.Dict)
	if !ok {
		t.Fatalf("%s is no object", name)
	}
	return d
}

// text is a value as JSON: equal text is equal content, types and order.
func text(v graph.Value) string { return string(graph.EncodeJSON(v, graph.JSONFormat{Compact: true})) }

// base is what the golden base files hold, from a state.
func base(st *enrich.State) map[string]graph.Value {
	return map[string]graph.Value{
		"graphdict": st.Graph.ToValue(), "meta_data": st.Meta,
		"node_list": graph.NewStrList(st.NodeList.Slice()...), "hidden": st.Hidden,
	}
}

// referenceHidden reads the hidden types of a provider from the dump of the pinned
// reference's configuration.
func referenceHidden(t *testing.T, provider string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("../../testdata/rules/reference", provider+".json")) //nolint:gosec // a test
	if err != nil {
		t.Fatal(err)
	}
	v, err := graph.DecodeJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	var find func(v graph.Value) graph.Value
	find = func(v graph.Value) graph.Value {
		d, _ := v.(*graph.Dict)
		for key, item := range d.All() {
			if key == strings.ToUpper(provider)+"_HIDE_NODES" {
				return item
			}
			if found := find(item); found != nil {
				return found
			}
		}
		return nil
	}
	hidden := find(v)
	if hidden == nil {
		t.Fatalf("no hidden types for %s in the dump", provider)
	}
	return text(hidden)
}

// TestTierB builds the base graph of every golden case from its plan and graph
// and compares with the recorded one, order included.
//
// The key "hidden" is not the case's own: it is a copy of a table of whichever
// version recorded the case, and most were recorded before 0.60. It is compared
// with the table of the pinned version, and with the recording where that is of
// the pinned version.
func TestTierB(t *testing.T) {
	cases, err := paritytest.Cases()
	if err != nil {
		t.Fatal(err)
	}
	type score struct{ exact, total int }
	scores := map[string]*score{}
	hiddenAsRecorded := 0
	for _, c := range cases {
		s := scores[c.Provider]
		if s == nil {
			s = &score{}
			scores[c.Provider] = s
		}
		s.total++
		if t.Run(c.Name, func(t *testing.T) {
			file := "base.json"
			if c.Stale() {
				file = "base.recaptured.json"
			}
			want := decode(t, c, file)
			st, err := build.New(build.Input{Plan: decode(t, c, "plan.json"), Graph: decode(t, c, "tfgraph.json")})
			if err == nil {
				err = build.MakeGraph(st)
			}
			if err != nil {
				t.Fatal(err)
			}
			for key, got := range base(st) {
				w, ok := want.Lookup(key)
				if !ok {
					t.Fatalf("%s has no %s", file, key)
				}
				if key == "hidden" {
					if text(got) != referenceHidden(t, c.Provider) {
						t.Errorf("hidden is not the table of the pinned reference: %.300s", text(got))
					}
					if text(got) == text(w) {
						hiddenAsRecorded++
					} else if c.Stale() {
						t.Errorf("hidden differs from %s, which the pinned reference made", file)
					}
					continue
				}
				if text(got) != text(w) {
					t.Errorf("%s differs from %s: %s", key, file, firstDifference(got, w))
				}
			}
			if text(st.OriginalGraph.ToValue()) != text(st.Graph.ToValue()) || text(st.OriginalMeta) != text(st.Meta) {
				t.Error("the snapshots differ from the graph")
			}
			// The plan in the golden cases went through this once already.
			again, err := build.New(build.Input{Plan: st.Plan, Graph: st.TFGraph})
			if err == nil {
				err = build.MakeGraph(again)
			}
			if err != nil || text(again.Meta) != text(st.OriginalMeta) || text(again.Graph.ToValue()) != text(st.OriginalGraph.ToValue()) {
				t.Errorf("a second build gives another result (%v)", err)
			}
		}) {
			s.exact++
		}
	}
	for _, p := range []string{"aws", "azure", "gcp"} {
		t.Logf("tier B, strict order: %s %d/%d", p, scores[p].exact, scores[p].total)
	}
	t.Logf("hidden: the pinned reference's table in all cases; equal to the recording in %d", hiddenAsRecorded)
}

func firstDifference(got, want graph.Value) string {
	g, okG := got.(*graph.Dict)
	w, okW := want.(*graph.Dict)
	if !okG || !okW {
		return fmt.Sprintf("got %.300s, want %.300s", text(got), text(want))
	}
	for key, v := range w.All() {
		if text(g.Get(key)) != text(v) {
			return fmt.Sprintf("%s: got %.300s, want %.300s", key, text(g.Get(key)), text(v))
		}
	}
	return "order or extra keys: got " + strings.Join(g.Keys(), " ")
}
