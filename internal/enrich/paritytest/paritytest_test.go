package paritytest

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/pipeline"
	"github.com/0xnyn/gocasso/internal/graph"
)

const goldenCases = 41

// mustPass fails the test unless every case passed: Check only skips a case that
// is pending.
func mustPass(t *testing.T, r Report) {
	t.Helper()
	if r.Status() != Pass {
		t.Errorf("not all passed: %s", r.Scoreboard())
	}
}

// TestSteps is the parity suite: every step on every golden case, from the
// oracle's state before it.
func TestSteps(t *testing.T) {
	t.Parallel()
	for _, s := range pipeline.Steps() {
		t.Run(s.Name, func(t *testing.T) {
			t.Parallel()
			r, err := RunStep(t.Context(), s.Name)
			if err != nil {
				t.Fatal(err)
			}
			r.Check(t)
			mustPass(t, r)
		})
	}
}

// The tests below are about the harness itself.

// recordedState is a "step" that replaces the state with the oracle's.
func recordedState(step int) func(*Case) enrich.Step {
	return func(c *Case) enrich.Step {
		return func(_ context.Context, st *enrich.State, _ enrich.Env) error {
			after, err := c.State(step)
			if err != nil {
				return err
			}
			*st = *after
			return nil
		}
	}
}

// The oracle's own states must pass for every step and case, in strict order
// too. This validates loader, State, codec and comparison together: the state
// compared went through all of them, the expectation only through the decoder.
func TestOracleStatesPass(t *testing.T) {
	t.Parallel()
	total := 0
	for _, s := range pipeline.Steps() {
		r, err := RunStep(t.Context(), s.Name, WithStepFor(recordedState(s.Number)))
		if err != nil {
			t.Fatal(err)
		}
		passed, strict, n := r.Count("")
		total += passed
		if passed != goldenCases || strict != goldenCases || n != goldenCases || r.Status() != Pass {
			t.Error(r.Scoreboard())
			for _, c := range r.Results {
				if c.Status != Pass {
					t.Error(c.Explain())
				}
			}
		}
	}
	t.Logf("%d of %d step results pass", total, LastStep*goldenCases)
}

// A step that does nothing must pass exactly where the oracle recorded no
// change of content, and fail everywhere else.
func TestDoingNothingFailsWhereTheReferenceDoesSomething(t *testing.T) {
	t.Parallel()
	cases, err := Cases()
	if err != nil {
		t.Fatal(err)
	}
	passed, failed := 0, 0
	nothing := func(context.Context, *enrich.State, enrich.Env) error { return nil }
	for _, s := range pipeline.Steps() {
		r, err := RunStep(t.Context(), s.Name, WithStep(nothing))
		if err != nil {
			t.Fatal(err)
		}
		for i, c := range cases {
			after, err := c.snapshot(s.Number)
			if err != nil {
				t.Fatal(err)
			}
			got := r.Results[i]
			quiet := len(after.changed) == 0
			// Changed is by text, so it includes changes of order alone.
			if quiet && !got.StrictOrder() || !quiet && got.StrictOrder() {
				t.Errorf("step %s: changed %v, but: %s", s.Name, slices.Sorted(maps.Keys(after.changed)), got.Explain())
			}
			if got.Status == Pass {
				passed++
			} else {
				failed++
			}
		}
	}
	t.Logf("%d pass, %d fail", passed, failed)
	if failed < 200 {
		t.Errorf("only %d failures", failed)
	}
}

// Exporting the oracle's last state must reproduce the golden files.
func TestExportOfOracleStates(t *testing.T) {
	t.Parallel()
	cases, err := Cases()
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != goldenCases {
		t.Errorf("%d cases, want %d", len(cases), goldenCases)
	}
	for _, c := range cases {
		st, err := c.State(LastStep)
		if err != nil {
			t.Fatal(err)
		}
		d, err := c.CheckExport(st)
		if err != nil {
			t.Fatal(err)
		}
		if !d.Equal() {
			t.Errorf("%s:\n%s", c.Name, d)
		}
		// Finish is the oracle's step 19.
		pipeline.Finish(st)
		sorted, err := c.snapshot(LastStep + 1)
		if err != nil {
			t.Fatal(err)
		}
		if d := compareStates(st.Dict(), sorted.state); !d.Equal() || len(d.Order) > 0 {
			t.Errorf("%s: after sorting: %v\n%s", c.Name, d.Order, d)
		}
	}
}

