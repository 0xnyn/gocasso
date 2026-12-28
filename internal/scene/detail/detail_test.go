package detail_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/engine/enginetest"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/shaping"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
	"github.com/0xnyn/gocasso/internal/scene/detail"
)

func environment(t *testing.T, st *enrich.State) enrich.Env {
	t.Helper()
	name := st.Provider()
	if name == "" {
		p, err := graph.ProviderOfGraph(st.Graph)
		if err != nil {
			t.Fatal(err)
		}
		name = string(p)
	}
	p, err := rules.Lookup(name)
	if err != nil {
		t.Fatal(err)
	}
	common := rules.Common()
	return enrich.Env{Rules: p, Common: common, Options: enrich.DefaultOptions(common)}
}

func view(t *testing.T, st *enrich.State, level detail.Level) *enrich.State {
	t.Helper()
	out, err := detail.View(st, environment(t, st), level)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func state(t *testing.T, name string) *enrich.State {
	t.Helper()
	cases, err := enginetest.Cases(false)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(cases, func(c enginetest.Case) bool { return c.Name == name })
	if i < 0 {
		t.Fatalf("there is no case %s", name)
	}
	st, err := cases[i].State()
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// describe writes a graph with the labels that the view has given.
func describe(st *enrich.State) []string {
	var out []string
	for node, links := range st.Graph.All() {
		line := node
		if text, ok := st.Annotations.GetDict("update").GetDict(node).GetStr("label"); ok {
			line += fmt.Sprintf(" (%s)", strings.ReplaceAll(text, "\n", " "))
		}
		if links.Len() > 0 {
			line += " -> " + strings.Join(links.Slice(), ", ")
		}
		out = append(out, line)
	}
	return out
}

func TestParse(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]detail.Level{"": detail.Full, "full": detail.Full, "standard": detail.Standard, "services": detail.Services} {
		if got, err := detail.Parse(name); err != nil || got != want {
			t.Errorf("%q: %v, %v", name, got, err)
		}
	}
	if _, err := detail.Parse("Full"); err == nil || !strings.Contains(err.Error(), "full, standard, services") {
		t.Errorf("error %v", err)
	}
}

// TestServices goes through the rules on a small graph.
func TestServices(t *testing.T) {
	t.Parallel()
	g := graph.NewGraph()
	g.SetLinks("tv_aws_users.a", "aws_lambda_function.api")
	g.SetLinks("tv_aws_users.b", "aws_lambda_function.api")
	g.SetLinks("aws_lambda_function.api", "aws_sqs_queue.jobs", "aws_dynamodb_table.orders")
	g.SetLinks("aws_lambda_function.work", "aws_dynamodb_table.orders", "aws_lambda_function.api")
	g.SetLinks("aws_sqs_queue.jobs", "aws_lambda_function.work")
	g.SetLinks("aws_dynamodb_table.orders")
	// A container with another one in it; its table is not one of those outside.
	g.SetLinks("aws_group.data", "aws_dynamodb_table.log", "aws_group.lake")
	g.SetLinks("aws_group.lake", "aws_dynamodb_table.raw", "aws_dynamodb_table.clean", "aws_glue_job.etl")
	g.SetLinks("aws_dynamodb_table.log")
	g.SetLinks("aws_dynamodb_table.raw", "aws_glue_job.etl")
	g.SetLinks("aws_dynamodb_table.clean")
	g.SetLinks("aws_glue_job.etl", "aws_dynamodb_table.clean", "aws_sqs_queue.jobs")
	st := &enrich.State{Graph: g, Meta: &graph.Dict{}, BidirectionalEdges: graph.MutualPairs(g)}
	before := graph.PyRepr(st.Dict())

	got := describe(view(t, st, detail.Services))
	want := []string{
		"tv_aws_users.a -> aws_lambda_function.services",
		"tv_aws_users.b -> aws_lambda_function.services",
		"aws_lambda_function.services (Lambda ×2) -> aws_sqs_queue.jobs, aws_dynamodb_table.orders",
		"aws_sqs_queue.jobs -> aws_lambda_function.services",
		"aws_dynamodb_table.orders",
		"aws_group.data -> aws_dynamodb_table.in_data, aws_glue_job.etl",
		"aws_dynamodb_table.in_data (DynamoDB Table ×3) -> aws_glue_job.etl",
		"aws_glue_job.etl -> aws_dynamodb_table.in_data, aws_sqs_queue.jobs",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if graph.PyRepr(st.Dict()) != before {
		t.Error("the state was changed")
	}
	if view(t, st, detail.Full) != st {
		t.Error("the full view is not the state itself")
	}
}

// TestLevels compares the levels on real graphs of each cloud: standard is what
// --simplified does; services has each type once in a container, and as many
// resources.
func TestLevels(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"golden/aws/wordpress", "golden/aws/nested-modules", "golden/azure/azure-aks", "golden/gcp/gcp-three-tier-webapp",
		"gallery/aws-payments-processing", "gallery/azure-hub-spoke", "gallery/gcp-saas-multi-tenant",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := state(t, name)
			before := graph.PyRepr(st.Dict())
			env := environment(t, st)
			simplified := st.Clone()
			if err := shaping.Simplify(simplified, env); err != nil {
				t.Fatal(err)
			}
			standard := view(t, st, detail.Standard)
			if graph.PyRepr(standard.Dict()) != graph.PyRepr(simplified.Dict()) {
				t.Error("standard is not --simplified")
			}
			services := view(t, st, detail.Services)
			if graph.PyRepr(st.Dict()) != before {
				t.Error("the state was changed")
			}
			boxes, outer := env.Rules.Tables.GroupNodes, slices.Clone(env.Rules.Tables.OuterNodes)
			for _, l := range env.Rules.Tables.GroupLinks {
				outer = append(outer, l.ResourceType)
			}
			in := map[string]string{}
			for node, links := range services.Graph.All() {
				if slices.Contains(boxes, graph.TypeOf(node)) {
					for _, l := range links.All() {
						if slices.Contains(boxes, graph.TypeOf(l)) {
							t.Errorf("%s is inside %s", l, node)
						}
						in[l] = node
					}
				}
			}
			seen := map[[2]string]string{}
			for node := range services.Graph.All() {
				typ := graph.TypeOf(node)
				if slices.Contains(boxes, typ) || slices.Contains(outer, typ) {
					continue
				}
				key := [2]string{in[node], typ}
				if other := seen[key]; other != "" {
					t.Errorf("%s and %s are both in %q", node, other, in[node])
				}
				seen[key] = node
			}
			full, some, few := st.Graph.Len(), standard.Graph.Len(), services.Graph.Len()
			t.Logf("%d, %d and %d nodes", full, some, few)
			if some > full || few > some {
				t.Errorf("%d, %d and %d nodes", full, some, few)
			}
			// It can be drawn, and all arrows have both ends.
			r, err := engine.Render(t.Context(), services, engine.RenderOptions{Warn: func(m string) { t.Log(m) }})
			if err != nil {
				t.Fatal(err)
			}
			if len(r.Scene.Boxes) == 0 {
				t.Error("nothing is drawn")
			}
		})
	}
}
