//go:build e2e && unix

package stack_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/tfexec"
	"github.com/0xnyn/gocasso/internal/ingest/tfexec/snapshot"
	"github.com/0xnyn/gocasso/internal/ingest/tfexec/tfexectest"
	"github.com/0xnyn/gocasso/internal/stack"
)

var temporary = regexp.MustCompile(`"/[^"]*?/testdata/stack/`)

// record writes a plan to the fixtures if GOCASSO_RECORD is set, without the
// paths of this machine and the time.
func record(t *testing.T, file string, plan []byte) {
	t.Helper()
	if os.Getenv("GOCASSO_RECORD") == "" {
		return
	}
	v, err := graph.DecodeJSON(temporary.ReplaceAll(plan, []byte(`"/project/testdata/stack/`)))
	if err != nil {
		t.Fatal(err)
	}
	d := v.(*graph.Dict)
	d.Set("timestamp", graph.Str("2026-01-01T00:00:00Z"))
	data := append(graph.EncodeJSON(d, graph.JSONFormat{Indent: 1, Unicode: true}), '\n')
	if home, err := os.UserHomeDir(); err == nil && bytes.Contains(data, []byte(home)) {
		t.Errorf("%s: a path of this machine is left", file)
	}
	if bytes.Contains(data, []byte("/var/folders/")) || bytes.Contains(data, []byte("/tmp/")) {
		t.Errorf("%s: a temporary path is left", file)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func limited(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	t.Cleanup(cancel)
	return ctx
}

// TestTerragruntWithEngines plans the Terragrunt fixture with real programs and
// compares the connections with those of the recorded plans.
func TestTerragruntWithEngines(t *testing.T) {
	root := filepath.Join(tfexectest.Root(t), "testdata", "stack", "terragrunt")
	before, err := snapshot.Of(root)
	if err != nil {
		t.Fatal(err)
	}
	live := filepath.Join(root, "live")
	o := tfexectest.Options(t, "tofu", live, tfexectest.Terragrunt(t))
	s, err := stack.PlanTerragrunt(limited(t), live, stack.PlanOptions{
		Engine: o, Load: stack.LoadOptions{Progress: func(m string) { t.Log(m) }},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range s.Warnings {
		t.Log("warning: ", w)
	}
	for _, u := range s.Units {
		t.Logf("%s: planned %v, depends on %v %s", u.ID, u.Plan != nil, u.Deps, u.Problem)
	}
	got := table(s.Resolve())
	if err := s.Close(); err != nil {
		t.Error(err)
	}
	if left, err := os.ReadDir(o.TempDir); err != nil || len(left) > 0 {
		t.Errorf("left in the temporary folder: %v %v", left, err)
	}
	if after, err := snapshot.Of(root); err != nil || after != before {
		t.Errorf("the source changed (%v)", err)
	}
	for _, u := range s.Units {
		if (u.Plan == nil) != (u.ID == "nomocks") {
			t.Errorf("%s: planned %v: %s", u.ID, u.Plan != nil, u.Problem)
		}
		if u.Plan != nil {
			record(t, filepath.Join(root, "plans", filepath.FromSlash(string(u.ID)), "tfplan.json"),
				graph.EncodeJSON(u.Plan, graph.JSONFormat{Unicode: true}))
		}
	}
	if u := s.Unit("nomocks"); !strings.Contains(u.Problem, `Add mock_outputs to the block dependency "network" in nomocks/terragrunt.hcl, with: vpc_id`) {
		t.Errorf("nomocks: %s", u.Problem)
	}
	t.Logf("\n%s", got)
	if want := expected(t, "terragrunt"); os.Getenv("GOCASSO_RECORD") == "" && got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// TestFullGraphs records the full graphs of the modules that the units use, in
// which variables and outputs are nodes.
func TestFullGraphs(t *testing.T) {
	if os.Getenv("GOCASSO_RECORD") == "" {
		t.Skip("only to record")
	}
	root := filepath.Join(tfexectest.Root(t), "testdata", "stack", "terragrunt")
	engine, env := tfexectest.Engine(t, "tofu"), tfexectest.Env(t)
	for unit, module := range map[string]string{"network": "network", "data-stores": "data", "app": "app", "frontend": "frontend"} {
		work := filepath.Join(t.TempDir(), module)
		if err := os.CopyFS(work, os.DirFS(filepath.Join(root, "modules", module))); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"init", "-input=false"}, {"graph", "-type=plan"}} {
			cmd := exec.CommandContext(limited(t), engine.Path, args...) //nolint:gosec // a test
			cmd.Dir, cmd.Env = work, env
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("%s %v: %v", unit, args, err)
			}
			if args[0] == "graph" {
				if err := os.WriteFile(filepath.Join(root, "plans", unit, "full.dot"), out, 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

// TestRemoteStateWithEngines makes the state of one root module with providers
// that need no account, and plans another that reads it.
func TestRemoteStateWithEngines(t *testing.T) {
	root := filepath.Join(tfexectest.Root(t), "testdata", "stack", "remote-state")
	work := filepath.Join(t.TempDir(), "testdata", "stack", "remote-state")
	if err := os.CopyFS(work, os.DirFS(root)); err != nil {
		t.Fatal(err)
	}
	engine, env := tfexectest.Engine(t, "terraform"), tfexectest.Env(t)
	run := func(dir string, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(limited(t), engine.Path, args...) //nolint:gosec // a test
		cmd.Dir, cmd.Env = filepath.Join(work, dir), env
		var errs strings.Builder
		cmd.Stderr = &errs
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", dir, args, err, errs.String())
		}
		return out
	}
	for _, unit := range []string{"network", "app"} {
		run(unit, "init", "-input=false")
		run(unit, "plan", "-input=false", "-out=tfplan")
		record(t, filepath.Join(root, unit, "plan.json"), run(unit, "show", "-json", "tfplan"))
		if unit == "network" {
			run(unit, "apply", "-input=false", "tfplan")
		}
	}
}

// TestAWSWithEngines plans the AWS fixtures with placeholder credentials, with
// the way out blocked.
func TestAWSWithEngines(t *testing.T) {
	root := filepath.Join(tfexectest.Root(t), "testdata", "stack", "aws")
	for _, dir := range []string{"whole", "units/network", "units/security", "units/app", "units/database"} {
		o := tfexectest.Options(t, "terraform", filepath.Join(root, dir),
			"TF_VAR_vpc_id=vpc-mock", "TF_VAR_subnet_id=subnet-mock", "TF_VAR_security_group_id=sg-mock",
			`TF_VAR_subnet_ids=["subnet-mock-a", "subnet-mock-b"]`)
		o.MockCreds = true
		run, err := tfexec.Run(limited(t), o)
		if err != nil {
			t.Fatal(err)
		}
		record(t, filepath.Join(root, dir, "tfplan.json"), run.PlanJSON)
		if err := run.Close(); err != nil {
			t.Error(err)
		}
	}
}
