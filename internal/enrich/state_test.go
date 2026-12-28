package enrich

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/graph"
)

func decode(t *testing.T, text string) *graph.Dict {
	t.Helper()
	v, err := graph.DecodeDump([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return v.(*graph.Dict)
}

func state(t *testing.T, text string) *State {
	t.Helper()
	st, err := FromDict(decode(t, text))
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestStateKeepsEverything(t *testing.T) {
	t.Parallel()
	const text = `{"graphdict": {"a.b": ["c.d", "c.d"]}, "node_list": ["a.b"], "hidden": {}, "annotations": null,` +
		` "zeta": [1, 1.0, null], "auto_grouped_resources": {"$set": ["x"]}, "alpha": {"$set": []}, "badges": {}}`
	d := decode(t, text)
	st := state(t, text)
	if !graph.PyEqual(st.Dict(), d) || st.Dict().Len() != d.Len() {
		t.Errorf("state holds %s", graph.PyRepr(st.Dict()))
	}
	if got := strings.Join(st.Extras.Keys(), " "); got != "annotations zeta alpha" {
		t.Errorf("extras = %s", got)
	}
	if st.Badges == nil || st.Annotations != nil || st.ConsolidatedInto != nil {
		t.Error("present and absent keys are mixed up")
	}
	c := st.Clone()
	c.Graph.Get("a.b").Append("e.f")
	c.Extras.GetList("zeta").Append(nil)
	if st.Graph.EdgeCount() != 2 || len(st.Extras.GetList("zeta").Items) != 3 {
		t.Error("a clone shares values with its original")
	}
}

func TestFromDictRefusesOtherTypes(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		`{"graphdict": []}`, `{"graphdict": {"a": "b"}}`, `{"meta_data": []}`, `{"node_list": [1]}`,
		`{"bidirectional_edges": ["not a set"]}`,
	} {
		if _, err := FromDict(decode(t, text)); err == nil {
			t.Errorf("%s is accepted", text)
		}
	}
}

func TestHiddenTypes(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		`{}`:                     "",
		`{"hidden": {}}`:         "",
		`{"hidden": ["a", "b"]}`: "a b",
		`{"hidden": {"k": "v"}}`: "k",
	} {
		if got := strings.Join(state(t, text).HiddenTypes(), " "); got != want {
			t.Errorf("%s: %q, want %q", text, got, want)
		}
	}
}

func TestNodeOperations(t *testing.T) {
	t.Parallel()
	const text = `{"graphdict": {"a": ["b", "c", "b"], "b": ["a"], "c": []}, "meta_data": {"b": {"n": 1}, "c": {}}}`
	for name, tt := range map[string]struct {
		do   func(*State)
		want string
	}{
		"delete": {
			func(s *State) { s.DeleteNode("b", true, true) },
			`{'graphdict': {'a': ['c', 'b'], 'c': []}, 'meta_data': {'c': {}}}`,
		},
		"delete key only": {
			func(s *State) { s.DeleteNode("b", false, false) },
			`{'graphdict': {'a': ['b', 'c', 'b'], 'c': []}, 'meta_data': {'b': {'n': 1}, 'c': {}}}`,
		},
		"rename": {
			func(s *State) { s.RenameNode("b", "x", true, true) },
			`{'graphdict': {'a': ['x', 'c', 'b'], 'c': [], 'x': ['a']}, 'meta_data': {'c': {}, 'x': {'n': 1}}}`,
		},
		"rename over": {
			func(s *State) { s.RenameNode("b", "c", false, false) },
			`{'graphdict': {'a': ['b', 'c', 'b'], 'c': ['a']}, 'meta_data': {'b': {'n': 1}, 'c': {}}}`,
		},
		"rename nothing": {
			func(s *State) { s.RenameNode("z", "x", true, true) },
			`{'graphdict': {'a': ['b', 'c', 'b'], 'b': ['a'], 'c': []}, 'meta_data': {'b': {'n': 1}, 'c': {}}}`,
		},
		"remove link": {
			func(s *State) {
				if !s.RemoveLink("a", "b") || s.RemoveLink("a", "z") || s.RemoveLink("z", "a") {
					t.Error("RemoveLink reports the wrong thing")
				}
			},
			`{'graphdict': {'a': ['c', 'b'], 'b': ['a'], 'c': []}, 'meta_data': {'b': {'n': 1}, 'c': {}}}`,
		},
	} {
		st := state(t, text)
		tt.do(st)
		if got := graph.PyRepr(st.Dict()); got != tt.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, tt.want)
		}
	}
}

func TestNewEnv(t *testing.T) {
	t.Parallel()
	st := state(t, `{"graphdict": {}, "provider_detection": {"primary_provider": "aws"}}`)
	env, err := NewEnv(st)
	if err != nil {
		t.Fatal(err)
	}
	if env.Rules.Name != "aws" || env.Options.MaxNodes != 10000 {
		t.Errorf("env = %s, %+v", env.Rules.Name, env.Options)
	}
}

func TestTFVarsFrom(t *testing.T) {
	t.Parallel()
	got := TFVarsFrom([]string{"HOME=/x", "TF_VAR_region=eu=west", "TF_VAR_empty=", "tf_var_no=1"})
	if len(got) != 2 || got["region"] != "eu=west" || got["empty"] != "" {
		t.Errorf("got %v", got)
	}
}

