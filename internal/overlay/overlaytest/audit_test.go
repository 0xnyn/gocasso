package overlaytest_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/enrich/steps/pipeline"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay"
	"github.com/0xnyn/gocasso/internal/overlay/overlaytest"
)

// added are the types of nodes that steps add, with nothing in the plan behind
// them, besides those with the prefix tv_.
func added() []string {
	return []string{
		"aws_account", "aws_az", "aws_eks_service", "aws_group", "azurerm_group", "azurerm_subscription", // boxes and annotations
		"aws_cloudwatch_log_group", "aws_ecr_repository", "google_logging_project_sink", // assumed for others
		"google_compute_instance", // the machines of an instance group
	}
}

// Every managed resource of every golden plan is on a node that is there, or has
// the right reason why it is on none. And every node either shows a resource or
// is one that a step adds: so no resource is reported missing while it is drawn
// under another name. Both as TerraVision draws and with gocasso's corrections,
// which give nodes other names.
func TestEveryPlannedResource(t *testing.T) {
	t.Parallel()
	cases, err := paritytest.Cases()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		for how, corrections := range map[string]enrich.Corrections{"terravision": {}, "corrected": enrich.DefaultCorrections()} {
			t.Run(c.Name+"/"+how, func(t *testing.T) {
				t.Parallel()
				audit(t, enriched(t, c, corrections))
			})
		}
	}
}

func enriched(t *testing.T, c *paritytest.Case, corrections enrich.Corrections) *enrich.State {
	t.Helper()
	st, err := c.Input(false)
	if err != nil {
		t.Fatal(err)
	}
	env, err := paritytest.RecordedEnv(st)
	if err != nil {
		t.Fatal(err)
	}
	env.Options.Corrections = corrections
	if err := pipeline.Run(t.Context(), st, env); err != nil {
		t.Fatal(err)
	}
	return st
}

func audit(t *testing.T, st *enrich.State) {
	t.Helper()
	x := overlay.NewPlanIndex(st, overlay.Visible(st))
	planned := map[string]bool{}
	for _, v := range st.PlannedResources.Items {
		rc, _ := v.(*graph.Dict)
		address, _ := rc.GetStr("address")
		if mode, _ := rc.GetStr("mode"); mode != "managed" {
			continue
		}
		planned[address] = true
		nodes, why := x.Nodes(address), x.WhyNotDrawn(address)
		for _, n := range nodes {
			if !st.Graph.Has(n) && !linked(st.Graph, n) {
				t.Errorf("%s is on %s, which is not in the graph", address, n)
			}
		}
		hidden := slices.Contains(st.HiddenTypes(), graph.TypeOf(address))
		var right bool
		switch why {
		case "":
			right = len(nodes) > 0
		case "resources of this type are not drawn":
			right = hidden
		case "it is left out as a detail of other resources":
			right = !hidden && inBase(st, address) && !slices.ContainsFunc(st.Graph.Keys(), func(n string) bool { return overlay.Address(n) == address })
		}
		if !right || why != "" && len(nodes) > 0 {
			t.Errorf("%s: nodes %q, but the reason is %q", address, nodes, why)
		}
	}
	for _, a := range x.Addresses() {
		if !planned[a] {
			t.Errorf("%s is in the index, but not in the plan", a)
		}
	}
	for _, n := range st.Graph.Keys() {
		typ := graph.TypeOf(n)
		if len(x.Sources(n)) > 0 || strings.HasPrefix(typ, "tv_") || slices.Contains(added(), typ) || slices.Contains(st.HiddenTypes(), typ) {
			continue
		}
		if st.NodeMeta(n).Get("_data_source") == graph.Value(graph.Bool(true)) {
			continue // looked up, so not in the plan
		}
		t.Errorf("no resource is behind %s", n)
	}
}

func linked(g *graph.Graph, node string) bool {
	return slices.ContainsFunc(g.Keys(), func(n string) bool { return g.Get(n).Contains(node) })
}

func inBase(st *enrich.State, address string) bool {
	return slices.ContainsFunc(st.NodeList.Slice(), func(n string) bool { return overlay.Address(n) == address })
}

// The database of hybrid_network is a "postgres" aws_db_instance in the plan, and
// an aws_rds_postgres in the diagram.
func TestVariantIsInTheDiagram(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		golden, address string
		nodes           []string
	}{
		"one node":             {"aws/secretsmanager-rds", "aws_db_instance.postgres", []string{"aws_rds_postgres.postgres"}},
		"in a module, copied":  {"aws/nested-modules", "module.gocasso-demo_aws_rds.aws_db_instance.this", []string{"module.gocasso-demo_aws_rds.aws_rds_postgres.this~1", "module.gocasso-demo_aws_rds.aws_rds_postgres.this~2"}},
		"a cluster, in 3 nets": {"aws/wordpress", "aws_rds_cluster.this", []string{"aws_rds_aurora_mysql.this~1", "aws_rds_aurora_mysql.this~2", "aws_rds_aurora_mysql.this~3"}},
		"Google Cloud":         {"gcp/gcp-three-tier-webapp", "google_sql_database_instance.main", []string{"google_sql_postgres.main"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, err := overlaytest.Case(tt.golden)
			if err != nil {
				t.Fatal(err)
			}
			st := enriched(t, c, enrich.DefaultCorrections())
			p := overlay.ReadPlan(st, overlay.NewRedactor(st, false)).Place(overlay.NewPlanIndex(st, nil))
			for _, node := range tt.nodes {
				if !slices.ContainsFunc(p.Nodes[node], func(f overlay.Fact) bool { return f.Address == tt.address }) {
					t.Errorf("%s does not show %s", node, tt.address)
				}
				// The recorded plan of nested-modules is one without changes.
				if mark := p.Marks()[node].Text; mark != "+" && tt.golden != "aws/nested-modules" {
					t.Errorf("%s has the sign %q", node, mark)
				}
			}
			for _, c := range p.NotDrawn {
				if c.Address == tt.address {
					t.Errorf("%s is said to be missing", c.Address)
				}
			}
		})
	}
}
