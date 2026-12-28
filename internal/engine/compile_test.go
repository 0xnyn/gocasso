package engine_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/enrich/steps/pipeline"
	"github.com/0xnyn/gocasso/internal/graph"
)

func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil { //nolint:gosec // G703: a folder of the test
		t.Fatal(err)
	}
	return path
}

// compat are the options for exactly the reference's result.
func compat() engine.Options {
	opt := engine.DefaultOptions()
	opt.Steps.Corrections = engine.Corrections{}
	return opt
}

// Compile on the recorded files, as a user would with --compat terravision, gives
// the reference's export, byte for byte.
func TestCompileReplaysTheGoldens(t *testing.T) {
	t.Parallel()
	cases, err := paritytest.Cases()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join("..", "..", "testdata", "golden", filepath.FromSlash(c.Name))
			st, report, err := engine.Compile(t.Context(),
				engine.Input{Source: filepath.Join(dir, "input.tfdata.json")}, compat())
			if err != nil {
				t.Fatal(err)
			}
			want, err := os.ReadFile(filepath.Join(dir, "oracle-final.json")) //nolint:gosec // G304: a golden file
			if err != nil {
				t.Fatal(err)
			}
			if string(pipeline.Export(st)) != string(want) {
				t.Error("another export than oracle-final.json")
			}
			if report.Kind != engine.KindReplay || len(report.Corrections.Active)+len(report.Corrections.Changed) > 0 {
				t.Errorf("kind %q, corrections %+v", report.Kind, report.Corrections)
			}
		})
	}
}

// dump is a small tfdata.json; more is JSON to add to it.
func dump(t *testing.T, more string) string {
	t.Helper()
	return writeFile(t, "Any-Name.JSON", `{
		"all_resource": {"main.tf": [{"aws_sqs_queue": {"q": {"name": "q"}}}, {"aws_lambda_function": {"f": {}}}]},
		"all_output": {}, "module_source_dict": {}, "hidden": {}, "annotations": {},
		"node_list": ["aws_sqs_queue.q", "aws_lambda_function.f"],
		"graphdict": {"left.over": ["from.before"]}, "meta_data": {"left.over": {}},
		"original_graphdict": {"aws_sqs_queue.q": [], "aws_lambda_function.f": ["aws_sqs_queue.q"]},
		"original_metadata": {"aws_sqs_queue.q": {"module": "main"}, "aws_lambda_function.f": {"module": "main"}}`+more+`}`)
}

func compile(t *testing.T, in engine.Input, opt engine.Options) (*enrich.State, engine.Report) {
	t.Helper()
	st, report, err := engine.Compile(t.Context(), in, opt)
	if err != nil {
		t.Fatal(err)
	}
	return st, report
}

func TestCompileReplay(t *testing.T) {
	t.Parallel()
	opt := engine.DefaultOptions()
	opt.Annotations = "mine.yml"
	st, report := compile(t, engine.Input{Source: dump(t, "")}, opt)
	if st.Graph.Has("left.over") || st.Meta.Has("left.over") {
		t.Error("the recorded result is used instead of the base graph")
	}
	if st.Graph.Get("aws_lambda_function.f") == nil || st.Provider() != "aws" {
		t.Errorf("provider %q, nodes %v", st.Provider(), st.Graph.Keys())
	}
	// --annotate has no effect, and unlike upstream we say so.
	if len(report.Warnings) != 1 || !strings.Contains(report.Warnings[0].Message, "ignored mine.yml") {
		t.Errorf("warnings %v", report.Warnings)
	}
}

// The annotations and the provider are those in the file; saved AI annotations
// are not applied; variable files without values do not stop a replay.
func TestCompileReplayUsesWhatIsRecorded(t *testing.T) {
	t.Parallel()
	st, report := compile(t, engine.Input{Source: dump(t, `,
		"annotations": {"add": {"aws_sns_topic.mine": {}}, "update": {"aws_lambda_function.g": {"label": "typo"}}},
		"ai_annotations": {"add": {"aws_sns_topic.ai": {}}},
		"all_variable": {"v.tf": [{"x": {}}]}, "varfile_list": ["gone.tfvars"],
		"provider_detection": {"primary_provider": "aws", "note": "recorded"}`)}, engine.DefaultOptions())
	if !st.Graph.Has("aws_sns_topic.mine") && !st.Graph.Has("aws_sns_topic.sns") {
		t.Errorf("recorded annotations are not applied: %v", st.Graph.Keys())
	}
	if st.Graph.Has("aws_sns_topic.ai") {
		t.Error("AI annotations are applied")
	}
	if !st.ProviderDetection.Has("note") {
		t.Error("the provider is detected again")
	}
	if !slices.ContainsFunc(report.Warnings, func(w enrich.Warning) bool { return w.Step == "add_annotations" }) {
		t.Errorf("no warning of a step: %v", report.Warnings)
	}
}

func TestCompileSimplified(t *testing.T) {
	t.Parallel()
	in := engine.Input{Source: filepath.Join("..", "..", "testdata", "golden", "aws", "bastion", "input.tfdata.json")}
	full, _ := compile(t, in, engine.DefaultOptions())
	opt := engine.DefaultOptions()
	opt.Simplified = true
	simple, _ := compile(t, in, opt)
	if simple.Graph.Len() >= full.Graph.Len() {
		t.Errorf("%d nodes, simplified %d", full.Graph.Len(), simple.Graph.Len())
	}
}

// A graph file is drawn as written: nothing is merged, added or removed.
func TestCompileGraphFile(t *testing.T) {
	t.Parallel()
	source := writeFile(t, "g.tvg.json", `{"aws_lb.a": ["aws_lb.b"], "aws_lb.b": ["aws_lb.a", "aws_lambda_function.f"]}`)
	opt := engine.DefaultOptions()
	opt.Annotations = writeFile(t, "a.yml", "connect:\n  aws_lb.b:\n    - aws_lambda_function.f: calls\n    - aws_lb.none: x\n")
	st, report := compile(t, engine.Input{Source: source}, opt)
	if got := graph.PyRepr(st.Graph.ToValue()); got !=
		"{'aws_lb.a': ['aws_lb.b'], 'aws_lb.b': ['aws_lb.a', 'aws_lambda_function.f'], 'aws_lambda_function.f': []}" {
		t.Errorf("graph %s", got)
	}
	if st.BidirectionalEdges.Len() != 1 || report.Kind != engine.KindGraph || len(report.Warnings) != 1 {
		t.Errorf("%d two-way links, report %+v", st.BidirectionalEdges.Len(), report)
	}
}

func TestCompileErrors(t *testing.T) {
	t.Parallel()
	for name, source := range map[string]string{
		"no file":             filepath.Join(t.TempDir(), "none.json"),
		"no base graph":       writeFile(t, "t.json", `{"all_resource": {}}`),
		"no cloud provider":   writeFile(t, "t.json", `{"all_resource": {}, "original_graphdict": {}, "original_metadata": {}}`),
		"not JSON":            writeFile(t, "t.json", `{`),
		"more than one graph": writeFile(t, "t.json", `{"aws_a.b": [], "google_a.b": []}`),
	} {
		if st, _, err := engine.Compile(t.Context(), engine.Input{Source: source}, engine.DefaultOptions()); err == nil || st != nil {
			t.Errorf("%s: no error", name)
		}
	}
	opt := engine.DefaultOptions()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := engine.Compile(ctx, engine.Input{Source: dump(t, "")}, opt); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}
