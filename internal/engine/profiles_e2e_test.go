//go:build e2e && unix

package engine_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/enrich/steps/pipeline"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/tfexec/tfexectest"
)

func exported(t *testing.T, st *enrich.State) (string, *graph.Graph) {
	t.Helper()
	data := pipeline.Export(st)
	v, err := graph.DecodeJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	g, err := graph.FromValue(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data), g
}

// TestProfiles plans code with a real engine and placeholder credentials. With
// the profile of the reference the graph is the recorded one, byte for byte; by
// default it differs from that by what project/internals/corrections.md lists for
// the golden case, which TestGoldenChanges keeps up to date.
func TestProfiles(t *testing.T) {
	root := tfexectest.Root(t)
	golden := map[string]*paritytest.Case{}
	all, err := paritytest.Cases()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range all {
		golden[c.Name] = c
	}
	for _, x := range []struct{ fixture, name string }{
		{"waf_alb", "aws/waf-alb"}, {"sns_sqs_lambda", "aws/sns-sqs-lambda"}, {"secretsmanager_rds", "aws/secretsmanager-rds"},
	} {
		code := filepath.Join(t.TempDir(), x.fixture)
		if err := os.CopyFS(code, os.DirFS(filepath.Join(root, "reference", "terravision-0.60", "tests", "fixtures", "aws_terraform", x.fixture))); err != nil {
			t.Fatal(err)
		}
		plan := func(set engine.Corrections, more func(*engine.Options)) (*enrich.State, engine.Report) {
			terraform := tfexectest.Engine(t, "terraform")
			opt := engine.OptionsFrom(tfexectest.Env(t, "PATH="+filepath.Dir(terraform.Path)+":/usr/bin:/bin"), t.TempDir())
			opt.Ingest.CacheDir, opt.Ingest.MockCreds, opt.Steps.Corrections = t.TempDir(), true, set
			if more != nil {
				more(&opt)
			}
			return compile(t, engine.Input{Source: code}, opt)
		}
		c := golden[x.name]
		st, _ := plan(engine.Corrections{}, nil)
		if d, err := c.CheckExport(st); err != nil || !d.Equal() {
			t.Errorf("%s: compat is not the recorded graph: %v\n%s", x.fixture, err, d)
		}
		_, exact := exported(t, st)

		dir := t.TempDir()
		st, report := plan(enrich.DefaultCorrections(), func(o *engine.Options) { o.DebugDir = dir })
		text, corrected := exported(t, st)
		record := func(set enrich.Corrections) paritytest.CorrectedRun {
			input, err := c.Input(false)
			if err != nil {
				t.Fatal(err)
			}
			r, err := paritytest.RunCorrected(t.Context(), input, set)
			if err != nil {
				t.Fatal(err)
			}
			return r
		}
		before, after := record(enrich.CompatCorrections()), record(enrich.DefaultCorrections())
		got := paritytest.CompareGraphs(exact, corrected, before.Boxes)
		want := paritytest.CompareGraphs(before.Graph, after.Graph, before.Boxes)
		if got.String() != want.String() || got.Empty() {
			t.Errorf("%s: the corrections change\n%s\nand for the golden case\n%s", x.fixture, got, want)
		}
		// The same input gives the same graph, every time.
		for range 10 {
			again, _ := compile(t, engine.Input{Source: report.DebugFile}, engine.DefaultOptions())
			if s, _ := exported(t, again); s != text {
				t.Fatalf("%s: another graph the next time", x.fixture)
			}
		}
		t.Logf("| %s | compat identical | default: %s | changed by %v | 10 replays identical |", x.fixture, got.Summary(), report.Corrections.Changed)
	}
}
