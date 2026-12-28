package relations_test

import (
	"bufio"
	"compress/gzip"
	"os"
	"slices"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/relations"
	"github.com/0xnyn/gocasso/internal/graph"
)

// TestAgainstReference compares the steps with what the reference did on
// generated inputs, which are full of what the golden cases lack: for_each keys
// and copies in modules, names that are part of others, odd CIDRs, unknown
// values, broken graphs. Each line has a step, its input, and the outcomes
// under six hash seeds, of which any will do. Links are compared as multisets.
//
// RELATIONS_FIXTURE names another file to use.
func TestAgainstReference(t *testing.T) {
	name := "testdata/reference.jsonl.gz"
	if other := os.Getenv("RELATIONS_FIXTURE"); other != "" {
		name = other
	}
	file, err := os.Open(name) //nolint:gosec // G304: chosen by whoever runs the test
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	unpacked, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	steps := map[string]enrich.Step{
		"inject_data_source_nodes": relations.InjectDataSourceNodes,
		"add_relations":            relations.AddRelations,
		"reverse_relations":        relations.ReverseRelations,
		"find_bidirectional_links": relations.FindBidirectionalLinks,
	}
	ran, failed := map[string]int{}, 0
	lines := bufio.NewScanner(unpacked)
	lines.Buffer(nil, 1<<24)
	for n := 1; lines.Scan(); n++ {
		v, err := graph.DecodeJSON(lines.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		c := v.(*graph.Dict)
		step, _ := c.GetStr("step")
		got := outcome(t, steps[step], c.GetDict("in"))
		ran[step]++
		if !c.GetList("want").Contains(got) {
			if failed++; failed <= 5 {
				t.Errorf("line %d, %s\ninput %s\ngot   %s\nwant  %s", n, step,
					graph.PyRepr(c.Get("in")), graph.PyRepr(got), graph.PyRepr(c.Get("want")))
			}
		}
	}
	if err := lines.Err(); err != nil {
		t.Fatal(err)
	}
	for step := range steps {
		if ran[step] == 0 {
			t.Errorf("no inputs for %s", step)
		}
	}
	t.Logf("ran %v, %d differ", ran, failed)
}

// outcome runs a step and returns the keys it may change, with everything
// sorted that has no fixed order.
func outcome(t *testing.T, step enrich.Step, input *graph.Dict) *graph.Dict {
	t.Helper()
	st, err := enrich.FromDict(input.DeepCopy())
	if err != nil {
		t.Fatal(err)
	}
	env, err := enrich.NewEnv(st)
	if err != nil {
		t.Fatal(err)
	}
	result := &graph.Dict{}
	if err := step(t.Context(), st, env); err != nil {
		result.Set("raises", graph.Str("KeyError"))
		return result
	}
	st.NodeList.Sort()
	result.Set("node_list", graph.NewStrList(st.NodeList.Slice()...))
	result.Set("graphdict", graph.SortGraph(st.Graph).ToValue())
	result.Set("meta_data", st.Meta)
	if st.GraphWithRelations != nil {
		result.Set("original_graphdict_with_relations", graph.SortGraph(st.GraphWithRelations).ToValue())
	}
	if st.AmbiguousRefs != nil {
		result.Set("ambiguous_instance_refs", st.AmbiguousRefs)
	}
	if st.BidirectionalEdges != nil {
		var pairs [][]string
		for _, pair := range st.BidirectionalEdges.Items() {
			var names []string
			for _, n := range pair.(*graph.Set).Items() {
				names = append(names, graph.PyStr(n))
			}
			slices.Sort(names)
			pairs = append(pairs, names)
		}
		slices.SortFunc(pairs, slices.Compare)
		list := graph.NewList()
		for _, names := range pairs {
			list.Append(graph.NewStrList(names...))
		}
		result.Set("bidirectional_edges", list)
	}
	return result
}
