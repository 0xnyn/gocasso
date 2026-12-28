package stack

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/dot"
	"github.com/0xnyn/gocasso/internal/ingest/plan"
	"github.com/0xnyn/gocasso/internal/ingest/source"
	"github.com/0xnyn/gocasso/internal/rules"
)

func goldenUnit(t *testing.T, c *paritytest.Case, id UnitID) *Unit {
	t.Helper()
	d, err := c.Dump()
	if err != nil {
		t.Fatal(err)
	}
	path := ""
	switch v := d.Get("codepath").(type) {
	case graph.Str:
		path = string(v)
	case *graph.List:
		if len(v.Items) > 0 {
			path = graph.PyStr(v.Items[0])
		}
	}
	return &Unit{ID: id, Plan: d.GetDict("plandata"), Graph: d.GetDict("tfgraph"), Source: d, CodePath: path}
}

func golden(t *testing.T) []*paritytest.Case {
	t.Helper()
	cases, err := paritytest.Cases()
	if err != nil {
		t.Fatal(err)
	}
	return cases
}

// resourceEdges returns the edges of a graph as dot.Read returns it, between
// blocks.
func resourceEdges(g *graph.Dict) map[[2]string]bool {
	names := map[graph.Value]string{}
	for _, o := range dicts(g.GetList("objects")) {
		name, _ := o.GetStr("name")
		name = strings.TrimSuffix(strings.TrimPrefix(name, "[root] "), " (expand)")
		names[o.Get("_gvid")] = name
	}
	next := map[string][]string{}
	for _, e := range dicts(g.GetList("edges")) {
		from, to := names[e.Get("tail")], names[e.Get("head")]
		next[from] = append(next[from], to)
	}
	out := map[[2]string]bool{}
	for from := range next {
		if !isBlock(from) {
			continue
		}
		seen, todo := map[string]bool{}, slices.Clone(next[from])
		for len(todo) > 0 {
			at := todo[0]
			todo = todo[1:]
			if seen[at] {
				continue
			}
			seen[at] = true
			if isBlock(at) {
				out[[2]string{from, at}] = true
			} else {
				todo = append(todo, next[at]...)
			}
		}
	}
	return out
}

// isBlock reports whether a node of a graph is a resource or data source, and
// not a variable, output, provider or module.
func isBlock(node string) bool {
	a, err := graph.ParseAddress(node)
	return err == nil && !slices.Contains([]string{"var", "local", "output", "provider", "module"}, a.Type) &&
		!strings.HasSuffix(node, "(close)")
}

func reaches(edges map[[2]string]bool, from, to string) bool {
	seen, todo := map[string]bool{}, []string{from}
	for len(todo) > 0 {
		at := todo[0]
		todo = todo[1:]
		for e := range edges {
			if e[0] == at && !seen[e[1]] {
				if e[1] == to {
					return true
				}
				seen[e[1]] = true
				todo = append(todo, e[1])
			}
		}
	}
	return false
}

// TestGraphFromPlan compares the graph that is made from the references in a plan
// with the one that Terraform printed, for all golden cases. No edge may be
// there that Terraform's graph does not imply. Edges may be missing where the
// source is not published or the plan leaves something out.
func TestGraphFromPlan(t *testing.T) {
	missing := map[bool]map[string]int{true: {}, false: {}}
	total := 0
	for _, c := range golden(t) {
		u := goldenUnit(t, c, "u")
		want := resourceEdges(u.Graph)
		total += len(want)
		for _, withSource := range []bool{true, false} {
			src := u.Source
			if !withSource {
				src = nil
			}
			g, err := GraphFromPlan(u.Plan, src, u.CodePath)
			if err != nil {
				t.Fatalf("%s: %v", c.Name, err)
			}
			got := resourceEdges(g)
			for e := range got {
				if !want[e] && !reaches(want, e[0], e[1]) {
					t.Errorf("%s, source %v: %s -> %s is not in Terraform's graph", c.Name, withSource, e[0], e[1])
				}
			}
			for e := range want {
				if !got[e] && !reaches(got, e[0], e[1]) {
					missing[withSource][c.Name]++
				}
			}
		}
	}
	t.Logf("%d edges; missing without source %v, with source %v", total, missing[false], missing[true])
	// The source of nested-modules is not public, and the recorded code of a module
	// that static-website calls is of another version than the plan. Without source
	// these are the five cases of project/spikes/S3-plan-edges.md.
	if got := slices.Sorted(maps.Keys(missing[true])); !slices.Equal(got, []string{"aws/nested-modules", "aws/static-website"}) {
		t.Errorf("edges missing with the source in %v", got)
	}
	if got := slices.Sorted(maps.Keys(missing[false])); !slices.Equal(got, []string{
		"aws/module-sources", "aws/nested-modules", "aws/static-website", "aws/wordpress", "gcp/gcp-us10-lb-http",
	}) {
		t.Errorf("edges missing without the source in %v", got)
	}
}