func TestDamageIsReported(t *testing.T) {
	t.Parallel()
	const node = "aws_sqs_queue.order_processing"
	tests := map[string]struct {
		damage func(st *enrich.State)
		want   []string
	}{
		"node removed": {
			func(st *enrich.State) { st.Graph.Delete(node) },
			[]string{"graphdict (left alone by the reference): node missing: " + node + " -> ["},
		},
		"node added": {
			func(st *enrich.State) { st.Graph.SetLinks("aws_x.y", "aws_z.a") },
			[]string{"graphdict (left alone by the reference): node extra: aws_x.y -> [aws_z.a]"},
		},
		"link replaced": {
			func(st *enrich.State) { st.Graph.Get(node).SetAt(0, "aws_x.y") },
			[]string{"graphdict (left alone by the reference): " + node + ": links missing [aws_", "links extra [aws_x.y]"},
		},
		"link doubled": {
			func(st *enrich.State) { st.Graph.Get(node).Append(st.Graph.Get(node).At(0)) },
			[]string{"graphdict (left alone by the reference): " + node + ": links extra [aws_"},
		},
		"type of a value": {
			func(st *enrich.State) { st.NodeMeta(node).Set("name", graph.Bool(true)) },
			[]string{"meta_data", "['" + node + "']['name'] is True, want '"},
		},
		"attribute removed": {
			func(st *enrich.State) { st.NodeMeta(node).Delete("name") },
			[]string{"['" + node + "']['name'] missing, want '"},
		},
		"attribute added": {
			func(st *enrich.State) { st.NodeMeta(node).Set("new", nil) },
			[]string{"['" + node + "']['new'] extra, is None"},
		},
		"plan modified": {
			func(st *enrich.State) { st.Plan.Set("format_version", graph.Float(1.2)) },
			[]string{"plandata (left alone by the reference): ['format_version'] is 1.2, want '1.2'"},
		},
		"side table removed": {
			func(st *enrich.State) { st.OriginalMeta = nil },
			[]string{"original_metadata (left alone by the reference): missing"},
		},
		"key added": {
			func(st *enrich.State) { st.Extras.Set("surprise", graph.Int(1)) },
			[]string{"surprise (left alone by the reference): should not exist"},
		},
		"other set": {
			func(st *enrich.State) {
				st.BidirectionalEdges = graph.NewSet(graph.NewSet(graph.Str("a"), graph.Str("b")))
			},
			[]string{`bidirectional_edges: item extra: {"$set": ["a", "b"]}`, "bidirectional_edges: item missing: "},
		},
		"panic": {
			func(*enrich.State) { panic("oops") },
			[]string{"panic: oops", "paritytest_test.go"},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			right := recordedState(15)
			r, err := RunStep(t.Context(), "find_bidirectional_links", OnlyCases("aws/sns-sqs-lambda"),
				WithStepFor(func(c *Case) enrich.Step {
					return func(ctx context.Context, st *enrich.State, env enrich.Env) error {
						if err := right(c)(ctx, st, env); err != nil {
							return err
						}
						tt.damage(st)
						return nil
					}
				}))
			if err != nil {
				t.Fatal(err)
			}
			if r.Status() == Pass {
				t.Fatal("damaged state passes")
			}
			got := r.Results[0].Explain()
			t.Log(got)
			for _, want := range tt.want {
				if !strings.Contains(got, want) {
					t.Errorf("%q is not in the explanation", want)
				}
			}
			if name != "panic" && len(r.Results[0].Diff.Content) > 4 {
				t.Errorf("%d differences for one change", len(r.Results[0].Diff.Content))
			}
		})
	}
}

func TestOrderIsReportedApart(t *testing.T) {
	t.Parallel()
	right := recordedState(14)
	r, err := RunStep(t.Context(), "reverse_relations", OnlyCases("aws/wordpress"),
		WithStepFor(func(c *Case) enrich.Step {
			return func(ctx context.Context, st *enrich.State, env enrich.Env) error {
				if err := right(c)(ctx, st, env); err != nil {
					return err
				}
				first := st.Graph.Keys()[0]
				links := st.Graph.Get(first)
				st.Graph.Delete(first)
				st.Graph.Set(first, links)
				return nil
			}
		}))
	if err != nil {
		t.Fatal(err)
	}
	got := r.Results[0]
	if got.Status != Pass || got.StrictOrder() || !slices.Equal(got.Diff.Order, []string{"graphdict"}) {
		t.Errorf("%s, order differs in %v", got.Explain(), got.Diff.Order)
	}
}

func TestUnportedStepsNeverPass(t *testing.T) {
	t.Parallel()
	noStep := WithStep(nil)
	r, err := RunStep(t.Context(), "add_relations", noStep)
	if err != nil {
		t.Fatal(err)
	}
	passed, _, total := r.Count("")
	if r.Status() != NotImplemented || passed != 0 || total != goldenCases ||
		!errors.Is(r.Results[0].Err, enrich.ErrNotImplemented) || !strings.Contains(r.Scoreboard(), "not implemented") {
		t.Errorf("%s: %d passed", r.Scoreboard(), passed)
	}
	r, err = RunSteps(t.Context(), 1, LastStep, noStep)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status() != NotImplemented {
		t.Errorf("pipeline: %s", r.Scoreboard())
	}
	if _, err := RunStep(t.Context(), "nonsense"); err == nil {
		t.Error("an unknown step runs")
	}
	if _, err := RunStep(t.Context(), "add_relations", OnlyCases("aws/nonsense")); err == nil {
		t.Error("a run without cases succeeds")
	}
}

