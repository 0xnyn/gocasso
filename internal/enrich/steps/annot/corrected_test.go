package annot

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

func correctedState(t *testing.T, set enrich.Corrections) (*enrich.State, enrich.Env) {
	t.Helper()
	detection := &graph.Dict{}
	detection.Set("primary_provider", graph.Str("aws"))
	st := &enrich.State{Graph: graph.NewGraph(), Meta: &graph.Dict{}, NodeList: graph.NewNames(), ProviderDetection: detection, Extras: &graph.Dict{}}
	env, err := enrich.NewEnv(st)
	if err != nil {
		t.Fatal(err)
	}
	env.Options.Corrections = set
	st.UseCorrections(set)
	return st, env
}

// KW-155: a runtime may call one that comes later in the file.
func TestRuntimesInAnyOrder(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "agentcore.json")
	const project = `{"name": "p", "runtimes": [
		{"name": "first", "connections": [{"to": {"type": "runtime", "arn": "arn:aws:bedrock-agentcore:us-east-1:111111111111:runtime/second"}}]},
		{"name": "second"}]}`
	if err := os.WriteFile(file, []byte(project), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, set := range []enrich.Corrections{enrich.CompatCorrections(), enrich.CompatCorrections().With(enrich.KW155)} {
		st, env := correctedState(t, set)
		env.Options.Agentcore = file
		if err := InjectAgentcoreProject(t.Context(), st, env); err != nil {
			t.Fatal(err)
		}
		const first, second = "aws_bedrockagentcore_agent_runtime.first", "aws_bedrockagentcore_agent_runtime.second"
		if !st.Graph.Has(first) || !st.Graph.Has(second) {
			t.Fatalf("nodes %v", st.Graph.Keys())
		}
		linked := st.Graph.Get(first).Contains(second) || st.Graph.Get(second).Contains(first)
		if linked != set.Has(enrich.KW155) || len(st.CorrectionReport().Changed) != set.Len() {
			t.Errorf("%v: linked %t, changed %v", set.IDs(), linked, st.CorrectionReport().Changed)
		}
	}
}

// KW-148: the annotations add labels to those there are.
func TestLabelsAreAdded(t *testing.T) {
	t.Parallel()
	for want, set := range map[string]enrich.Corrections{
		"[{'aws_b.b': 'new'}, 'aws_c.c']":           enrich.CompatCorrections(),
		"[{'aws_d.d': 'kept'}, {'aws_b.b': 'new'}]": enrich.CompatCorrections().With(enrich.KW148),
	} {
		st, _ := correctedState(t, set)
		st.Graph.SetLinks("aws_a.a")
		st.Meta.Set("aws_a.a", must(t, `{"edge_labels": [{"aws_b.b": "old"}, {"aws_d.d": "kept"}]}`))
		modifyMetadata(st, must(t, `{"connect": {"aws_a.a": [{"aws_b.b": "new"}, "aws_c.c"]}}`), nil)
		if got := graph.PyRepr(st.NodeMeta("aws_a.a").Get("edge_labels")); got != want {
			t.Errorf("%v: %s, want %s", set.IDs(), got, want)
		}
		if len(st.CorrectionReport().Changed) != set.Len() {
			t.Errorf("changed %v", st.CorrectionReport().Changed)
		}
	}
}

