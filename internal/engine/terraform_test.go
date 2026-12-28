package engine_test

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/enrich/steps/pipeline"
	"github.com/0xnyn/gocasso/internal/graph"
)

func plans(name string) engine.Input {
	dir := filepath.Join("..", "..", "testdata", "plans", name)
	return engine.Input{Source: dir, PlanFile: filepath.Join(dir, "plan.json"), GraphFile: filepath.Join(dir, "graph.dot")}
}

// TestCompilePlanFiles compares with recorded exports of the reference for the
// same files; see TestCompilePlanFilesAgainstPython.
func TestCompilePlanFiles(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"hybrid_network", "glue_catalog_planfile"} {
		opt := compat()
		opt.DebugDir = t.TempDir()
		st, report := compile(t, plans(name), opt)
		if report.Kind != engine.KindPlan || report.Engine != "" {
			t.Errorf("%s: %+v", name, report)
		}
		want, err := os.ReadFile(filepath.Join("testdata", name+".tvg.json")) //nolint:gosec // a golden file
		if err != nil {
			t.Fatal(err)
		}
		if string(pipeline.Export(st)) != string(want) {
			t.Errorf("%s: another export than the reference's", name)
		}
		// The dump replays to the same graph, and nobody else can read it.
		info, err := os.Stat(report.DebugFile)
		if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Fatal(info, err)
		}
		again, _ := compile(t, engine.Input{Source: report.DebugFile}, compat())
		if string(pipeline.Export(again)) != string(want) {
			t.Errorf("%s: the dump gives another graph", name)
		}
	}
}

