package pipeline_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// The default corrections were made and tested one at a time. This says what has
// to be true of a diagram with all of them on, in every golden case and in those
// that were captured again.
func TestDefaultInvariants(t *testing.T) {
	t.Parallel()
	for name, c := range cases(t) {
		for _, recaptured := range []bool{false, true} {
			if recaptured && !c.Stale() {
				continue
			}
			sub := name
			if recaptured {
				sub += " recaptured"
			}
			t.Run(sub, func(t *testing.T) {
				t.Parallel()
				run := func() paritytest.CorrectedRun {
					st, err := c.Input(recaptured)
					if err != nil {
						t.Fatal(err)
					}
					r, err := paritytest.RunCorrected(t.Context(), st, enrich.DefaultCorrections())
					if err != nil {
						t.Fatal(err)
					}
					return r
				}
				r := run()
				checkInvariants(t, r)
				for range 9 {
					if again := run(); string(again.Export) != string(r.Export) {
						t.Fatal("another run gives another graph")
					}
				}
			})
		}
	}
}

func checkInvariants(t *testing.T, r paritytest.CorrectedRun) {
	t.Helper()
	st := r.State
	env, err := paritytest.RecordedEnv(st)
	if err != nil {
		t.Fatal(err)
	}
	isBox := func(node string) bool { return slices.Contains(r.Boxes, graph.TypeOf(node)) }
	made := func(node string) bool { return graph.Truthy(st.NodeMeta(node).Get(enrich.InferredKey)) }
	exported := enrich.Exported(st)

	for what, g := range map[string]*graph.Graph{"diagram": st.Graph, "export": exported} {
		boxes := map[string][]string{}
		for node, links := range g.All() {
			if isBox(node) && links.Len() == 0 && !st.OriginalGraph.Has(node) {
				t.Errorf("%s: %s is a box with nothing in it, and not in the plan", what, node)
			}
			seen := map[string]bool{}
			for _, to := range links.All() {
				switch {
				case !g.Has(to):
					t.Errorf("%s: %s points at %s, which is no node", what, node, to)
				case to == node:
					t.Errorf("%s: %s points at itself", what, node)
				case seen[to]:
					t.Errorf("%s: %s has %s twice", what, node, to)
				case node < to && g.Get(to).Contains(node):
					t.Errorf("%s: an arrow both ways, %s and %s", what, node, to)
				}
				seen[to] = true
				if isBox(node) {
					boxes[to] = append(boxes[to], node)
				}
			}
		}
		for node, in := range boxes {
			if len(in) > 1 {
				t.Errorf("%s: %s is in %d boxes: %s", what, node, len(in), strings.Join(in, ", "))
			}
		}
	}

	drawn := drawnResources(st)
	for _, resource := range st.OriginalGraph.Keys() {
		if len(drawn[resource]) == 0 && !becomesLinks(resource) && !protectsNothing(st, resource) {
			t.Errorf("%s of the plan is not drawn", resource)
		}
	}
	planned := map[string]bool{}
	for _, nodes := range drawn {
		for _, node := range nodes {
			planned[node] = true
		}
	}
	for node := range st.Graph.All() {
		kind := graph.TypeOf(node)
		if a, err := graph.ParseAddress(node); err == nil && a.Copy > 0 {
			a.Copy = 0
			// The control plane of EKS is one thing and its interfaces in the subnets
			// another, which TerraVision draws as copies of it.
			if whole := a.String(); st.Graph.Has(whole) && kind != "aws_eks_cluster" && !isBox(node) {
				t.Errorf("both %s and its copy %s are drawn", whole, node)
			}
		}
		if family, ok := handlers.Family(env, node); ok && family == node && !planned[node] && !made(node) {
			t.Errorf("%s stands for all of its kind, besides nodes for each", node)
		}
		if made(node) && exported.Has(node) {
			t.Errorf("%s is made up, and in the export", node)
		}
		fromPlan := planned[node] || graph.Truthy(st.NodeMeta(node).Get("_data_source"))
		if !fromPlan && !made(node) && !isBox(node) && !strings.HasPrefix(graph.PublicName(kind+".x"), "tv_") && kind != "aws_eks_service" &&
			kind != "google_compute_instance" { // the machines of an instance group

			t.Errorf("%s is not in the plan and not marked as made up", node)
		}
	}
	checkDirections(t, r, drawn)
}