func TestFromReplay(t *testing.T) {
	t.Parallel()
	const text = `{"all_resource": {"main.tf": [{"aws_a": {"b": {}}}]}, "graphdict": "left from a crash",
		"original_graphdict": {"aws_a.b": []}, "original_metadata": {"aws_a.b": {"n": 1}},
		"bidirectional_edges": "{frozenset()}", "auto_grouped_resources": "{'x'}",
		"varfile_values": {"v": 1}, "codepath": ["."]}`
	st, err := FromReplay(decode(t, text))
	if err != nil {
		t.Fatal(err)
	}
	if st.BidirectionalEdges != nil || st.AutoGrouped != nil || st.VarFileValues.Len() != 1 || st.CodePath == nil {
		t.Errorf("state holds %s", graph.PyRepr(st.Dict()))
	}
	if err := st.DetectProvider(); err != nil || st.Provider() != "aws" {
		t.Errorf("provider %q, %v", st.Provider(), err)
	}
	// The outer dicts are copies, what is in them is shared.
	st.Graph.Get("aws_a.b").Append("aws_c.d")
	st.NodeMeta("aws_a.b").Set("n", graph.Int(2))
	st.Graph.SetLinks("aws_e.f")
	st.Meta.Set("aws_e.f", nil)
	const want = "{'original_graphdict': {'aws_a.b': ['aws_c.d']}, 'original_metadata': {'aws_a.b': {'n': 2}}}"
	got := &graph.Dict{}
	got.Set("original_graphdict", st.OriginalGraph.ToValue())
	got.Set("original_metadata", st.OriginalMeta)
	if graph.PyRepr(got) != want {
		t.Errorf("got  %s\nwant %s", graph.PyRepr(got), want)
	}
	for _, bad := range []string{`{"aws_a.b": []}`, `{"all_resource": {}}`, `{"all_resource": {}, "original_graphdict": {}}`} {
		if _, err := FromReplay(decode(t, bad)); err == nil {
			t.Errorf("%s is accepted", bad)
		}
	}
}

func TestApply(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	var warned []Warning
	env := Env{Warnings: func(w Warning) { warned = append(warned, w) }}
	s := StepInfo{Number: 5, Name: "x", Run: func(_ context.Context, _ *State, env Env) error {
		env.Warnf("x", "%d links", 2)
		return boom
	}}
	if err := s.Apply(t.Context(), nil, env); !errors.Is(err, boom) || !strings.Contains(err.Error(), "step 05 x") {
		t.Errorf("error = %v", err)
	}
	if len(warned) != 1 || warned[0] != (Warning{"x", "2 links"}) {
		t.Errorf("warnings = %v", warned)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := s.Apply(ctx, nil, env); !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want Canceled", err)
	}
	if err := (StepInfo{Number: 5, Name: "x"}).Apply(t.Context(), nil, env); !errors.Is(err, ErrNotImplemented) {
		t.Errorf("error = %v, want ErrNotImplemented", err)
	}
	s.Run = func(context.Context, *State, Env) error { panic("oops") }
	var crash *PanicError
	if err := s.Apply(t.Context(), nil, env); !errors.As(err, &crash) || crash.Value != "oops" || len(crash.Stack) == 0 ||
		!strings.Contains(err.Error(), "step 05 x: panic: oops") {
		t.Errorf("error = %v, want a PanicError", err)
	}
	env.Warnings = nil
	env.Warnf("x", "discarded")
	if _, err := NewEnv(&State{}); err == nil {
		t.Error("an environment without provider")
	}
}

// With the correction of KW-75 the planned instances decide on the provider, as
// they do for the base graph, and not the blocks in the source.
func TestProviderOfThePlan(t *testing.T) {
	t.Parallel()
	const text = `{"all_resource": {"main.tf": [{"google_storage_bucket": {"a": {}}}, {"google_storage_bucket": {"b": {}}}, {"aws_sqs_queue": {"q": {"count": 3}}}]},
		"original_graphdict": {}, "original_metadata": {}, "tf_resources_created": [
		{"address": "google_storage_bucket.a", "mode": "managed", "type": "google_storage_bucket"},
		{"address": "aws_sqs_queue.q[0]", "mode": "managed", "type": "aws_sqs_queue"},
		{"address": "aws_sqs_queue.q[1]", "mode": "managed", "type": "aws_sqs_queue"},
		{"address": "data.google_project.p", "mode": "data", "type": "google_project"}]}`
	for want, set := range map[string]Corrections{"gcp": CompatCorrections(), "aws": CompatCorrections().With(KW75)} {
		st, err := FromReplay(decode(t, text))
		if err != nil {
			t.Fatal(err)
		}
		st.UseCorrections(set)
		if err := st.DetectProvider(); err != nil || st.Provider() != want {
			t.Errorf("%v: provider %q, %v; want %s", set.IDs(), st.Provider(), err, want)
		}
		if got := st.CorrectionReport().Changed; len(got) != set.Len() {
			t.Errorf("%v: changed %v", set.IDs(), got)
		}
	}
}
