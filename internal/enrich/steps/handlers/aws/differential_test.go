package awshandlers

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/annot"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// The files in testdata hold inputs and what the Python functions of the pinned
// reference made of them, one case a line:
//
//   - cases.jsonl.gz: cases written by hand, from the reference's tests and for
//     single branches;
//   - random.jsonl.gz: random graphs and attributes, for every function.
//
// A case has a kind (how the function is called), a name, its input or args and
// params, and one of
//
//   - output: the keys of the state that changed;
//   - value: what a function without a state returned;
//   - error: the exception.
//
// "unordered" marks cases in which the reference's own order changes with
// Python's hash seed; those in which more changes were left out. $GOCASSO_CASES
// names another file to check as well, for larger runs.

// ported lists the functions by how they are called, besides those that
// [Register] knows.
func ported() map[string]change {
	onGraph := func(f func(*graph.Graph)) change {
		return func(st *enrich.State, _ enrich.Env) { f(st.Graph) }
	}
	newGraph := func(f func(*graph.Graph) *graph.Graph) change {
		return func(st *enrich.State, _ enrich.Env) { st.Graph = f(st.Graph) }
	}
	return map[string]change{
		"place_regional_nat_gateways":       placeRegionalNATGateways,
		"link_lb_to_ecs_services":           linkLBToECSServices,
		"_dedupe_placeholder_nodes":         dedupePlaceholderNodes,
		"match_sg_to_subnets":               newGraph(matchSGToSubnets),
		"link_ec2_to_iam_roles":             newGraph(linkEC2ToIAMRoles),
		"link_sqs_queue_policy":             newGraph(func(g *graph.Graph) *graph.Graph { return linkSQSQueuePolicy(&enrich.State{Graph: g}) }),
		"_remove_consolidated_subnet_refs":  onGraph(func(g *graph.Graph) { removeConsolidatedSubnetRefs(&enrich.State{Graph: g}) }),
		"_fill_empty_groups_with_space":     onGraph(fillEmptyGroupsWithSpace),
		"_remove_redundant_blanks":          onGraph(removeRedundantBlanks),
		"_spread_copies_over_keyed_subnets": onGraph(func(g *graph.Graph) { spreadCopiesOverKeyedSubnets(&enrich.State{Graph: g}) }),
	}
}

func readCases(t *testing.T, name string) []*graph.Dict {
	t.Helper()
	data, err := os.ReadFile(name) //nolint:gosec // G304: a test's own file
	if err != nil {
		t.Fatal(err)
	}
	z, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	var cases []*graph.Dict
	lines := bufio.NewScanner(z)
	lines.Buffer(nil, 1<<26)
	for lines.Scan() {
		v, err := graph.DecodeDump(lines.Bytes())
		if err != nil {
			t.Fatalf("%s, line %d: %v", name, len(cases)+1, err)
		}
		cases = append(cases, v.(*graph.Dict))
	}
	if err := lines.Err(); err != nil {
		t.Fatal(err)
	}
	return cases
}

func TestDifferential(t *testing.T) {
	t.Parallel()
	files := []string{"testdata/cases.jsonl.gz", "testdata/random.jsonl.gz"}
	if extra := os.Getenv("GOCASSO_CASES"); extra != "" {
		files = append(files, extra)
	}
	reg := handlers.NewRegistry()
	Register(reg)
	covered := map[string]int{}
	for _, file := range files {
		cases := readCases(t, file)
		failed := 0
		for i, c := range cases {
			name, _ := c.GetStr("name")
			title, _ := c.GetStr("title")
			covered[name]++
			if problem := check(t, reg, c); problem != "" {
				if failed++; failed <= 10 {
					t.Errorf("%s, case %d, %s %s:\n%s", file, i+1, name, title, problem)
				}
			}
		}
		t.Logf("%s: %d of %d cases agree", file, len(cases)-failed, len(cases))
	}

	names := []string{"handle_special_resources"}
	for name := range ported() {
		names = append(names, name)
	}
	env := newEnv(t)
	names = append(names, env.Rules.HandlerFunctions...)
	for _, spec := range env.Common.Transformers {
		names = append(names, spec.Name)
	}
	for _, name := range names {
		if covered[name] == 0 {
			t.Errorf("no case for %s", name)
		}
	}
}

