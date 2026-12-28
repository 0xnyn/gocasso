//go:build e2e && pyoracle && unix

package engine_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/enrich/steps/pipeline"
	"github.com/0xnyn/gocasso/internal/ingest/tfexec/tfexectest"
)

func runReference(t *testing.T, args ...string) {
	t.Helper()
	cmd := exec.Command("../../tools/fixtures/run", append([]string{"ingest/reference.py"}, args...)...) //nolint:gosec // a test
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("reference: %v\n%s", err, out)
	}
}

func contents(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // a test
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestCompileSource goes from Terraform code to the finished graph with a real
// engine. The dump that Compile writes must be what the reference's
// export_tfdata would write, byte for byte, and the reference must make the same
// graph of it.
func TestCompileSource(t *testing.T) {
	root := tfexectest.Root(t)
	theirs := filepath.Join(root, "reference", "terravision-0.60", "tests", "fixtures")
	// Our own fixtures in testdata/terraform cannot be used: their resources are
	// of AWS by name only, and enrichment goes by the types in the source.
	sources := []string{
		filepath.Join(theirs, "aws_terraform", "waf_alb"),
		filepath.Join(theirs, "aws_terraform", "agentcore"),
		filepath.Join(theirs, "gcp_terraform", "us3_load_balancer"),
		filepath.Join(theirs, "terragrunt-multi"),
	}
	for _, source := range sources {
		name, err := filepath.Rel(root, source)
		if err != nil {
			t.Fatal(err)
		}
		out := t.TempDir()
		terraform := tfexectest.Engine(t, "terraform")
		_, terragrunt, _ := strings.Cut(tfexectest.Terragrunt(t), "=")
		dir, _, _ := strings.Cut(terragrunt, ":")
		opt := engine.OptionsFrom(tfexectest.Env(t, "PATH="+filepath.Dir(terraform.Path)+":"+dir+":/usr/bin:/bin"), out)
		opt.DebugDir, opt.Ingest.CacheDir = out, t.TempDir()
		opt.Steps.Corrections = engine.Corrections{}
		st, report, err := engine.Compile(t.Context(), engine.Input{Source: source}, opt)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if report.Kind != engine.KindTerraform || !strings.HasPrefix(report.Engine, "Terraform 1.") {
			t.Errorf("%+v", report)
		}
		got := string(pipeline.Export(st))

		again, replayed := filepath.Join(out, "again.json"), filepath.Join(out, "graph.json")
		runReference(t, "redump", report.DebugFile, again)
		sameDump := contents(t, again) == contents(t, report.DebugFile)
		if !sameDump {
			t.Errorf("%s: the reference writes another dump", name)
		}
		runReference(t, "compile", replayed, report.DebugFile)
		sameGraph := contents(t, replayed) == got
		if strings.Contains(name, "terragrunt") {
			// Known: a replay has no links between units, in the reference too.
			if sameGraph {
				t.Error("the replay of units has the links between them")
			}
			mine, _ := compile(t, engine.Input{Source: report.DebugFile}, compat())
			sameGraph = contents(t, replayed) == string(pipeline.Export(mine))
		}
		if !sameGraph {
			t.Errorf("%s: the reference makes another graph of the dump:\n%s\nbut\n%s", name, contents(t, replayed), got)
		}
		t.Logf("%s: nodes %d links %d mock %v, dump identical %v, final graph identical %v, %d warnings",
			name, st.Graph.Len(), st.Graph.EdgeCount(), report.MockCreds, sameDump, sameGraph, len(report.Warnings))
	}
}

// TestCompileUnits plans the reference's folder of units, by default as a stack
// with the links that the code says, and as the reference does with its profile.
func TestCompileUnits(t *testing.T) {
	source := filepath.Join(tfexectest.Root(t), "reference", "terravision-0.60", "tests", "fixtures", "terragrunt-multi")
	terraform := tfexectest.Engine(t, "terraform")
	_, terragrunt, _ := strings.Cut(tfexectest.Terragrunt(t), "=")
	dir, _, _ := strings.Cut(terragrunt, ":")
	for name, set := range map[string]engine.Corrections{"default": engine.DefaultOptions().Steps.Corrections, "terravision": {}} {
		opt := engine.OptionsFrom(tfexectest.Env(t, "PATH="+filepath.Dir(terraform.Path)+":"+dir+":/usr/bin:/bin"), t.TempDir())
		opt.Steps.Corrections = set
		st, report, err := engine.Compile(t.Context(), engine.Input{Source: source}, opt)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		exact := name == "default"
		if got := st.Graph.Get("aws_subnet.public").Contains("aws_instance.web"); got != exact || (report.Kind == engine.KindStack) != exact {
			t.Errorf("%s: a %s, the instance is in the subnet: %v\n%s", name, report.Kind, got, pipeline.Export(st))
		}
	}
}
