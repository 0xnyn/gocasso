package interp

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// The files in testdata hold calls of the reference's functions and what came
// of them. scenarios.json has those of its own tests (interpreter_unit_test.py,
// interpreter_perf_unit_test.py, test_module_output_resolution.py,
// test_module_calls_metadata.py), under the names they have there, and one for
// each thing the audit found (appendix A, sections 3.4 to 3.7).
// random.json.gz has calls with random input made to provoke odd cases.

func TestScenarios(t *testing.T) {
	data, err := os.ReadFile("testdata/scenarios.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := graph.DecodeJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range v.(*graph.List).Items {
		call := c.(*graph.Dict)
		name, _ := call.GetStr("name")
		t.Run(name, func(t *testing.T) { checkCall(t, call) })
	}
}

func TestRandomCalls(t *testing.T) {
	file, err := os.Open("testdata/random.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	unzipped, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(unzipped)
	if err != nil {
		t.Fatal(err)
	}
	for line := range bytes.Lines(data) {
		v, err := graph.DecodeJSON(line)
		if err != nil {
			t.Fatal(err)
		}
		call := v.(*graph.Dict)
		name, _ := call.GetStr("name")
		t.Run(name, func(t *testing.T) { checkCall(t, call) })
	}
}

func checkCall(t *testing.T, call *graph.Dict) {
	var environ []string
	for name, value := range call.GetDict("env").All() {
		environ = append(environ, name+"="+graph.PyStr(value))
	}
	fn, _ := call.GetStr("fn")
	args := call.GetList("args").Items
	before := graph.PyRepr(call.GetList("args"))
	st, original := &enrich.State{Extras: &graph.Dict{}}, &graph.Dict{}
	if takesState(fn) {
		var err error
		original = args[0].(*graph.Dict).DeepCopy()
		if st, err = enrich.FromDict(args[0].(*graph.Dict)); err != nil {
			t.Fatal(err)
		}
		args = args[1:]
	}
	warnings := []string{}
	env := enrich.Env{
		Options:  enrich.Options{TFVars: enrich.TFVarsFrom(environ)},
		Warnings: func(w enrich.Warning) { warnings = append(warnings, w.Message) },
	}
	got, err := run(t.Context(), fn, st, env, args)

	fail := func(format string, a ...any) {
		t.Helper()
		t.Errorf("%s(%.3000s)\n%s", fn, before, fmt.Sprintf(format, a...))
	}
	var raised *PythonError
	var exit *ExitError
	switch {
	case errors.As(err, &raised):
		if want, _ := call.GetStr("raises"); want != raised.Type {
			fail("got error %v, want %q", err, want)
		}
	case errors.As(err, &exit):
		if want, _ := call.GetStr("exit"); want != exit.Message {
			fail("got exit %q, want %q", exit.Message, want)
		}
	case err != nil:
		fail("got error %v", err)
	case !call.Has("result"):
		fail("got %s, want %s %s", graph.PyRepr(got), graph.PyRepr(call.Get("raises")), graph.PyRepr(call.Get("exit")))
	default:
		if want := call.Get("result"); graph.PyRepr(got) != graph.PyRepr(want) {
			fail("got  %s\nwant %s", graph.PyRepr(got), graph.PyRepr(want))
		}
		// Orders included, and the keys that the reference leaves alone too.
		want := original
		for key, v := range call.GetDict("after").All() {
			want.Set(key, v)
		}
		for key, v := range st.Dict().All() {
			if w, ok := want.Pop(key); !ok || graph.PyRepr(v) != graph.PyRepr(w) {
				fail("%s: got  %s\nwant %s", key, graph.PyRepr(v), graph.PyRepr(w))
			}
		}
		if want.Len() > 0 {
			fail("keys missing: %q", want.Keys())
		}
	}
	var want []string
	for _, w := range call.GetList("warnings").Items {
		want = append(want, graph.PyStr(w))
	}
	if !slices.Equal(warnings, want) {
		fail("got warnings  %q\nwant warnings %q", warnings, want)
	}
}

// takesState reports whether the first argument of a function is tfdata.
func takesState(fn string) bool {
	switch fn {
	case "replace_data_values", "replace_variables", "without_module_keys", "without_own_index",
		"parse_resource_node", "module_calls_for_file", "plan_address", "plan_value",
		"is_hcl_function_suffix", "normpath", "parent", "lower", "message_path":
		return false
	}
	return true
}

// run calls the port of one of the reference's functions.
func run(
	ctx context.Context, fn string, st *enrich.State, env enrich.Env, args []graph.Value,
) (graph.Value, error) {
	r := newResolver(st, env)
	str := func(i int) string { return string(args[i].(graph.Str)) }
	strs := func(i int) []string {
		var list []string
		for _, v := range args[i].(*graph.List).Items {
			list = append(list, string(v.(graph.Str)))
		}
		return list
	}
	flag := func(i int) bool { return bool(args[i].(graph.Bool)) }
	text := func(s string, err error) (graph.Value, error) { return graph.Str(s), err }
	found := func(s string, ok bool, err error) (graph.Value, error) {
		if !ok {
			return nil, err
		}
		return graph.Str(s), err
	}
	switch fn {
	case "prefix_module_names":
		return nil, PrefixModuleNames(ctx, st, env)
	case "both":
		if err := PrefixModuleNames(ctx, st, env); err != nil {
			return nil, err
		}
		return nil, NewResolveAllVariables(true)(ctx, st, env)
	case "resolve_all_variables":
		env.Options.Debug = flag(0)
		return nil, NewResolveAllVariables(flag(1))(ctx, st, env)
	case "get_variable_values":
		return nil, loadVariables(st, flag(0))
	case "extract_locals":
		return nil, extractLocals(st)
	case "merge_metadata":
		return nil, r.mergeMetadata()
	case "handle_metadata_vars":
		return nil, r.resolveMetadata(ctx)
	case "inject_module_variables":
		return nil, r.injectModuleVariables()
	case "find_replace_values":
		return text(r.resolve(str(0), str(1), 0))
	case "replace_data_values":
		return replaceData(strs(0), str(1)), nil
	case "replace_local_values":
		return r.replaceLocals(strs(0), args[1], str(2))
	case "replace_module_vars":
		return r.replaceModuleOutputs(strs(0), args[1], str(2), 0)
	case "replace_var_values":
		return r.replaceVars(strs(0), strs(1), args[2], str(3))
	case "handle_module_vars":
		return text(handleModuleVars(str(0), st))
	case "replace_variables":
		return replaceVariables(args[0], args[1], args[2], env.Options.TFVars)
	case "handle_implied_resources":
		meta := &graph.Dict{}
		return meta, addImpliedResources(st, meta, args[0], str(1), str(2))
	case "handle_numbered_nodes":
		meta := args[1].(*graph.Dict)
		copyToInstances(st, meta, str(0))
		return meta, nil
	case "without_module_keys":
		return graph.Str(withoutModuleKeys(str(0))), nil
	case "without_own_index":
		return graph.Str(graph.WithoutOwnIndex(str(0))), nil
	case "parse_resource_node":
		return graph.NewStrList(parseResourceNode(str(0))), nil
	case "module_calls_for_file":
		return graph.NewStrList(moduleCallsForFile(str(0), args[1].(*graph.Dict))...), nil
	case "plan_address":
		return found(NewPlanResolver(args[1].(*graph.Dict)).Address(str(0)))
	case "plan_value":
		return found(NewPlanResolver(args[1].(*graph.Dict)).Value(str(0)))
	case "is_hcl_function_suffix":
		return graph.Bool(IsHCLFunctionSuffix(str(0))), nil
	case "normpath":
		return graph.Str(graph.NormPath(str(0))), nil
	case "parent":
		return graph.Str(parentDir(str(0))), nil
	case "lower":
		return graph.Str(lower(str(0))), nil
	case "message_path":
		return graph.Str(baseName(dirName(str(0))) + "/" + baseName(str(0))), nil
	}
	return nil, fmt.Errorf("unknown function %q", fn)
}
