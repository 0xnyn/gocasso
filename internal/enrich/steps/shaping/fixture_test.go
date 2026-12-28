package shaping_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"os"
	"slices"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/enrich/steps/shaping"
	"github.com/0xnyn/gocasso/internal/graph"
)

// testdata/reference.json.gz records what the reference's functions return, at
// the commit it names:
//
//   - "cases": for random states of all providers, with awkward names and
//     metadata, and for the two replays of upstream's test_annotation_groups.py;
//   - "golden": for every golden case, simplify_graphdict on the finished graph,
//     auto_group_by_type before step 17, and consolidate_nodes before step 7.
//
// The recorder gave consolidate_nodes a set that keeps insertion order in place
// of Python's, so that its links have an order to compare with.
func readReference(t *testing.T) *graph.Dict {
	t.Helper()
	name := "testdata/reference.json.gz"
	if other := os.Getenv("GOCASSO_SHAPING_REFERENCE"); other != "" {
		name = other // a larger recording
	}
	packed, err := os.ReadFile(name) //nolint:gosec // G304: the test's own file
	if err != nil {
		t.Fatal(err)
	}
	r, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	v, err := graph.DecodeDump(data)
	if err != nil {
		t.Fatal(err)
	}
	return v.(*graph.Dict)
}

func function(t *testing.T, name string) enrich.Step {
	t.Helper()
	switch name {
	case "consolidate":
		return shaping.ConsolidateNodes
	case "variants":
		return shaping.HandleVariants
	case "repeated":
		return shaping.GroupRepeatedTypes
	case "annotated":
		return shaping.PlaceAnnotationGroups
	case "simplify":
		return simplify
	case "boxed2":
		return boxFromTwo
	}
	t.Fatalf("unknown function %q", name)
	return nil
}

func simplify(_ context.Context, st *enrich.State, env enrich.Env) error {
	return shaping.Simplify(st, env)
}

// boxFromTwo is auto_group_by_type with limits that small graphs reach: 3 for
// the first three types by name, 2 for the others.
func boxFromTwo(_ context.Context, st *enrich.State, env enrich.Env) error {
	var types []string
	for node := range st.Graph.All() {
		types = append(types, graph.TypeOf(node))
	}
	slices.Sort(types)
	types = slices.Compact(types)
	handlers.AutoGroupByType(st, env, types[:min(3, len(types))], 3, 2, env.Rules.Tables.LogicalGroupNodes[0])
	return nil
}

func text(v graph.Value) string {
	return string(graph.EncodeJSON(v, graph.JSONFormat{Indent: 1, Unicode: true}))
}

// newState makes a state and its environment; warnings go to the returned list.
func newState(t *testing.T, tfdata *graph.Dict) (*enrich.State, enrich.Env, *[]string) {
	t.Helper()
	st, err := enrich.FromDict(tfdata)
	if err != nil {
		t.Fatal(err)
	}
	env, err := enrich.NewEnv(st)
	if err != nil {
		t.Fatal(err)
	}
	warnings := &[]string{}
	env.Warnings = func(w enrich.Warning) { *warnings = append(*warnings, w.Message) }
	return st, env, warnings
}

// TestReference compares everything, orders included, with the reference.
func TestReference(t *testing.T) {
	failed, ran := map[string]int{}, map[string]int{}
	for i, item := range readReference(t).GetList("cases").Items {
		c := item.(*graph.Dict)
		name, _ := c.GetStr("function")
		ran[name]++
		in := c.GetDict("in")
		before := text(in)
		st, env, warnings := newState(t, in)
		err := function(t, name)(t.Context(), st, env)
		if _, raises := c.GetStr("raises"); raises || err != nil {
			if !raises || err == nil {
				t.Errorf("case %d, %s: error %v, reference raises %v", i, name, err, c.Get("raises"))
			}
			continue
		}
		var want []string
		if l := c.GetList("warnings"); l != nil {
			for _, w := range l.Items {
				want = append(want, graph.PyStr(w))
			}
		}
		ok := slices.Equal(*warnings, want)
		got, out := st.Dict(), c.GetDict("out")
		for key := range got.All() {
			ok = ok && out.Has(key)
		}
		for key, w := range out.All() {
			if g, has := got.Lookup(key); !has || text(g) != text(w) {
				ok = false
				if failed[name] < 2 {
					t.Logf("%s:\ngot  %s\nwant %s", key, text(g), text(w))
				}
			}
		}
		if !ok {
			if failed[name]++; failed[name] <= 2 {
				t.Errorf("case %d, %s: differs\ninput %s\nwarnings %q\nwant     %q", i, name, before, *warnings, want)
			}
		}
	}
	t.Logf("ran %v, failed %v", ran, failed)
	if len(ran) != 6 || len(failed) > 0 {
		t.Errorf("ran %v, failed %v", ran, failed)
	}
}

// TestReferenceOnGoldenGraphs compares what the step files do not show, orders
// included: --simplified, a low limit for boxes per type, and the order of
// consolidated links.
func TestReferenceOnGoldenGraphs(t *testing.T) {
	cases, err := paritytest.Cases()
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]*paritytest.Case{}
	for _, c := range cases {
		byName[c.Name] = c
	}
	recorded := readReference(t).GetList("golden").Items
	if len(recorded) != 3*len(cases) {
		t.Fatalf("%d records for %d cases", len(recorded), len(cases))
	}
	for _, item := range recorded {
		want := item.(*graph.Dict)
		name, _ := want.GetStr("case")
		fn, _ := want.GetStr("function")
		t.Run(fn+"/"+name, func(t *testing.T) {
			step := 16
			switch fn {
			case "simplify":
				step = paritytest.LastStep
			case "consolidate":
				step = 6
			}
			st, err := byName[name].State(step)
			if err != nil {
				t.Fatal(err)
			}
			if fn == "simplify" {
				enrich.Finish(st)
			}
			env, err := enrich.NewEnv(st)
			if err != nil {
				t.Fatal(err)
			}
			if err := function(t, fn)(t.Context(), st, env); err != nil {
				t.Fatal(err)
			}
			got := &graph.Dict{}
			got.Set("graphdict", st.Graph.ToValue())
			got.Set("annotations", st.Annotations)
			got.Set("meta_keys", graph.NewStrList(st.Meta.Keys()...))
			if st.AutoGrouped != nil {
				got.Set("auto", st.AutoGrouped)
			}
			for key, g := range got.All() {
				if text(g) != text(want.Get(key)) {
					t.Errorf("%s:\ngot  %s\nwant %s", key, text(g), text(want.Get(key)))
				}
			}
		})
	}
}
