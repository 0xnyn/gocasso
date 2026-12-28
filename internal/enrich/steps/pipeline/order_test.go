package pipeline_test

import (
	"math/rand/v2"
	"path/filepath"
	"slices"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/graph"
)

// shuffle puts the nodes of the base graph, and the links of each, in another
// order. Seed 0 leaves them.
func shuffle(st *enrich.State, seed uint64) {
	if seed == 0 {
		return
	}
	r := rand.New(rand.NewPCG(seed, 7)) //nolint:gosec // not for a secret
	mixed := func(list []string) []string {
		list = slices.Clone(list)
		r.Shuffle(len(list), func(i, j int) { list[i], list[j] = list[j], list[i] })
		return list
	}
	g, meta := graph.NewGraph(), &graph.Dict{}
	for _, node := range mixed(st.OriginalGraph.Keys()) {
		g.SetLinks(node, mixed(st.OriginalGraph.Get(node).Slice())...)
		if v, ok := st.OriginalMeta.Lookup(node); ok {
			meta.Set(node, v)
		}
	}
	st.OriginalGraph, st.OriginalMeta = g, meta
	st.Graph, st.Meta = g.Clone(), meta.DeepCopy()
}

// These corrections also make the graph independent of the order in which the
// plan lists resources: without them the examples have several results.
func TestCorrectionsRemoveOrderDependence(t *testing.T) {
	t.Parallel()
	for _, id := range []enrich.Correction{enrich.KW04, enrich.KW05, enrich.KW23, enrich.KW114, enrich.KW117, enrich.KW126} {
		input := readFile(t, filepath.Join(repository, "testdata/corrections", id.String(), "input.json"))
		results := func(set enrich.Corrections) int {
			all := map[string]bool{}
			for seed := range uint64(25) {
				v, err := graph.DecodeJSON([]byte(input))
				if err != nil {
					t.Fatal(err)
				}
				st, err := paritytest.Load(v.(*graph.Dict))
				if err != nil {
					t.Fatal(err)
				}
				shuffle(st, seed)
				r, err := paritytest.RunCorrected(t.Context(), st, set)
				if err != nil {
					t.Fatalf("%s: %v", id, err)
				}
				all[string(r.Export)] = true
			}
			return len(all)
		}
		set := enrich.DefaultCorrections()
		// These come to one result another way.
		if id == enrich.KW23 {
			set = set.Without(enrich.KW130)
		}
		if id == enrich.KW04 {
			set = set.Without(enrich.KW03)
		}
		if n := results(set); n != 1 {
			t.Errorf("%s: %d results", id, n)
		}
		if n := results(set.Without(id)); n < 2 {
			t.Errorf("%s: one result without it too", id)
		}
	}
}