// drawnResources returns the nodes that stand for each resource of the plan: it,
// its copies, itself as a variant such as a Fargate service, or what it was
// merged into.
func drawnResources(st *enrich.State) map[string][]string {
	name := func(node string) string { // module and name, without the type
		a, err := graph.ParseAddress(node)
		if err != nil {
			return node
		}
		return a.ModulePath() + "|" + a.Name
	}
	family := func(node string) string { // aws_lb and aws_alb, aws_rds_cluster and aws_rds_mysql
		kind := strings.TrimPrefix(graph.PublicName(graph.TypeOf(node)+".x"), "tv_")
		for to, from := range map[string][]string{
			"balancer": {"aws_lb.", "aws_alb.", "aws_nlb.", "aws_gwlb."}, "database": {"aws_db_instance.", "aws_rds_", "google_sql_"},
			"service": {"aws_ecs_service.", "aws_fargate.", "aws_ec2ecs."}, "cluster": {"aws_eks_cluster"},
			"group": {"aws_security_group."},
		} {
			if slices.ContainsFunc(from, func(p string) bool { return strings.HasPrefix(kind, p) }) {
				return to
			}
		}
		return kind
	}
	drawn := map[string][]string{}
	for resource := range st.OriginalGraph.All() {
		wanted := []string{resource}
		if into, ok := st.ConsolidatedInto.GetStr(resource); ok {
			wanted = append(wanted, into)
		}
		for node := range st.Graph.All() {
			if slices.ContainsFunc(wanted, func(w string) bool {
				if family(node) != family(w) {
					return false
				}
				own, drawnAs := name(w), name(node)
				// The box of a security group ends in what is in it; a cluster in auto
				// mode has a number.
				return own == drawnAs && (family(w) != graph.TypeOf(w)+".x" || graph.WithoutOwnIndex(w) != graph.WithoutOwnIndex(node) ||
					sameInstance(w, node)) ||
					(family(w) == "group" || family(w) == "cluster") && strings.HasPrefix(drawnAs, own+"_")
			}) {
				drawn[resource] = append(drawn[resource], node)
			}
		}
	}
	return drawn
}

// sameInstance reports whether two nodes of one resource are the same instance,
// as far as both say which they are.
func sameInstance(a, b string) bool {
	x, errX := graph.ParseAddress(a)
	y, errY := graph.ParseAddress(b)
	return errX != nil || errY != nil || x.Key.Kind == graph.NoKey || y.Key.Kind == graph.NoKey || x.Key.String() == y.Key.String()
}

// becomesLinks reports whether a resource only joins others: the diagram has it
// as an arrow, or as a place in a box, and not as a node.
func becomesLinks(resource string) bool {
	switch kind := graph.TypeOf(resource); kind {
	case "aws_lambda_event_source_mapping", "azurerm_role_assignment", "random_string", "null_resource",
		"azurerm_lb_backend_address_pool", "azurerm_lb_probe", "azurerm_lb_rule":
		return true
	default:
		return strings.HasSuffix(kind, "_attachment") || strings.HasSuffix(kind, "_association")
	}
}

// protectsNothing reports whether a security group has no use that a diagram
// shows: nothing names it, or only an EKS cluster, whose control plane is in the
// account of AWS. Such a group would be an empty box.
func protectsNothing(st *enrich.State, group string) bool {
	g, err := graph.ParseAddress(group)
	if err != nil || g.Type != "aws_security_group" {
		return false
	}
	for node, refs := range st.References() {
		kind := graph.TypeOf(node)
		if kind == "aws_eks_cluster" || kind == "aws_security_group" || strings.HasPrefix(kind, "aws_security_group_rule") || strings.HasPrefix(kind, "aws_vpc_security_group_") {
			continue
		}
		if slices.ContainsFunc(refs, func(r enrich.TypedReference) bool {
			return r.Type == g.Type && r.Name == g.Name && (graph.Address{Module: r.Module}).ModulePath() == g.ModulePath()
		}) {
			return false
		}
	}
	return true
}

// checkDirections compares the arrows with the references in the code: what
// refers to something points at it. A load balancer points at what it sends
// requests to, and an automatic annotation has its own direction.
func checkDirections(t *testing.T, r paritytest.CorrectedRun, drawn map[string][]string) {
	t.Helper()
	st := r.State
	behind := map[string][]string{}
	for _, resource := range slices.Sorted(maps.Keys(drawn)) {
		for _, node := range drawn[resource] {
			behind[node] = append(behind[node], resource)
		}
	}
	refers := func(from, to string) bool {
		return slices.ContainsFunc(behind[from], func(a string) bool {
			return slices.ContainsFunc(st.References()[a], func(ref enrich.TypedReference) bool {
				return slices.ContainsFunc(behind[to], func(b string) bool {
					x, err := graph.ParseAddress(b)
					return err == nil && !ref.Data && x.Type == ref.Type && x.Name == ref.Name && x.ModulePath() == (graph.Address{Module: ref.Module}).ModulePath()
				})
			})
		})
	}
	env, err := paritytest.RecordedEnv(st)
	if err != nil {
		t.Fatal(err)
	}
	for from, links := range st.Graph.All() {
		balancer := slices.Contains([]string{"aws_alb", "aws_nlb", "aws_gwlb", "aws_lb", "azurerm_lb", "azurerm_application_gateway"}, graph.TypeOf(from))
		if slices.Contains(r.Boxes, graph.TypeOf(from)) || balancer {
			continue
		}
		for _, to := range links.All() {
			annotated := slices.ContainsFunc(env.Rules.Tables.AutoAnnotations, func(a model.AutoAnnotation) bool {
				return strings.HasPrefix(graph.NoModuleName(from), a.Prefix) || strings.HasPrefix(graph.NoModuleName(to), a.Prefix)
			})
			if !annotated && !slices.Contains(r.Boxes, graph.TypeOf(to)) && refers(to, from) && !refers(from, to) {
				t.Errorf("%s points at %s, but it is the other that refers to it", from, to)
			}
		}
	}
}