func must(t *testing.T, text string) *graph.Dict {
	t.Helper()
	v, err := graph.DecodeJSON([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return v.(*graph.Dict)
}

// KW-148: the labels of x[0] are not for the x of another instance of a module.
func TestLabelsStayInTheModule(t *testing.T) {
	t.Parallel()
	const label = `[{"aws_b.b": "calls"}]`
	for _, set := range []enrich.Corrections{enrich.CompatCorrections(), enrich.CompatCorrections().With(enrich.KW148)} {
		st, _ := correctedState(t, set)
		for _, node := range []string{`module.m[0].aws_a.a[0]~1`, `module.m[0].aws_a.a[1]~2`, `module.m[1].aws_a.a[0]~1`} {
			st.Graph.SetLinks(node, "aws_b.b")
			st.Meta.Set(node, &graph.Dict{})
		}
		st.Meta.Set(`module.m[0].aws_a.a[0]~1`, must(t, `{"edge_labels": `+label+`}`))
		fanOutEdgeLabels(st)
		if !st.NodeMeta(`module.m[0].aws_a.a[1]~2`).Has("edge_labels") {
			t.Error("the other copy has no label")
		}
		if st.NodeMeta(`module.m[1].aws_a.a[0]~1`).Has("edge_labels") == set.Has(enrich.KW148) {
			t.Errorf("%v: label in the other module instance %t", set.IDs(), !set.Has(enrich.KW148))
		}
	}
}

// KW-152: the first copy that there is is the one with the lowest number.
func TestFirstCopyByNumber(t *testing.T) {
	t.Parallel()
	for want, set := range map[string]enrich.Corrections{
		"aws_a.a~10": enrich.CompatCorrections(), "aws_a.a~2": enrich.CompatCorrections().With(enrich.KW152),
	} {
		st, env := correctedState(t, set)
		st.Graph.SetLinks("aws_a.a~10")
		st.Graph.SetLinks("aws_a.a~2")
		out, err := ResolveAnnotationNames(must(t, `{"flows": {"f": {"steps": [{"resource": "aws_a.a"}]}}}`), st, env.Rules)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := out.GetDict("flows").GetDict("f").GetList("steps").Items[0].(*graph.Dict).GetStr("resource"); got != want || len(st.CorrectionReport().Changed) != set.Len() {
			t.Errorf("%v: %s, want %s", set.IDs(), got, want)
		}
	}
}

// KW-154: nothing is said about a label that nobody gave.
func TestNoWarningWithoutALabel(t *testing.T) {
	t.Parallel()
	for want, set := range map[int]enrich.Corrections{2: enrich.CompatCorrections(), 1: enrich.CompatCorrections().With(enrich.KW154)} {
		st, _ := correctedState(t, set)
		st.Graph.SetLinks("aws_a.a")
		st.Graph.SetLinks("aws_b.b")
		warnings, err := ApplyEdgeLabels(st, must(t, `{"aws_a.a": ["aws_b.b"], "aws_b.b": [{"aws_a.a": "calls"}]}`))
		if err != nil || len(warnings) != want || len(st.CorrectionReport().Changed) != set.Len() {
			t.Errorf("%v: %q, %v", set.IDs(), warnings, err)
		}
	}
}

// KW-155: an ARN says which service it is of.
func TestARNNamesTheService(t *testing.T) {
	t.Parallel()
	const role, table = "aws_iam_role.r", "aws_dynamodb_table.t"
	for _, set := range []enrich.Corrections{enrich.CompatCorrections(), enrich.CompatCorrections().With(enrich.KW155)} {
		st, _ := correctedState(t, set)
		in := &injector{st: st, names: map[string][]string{"orders": {table, role}}}
		want := []string{table, role}
		if set.Has(enrich.KW155) {
			want = []string{role}
		}
		if got := in.planNodes(graph.Str("arn:aws:iam::111111111111:role/orders")); !slices.Equal(got, want) {
			t.Errorf("%v: %v, want %v", set.IDs(), got, want)
		}
		if got := in.planNodes(graph.Str("orders")); len(got) != 2 {
			t.Errorf("a bare name: %v", got)
		}
	}
}

// KW-153: when files are joined, only the names of nodes are renamed.
func TestMergeKeepsTexts(t *testing.T) {
	t.Parallel()
	const users = "tv_aws_fargate.jobs"
	internal := graph.InternalName(users)
	if internal == users {
		t.Fatal("the type has one name only")
	}
	first := must(t, `{"title": "`+users+`", "add": {"`+users+`": {"label": "`+users+`"}},
		"connect": {"`+users+`": [{"aws_a.a": "`+users+`"}, "`+users+`"]}, "remove": ["`+users+`"],
		"update": {"aws_a.a": {"label": "`+users+`", "edge_labels": [{"`+users+`": "`+users+`"}]}}}`)
	second := must(t, `{"disconnect": {"`+users+`": ["`+users+`"]},
		"flows": {"f": {"description": "`+users+`", "steps": [{"resource": "`+users+` -> aws_a.a", "detail": "`+users+`"}]}}}`)
	got, err := MergeExact(nil, first, second, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := must(t, `{"title": "`+users+`", "add": {"`+internal+`": {"label": "`+users+`"}},
		"connect": {"`+internal+`": [{"aws_a.a": "`+users+`"}, "`+internal+`"]}, "disconnect": {"`+internal+`": ["`+internal+`"]},
		"remove": ["`+internal+`"],
		"update": {"aws_a.a": {"label": "`+users+`", "edge_labels": [{"`+internal+`": "`+users+`"}]}},
		"flows": {"f": {"description": "`+users+`", "steps": [{"resource": "`+internal+` -> aws_a.a", "detail": "`+users+`"}]}}}`)
	if !graph.PyEqual(got, want) {
		t.Errorf("got  %s\nwant %s", graph.PyRepr(got), graph.PyRepr(want))
	}
	if title, _ := first.GetStr("title"); title != users || !first.GetDict("add").Has(users) {
		t.Error("the file itself was changed")
	}
	upstream, err := MergeAnnotations(nil, first, second, nil)
	if err != nil {
		t.Fatal(err)
	}
	if title, _ := upstream.GetStr("title"); title != internal {
		t.Errorf("the reference's title: %q", title)
	}
}
