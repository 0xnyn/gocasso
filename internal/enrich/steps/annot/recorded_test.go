package annot

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
)

// TestRecorded replays calls of the reference's functions and compares results,
// changes to the state, warnings and error messages, with the order of all keys.
//
// The recording holds every call that the reference's own tests make
// (annotations_unit_test, test_annotation_merge, test_annotation_name_resolution,
// test_graph_flows, test_graph_annotation_attributes, test_edge_label_targets,
// test_flow_badges, test_agentcore, test_ai_annotations), its example annotation
// files, and random input, malformed input included.
func TestRecorded(t *testing.T) {
	counts := map[string]int{}
	for i, c := range readCases(t, recording("testdata/cases.jsonl.gz", "GOCASSO_ANNOT_CASES")) {
		op, _ := c.GetStr("op")
		counts[op]++
		var warnings []string
		got, err := replay(t, op, c.GetDict("args").DeepCopy(), func(w string) { warnings = append(warnings, w) })
		fail := func(format string, args ...any) {
			t.Helper()
			t.Errorf("case %d, %s:\nargs %.3000s", i, op, text(c.Get("args")))
			t.Errorf(format, args...)
		}
		var invalid *InvalidError
		errors.As(err, &invalid)
		if want, ok := c.GetStr("invalid"); ok {
			if invalid == nil || invalid.Message != want {
				fail(" got error %v\nwant error %s", err, want)
			}
		} else if c.Has("crash") {
			if err == nil || invalid != nil {
				fail(" got %s, %v\nwant a crash: %s", text(got), err, text(c.Get("crash")))
			}
		} else if err != nil || text(got) != text(c.Get("out")) {
			fail(" got %s, %v\nwant %s", text(got), err, text(c.Get("out")))
		}
		if !c.Has("crash") && text(graph.NewStrList(warnings...)) != text(c.Get("warnings")) {
			fail(" got warnings %q\nwant %s", warnings, text(c.Get("warnings")))
		}
	}
	t.Log(counts)
}

// text is v as JSON. The keys of a state are sorted, as State has an order of
// its own for them; all others stay in order.
func text(v graph.Value) string {
	if l, ok := v.(*graph.List); ok && len(l.Items) == 2 {
		return text(l.Items[0]) + text(l.Items[1])
	}
	if d, ok := v.(*graph.Dict); ok && d.Has("graphdict") {
		keys, sorted := d.Keys(), &graph.Dict{}
		slices.Sort(keys)
		for _, k := range keys {
			sorted.Set(k, d.Get(k))
		}
		v = sorted
	}
	return string(graph.EncodeJSON(v, graph.JSONFormat{}))
}

