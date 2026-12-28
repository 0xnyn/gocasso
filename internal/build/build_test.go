package build_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/build"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/dot"
	"github.com/0xnyn/gocasso/internal/ingest/plan"
)

// change is a planned resource as JSON; more is JSON to add to it.
func change(address, kind, more string) string {
	return `{"address": ` + quoted(address) + `, "mode": "managed", "type": "` + kind + `"` + more +
		`, "change": {"actions": ["create"], "after": {"known": "x", "none": null}, "after_unknown": {"id": true, "none": true, "known": true}}}`
}

func quoted(s string) string { return string(graph.EncodeJSON(graph.Str(s), graph.JSONFormat{})) }

func makeGraph(t *testing.T, dotText string, changes ...string) (*enrich.State, error) {
	t.Helper()
	p, err := plan.Decode([]byte(`{"resource_changes": [` + strings.Join(changes, ",") + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	g, err := dot.Read([]byte(dotText))
	if err != nil {
		t.Fatal(err)
	}
	st, err := build.New(build.Input{Plan: p, Graph: g, Engine: "tofu"})
	if err != nil {
		return st, err
	}
	return st, build.MakeGraph(st)
}

// The links of an instance of a module stay in that instance (upstream's
// tests/test_module_instance_graph_edges.py).
func TestEdgesStayInTheInstance(t *testing.T) {
	st, err := makeGraph(t, `digraph { subgraph "cluster_module.m" { label="module.m";
		"module.m.aws_a.x" [label="aws_a.x"]; "module.m.aws_b.y" [label="aws_b.y"] }
		"module.m.aws_b.y" -> "module.m.aws_a.x" }`,
		change(`module.m["1"].aws_a.x`, "aws_a", `, "module_address": "module.m[\"1\"]"`),
		change(`module.m["2"].aws_a.x`, "aws_a", `, "module_address": "module.m[\"2\"]"`),
		change(`module.m["1"].aws_b.y`, "aws_b", `, "module_address": "module.m[\"1\"]"`),
		change(`module.m["2"].aws_b.y`, "aws_b", `, "module_address": "module.m[\"2\"]"`))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"1", "2"} {
		node := `module.m["` + key + `"].aws_a.x`
		if got := strings.Join(st.Graph.Get(node).Slice(), " "); got != `module.m["`+key+`"].aws_b.y` {
			t.Errorf("%s -> %s", node, got)
		}
		if m, _ := st.NodeMeta(node).GetStr("module"); m != "m" {
			t.Errorf("%s is in module %q", node, m)
		}
	}
}

func TestNodes(t *testing.T) {
	st, err := makeGraph(t, `digraph { "aws_a.x" [label="aws_a.x"] }`,
		change("aws_a.x[1]", "aws_a", `, "index": 1`), change(`aws_a.x["k"]`, "aws_a", `, "index": "k"`),
		change(`aws_a.x["q\"q"]`, "aws_a", `, "index": "q\"q"`), change(`aws_a.x["module.z"]`, "aws_a", `, "index": "module.z"`),
		`{"address": "aws_a.x", "mode": "managed", "change": {"actions": ["delete"], "after": null}}`,
		`{"address": "data.aws_c.d", "mode": "data"}`)
	if err != nil {
		t.Fatal(err)
	}
	want := `aws_a.x[1]~2 | aws_a.x["k"] | aws_a.x["q\"q"][q"q] | aws_a.x["module.z"] | aws_a.x`
	if got := strings.Join(st.Graph.Keys(), " | "); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := text(st.NodeMeta(`aws_a.x["module.z"]`)); got != `{"known":"x","none":true,"id":true,"module":"main"}` {
		t.Error(got)
	}
	if st.Meta.Has("aws_a.x") {
		t.Error("a resource to delete has attributes")
	}
}

func TestErrors(t *testing.T) {
	const empty = `digraph { "aws_a.near_x" [label="aws_a.near_x"] }`
	if st, err := makeGraph(t, empty); !errors.Is(err, build.ErrNoResources) || st == nil ||
		!strings.HasPrefix(err.Error(), "'tofu plan' found no resources to create. If the source is a reusable module") {
		t.Error(err)
	}
	var node *build.NodeError
	if _, err := makeGraph(t, empty, change("aws_a.x[0]", "aws_a", `, "index": 0`)); !errors.As(err, &node) ||
		!strings.Contains(err.Error(), "Cannot map node aws_a.x[0]~1 to graph connections.\n  Normalized form tried: aws_a.x\n  gvid_table has 1 entries; nearest matches:\n  aws_a.near_x") {
		t.Error(err)
	}
	if _, err := makeGraph(t, empty, change("null_a.x", "null_a", "")); !errors.Is(err, graph.ErrNoProvider) {
		t.Error(err)
	}
	if _, err := makeGraph(t, `digraph {}`, change("aws_a.x", "aws_a", "")); err == nil {
		t.Error("an empty graph is accepted")
	}
}

func TestCheckConsistency(t *testing.T) {
	st, err := makeGraph(t, `digraph { "aws_a.x" [label="aws_a.x"] }`, change("aws_a.x", "aws_a", ""))
	if err != nil {
		t.Fatal(err)
	}
	for source, ok := range map[string]bool{
		`{}`: true, `{"all_resource": {"f": [{"aws_z": {}}]}}`: true, `{"all_resource": {"f": [{"google_z": {}}]}}`: false,
	} {
		v, err := graph.DecodeJSON([]byte(source))
		if err != nil {
			t.Fatal(err)
		}
		st.Resources = nil
		if err := build.AddSource(st, v.(*graph.Dict)); err != nil {
			t.Fatal(err)
		}
		var mismatch *build.MismatchError
		if err := build.CheckConsistency(st); (err == nil) != ok || !ok && (!errors.As(err, &mismatch) ||
			!strings.Contains(err.Error(), "Plan resources use 'aws_' prefix but source directory contains no matching")) {
			t.Errorf("%s: %v", source, err)
		}
	}
}

func TestDebugDump(t *testing.T) {
	st, err := makeGraph(t, `digraph { "aws_a.x" [label="aws_a.x"] }`, change("aws_a.x", "aws_a", ""))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, build.DumpName), []byte("old"), 0o644); err != nil { //nolint:gosec // the test is about this mode
		t.Fatal(err)
	}
	path, err := build.DebugDump(st, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Error(info, err)
	}
	if data, err := os.ReadFile(path); err != nil || !strings.HasPrefix(string(data), "{\n    \"workdir\": \"\",\n    \"plandata\": {\n") { //nolint:gosec // our file
		t.Errorf("%.80s %v", data, err)
	}
}