func newEnv(t *testing.T) enrich.Env {
	t.Helper()
	detection := &graph.Dict{}
	detection.Set("primary_provider", graph.Str(provider))
	env, err := enrich.NewEnv(&enrich.State{ProviderDetection: detection})
	if err != nil {
		t.Fatal(err)
	}
	return env
}

// check runs one case and says what is different from the reference, if
// anything.
func check(t *testing.T, reg handlers.Registry, c *graph.Dict) (problem string) {
	t.Helper()
	wantError, raises := c.GetStr("error")
	verdict := func(err error) string {
		switch {
		case err != nil && !raises:
			return "error: " + err.Error()
		case err == nil && raises:
			return "no error, but the reference raises " + wantError
		default:
			return ""
		}
	}
	defer func() {
		if p := recover(); p != nil {
			problem = fmt.Sprintf("panic: %v (reference error: %q)", p, wantError)
		}
	}()
	kind, _ := c.GetStr("kind")
	name, _ := c.GetStr("name")
	if kind == "value" {
		v, err := pureFunction(newEnv(t), name, c.GetList("args").Items)
		if err != nil || raises {
			return verdict(err)
		}
		if got, want := textOf(v, true), textOf(c.Get("value"), true); got != want {
			return "got " + got + "\nwant " + want
		}
		return ""
	}

	st, err := enrich.FromDict(c.GetDict("input").DeepCopy())
	if err != nil {
		return err.Error()
	}
	if err := apply(t, reg, kind, name, c, st); err != nil || raises {
		return verdict(err)
	}
	want := c.GetDict("input").DeepCopy()
	for key, v := range c.GetDict("output").All() {
		want.Set(key, v)
	}
	return compare(st.Dict(), want, c.Get("unordered") == nil)
}

func apply(t *testing.T, reg handlers.Registry, kind, name string, c *graph.Dict, st *enrich.State) error {
	t.Helper()
	env := newEnv(t)
	switch kind {
	case "transform":
		return handlers.ApplyTransformations(t.Context(), reg,
			[]model.Transformation{{Operation: name, Params: params(t, c.GetDict("params"))}}, st, env)
	case "handlers":
		_, step, _ := handlers.NewSteps(reg)
		return step(t.Context(), st, env)
	case "step": // through the registry, as a handler entry would
		env.Rules.Handlers = []model.HandlerConfig{{Pattern: "", Description: "test", Function: name}}
		if st.NodeList.Len() == 0 {
			st.NodeList.Append("aws_any.x")
			defer func() { st.NodeList.Remove("aws_any.x") }()
		}
		_, step, _ := handlers.NewSteps(reg)
		return step(t.Context(), st, env)
	default:
		f := ported()[name]
		if f == nil {
			t.Fatalf("no function %s", name)
		}
		return handlers.Guard(f.step())(t.Context(), st, env)
	}
}

func params(t *testing.T, d *graph.Dict) []model.Param {
	t.Helper()
	var out []model.Param
	for name, v := range d.All() {
		p := model.Param{Name: name}
		switch v := v.(type) {
		case nil:
			p.Value = model.Null{}
		case graph.Str:
			p.Value = model.String(v)
		case graph.Bool:
			p.Value = model.Bool(v)
		case graph.Int:
			p.Value = model.Int(v)
		case *graph.List:
			texts := model.Strings{}
			for _, x := range v.Items {
				texts = append(texts, string(x.(graph.Str)))
			}
			p.Value = texts
		default:
			t.Fatalf("parameter %s: %T", name, v)
		}
		out = append(out, p)
	}
	return out
}