func replay(t *testing.T, op string, args *graph.Dict, warn Warn) (out graph.Value, err error) {
	t.Helper()
	st, err := enrich.FromDict(args.GetDict("state"))
	if err != nil {
		t.Fatal(err)
	}
	provider := st.Provider()
	if provider == "" {
		provider = "aws"
	}
	p, err := rules.Lookup(provider)
	if err != nil {
		t.Fatal(err)
	}
	env := enrich.Env{Rules: p, Warnings: func(w enrich.Warning) { warn(w.Message) }}
	state := func(err error) (graph.Value, error) {
		st.CodePath = nil
		return st.Dict(), err
	}
	warned := func(warnings []string, err error) (graph.Value, error) {
		s, err := state(err)
		return graph.NewList(graph.NewStrList(warnings...), s), err
	}

	switch op {
	case "merge":
		return wrap(MergeAnnotations(args.GetDict("ai"), args.GetDict("user"), args.GetDict("cli"), warn))
	case "add_annotations":
		return state(AddAnnotations(t.Context(), st, env))
	case "apply_ai":
		return state(ApplyAIAnnotations(st, args.GetDict("ai"), warn))
	case "resolve":
		return wrap(ResolveAnnotationNames(args.GetDict("annotations"), st, p))
	case "modify":
		return state(func() (err error) {
			defer catch(&err)
			modifyNodes(st, args.GetDict("annotations"), warn)
			modifyMetadata(st, args.GetDict("annotations"), warn)
			return nil
		}())
	case "badges":
		b, err := FlowBadges(args.Get("flows"))
		return badgesValue(b), err
	case "check_flows":
		return nil, CheckFlows(args.Get("flows"))
	case "flow_warnings":
		w, err := FlowWarnings(args.Get("flows"), st.Graph)
		return graph.NewStrList(w...), err
	case "edge_labels_to_connect":
		return wrap(EdgeLabelsToConnect(args.Get("labels")))
	case "apply_edge_labels":
		return warned(ApplyEdgeLabels(st, args.Get("connect")))
	case "check_updates":
		what, _ := args.GetStr("what")
		return nil, CheckAttributeUpdates(args.Get("update"), what)
	case "apply_updates":
		return warned(ApplyAttributeUpdates(st, args.Get("update")))
	case "load":
		return replayLoad(t, args, st.Graph, warn)
	case "closest":
		name, _ := args.GetStr("name")
		nodes, err := graph.NamesFromValue(args.Get("nodes"))
		return graph.Str(closestNode(name, nodes.Slice())), err
	case "ratio":
		word, _ := args.GetStr("word")
		m, ratios := newMatcher(word), graph.NewList()
		for _, a := range args.GetList("against").Items {
			ratios.Append(graph.Float(m.ratio(string(a.(graph.Str)))))
		}
		return ratios, nil
	case "host":
		defer catch(&err)
		return graph.Str(outsideHost(args.Get("url"))), nil
	case "inject":
		dir := t.TempDir()
		for name, content := range args.GetDict("files").All() {
			write(t, filepath.Join(dir, name), string(content.(graph.Str)))
		}
		write(t, filepath.Join(dir, ".git", "HEAD"), "")
		st.CodePath = graph.Str(dir)
		env.Warnings = func(w enrich.Warning) {
			if strings.HasPrefix(w.Message, "cannot read") {
				if strings.Contains(w.Message, "unsupported") {
					return // date.yaml, on which the reference is silent
				}
				w.Message = "cannot read" // JSON errors have other texts in Go
			}
			warn(w.Message)
		}
		return state(InjectAgentcoreProject(t.Context(), st, env))
	case "enrich":
		return state(EnrichAgentcore(st, func(node string) string { return "P\n" + node }))
	}
	t.Fatalf("unknown op %s", op)
	return nil, nil
}

// wrap makes a Value of a *Dict that may be nil.
func wrap(d *graph.Dict, err error) (graph.Value, error) {
	if d == nil {
		return nil, err
	}
	return d, err
}

func badgesValue(b Badges) graph.Value {
	ints := func(steps []int) *graph.List {
		l := graph.NewList()
		for _, s := range steps {
			l.Append(graph.Int(s))
		}
		return l
	}
	nodes, edges, legend := &graph.Dict{}, graph.NewList(), graph.NewList()
	for node, steps := range b.Nodes.All() {
		nodes.Set(node, ints(steps))
	}
	for _, e := range b.Edges {
		edges.Append(graph.NewList(graph.NewStrList(e.From, e.To), ints(e.Steps)))
	}
	for _, e := range b.Legend {
		legend.Append(dict("step_number", graph.Int(e.Step), "flow_name", graph.Str(e.Flow),
			"description", e.Description, "xlabel", e.XLabel, "detail", e.Detail, "color", e.Color))
	}
	return graph.NewList(nodes, edges, legend)
}

func replayLoad(t *testing.T, args *graph.Dict, g *graph.Graph, warn Warn) (graph.Value, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "a.yml")
	if content, ok := args.GetStr("text"); ok {
		write(t, path, content)
	}
	d, err := LoadGraphAnnotations(path, g, DecodeYAML, func(w string) { warn(strings.ReplaceAll(w, path, "PATH")) })
	var invalid *InvalidError
	if errors.As(err, &invalid) {
		invalid.Message = strings.ReplaceAll(invalid.Message, graph.PyRepr(graph.Str(path)), "'PATH'")
		invalid.Message = strings.ReplaceAll(invalid.Message, path, "PATH")
	}
	return wrap(d, err)
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