// TestHopsAgainstTerraform checks hops one and three against the full graph of
// both engines, where variables and outputs are nodes: which resources lead to a
// variable of the root module, and to which ones an output leads.
func TestHopsAgainstTerraform(t *testing.T) {
	const recorded = "../../testdata/terraform"
	const units = "../../testdata/stack/terragrunt"
	checked := 0
	for unit, code := range map[string]string{"network": "network", "data-stores": "data", "app": "app", "frontend": "frontend"} {
		dir := filepath.Join(units, "plans", unit)
		checked += checkHops(t, unit, filepath.Join(dir, "tfplan.json"), filepath.Join(dir, "full.dot"), filepath.Join(units, "modules", code))
	}
	for _, name := range []string{"basic", "modules", "backend", "cloud", "variables", "writes"} {
		for _, engine := range []string{"terraform", "tofu"} {
			folder := filepath.Join(recorded, name, "recorded")
			code := map[string]string{"modules": "modules/envs/prod/app", "writes": "writes/root"}[name]
			if code == "" {
				code = name
			}
			checked += checkHops(t, name+"/"+engine, filepath.Join(folder, engine+"-plan.json"),
				filepath.Join(folder, engine+"-full.dot"), filepath.Join(recorded, code))
		}
	}
	if checked < 20 {
		t.Errorf("only %d variables and outputs", checked)
	}
	t.Logf("%d variables and outputs", checked)
}