func TestCompileCodeErrors(t *testing.T) {
	t.Parallel()
	empty := t.TempDir()
	none := filepath.Join(empty, "none")
	plan := plans("hybrid_network")
	for name, c := range map[string]struct {
		in   engine.Input
		text string
	}{
		"a file":          {engine.Input{Source: "main.tf"}, "You have passed a .tf file as source"},
		"no folder":       {engine.Input{Source: "/no/such/folder"}, "Source directory not found: /no/such/folder"},
		"nothing":         {engine.Input{}, "Source directory not found"},
		"no code":         {engine.Input{Source: empty}, "no Terraform .tf files found in " + empty},
		"no environment":  {engine.Input{Source: "testdata/changes"}, "needs Options.Ingest.Env"},
		"no cache":        {engine.Input{Source: "https://github.com/o/r"}, "cannot download without a cache folder"},
		"graph alone":     {engine.Input{Source: empty, GraphFile: "g"}, "--graphfile requires --planfile."},
		"plan alone":      {engine.Input{Source: empty, PlanFile: "p"}, "--planfile requires --graphfile and --source."},
		"no plan":         {engine.Input{Source: empty, PlanFile: none, GraphFile: plan.GraphFile}, "Plan file not found: " + none},
		"swapped":         {engine.Input{Source: empty, PlanFile: plan.GraphFile, GraphFile: plan.PlanFile}, "File is not valid JSON"},
		"another project": {engine.Input{Source: plan.Source, PlanFile: plan.PlanFile, GraphFile: plans("glue_catalog_planfile").GraphFile}, "Cannot map node "},
	} {
		st, _, err := engine.Compile(t.Context(), c.in, engine.DefaultOptions())
		if st != nil || err == nil || !strings.Contains(err.Error(), c.text) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestProvidersDisagree has a plan with more AWS instances and a source with more
// Google blocks: the reference builds the base graph as for AWS and enriches as
// for Google Cloud. By default both go by the plan (KW-75).
func TestProvidersDisagree(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	change := func(kind, name, more string) string {
		return `{"address": "` + kind + `.` + name + `", "mode": "managed", "type": "` + kind + `", "name": "` + name + `"` + more +
			`, "change": {"actions": ["create"], "after": {}, "after_unknown": {}}}`
	}
	files := map[string]string{
		"main.tf": "resource \"aws_eip\" \"e\" {\n  count = 2\n}\nresource \"google_a\" \"g\" {\n}\nresource \"google_b\" \"g\" {\n  count = 0\n}\n",
		"plan.json": `{"format_version": "1.2", "resource_changes": [` + change("google_a", "g", "") + "," +
			change("aws_eip", "e[0]", `, "index": 0`) + "," + change("aws_eip", "e[1]", `, "index": 1`) + `]}`,
		"graph.dot": "digraph G {\n \"aws_eip.e\" [label=\"aws_eip.e\"];\n \"google_a.g\" [label=\"google_a.g\"];\n}\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for want, opt := range map[graph.Provider]engine.Options{graph.GCP: compat(), graph.AWS: engine.DefaultOptions()} {
		st, report := compile(t, engine.Input{
			Source: dir, PlanFile: filepath.Join(dir, "plan.json"), GraphFile: filepath.Join(dir, "graph.dot"),
		}, opt)
		if hidden := st.HiddenTypes(); len(hidden) == 0 || !strings.HasPrefix(hidden[0], "aws_") {
			t.Errorf("hidden types %v", hidden)
		}
		if st.Provider() != string(want) || slices.Contains(report.Corrections.Changed, "KW-75") != (want == graph.AWS) {
			t.Errorf("enriched as %s, want %s; corrected %v", st.Provider(), want, report.Corrections.Changed)
		}
	}
}

// KW-190: code in the files of OpenTofu is read too.
func TestTofuFilesAreRead(t *testing.T) {
	t.Parallel()
	in := plans("hybrid_network")
	data, err := os.ReadFile(filepath.Join(in.Source, "main.tf"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.tofu"), data, 0o600); err != nil { //nolint:gosec // a folder of the test
		t.Fatal(err)
	}
	in.Source = dir
	if _, _, err := engine.Compile(t.Context(), in, compat()); err == nil {
		t.Error("the reference finds no code there")
	}
	st, report := compile(t, in, engine.DefaultOptions())
	if st.Graph.Len() == 0 || !slices.Contains(report.Corrections.Changed, "KW-190") {
		t.Errorf("%d nodes, corrected %v", st.Graph.Len(), report.Corrections.Changed)
	}
}

func TestLimitsFrom(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		env     []string
		timeout time.Duration
		nodes   int
	}{
		{nil, 20 * time.Minute, 10000},
		{[]string{"TV_TIMEOUT_MINUTES=0.5", "TV_MAX_NODES=1e3"}, 30 * time.Second, 1000},
		{[]string{"TV_TIMEOUT_MINUTES=5", "GOCASSO_TIMEOUT_MINUTES=1", "GOCASSO_MAX_NODES=0"}, time.Minute, 0},
		{[]string{"TV_TIMEOUT_MINUTES=x", "TV_MAX_NODES="}, 20 * time.Minute, 10000},
		{[]string{"TV_TIMEOUT_MINUTES=-1", "TV_MAX_NODES=-5"}, 20 * time.Minute, 10000}, // ReadLimits has an error
	} {
		if timeout, nodes := engine.LimitsFrom(c.env); timeout != c.timeout || nodes != c.nodes {
			t.Errorf("%v: %v %d", c.env, timeout, nodes)
		}
	}
	opt := engine.OptionsFrom([]string{"TV_MAX_NODES=7", "HOME=/h", "USERPROFILE=/h"}, "/w")
	if opt.Steps.MaxNodes != 7 || opt.Timeout != 20*time.Minute || opt.Ingest.HomeDir != "/h" || opt.Ingest.Env == nil {
		t.Errorf("%+v", opt)
	}
	if opt := engine.OptionsFrom(nil, "/w"); opt.Ingest.Env != nil || opt.Ingest.CacheDir != "" {
		t.Errorf("%+v", opt.Ingest)
	}
}

// KW-190: a folder with only .tofu or .tf.json files is code, and goes to the
// engine; TerraVision wants a .tf file.
func TestFoldersWithoutTF(t *testing.T) {
	t.Parallel()
	for name, isCode := range map[string]bool{"main.tofu": true, "main.tf.json": true, "main.tofu.json": true, "main.tf": true, "notes.txt": false} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, opt := range []engine.Options{engine.DefaultOptions(), compat()} {
			opt.Ingest.Env = []string{"PATH=/nonexistent"} // so it ends where the engine is looked for
			_, _, err := engine.Compile(t.Context(), engine.Input{Source: dir}, opt)
			want := "not found in PATH"
			if !isCode || opt.Steps.Corrections.Len() == 0 && name != "main.tf" {
				want = "no Terraform .tf files found"
			}
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%s, %d corrections: %v, want %q", name, opt.Steps.Corrections.Len(), err, want)
			}
		}
	}
}
