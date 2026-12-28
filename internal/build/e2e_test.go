//go:build e2e && pyoracle && unix

package build_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0xnyn/gocasso/internal/build"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/dot"
	"github.com/0xnyn/gocasso/internal/ingest/plan"
	"github.com/0xnyn/gocasso/internal/ingest/tfexec"
	"github.com/0xnyn/gocasso/internal/ingest/tfexec/snapshot"
	"github.com/0xnyn/gocasso/internal/ingest/tfexec/tfexectest"
)

// planned is one plan with a real engine, and what gocasso makes of it.
type planned struct {
	name      string
	plan, dot string // files, for the reference
	st        *enrich.State
	err       error
	mock      bool
}

// planAndBuild plans a folder and builds the base graph. It leaves the files for
// the reference in out.
func planAndBuild(t *testing.T, name string, o tfexec.Options, out string) planned {
	t.Helper()
	before, err := snapshot.Of(o.Dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	var notes []string
	o.Notify = func(s string) { notes = append(notes, s) }
	run, err := tfexec.Run(ctx, o)
	if err != nil {
		t.Fatalf("%s: %v\n%s", name, err, strings.Join(notes, "\n"))
	}
	defer func() {
		if err := run.Close(); err != nil {
			t.Error(err)
		}
	}()
	p := planned{name: name, mock: run.MockCreds}
	folder := filepath.Join(out, strings.ReplaceAll(name, "/", "-"))
	if err := os.MkdirAll(folder, 0o700); err != nil { //nolint:gosec // a test
		t.Fatal(err)
	}
	p.plan, p.dot = filepath.Join(folder, "plan.json"), filepath.Join(folder, "graph.dot")
	graphCommand := func(args ...string) []byte {
		cmd := exec.Command(o.Engine.Path, append([]string{"graph"}, args...)...) //nolint:gosec // a test
		cmd.Dir, cmd.Env = run.InitDir, append(tfexectest.Env(t), "TF_DATA_DIR="+run.DataDir)
		got, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: graph: %v", name, err)
		}
		return got
	}
	files := map[string][]byte{"plan.json": run.PlanJSON, "graph.dot": run.GraphDOT, "full.dot": graphCommand("-type=plan")}
	// This is what the reference runs.
	if o.Engine.Name == "terraform" {
		if own := graphCommand(); !bytes.Equal(own, run.GraphDOT) {
			t.Errorf("%s: the reduced graph is not that of terraform graph:\n%s\nbut\n%s", name, run.GraphDOT, own)
		}
	}
	for file, data := range files {
		if err := os.WriteFile(filepath.Join(folder, file), data, 0o600); err != nil { //nolint:gosec // a test
			t.Fatal(err)
		}
	}
	p.st, p.err = buildFiles(t, p.plan, p.dot)
	after, err := snapshot.Of(o.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Errorf("%s: the source changed", name)
	}
	return p
}

// compareWithReference has the reference build all the graphs, in one process,
// and compares.
func compareWithReference(t *testing.T, plans []planned) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "base.jsonl")
	args := []string{"base", out}
	for _, p := range plans {
		args = append(args, p.name+"="+p.plan+","+p.dot)
	}
	reference(t, args...)
	want := readLines(t, out)
	for _, p := range plans {
		w := want[p.name]
		if problem, ok := w.GetStr("error"); ok {
			same := p.err != nil && strings.Contains(p.err.Error(), strings.TrimPrefix(problem[strings.Index(problem, ": ")+2:], ": "))
			t.Logf("%-42s error in both: %v", p.name, same)
			if !same {
				t.Errorf("%s: %v, the reference has %s", p.name, p.err, problem)
			}
			continue
		}
		if p.err != nil {
			t.Errorf("%s: %v", p.name, p.err)
			continue
		}
		got := base(p.st)
		got["original_graphdict"], got["original_metadata"], got["tfgraph"] = p.st.OriginalGraph.ToValue(), p.st.OriginalMeta, p.st.TFGraph
		same := true
		for key, v := range got {
			if text(v) != text(w.Get(key)) {
				t.Errorf("%s: %s: %s", p.name, key, firstDifference(v, w.Get(key)))
				same = false
			}
		}
		t.Logf("%-42s nodes %3d links %3d mock %-5v identical %v", p.name, p.st.Graph.Len(), p.st.Graph.EdgeCount(), p.mock, same)
	}
}

type fixture struct {
	name, root string
	varFiles   []string
	workspace  string
}

func fixtures() []fixture {
	return []fixture{
		{name: "basic"},
		{name: "modules", root: "envs/prod/app"},
		{name: "backend"},
		{name: "cloud"},
		{name: "variables", varFiles: []string{"first.tfvars", "second.tfvars"}, workspace: "staging"},
		{name: "writes", root: "root"},
		{name: "no-cloud"},
	}
}