// pureFunction calls one of the functions that take no state.
func pureFunction(env enrich.Env, name string, args []graph.Value) (v graph.Value, err error) {
	defer func() {
		switch p := recover().(type) {
		case nil:
		case *handlers.Fault:
			err = p
		default:
			panic(p)
		}
	}()
	text := func(i int) string { return string(args[i].(graph.Str)) }
	switch name {
	case "generate_az_node_name":
		return graph.Str(generateAZNodeName(text(0), args[1].(*graph.Dict))), nil
	case "is_eks_auto_mode":
		st := &enrich.State{Meta: &graph.Dict{}}
		st.Meta.Set("c", args[0])
		return graph.Bool(isEKSAutoMode(st, "c")), nil
	case "pretty_name":
		return graph.Str(cardLabel(nil, env, text(0))), nil
	case "host":
		return hostOf(args[0])
	case "check_variant":
		if kind, ok := handlers.CheckVariant(env, text(0), args[1].(*graph.Dict)); ok {
			return graph.Str(kind), nil
		}
		return graph.Bool(false), nil
	case "subnet_ids":
		return graph.NewStrList(subnetIDs(env, args[0].(*graph.Dict))...), nil
	case "subnets_named_by":
		var subnets []string
		for _, s := range args[0].(*graph.List).Items {
			subnets = append(subnets, string(s.(graph.Str)))
		}
		return graph.NewStrList(subnetsNamedBy(subnets, args[1].(*graph.List).Items)...), nil
	}
	return nil, errors.New("no pure function " + name)
}

func hostOf(v graph.Value) (graph.Value, error) {
	host, err := annot.OutsideHost(v)
	if host == "" {
		return nil, err
	}
	return graph.Str(host), err
}

// compare returns the first few differences, key by key. Order counts in
// everything but sets, unless ordered is false.
func compare(got, want *graph.Dict, ordered bool) string {
	var b strings.Builder
	for _, key := range slices.Compact(slices.Sorted(slices.Values(append(got.Keys(), want.Keys()...)))) {
		g, okG := got.Lookup(key)
		w, okW := want.Lookup(key)
		if okG != okW {
			fmt.Fprintf(&b, "%s: present %v, want %v\n", key, okG, okW)
			continue
		}
		if textOf(g, ordered) == textOf(w, ordered) {
			continue
		}
		fmt.Fprintf(&b, "%s differs\n", key)
		gd, _ := g.(*graph.Dict)
		wd, _ := w.(*graph.Dict)
		if gd == nil || wd == nil {
			fmt.Fprintf(&b, "  got  %s\n  want %s\n", textOf(g, ordered), textOf(w, ordered))
			continue
		}
		if ordered && !slices.Equal(gd.Keys(), wd.Keys()) {
			fmt.Fprintf(&b, "  keys got  %q\n  keys want %q\n", gd.Keys(), wd.Keys())
		}
		for node := range wd.All() {
			if x, y := textOf(gd.Get(node), ordered), textOf(wd.Get(node), ordered); x != y {
				fmt.Fprintf(&b, "  %s\n    got  %s\n    want %s\n", node, x, y)
			}
		}
	}
	return b.String()
}

func textOf(v graph.Value, ordered bool) string {
	if !ordered {
		v = sortLists(v)
	}
	return string(graph.EncodeJSON(v, graph.JSONFormat{Compact: true, SortKeys: !ordered}))
}

func sortLists(v graph.Value) graph.Value {
	switch v := v.(type) {
	case *graph.Dict:
		d := &graph.Dict{}
		for k, x := range v.All() {
			d.Set(k, sortLists(x))
		}
		return d
	case *graph.List:
		l := graph.NewList(v.Items...)
		l.Items = slices.Clone(l.Items)
		slices.SortStableFunc(l.Items, func(a, b graph.Value) int {
			return strings.Compare(graph.PyRepr(a), graph.PyRepr(b))
		})
		return l
	default:
		return v
	}
}
