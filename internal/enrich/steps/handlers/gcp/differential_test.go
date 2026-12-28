package gcphandlers

import (
	"os"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers/azure/recorded"
	"github.com/0xnyn/gocasso/internal/graph"
)

// TestDifferential compares every function, and every operation on GCP graphs,
// with what the reference did: cases written by hand, which include its own
// tests, and random ones. $GOCASSO_CASES_GCP names another file to check, for
// larger runs; see tools/fixtures/handlers-azure-gcp.
func TestDifferential(t *testing.T) {
	t.Parallel()
	reg := handlers.NewRegistry()
	Register(reg)
	files := []string{"testdata/cases.jsonl.gz", "testdata/random.jsonl.gz"}
	if extra := os.Getenv("GOCASSO_CASES_GCP"); extra != "" {
		files = append(files, extra)
	}
	name := func(generate handlers.Generator) recorded.Function {
		return func(_ *enrich.State, a []graph.Value) graph.Value {
			return graph.Str(generate(string(a[0].(graph.Str)), a[1].(*graph.Dict)))
		}
	}
	recorded.Suite{Provider: provider, Registry: reg, Files: files, Functions: map[string]recorded.Function{
		"generate_region_node_name": name(generateRegionNodeName),
		"generate_zone_node_name":   name(generateZoneNodeName),
	}}.Run(t)
}