// TestFixtures plans our own configurations with both engines. With
// GOCASSO_RECORD it also stores the results in testdata/terraform.
func TestFixtures(t *testing.T) {
	out := t.TempDir()
	var plans []planned
	byName := map[string]planned{}
	for _, f := range fixtures() {
		for _, engine := range []string{"terraform", "tofu"} {
			dir := filepath.Join(tfexectest.Root(t), "testdata", "terraform", f.name, f.root)
			o := tfexectest.Options(t, engine, dir)
			o.Workspace = f.workspace
			for _, v := range f.varFiles {
				o.VarFiles = append(o.VarFiles, filepath.Join(dir, v))
			}
			p := planAndBuild(t, f.name+"/"+engine, o, out)
			plans = append(plans, p)
			byName[p.name] = p
		}
	}
	compareWithReference(t, plans)
	for _, f := range fixtures() {
		a, b := byName[f.name+"/terraform"], byName[f.name+"/tofu"]
		if a.err != nil || b.err != nil {
			continue
		}
		if g, w := text(b.st.Graph.ToValue()), text(a.st.Graph.ToValue()); g != w {
			t.Errorf("%s: the engines give different graphs: %s", f.name, firstDifference(b.st.Graph.ToValue(), a.st.Graph.ToValue()))
		}
		var differ []string
		for node, v := range a.st.Meta.All() {
			for key, x := range v.(*graph.Dict).All() {
				if text(b.st.NodeMeta(node).Get(key)) != text(x) {
					differ = append(differ, node+"."+key)
				}
			}
		}
		t.Logf("%s: terraform and tofu: same graph, attributes that differ: %v", f.name, differ)
	}
	if os.Getenv("GOCASSO_RECORD") != "" {
		record(t, plans)
	}
}

// record stores plans as fixtures, with the reference's result.
func record(t *testing.T, plans []planned) {
	t.Helper()
	root, err := filepath.Abs(tfexectest.Root(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range plans {
		name, engine, _ := strings.Cut(p.name, "/")
		folder := filepath.Join(root, "testdata", "terraform", name, "recorded")
		if err := os.MkdirAll(folder, 0o750); err != nil {
			t.Fatal(err)
		}
		store := func(from, to string) {
			data, err := os.ReadFile(filepath.Join(filepath.Dir(p.plan), from)) //nolint:gosec // a test
			if err != nil {
				t.Fatal(err)
			}
			data = bytes.ReplaceAll(data, []byte(root), []byte("/project"))
			if err := os.WriteFile(filepath.Join(folder, to), data, 0o600); err != nil { //nolint:gosec // a test
				t.Fatal(err)
			}
		}
		store("plan.json", engine+"-plan.json")
		store("full.dot", engine+"-full.dot")
		if engine == "terraform" {
			store("graph.dot", "graph.dot")
		}
	}
	// From the stored files, so that paths agree.
	args := []string{"base", filepath.Join(root, "testdata", "terraform", "base.jsonl")}
	for _, p := range plans {
		name, engine, _ := strings.Cut(p.name, "/")
		folder := filepath.Join(root, "testdata", "terraform", name, "recorded")
		args = append(args, p.name+"="+filepath.Join(folder, engine+"-plan.json")+","+filepath.Join(folder, "graph.dot"))
	}
	reference(t, args...)
}

// TestReferenceFixtures plans configurations of the reference that need cloud
// providers. There are no credentials, so all that have none of their own go
// through the automatic second try with placeholder ones. static-website is not among them: a module of
// it asks AWS who is calling, which placeholder credentials cannot answer. Select with GOCASSO_REFERENCE_FIXTURES.
func TestReferenceFixtures(t *testing.T) {
	names := []string{
		"aws_terraform/waf_alb", "aws_terraform/sns_sqs_lambda", "aws_terraform/secretsmanager_rds",
		"aws_terraform/agentcore", "aws_terraform/hybrid_network",
		"gcp_terraform/three_tier_webapp", "gcp_terraform/us3_load_balancer", "gcp_terraform/us10_registry_lb_http",
	}
	if only := os.Getenv("GOCASSO_REFERENCE_FIXTURES"); only != "" {
		names = strings.Split(only, ",")
	}
	out := t.TempDir()
	var plans []planned
	for _, name := range names {
		dir := filepath.Join(tfexectest.Root(t), "reference", "terravision-0.60", "tests", "fixtures", name)
		plans = append(plans, planAndBuild(t, name, tfexectest.Options(t, "terraform", dir), out))
	}
	compareWithReference(t, plans)
}

func buildFiles(t *testing.T, planFile, dotFile string) (*enrich.State, error) {
	t.Helper()
	p, err := plan.LoadFile(planFile, "terraform", nil)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(dotFile) //nolint:gosec // a test
	if err != nil {
		t.Fatal(err)
	}
	g, err := dot.Read(data)
	if err != nil {
		return nil, err
	}
	st, err := build.New(build.Input{Plan: p, Graph: g})
	if err != nil {
		return nil, err
	}
	return st, build.MakeGraph(st)
}