// KW-183: the edges of Terraform's graph are about whole addresses.
func TestCorrectedEdges(t *testing.T) {
	const network = `"aws_vpc.main" [label="aws_vpc.main"]; `
	for name, c := range map[string]struct {
		dot               string
		changes           []string
		node              string
		upstream, correct string
	}{
		// web is not planned; web_admin is another resource.
		"not planned": {
			`digraph { ` + network + `"aws_a.web" [label="aws_a.web"]; "aws_a.web_admin" [label="aws_a.web_admin"]; "aws_a.web" -> "aws_vpc.main" }`,
			[]string{change("aws_vpc.main", "aws_vpc", ""), change("aws_a.web_admin", "aws_a", "")},
			"aws_vpc.main", "aws_a.web_admin", "",
		},
		// The one instance of web, although web_admin starts like it.
		"one instance": {
			`digraph { ` + network + `"aws_a.web" [label="aws_a.web"]; "aws_a.web_admin" [label="aws_a.web_admin"]; "aws_a.web" -> "aws_vpc.main" }`,
			[]string{change("aws_vpc.main", "aws_vpc", ""), change("aws_a.web[0]", "aws_a", `, "index": 0`), change("aws_a.web_admin", "aws_a", "")},
			"aws_vpc.main", "aws_a.web", "aws_a.web[0]~1",
		},
		// Several instances keep the name that stands for all.
		"several": {
			`digraph { ` + network + `"aws_a.web" [label="aws_a.web"]; "aws_a.web" -> "aws_vpc.main" }`,
			[]string{change("aws_vpc.main", "aws_vpc", ""), change("aws_a.web[0]", "aws_a", `, "index": 0`), change("aws_a.web[1]", "aws_a", `, "index": 1`)},
			"aws_vpc.main", "aws_a.web", "aws_a.web",
		},
	} {
		for _, set := range []enrich.Corrections{{}, enrich.DefaultCorrections()} {
			p, err := plan.Decode([]byte(`{"resource_changes": [` + strings.Join(c.changes, ",") + `]}`))
			if err != nil {
				t.Fatal(err)
			}
			g, err := dot.Read([]byte(c.dot))
			if err != nil {
				t.Fatal(err)
			}
			st, err := build.New(build.Input{Plan: p, Graph: g, Corrections: set})
			if err == nil {
				err = build.MakeGraph(st)
			}
			if err != nil {
				t.Fatal(err)
			}
			want := c.upstream
			if set.Has(enrich.KW183) {
				want = c.correct
			}
			if got := strings.Join(st.Graph.Get(c.node).Slice(), " "); got != want {
				t.Errorf("%s, corrected %t: %s -> %q, want %q", name, set.Has(enrich.KW183), c.node, got, want)
			}
			if changed := slices.Contains(st.CorrectionReport().Changed, enrich.KW183); changed != (set.Has(enrich.KW183) && c.upstream != c.correct) {
				t.Errorf("%s: the report says changed %t", name, changed)
			}
		}
	}
}
