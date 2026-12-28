// Package recorded checks the Azure and GCP handler functions, and the generic
// operations on Azure and GCP graphs, against recorded results of the Python
// ones. Only tests import it.
//
// A fixture file has one case a line, made by tools/fixtures/handlers-azure-gcp.
// A case has a kind (how the function is called), a name, its input, args or
// params, and one of
//
//   - output: the keys of the state that changed;
//   - value: what a function that is no step returned;
//   - error: the exception.
//
// "unordered" marks cases in which the reference's own order changes with
// Python's hash seed.
//
// Allowed imports from this module: enrich, enrich/steps/handlers, graph,
// rules/model.
package recorded

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// Function is a function that is no step; st is nil if the case has no input. It
// may use [handlers.Raise].
type Function func(st *enrich.State, args []graph.Value) graph.Value

// Suite is what to check.
type Suite struct {
	Provider string
	Registry handlers.Registry
	// Functions are the functions that are no steps, by their Python names.
	Functions map[string]Function
	Files     []string
}

// Run checks every case, and that there are cases for every function the
// provider has upstream, for every operation and for every one of Functions.
func (s Suite) Run(t *testing.T) {
	t.Helper()
	if err := s.Registry.Validate(s.Provider); err != nil {
		t.Fatal(err)
	}
	covered := map[string]int{}
	for _, file := range s.Files {
		cases := readCases(t, file)
		failed := 0
		for i, c := range cases {
			name, _ := c.GetStr("name")
			title, _ := c.GetStr("title")
			covered[name]++
			if problem := s.check(t, c); problem != "" {
				if failed++; failed <= 10 {
					t.Errorf("%s, case %d, %s %s:\n%s", file, i+1, name, title, problem)
				}
			}
		}
		t.Logf("%s: %d of %d cases agree", file, len(cases)-failed, len(cases))
	}
	env := s.env(t)
	names := append([]string{"handle_special_resources"}, env.Rules.HandlerFunctions...)
	for _, spec := range env.Common.Transformers {
		names = append(names, spec.Name)
	}
	for name := range s.Functions {
		names = append(names, name)
	}
	for _, name := range names {
		if covered[name] == 0 {
			t.Errorf("no case for %s", name)
		}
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

func (s Suite) env(t *testing.T) enrich.Env {
	t.Helper()
	detection := &graph.Dict{}
	detection.Set("primary_provider", graph.Str(s.Provider))
	env, err := enrich.NewEnv(&enrich.State{ProviderDetection: detection})
	if err != nil {
		t.Fatal(err)
	}
	// The handler table is replaced in some cases
	table := *env.Rules
	env.Rules = &table
	return env
}

// check runs one case and says what is different from the reference, if anything.
func (s Suite) check(t *testing.T, c *graph.Dict) (problem string) {
	t.Helper()
	wantError, raises := c.GetStr("error")
	defer func() {
		if p := recover(); p != nil {
			problem = fmt.Sprintf("panic: %v (reference error: %q)", p, wantError)
		}
	}()
	var st *enrich.State
	if input := c.GetDict("input"); input != nil {
		var err error
		if st, err = enrich.FromDict(input.DeepCopy()); err != nil {
			return err.Error()
		}
	}
	v, err := s.apply(t, c, st)
	switch {
	case err != nil && !raises:
		return "error: " + err.Error()
	case err == nil && raises:
		return "no error, but the reference raises " + wantError
	case raises:
		return ""
	}
	if want, ok := c.Lookup("value"); ok {
		if got, want := textOf(v, true), textOf(want, true); got != want {
			return "got " + got + "\nwant " + want
		}
		return ""
	}
	want := c.GetDict("input").DeepCopy()
	for key, v := range c.GetDict("output").All() {
		want.Set(key, v)
	}
	return compare(st.Dict(), want, c.Get("unordered") == nil)
}

func (s Suite) apply(t *testing.T, c *graph.Dict, st *enrich.State) (graph.Value, error) {
	t.Helper()
	env := s.env(t)
	kind, _ := c.GetStr("kind")
	name, _ := c.GetStr("name")
	_, dispatch, _ := handlers.NewSteps(s.Registry)
	switch kind {
	case "value":
		f := s.Functions[name]
		if f == nil {
			t.Fatalf("no function %s", name)
		}
		return call(f, st, c.GetList("args").Items)
	case "transform":
		return nil, handlers.ApplyTransformations(t.Context(), s.Registry,
			[]model.Transformation{{Operation: name, Params: params(t, c.GetDict("params"))}}, st, env)
	case "handlers":
		return nil, dispatch(t.Context(), st, env)
	case "step": // through the registry, as a handler entry would
		env.Rules.Handlers = []model.HandlerConfig{{Pattern: "", Description: "test", Function: name}}
		if st.NodeList.Len() == 0 {
			st.NodeList.Append("any.x")
			defer func() { st.NodeList.Remove("any.x") }()
		}
		return nil, dispatch(t.Context(), st, env)
	}
	t.Fatalf("no kind %s", kind)
	return nil, nil
}

func call(f Function, st *enrich.State, args []graph.Value) (v graph.Value, err error) {
	defer func() {
		switch p := recover().(type) {
		case nil:
		case *handlers.Fault:
			err = p
		default:
			panic(p)
		}
	}()
	return f(st, args), nil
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
			p.Value = model.Strings(Texts(v))
		default:
			t.Fatalf("parameter %s: %T", name, v)
		}
		out = append(out, p)
	}
	return out
}

// Texts returns the items of a list of texts.
func Texts(v graph.Value) []string {
	texts := []string{}
	for _, x := range v.(*graph.List).Items {
		texts = append(texts, string(x.(graph.Str)))
	}
	return texts
}

// compare returns the differences, key by key. Order counts in everything but
// sets, unless ordered is false.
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
		l := graph.NewList(slices.Clone(v.Items)...)
		slices.SortStableFunc(l.Items, func(a, b graph.Value) int {
			return strings.Compare(graph.PyRepr(a), graph.PyRepr(b))
		})
		return l
	default:
		return v
	}
}
