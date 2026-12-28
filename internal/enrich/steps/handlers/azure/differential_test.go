package azurehandlers

import (
	"os"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers/azure/recorded"
	gcphandlers "github.com/0xnyn/gocasso/internal/enrich/steps/handlers/gcp"
	"github.com/0xnyn/gocasso/internal/graph"
)

// TestDifferential compares every function, and every operation on Azure graphs,
// with what the reference did: cases written by hand, which include its own
// tests, and random ones. $GOCASSO_CASES_AZURE names another file to check, for
// larger runs; see tools/fixtures/handlers-azure-gcp.
func TestDifferential(t *testing.T) {
	t.Parallel()
	reg := handlers.NewRegistry()
	Register(reg)
	// Upstream looks for name generators in the modules of all providers, and
	// Azure has none of its own
	gcphandlers.Register(reg)
	files := []string{"testdata/cases.jsonl.gz", "testdata/random.jsonl.gz"}
	if extra := os.Getenv("GOCASSO_CASES_AZURE"); extra != "" {
		files = append(files, extra)
	}
	text := func(v graph.Value) string { return string(v.(graph.Str)) }
	recorded.Suite{Provider: provider, Registry: reg, Files: files, Functions: map[string]recorded.Function{
		"_eval_zone_arithmetic": func(_ *enrich.State, a []graph.Value) graph.Value {
			v, ok := evalZoneArithmetic(text(a[0]))
			if !ok {
				handlers.Raise("no arithmetic")
			}
			return v
		},
		"references": func(_ *enrich.State, a []graph.Value) graph.Value {
			return graph.NewStrList(reference.FindAllString(text(a[0]), -1)...)
		},
		"_node_matches": func(st *enrich.State, a []graph.Value) graph.Value {
			return graph.Bool(nodeMatches(st, text(a[0]), a[1]))
		},
		"_search_text": func(st *enrich.State, a []graph.Value) graph.Value {
			return graph.Str(searchText(st, text(a[0]), text(a[1])))
		},
		"_value": func(st *enrich.State, a []graph.Value) graph.Value {
			return graph.Str(textValue(st, text(a[0]), text(a[1])))
		},
		"_source_value": func(st *enrich.State, a []graph.Value) graph.Value {
			return graph.Str(sourceValue(st, text(a[0]), text(a[1])))
		},
		"_referenced_nodes": func(st *enrich.State, a []graph.Value) graph.Value {
			return graph.NewStrList(referencedNodes(st, text(a[0]), text(a[1]))...)
		},
		"_vnet_containing": func(st *enrich.State, a []graph.Value) graph.Value {
			return graph.Str(vnetContaining(st, recorded.Texts(a[0])))
		},
	}}.Run(t)
}