func checkHops(t *testing.T, name, planFile, graphFile, code string) int {
	t.Helper()
	p, err := plan.LoadFile(planFile, "terraform", nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(graphFile) //nolint:gosec // a fixture
	if err != nil {
		t.Fatal(err)
	}
	full, err := dot.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := filepath.Abs(code)
	if err != nil {
		t.Fatal(err)
	}
	found, err := source.Read(t.Context(), []string{dir}, source.Options{WorkDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	return compareHops(t, name, newConfiguration(p, found.TFData, dir), full)
}

func compareHops(t *testing.T, name string, c *configuration, full *dot.Graph) int {
	t.Helper()
	next := map[string][]string{}
	plain := func(s string) string {
		s, _, _ = strings.Cut(strings.TrimPrefix(s, "[root] "), " (")
		return s
	}
	for _, e := range full.Edges() {
		next[plain(e.Tail.Name)] = append(next[plain(e.Tail.Name)], plain(e.Head.Name))
	}
	// lead follows the graph to managed resources and root variables. It goes
	// through data sources, as the package does.
	lead := func(from string) []string {
		var out []string
		seen, todo := map[string]bool{}, slices.Clone(next[from])
		for len(todo) > 0 {
			at := todo[0]
			todo = todo[1:]
			if seen[at] {
				continue
			}
			seen[at] = true
			if c.resources[at] || strings.HasPrefix(at, "var.") {
				out = append(out, at)
				continue
			}
			todo = append(todo, next[at]...)
		}
		slices.Sort(out)
		return out
	}
	texts := func(targets []target) []string {
		var out []string
		for _, t := range targets {
			switch t.kind {
			case toResource:
				out = append(out, t.address)
			case toInput:
				out = append(out, "var."+t.input.Variable)
			case toData:
			}
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	n := 0
	for output := range c.root.conf.GetDict("outputs").All() {
		n++
		targets, _ := c.output(output, nil)
		want := lead("output." + output)
		// The graph leaves out an edge that a longer path implies.
		got := slices.DeleteFunc(texts(targets), func(r string) bool {
			return !slices.Contains(want, r) && slices.ContainsFunc(want, func(w string) bool { return slices.Contains(lead(w), r) })
		})
		if !slices.Equal(got, want) {
			t.Errorf("%s: output %s leads to %v, in Terraform's graph to %v", name, output, got, want)
		}
	}
	users, all := map[string][]string{}, c.uses()
	for _, u := range all {
		if u.target.kind == toInput {
			users[u.target.input.Variable] = append(users[u.target.input.Variable], u.resource)
		}
	}
	for variable := range c.root.conf.GetDict("variables").All() {
		n++
		got := users[variable]
		slices.Sort(got)
		got = slices.Compact(got)
		var want []string
		for r := range c.resources {
			if slices.Contains(lead(r), "var."+variable) {
				want = append(want, r)
			}
		}
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s: var.%s is used by %v, in Terraform's graph by %v", name, variable, got, want)
		}
	}
	return n
}

// The routes of the subnets of a unit are known in the whole stack too (KW-214),
// under the names that it has there. With route tables in two units nobody knows:
// one can be about the subnets of the other.
func TestRoutesOfAStack(t *testing.T) {
	cases := map[string]*paritytest.Case{}
	for _, c := range golden(t) {
		cases[c.Name] = c
	}
	steps := enrich.DefaultOptions(rules.Common())
	steps.Replay = true
	steps.Corrections = enrich.DefaultCorrections()
	routes := func(all bool, names ...string) (*Result, map[string]enrich.SubnetRoutes) {
		t.Helper()
		var units []*Unit
		for i, name := range names {
			units = append(units, goldenUnit(t, cases[name], UnitID(fmt.Sprintf("u%d", i))))
		}
		r, err := Compile(t.Context(), &Stack{Units: units}, CompileOptions{Steps: steps, scopeAll: all})
		if err != nil {
			t.Fatal(err)
		}
		return r, r.State.SubnetRoutes()
	}
	r, found := routes(true, "aws/bastion", "aws/static-website")
	const network = "module.private-vpc."
	in := func(name string) string { return r.Scopes["u0"] + "." + network + name }
	got, ok := found[in("aws_subnet.private_subnets[0]")]
	want := enrich.SubnetRoutes{
		Table: in("aws_route_table.vpc_private_rt"), Association: in("aws_route_table_association.private[0]~1"),
		Gateways: []enrich.NATRoute{{Gateway: in("aws_nat_gateway.nat_gw"), Route: in("aws_route.private_nat_gateway")}},
	}
	if !ok || got.Table != want.Table || got.Association != want.Association || !slices.Equal(got.Gateways, want.Gateways) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if _, found := routes(false, "aws/bastion", "aws/eks-basic"); len(found) > 0 {
		t.Errorf("tables in two units: %v", found)
	}
}

// TestUnrelatedUnits merges pairs of golden cases that have nothing to do with
// each other. Links between the two may only go to nodes that enrichment makes
// one of for the whole diagram. It also shows why only units with clashing
// addresses get a scope: with one for each, fewer pairs give what the two give
// alone.
func TestUnrelatedUnits(t *testing.T) {
	steps := enrich.DefaultOptions(rules.Common())
	steps.Replay = true // the recorded variable files have no values
	steps.Corrections = enrich.DefaultCorrections()
	compile := func(o CompileOptions, u ...*Unit) *Result {
		t.Helper()
		o.Steps = steps
		r, err := Compile(t.Context(), &Stack{Units: u}, o)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	links := func(r *Result) []string {
		plain := func(s string) string {
			for _, scope := range r.Scopes {
				s = strings.TrimPrefix(s, scope+".")
			}
			return s
		}
		var out []string
		for node, l := range r.State.Graph.All() {
			out = append(out, plain(node))
			for _, x := range l.All() {
				out = append(out, plain(node)+" -> "+plain(x))
			}
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	equal := map[bool]int{}
	cases := golden(t)
	pairs := 0
	for i, a := range cases {
		b := cases[(i+1)%len(cases)]
		if a.Provider != b.Provider {
			continue
		}
		pairs++
		alone := append(links(compile(CompileOptions{}, goldenUnit(t, a, "a"))), links(compile(CompileOptions{}, goldenUnit(t, b, "b")))...)
		slices.Sort(alone)
		alone = slices.Compact(alone)
		for _, all := range []bool{true, false} {
			r := compile(CompileOptions{scopeAll: all}, goldenUnit(t, a, "a"), goldenUnit(t, b, "b"))
			if slices.Equal(links(r), alone) {
				equal[all]++
			}
			if all {
				continue
			}
			for node, l := range r.State.Graph.All() {
				for _, x := range l.All() {
					from, to := r.UnitsOf(node), r.UnitsOf(x)
					if len(from) == 1 && len(to) == 1 && from[0] != to[0] && !merged(r, node) && !merged(r, x) {
						t.Errorf("%s and %s: %s -> %s", a.Name, b.Name, node, x)
					}
				}
			}
		}
	}
	t.Logf("%d pairs; as alone with a scope for all units: %d, for clashes only: %d", pairs, equal[true], equal[false])
	if equal[false] < equal[true] {
		t.Error("a scope for all units does better")
	}
}

func merged(r *Result, node string) bool {
	node, _, _ = strings.Cut(node, "~")
	for _, into := range r.State.ConsolidatedInto.All() {
		if into == graph.Str(node) {
			return true
		}
	}
	return false
}
