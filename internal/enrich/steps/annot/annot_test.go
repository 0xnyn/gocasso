package annot

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
)

func decode(t *testing.T, yaml string) *graph.Dict {
	t.Helper()
	v, err := DecodeYAML([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	d, ok := v.(*graph.Dict)
	if !ok {
		t.Fatalf("not a mapping: %s", graph.PyRepr(v))
	}
	return d
}

func realDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// From test_agentcore.py: test_project_is_found_above_the_source_up_to_the_
// repository and test_project_can_be_turned_off_or_named; and where this port
// takes a working directory instead of using that of the process.
func TestFindAgentcoreProject(t *testing.T) {
	repo := realDir(t)
	project := filepath.Join(repo, "agentcore", "agentcore.json")
	named := filepath.Join(repo, "elsewhere.json")
	nested := filepath.Join(repo, "nested")
	infra := filepath.Join(repo, "infra", "terraform")
	flat := filepath.Join(repo, "flat", "agentcore.json")
	for _, f := range []string{
		project, named, flat, filepath.Join(repo, ".git", "HEAD"),
		filepath.Join(nested, ".git", "HEAD"), filepath.Join(infra, "main.tf"),
	} {
		write(t, f, "{}")
	}
	str := func(s string) graph.Value { return graph.Str(s) }
	for _, c := range []struct {
		name             string
		codepath         graph.Value
		setting, workDir string
		want             string
	}{
		{"above the source", str(infra), "", "", project},
		{"in a list", graph.NewList(nil, str(""), str(repo+"/none"), str(infra)), "", "", project},
		{"not above the repository", str(nested), "", "", ""},
		{"without the folder", str(filepath.Dir(flat)), "", "", flat},
		{"a file is no source folder", str(infra + "/main.tf"), "", "", ""},
		{"no source", nil, "", "", ""},
		{"off", str(infra), " OFF ", "", ""},
		{"no", str(infra), "no", "", ""},
		{"named", str(infra), named, "", named},
		{"named, missing", str(infra), named + "x", "", ""},
		{"relative", str("infra/terraform"), "", repo, project},
		{"relative to nothing", str("."), "", "", ""},
		{"named, relative", nil, "elsewhere.json", repo, named},
		{"named, relative to nothing", nil, "elsewhere.json", "", ""},
	} {
		if got := FindAgentcoreProject(c.codepath, c.setting, c.workDir); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestInjectReportsWhatItCannotRead(t *testing.T) {
	for _, c := range []struct{ name, project, schema, want string }{
		{"bad JSON", `{`, "", "agentcore.json"},
		{
			"schema beyond the YAML decoder",
			`{"agentCoreGateways": [{"name": "g", "targets": [{"name": "t", "targetType": "openApiSchema",
				"schemaSource": {"inline": {"path": "s.yaml"}}}]}]}`,
			"1: x\nservers: [{url: 'https://a.example'}]", "unsupported: the mapping key 1",
		},
	} {
		dir := realDir(t)
		write(t, filepath.Join(dir, "agentcore", "agentcore.json"), c.project)
		write(t, filepath.Join(dir, "s.yaml"), c.schema)
		st := &enrich.State{Graph: graph.NewGraph(), CodePath: graph.Str(dir)}
		var warnings []string
		env := enrich.Env{Warnings: func(w enrich.Warning) { warnings = append(warnings, w.Message) }}
		if err := InjectAgentcoreProject(t.Context(), st, env); err != nil {
			t.Fatal(err)
		}
		if len(warnings) != 1 || !strings.HasPrefix(warnings[0], "cannot read "+dir) || !strings.Contains(warnings[0], c.want) {
			t.Errorf("%s: warnings %q, want one about %q", c.name, warnings, c.want)
		}
	}
}

// Later steps change metadata in place, so what the reference shares must be
// shared here. The recordings cannot show it.
func TestSharing(t *testing.T) {
	p, err := rules.Lookup("aws")
	if err != nil {
		t.Fatal(err)
	}
	a := decode(t, "connect: {x.a: [x.b]}\nupdate: {x.b: {tags: [1]}}")
	input := graph.PyRepr(a)
	st := &enrich.State{
		Graph: graph.NewGraph(), Meta: &graph.Dict{}, Annotations: a,
		ProviderDetection: dict("primary_provider", graph.Str("aws")),
	}
	st.Graph.SetLinks("x.a")
	st.Graph.SetLinks("x.b")
	if err := AddAnnotations(t.Context(), st, enrich.Env{Rules: p}); err != nil {
		t.Fatal(err)
	}
	if graph.PyRepr(a) != input {
		t.Errorf("the annotations passed in changed to %s", graph.PyRepr(a))
	}
	if st.NodeMeta("x.a").Get("edge_labels") != st.Annotations.GetDict("connect").Get("x.a") {
		t.Error("edge labels are a copy of the connect section")
	}
	if st.NodeMeta("x.b").Get("tags") != st.Annotations.GetDict("update").GetDict("x.b").Get("tags") {
		t.Error("updated attributes are copies")
	}

	dir := realDir(t)
	write(t, filepath.Join(dir, "agentcore.json"), `{"memories": [{"name": "m", "strategies": [{"type": "S"}]}]}`)
	st.CodePath = graph.Str(dir)
	if err := InjectAgentcoreProject(t.Context(), st, enrich.Env{}); err != nil {
		t.Fatal(err)
	}
	const memory = acMemory + ".m"
	if st.NodeMeta(memory) == nil || st.NodeMeta(memory) == st.OriginalMeta.GetDict(memory) {
		t.Error("the two metadata dicts share an entry")
	}
	if st.NodeMeta(memory).Get("strategies") != st.OriginalMeta.GetDict(memory).Get("strategies") {
		t.Error("the values in the two metadata dicts are copies")
	}
}

func TestResolveRefusesACycle(t *testing.T) {
	st := &enrich.State{Graph: graph.NewGraph(), ConsolidatedInto: dict("x.a", graph.Str("x.b"), "x.b", graph.Str("x.a"))}
	if _, err := ResolveAnnotationNames(decode(t, "remove: [x.a]"), st, nil); err == nil {
		t.Error("no error")
	}
}

func TestLoadGraphAnnotationsFailures(t *testing.T) {
	path := filepath.Join(realDir(t), "a.yml")
	load := func() error {
		_, err := LoadGraphAnnotations(path, graph.NewGraph(), DecodeYAML, nil)
		return err
	}
	if err := load(); err == nil || !strings.Contains(err.Error(), "[Errno 2] No such file or directory: "+graph.PyRepr(graph.Str(path))) {
		t.Errorf("missing file: %v", err)
	}
	if err := os.WriteFile(path, []byte("title: \xff"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := load(); err == nil || !strings.Contains(err.Error(), "UTF-8") {
		t.Errorf("bad encoding: %v", err)
	}
	write(t, path, "title: 2020-01-01")
	if err := load(); err == nil || !strings.Contains(err.Error(), "put it in quotes") {
		t.Errorf("a date: %v", err)
	}
}

func TestVariantSources(t *testing.T) {
	p, err := rules.Lookup("aws")
	if err != nil {
		t.Fatal(err)
	}
	r := newResolver(&enrich.State{Graph: graph.NewGraph(), ProviderDetection: dict("primary_provider", graph.Str("aws"))}, p)
	for node, want := range map[string][]string{
		"module.x.aws_alb.web~1": {"module.x.aws_lb.web~1"},
		"aws_rds_mysql.db":       {"aws_rds.db", "aws_db_instance.db"},
		"aws_lb.web":             nil,
		"aws_alb":                nil,
	} {
		if got := r.variantSources(node); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", node, got, want)
		}
	}
}