// Running all steps compares the export as well.
func TestPipelineChecksTheExport(t *testing.T) {
	t.Parallel()
	r, err := RunSteps(t.Context(), 3, LastStep, WithStepFor(recordedState(LastStep)))
	if err != nil {
		t.Fatal(err)
	}
	if passed, _, _ := r.Count(""); passed != goldenCases {
		t.Error(r.Scoreboard())
	}
	r, err = RunSteps(t.Context(), 3, LastStep, WithStepFor(recordedState(LastStep-10)), OnlyCases("aws/bastion"))
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Results[0]; !slices.ContainsFunc(got.Diff.Content, func(l string) bool {
		return strings.HasPrefix(l, "expected.json: ")
	}) {
		t.Errorf("a wrong final graph is not compared with expected.json: %s", got.Explain())
	}
}

// Every key that any step writes has a field in State, except one flag.
func TestStateHasAFieldForEveryKeyStepsWrite(t *testing.T) {
	t.Parallel()
	cases, err := Cases()
	if err != nil {
		t.Fatal(err)
	}
	written, extras := map[string]bool{}, map[string]bool{}
	for _, c := range cases {
		for step := range LastStep + 2 {
			s, err := c.snapshot(step)
			if err != nil {
				t.Fatal(err)
			}
			maps.Copy(written, s.changed)
		}
		st, err := c.State(LastStep)
		if err != nil {
			t.Fatal(err)
		}
		for key := range st.Extras.All() {
			extras[key] = true
		}
	}
	t.Logf("written by steps: %v", slices.Sorted(maps.Keys(written)))
	t.Logf("kept in Extras: %v", slices.Sorted(maps.Keys(extras)))
	for key := range written {
		if extras[key] && key != "_gcp_igm_zones_processed" {
			t.Errorf("steps write %q, which has no field", key)
		}
	}
}

// TestPipeline is the whole proof: all steps in a row from each case's input,
// compared after every step, then the export.
func TestPipeline(t *testing.T) {
	t.Parallel()
	p, err := RunPipeline(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	p.Check(t)
	for _, r := range p.Reports() {
		mustPass(t, r)
	}
	if n := len(p.Export.Results); n != goldenCases {
		t.Errorf("%d cases", n)
	}
	if n := len(p.Recaptured.Results); n != 5 {
		t.Errorf("%d stale cases", n)
	}
}

// A fresh run copies the base graph, where a replay shares its links with the
// graph that the steps change. The result is the same: here nothing is shared.
func TestPipelineWithoutTheSharingOfAReplay(t *testing.T) {
	t.Parallel()
	r, err := RunSteps(t.Context(), 1, LastStep)
	if err != nil {
		t.Fatal(err)
	}
	r.Check(t)
	mustPass(t, r)
}

// A mistake in one step is reported for that step, the steps after it and the
// export, and nothing before.
func TestPipelineNamesTheFirstDivergence(t *testing.T) {
	t.Parallel()
	const caseName = "aws/bastion"
	damage := func(step int, st *enrich.State) {
		if step == 9 {
			st.Graph.Set("aws_x.y", graph.NewNames())
		}
	}
	p, err := RunPipeline(t.Context(), OnlyCases(caseName), func(c *config) { c.after = damage })
	if err != nil {
		t.Fatal(err)
	}
	if got := p.FirstDivergence(caseName); got != "pipeline 09 detect_and_set_counts" {
		t.Errorf("first divergence %q", got)
	}
	for i, r := range p.Steps {
		if want := i+1 < 9; (r.Status() == Pass) != want {
			t.Errorf("%s: %s", r.Title, r.Status())
		}
	}
	if p.Export.Status() != Fail {
		t.Errorf("export: %s", p.Export.Status())
	}

	p, err = RunPipeline(t.Context(), OnlyCases(caseName), func(c *config) {
		c.after = func(step int, _ *enrich.State) {
			if step == 9 {
				panic("oops")
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.Steps[7].Status() != Pass || p.Steps[8].Status() != Error || p.Export.Status() != Error {
		t.Errorf("after a panic: %s, %s, %s", p.Steps[7].Status(), p.Steps[8].Status(), p.Export.Status())
	}
}

// The sharing that FromReplay copies from the reference matters in one case:
// step 3 changes the "original" graph there.
func TestReplaySharingIsNeeded(t *testing.T) {
	t.Parallel()
	const caseName = "aws/sns-sqs-lambda"
	unshare := func(step int, st *enrich.State) {
		if step == 2 {
			st.OriginalGraph = st.OriginalGraph.Clone()
		}
	}
	p, err := RunPipeline(t.Context(), OnlyCases(caseName), func(c *config) { c.after = unshare })
	if err != nil {
		t.Fatal(err)
	}
	if got := p.FirstDivergence(caseName); got != "pipeline 03 handle_special_cases" {
		t.Errorf("first divergence %q", got)
	}
}
