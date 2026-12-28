package ai

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/annot"
	"github.com/0xnyn/gocasso/internal/graph"
)

// orders is the sample of the reference's tests.
const orders = `{
	"graphdict": {
		"aws_lambda_function.api": ["aws_dynamodb_table.orders"],
		"aws_dynamodb_table.orders": [],
		"aws_secretsmanager_secret.db_creds": []
	},
	"meta_data": {"aws_lambda_function.api": {"tags": {"app": "orders"}}},
	"provider_detection": {"primary_provider": "aws"}
}`

func parse(t *testing.T, reply string, st *enrich.State) (Suggestion, []Dropped) {
	t.Helper()
	s, dropped, err := Parse(reply, st)
	if err != nil {
		t.Fatal(err)
	}
	return s, dropped
}

func hasDrop(dropped []Dropped, section, text string) bool {
	return slices.ContainsFunc(dropped, func(d Dropped) bool {
		return d.Section == section && strings.Contains(d.String(), text)
	})
}

const good = `format: "0.2"
title: "Serverless Order Processing"
add:
  tv_aws_users.users:
    label: "End Users"
connect:
  tv_aws_users.users:
    - aws_lambda_function.api: "Sends orders"
  aws_lambda_function.api:
    - aws_dynamodb_table.orders: "Persists order records"
    - aws_secretsmanager_secret.db_creds: "Reads DB credentials"
flows:
  order:
    description: "An order"
    color: "#336699"
    steps:
      - resource: tv_aws_users.users
        xlabel: Request
      - resource: aws_lambda_function.api -> aws_dynamodb_table.orders
        detail: Stored
      - resource: aws_lambda_function.api -> aws_secretsmanager_secret.db_creds
`

func TestParseAndApply(t *testing.T) {
	st := stateOf(t, orders)
	s, dropped := parse(t, good, st)
	if len(dropped) != 2 || !hasDrop(dropped, "connect", "no such arrow") || !hasDrop(dropped, "flows", "step 3 of order") {
		t.Errorf("dropped %q", dropped)
	}
	if got, want := s.Summary(), "a title, 1 arrow label, 1 actor, 1 flow"; got != want {
		t.Errorf("summary %q, want %q", got, want)
	}
	applied, dropped, err := s.Apply(st)
	if err != nil || len(dropped) != 0 {
		t.Fatal(dropped, err)
	}
	if fmt.Sprint(applied) != fmt.Sprint(s) {
		t.Errorf("applied %v, want %v", applied, s)
	}
	if got := st.Graph.Get("tv_aws_users.users").Slice(); !slices.Equal(got, []string{"aws_lambda_function.api"}) {
		t.Errorf("the actor links to %q", got)
	}
	want := `{'aws_lambda_function.api': {'tags': {'app': 'orders'}, 'edge_labels': [{'aws_dynamodb_table.orders': 'Persists order records'}]}, ` +
		`'tv_aws_users.users': {'label': 'End Users', 'edge_labels': [{'aws_lambda_function.api': 'Sends orders'}]}}`
	if got := graph.PyRepr(st.Meta); got != want {
		t.Errorf("metadata\n%s\nwant\n%s", got, want)
	}
	if title, _ := st.Annotations.GetStr("title"); title != "Serverless Order Processing" {
		t.Errorf("title %q", title)
	}
	if err := annot.CheckFlows(st.Annotations.Get("flows")); err != nil {
		t.Error(err)
	}
	if found, err := annot.FlowWarnings(st.Annotations.Get("flows"), st.Graph); err != nil || len(found) != 0 {
		t.Error(found, err)
	}
}

// Everything the reference let through that changes the graph, and every other
// thing a suggestion may not have, is dropped with a reason (KW-43).
func TestDropped(t *testing.T) {
	st := stateOf(t, `{
		"graphdict": {
			"aws_vpc.v": ["aws_lb.a"], "aws_lb.a": ["aws_iam_group.of_services"],
			"aws_x.w[\"*.a\"]": ["aws_lb.a"], "tv_aws_internet.internet": ["aws_lb.a"]
		},
		"meta_data": {}, "provider_detection": {"primary_provider": "aws"}
	}`)
	for _, c := range []struct{ reply, section, want string }{
		{`remove: ["aws_*"]`, "remove", "aws_*: a suggestion cannot remove anything"},
		{"remove: aws_lb.a", "remove", "cannot remove"},
		{"disconnect: {aws_vpc.v: [aws_lb.a]}", "disconnect", "aws_vpc.v: a suggestion cannot disconnect"},
		{`update: {"aws_*": {label: x}}`, "update", "aws_*: a suggestion cannot update"},
		{"add: {aws_instance.new: {}}", "add", "aws_instance.new: only these can be added: tv_aws_client"},
		{"add: [aws_instance.new]", "add", "only these"},
		{"add: {tv_aws_users.users: {}}", "add", "has no arrow to a resource"},
		{"add: {tv_aws_users.users: {iconsize: 9}}", "add", "only a label can be set, not iconsize"},
		{"add: {tv_aws_users.users: {}}\nconnect: {tv_aws_users.users: [aws_vpc.v]}", "connect", "aws_vpc.v is a box"},
		{"add: {tv_aws_users.users: {}}\nconnect: {aws_lb.a: [tv_aws_users.users: x]}", "connect", "tv_aws_users.users is not in the diagram"},
		{"add: {tv_aws_internet.internet: {label: x}}", "add", "is in the diagram already"},
		{"add: {aws_n.w: {}}\nconnect: {aws_n.w: [aws_lb.a: x]}", "connect", "aws_n.w -> aws_lb.a: aws_n.w is not added"},
		{"connect: {aws_lb.a: [aws_vpc.v: x]}", "connect", "there is no such arrow"},
		{"connect: {aws_lb.a: [aws_iam_group.of_services: x]}", "connect", "aws_iam_group.of_services is not in the diagram"},
		{"connect: {'aws_*': [aws_lb.a: x]}", "connect", "aws_* is not in the diagram"},
		{`connect: {'aws_x.w["*.a"]': [aws_lb.a: x]}`, "connect", `a name with "*"`},
		{"connect: {aws_vpc.v: [aws_lb.a: x]}", "connect", "aws_vpc.v is a box"},
		{"connect: {tv_aws_internet.internet: [aws_lb.a]}", "connect", "has no label"},
		{"connect: {tv_aws_internet.internet: [aws_lb.a: x, aws_lb.a: y]}", "connect", "has a label already"},
		{"connect: {tv_aws_internet.internet: [{}, [1]]}", "connect", "expected a target"},
		{"connect: [a]", "connect", "expected a mapping"},
		{"flows: {f: {steps: [{resource: aws_none.x}]}}", "flows", "aws_none.x is not in the diagram"},
		{"flows: {f: {steps: [{resource: [a]}]}}", "flows", "expected a text"},
		{"flows: {f: {steps: 3}}", "flows", "steps must be a list"},
		{"flows: {f: {steps: [{resource: aws_lb.a}], color: 'red;x'}}", "flows", "is not a colour"},
		{"flows: [a]", "flows", "expected a mapping"},
		{"title: [a]", "title", "expected a text"},
		{"title: " + strings.Repeat("x", 300), "title", "shortened to 200"},
		{"title: x\nfontsize: 3", "fontsize", "no such section"},
	} {
		if strings.HasPrefix(c.reply, "add: {tv_aws_users.users: {iconsize") {
			c.reply += "\nconnect: {tv_aws_users.users: [aws_lb.a]}"
		}
		if _, dropped := parse(t, c.reply, st); !hasDrop(dropped, c.section, c.want) {
			t.Errorf("%s\ndropped %q, want %s ... %s", c.reply, dropped, c.section, c.want)
		}
	}
}

func TestTidy(t *testing.T) {
	if got := tidy("a\x00b \u202Eevil\u202C\n\t c\u200b👩\u200d💻"); got != "a b evil c👩\u200d💻" {
		t.Errorf("%q", got)
	}
}

func TestExtractYAML(t *testing.T) {
	const want = `{'format': '0.2', 'add': {'tv_aws_users.users': {'title': 'x'}}, 'title': 'T'}`
	const file = "format: \"0.2\"\nadd:\n  tv_aws_users.users:\n    title: x\ntitle: T\n"
	indent := func(s, by string) string {
		return by + strings.ReplaceAll(strings.TrimSuffix(s, "\n"), "\n", "\n"+by) + "\n"
	}
	for name, reply := range map[string]string{
		"bare":                         file,
		"prose before":                 "Sure! Here it is.\n\n" + file,
		"fenced":                       "Here:\n```yaml\n" + file + "```\nLet me know: anything else?",
		"fence without language, CRLF": strings.ReplaceAll("```\n"+file+"```", "\n", "\r\n"),
		// The reference strips the first line only and then has to repair it.
		"indented fence": "  ```yaml\n" + indent(file, "   ") + "  ```",
		"indented bare":  "Here:\n" + indent(file, "    "),
		"tabs":           "```yaml\n" + indent(file, "\t") + "```",
		"unclosed fence": "```yaml\n" + file,
		"other block":    "```sh\nls\n```\n```yaml\n" + file + "```",
		"thinking":       "<think>\nformat: wrong\ntitle: draft\n</think>\n" + file,
	} {
		d, err := extractYAML(reply)
		if err != nil {
			t.Errorf("%s: %v", name, err)
		} else if got := graph.PyRepr(d); got != want {
			t.Errorf("%s: %s", name, got)
		}
	}
	for name, reply := range map[string]string{
		"empty":        " \n",
		"prose":        "Sure! Here is your annotation file. Let me know if you need anything else.",
		"not YAML":     "this is not yaml: : : { unclosed",
		"broken":       "title: x\nconnect: {",
		"mixed indent": "format: \"0.2\"\n   title: \"T\"\n   connect:\n     a.b:\n       - c.d: x\n",
		"a list":       "```yaml\n- title: x\n```",
	} {
		_, err := extractYAML(reply)
		var bad *ReplyError
		if !errors.As(err, &bad) {
			t.Errorf("%s: got %v", name, err)
		} else if bad.Reply != reply {
			t.Errorf("%s: the reply is not kept", name)
		}
	}
}

// What the user wrote wins, and stays as it is: also the sizes, which the
// reference loses (KW-38), and nothing of it is applied again (KW-40).
func TestUserWins(t *testing.T) {
	st := stateOf(t, orders)
	st.Graph.SetLinks("aws_sqs_queue.q", "aws_lambda_function.api", "aws_dynamodb_table.orders")
	v, err := annot.DecodeYAML([]byte("title: Mine\nfontsize: 40\nremove: [aws_secretsmanager_secret.db_creds]\nflows: {order: {steps: [{resource: aws_sqs_queue.q}]}}\n"))
	if err != nil {
		t.Fatal(err)
	}
	st.Annotations = v.(*graph.Dict)
	labels, _ := graph.DecodeJSON([]byte(`{"edge_labels": [{"aws_lambda_function.api": "my label"}, "aws_dynamodb_table.orders"]}`))
	st.Meta.Set("aws_sqs_queue.q", labels)
	s, _ := parse(t, good+`
  other: {steps: [{resource: aws_sqs_queue.q}]}
`, st)
	s.Labels = append(s.Labels, Label{"aws_sqs_queue.q", "aws_lambda_function.api", "AI label"}, Label{"aws_sqs_queue.q", "aws_dynamodb_table.orders", "AI label"})
	applied, dropped, err := s.Apply(st)
	if err != nil {
		t.Fatal(err)
	}
	if !hasDrop(dropped, "title", "yours") && !hasDrop(dropped, "title", "your annotations") ||
		!hasDrop(dropped, "flows", "order: your annotations") || !hasDrop(dropped, "connect", "has a label already") {
		t.Errorf("dropped %q", dropped)
	}
	if applied.Title != "" || len(applied.Flows) != 1 {
		t.Errorf("applied %v", applied)
	}
	a := st.Annotations
	if got := graph.PyRepr(a.Get("title")) + graph.PyRepr(a.Get("fontsize")) + graph.PyRepr(graph.NewStrList(a.GetDict("flows").Keys()...)); got != "'Mine'40['other', 'order']" {
		t.Errorf("annotations now %s", got)
	}
	if !st.Graph.Has("aws_secretsmanager_secret.db_creds") {
		t.Error("the user's annotations were applied a second time")
	}
	want := "[{'aws_lambda_function.api': 'my label'}, {'aws_dynamodb_table.orders': 'AI label'}]"
	if got := graph.PyRepr(st.Meta.GetDict("aws_sqs_queue.q").Get("edge_labels")); got != want {
		t.Errorf("labels %s, want %s", got, want)
	}
}

func TestSaveAndLoad(t *testing.T) {
	st := stateOf(t, orders)
	st.Graph.SetLinks(`module.a["x: y"].aws_lb.b[0]~1`, "aws_lambda_function.api")
	s, _ := parse(t, good, st)
	s.Title = `Say "hi": 1 \ 2 # no — é 👍`
	s.Labels = append(s.Labels, Label{`module.a["x: y"].aws_lb.b[0]~1`, "aws_lambda_function.api", "yes"})
	s.Flows[0].Name = "yes" // a boolean without quotes
	s.GeneratedBy = &GeneratedBy{"ollama", "llama3", "2026-12-23T10:00:00Z"}
	dir := t.TempDir()
	path, err := s.Save(dir)
	if err != nil || filepath.Base(path) != "gocasso.ai.yml" {
		t.Fatal(path, err)
	}
	loaded, from, dropped, err := Load(st, t.TempDir(), dir)
	if err != nil || from != path || len(dropped) != 0 {
		t.Fatal(from, dropped, err)
	}
	if got, want := graph.PyRepr(loaded.Annotations()), graph.PyRepr(s.Annotations()); got != want {
		t.Errorf("loaded\n%s\nwant\n%s", got, want)
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Errorf("%d files are left", len(files))
	}
}

// A saved file is checked against the graph of today (KW-44), by either name.
func TestSavedFileIsRevalidated(t *testing.T) {
	st := stateOf(t, orders)
	dir := t.TempDir()
	file := "format: 0.2\ntitle: Saved AI Title\nremove: ['aws_*']\nconnect:\n  aws_lambda_function.api:\n" +
		"    - aws_dynamodb_table.orders: Stores\n    - aws_sqs_queue.gone: Was here\n  aws_sqs_queue.gone:\n    - aws_lambda_function.api: Was here\n"
	if err := os.WriteFile(filepath.Join(dir, "terravision.ai.yml"), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	before := st.Graph.Clone()
	var warnings []string
	report, err := Annotate(t.Context(), st, Options{SavedIn: []string{dir}, Warn: func(s string) { warnings = append(warnings, s) }})
	if err != nil {
		t.Fatal(err)
	}
	if report.Applied.Title != "Saved AI Title" || len(report.Applied.Labels) != 1 || report.Fresh || filepath.Dir(report.File) != dir {
		t.Errorf("report %+v", report)
	}
	if len(report.Dropped) != 3 || len(warnings) != 3 || !hasDrop(report.Dropped, "remove", "aws_*") {
		t.Errorf("dropped %q, warnings %q", report.Dropped, warnings)
	}
	if !graph.PyEqual(before.ToValue(), st.Graph.ToValue()) {
		t.Error("the graph changed")
	}

	// Our name goes first.
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte("title: Newer\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if s, _, _, err := Load(st, dir); err != nil || s.Title != "Newer" {
		t.Error(s, err)
	}
	// One that cannot be read is a warning.
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte("title: {"), 0o600); err != nil {
		t.Fatal(err)
	}
	warnings = nil
	if _, err := Annotate(t.Context(), st, Options{SavedIn: []string{dir}, Warn: func(s string) { warnings = append(warnings, s) }}); err != nil || len(warnings) != 1 {
		t.Error(err, warnings)
	}
}

// random makes suggestion documents of names that exist, almost exist and are
// patterns, in shapes that are right, wrong and hostile.
type random struct {
	*rand.Rand
	names []string
}

func (r random) pick(s ...string) string { return s[r.IntN(len(s))] }

func (r random) name() string {
	name := r.names[r.IntN(len(r.names))]
	switch r.IntN(12) {
	case 0:
		return "aws_*"
	case 1:
		return "*"
	case 2:
		return name + "*"
	case 3:
		return name + " -> " + r.names[r.IntN(len(r.names))]
	case 4:
		return "aws_instance.invented"
	}
	return name
}

func (r random) scalar() graph.Value {
	switch r.IntN(8) {
	case 0:
		return nil
	case 1:
		return graph.Bool(true)
	case 2:
		return graph.Int(r.IntN(100))
	case 3:
		return graph.Str(r.name())
	case 4:
		return graph.Str("")
	}
	return graph.Str(r.pick("Reads", "tv_aws_fargate.x", "a -> b", "x\x00\u202ey", strings.Repeat("long ", 300)))
}

func (r random) value(depth int) graph.Value {
	if depth == 0 || r.IntN(3) == 0 {
		return r.scalar()
	}
	if r.IntN(2) == 0 {
		l := graph.NewList()
		for range r.IntN(4) {
			l.Append(r.value(depth - 1))
		}
		return l
	}
	d := &graph.Dict{}
	for range r.IntN(4) {
		d.Set(r.pick(r.name(), "label", "steps", "resource", "edge_labels", "tags"), r.value(depth-1))
	}
	return d
}

func (r random) document() *graph.Dict {
	d := &graph.Dict{}
	mapping := func(value func() graph.Value) graph.Value {
		if r.IntN(8) == 0 {
			return r.value(3)
		}
		out := &graph.Dict{}
		for range 1 + r.IntN(6) {
			out.Set(r.name(), value())
		}
		return out
	}
	targets := func() graph.Value {
		l := graph.NewList()
		for range r.IntN(5) {
			if r.IntN(4) == 0 {
				l.Append(graph.Str(r.name()))
				continue
			}
			entry := &graph.Dict{}
			entry.Set(r.name(), r.scalar())
			l.Append(entry)
		}
		return l
	}
	d.Set("title", r.scalar())
	d.Set("add", mapping(func() graph.Value { return r.value(2) }))
	d.Set("connect", mapping(targets))
	d.Set("disconnect", mapping(targets))
	d.Set("update", mapping(func() graph.Value { return r.value(2) }))
	d.Set("remove", graph.NewStrList("aws_*", "*", r.name(), r.name()))
	d.Set("flows", mapping(func() graph.Value {
		flow, steps := &graph.Dict{}, graph.NewList()
		for range r.IntN(4) {
			step := &graph.Dict{}
			step.Set("resource", graph.Str(r.pick(r.name(), r.name()+" -> "+r.name())))
			step.Set(r.pick("detail", "xlabel", "evil"), r.scalar())
			steps.Append(step)
		}
		flow.Set("steps", steps)
		return flow
	}))
	return d
}

// suggestion makes a value that no reader has seen, as a caller might.
func (r random) suggestion() Suggestion {
	text := func() string { return graph.PyStr(r.scalar()) }
	s := Suggestion{Title: text()}
	for range r.IntN(6) {
		s.Labels = append(s.Labels, Label{r.name(), r.name(), text()})
	}
	for range r.IntN(4) {
		a := Actor{Name: r.name(), Label: text()}
		for range r.IntN(4) {
			a.Arrows = append(a.Arrows, ActorArrow{r.name(), text()})
		}
		s.Actors = append(s.Actors, a)
	}
	for range r.IntN(3) {
		s.Flows = append(s.Flows, Flow{Name: text(), Color: text(), Steps: []FlowStep{{r.name(), r.name(), text(), text()}, {Node: r.name()}}})
	}
	return s
}

// No suggestion, however it was made, removes a node or link, adds a link to a
// node that was there, or changes an attribute (KW-43). Each may only add
// actors on the list, and texts for arrows that exist.
func TestNoSuggestionHarmsTheGraph(t *testing.T) {
	const tfdata = `{
		"graphdict": {
			"aws_vpc.v": ["aws_subnet.s[0]", "aws_subnet.s[1]"],
			"aws_subnet.s[0]": ["aws_lb.a~1"], "aws_subnet.s[1]": ["aws_lb.a~2"],
			"aws_lb.a~1": ["aws_fargate.f", "aws_iam_group.of_services"], "aws_lb.a~2": ["aws_fargate.f"],
			"aws_fargate.f": ["aws_dynamodb_table.t", "aws_dynamodb_table.t"],
			"aws_dynamodb_table.t": ["aws_fargate.f"],
			"aws_route53_record.w[\"*.example.com\"]": ["aws_lb.a~1"],
			"aws_route53_record.w[\"example.com\"]": ["aws_lb.a~2"],
			"module.m[\"a -> b\"].aws_sqs_queue.q": ["aws_fargate.f"],
			"tv_aws_internet.internet": ["aws_lb.a~1"]
		},
		"meta_data": {
			"aws_vpc.v": {"cidr_block": "10.0.0.0/16", "label": "net"},
			"aws_lb.a~1": {"internal": false, "count": 2, "edge_labels": [{"aws_fargate.f": "mine"}]},
			"aws_lb.a~2": {"internal": false, "count": 2},
			"aws_fargate.f": {"tags": {"a": "b"}},
			"aws_dynamodb_table.t": "odd",
			"aws_gone.x": {"y": 1}
		},
		"annotations": {"remove": ["aws_sqs_queue.*"], "update": {"aws_vpc.v": {"label": "net"}}, "fontsize": 3},
		"provider_detection": {"primary_provider": "aws"}
	}`
	names := append(stateOf(t, tfdata).Graph.Keys(), "aws_iam_group.of_services", "tv_aws_fargate.f",
		"tv_aws_users.users", "tv_aws_users.users", "tv_aws_client.workstation", "tv_aws_mobile_client.mobile")
	actors, labels, flows := 0, 0, 0
	for seed := range uint64(6000) {
		r := random{rand.New(rand.NewPCG(seed, 1)), names} //nolint:gosec // not for secrets
		st, before := stateOf(t, tfdata), stateOf(t, tfdata)
		scope, err := newScope(st)
		if err != nil {
			t.Fatal(err)
		}
		var s Suggestion
		if seed%3 == 0 {
			s = r.suggestion()
		} else {
			c := checker{scope: scope}
			s = c.read(r.document())
			if len(c.dropped) < 4 {
				t.Fatalf("seed %d: remove was not reported: %q", seed, c.dropped)
			}
		}
		applied, _, err := s.Apply(st)
		if err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		actors, labels, flows = actors+len(applied.Actors), labels+len(applied.Labels), flows+len(applied.Flows)

		for node, links := range before.Graph.All() {
			if now, ok := st.Graph.Lookup(node); !ok || !slices.Equal(links.Slice(), now.Slice()) {
				t.Fatalf("seed %d: %s was %q and is %q", seed, node, links.Slice(), now.Slice())
			}
		}
		for node, links := range st.Graph.All() {
			if before.Graph.Has(node) {
				continue
			}
			if !slices.Contains(scope.actors, node) || links.Len() == 0 {
				t.Fatalf("seed %d: added %s with %q", seed, node, links.Slice())
			}
			for _, to := range links.All() {
				if !before.Graph.Has(to) {
					t.Fatalf("seed %d: %s links to %s", seed, node, to)
				}
			}
			for key := range st.Meta.GetDict(node).All() {
				if key != "label" && key != "edge_labels" {
					t.Fatalf("seed %d: %s has %s", seed, node, key)
				}
			}
		}
		for node := range st.Meta.All() {
			if slices.Contains(scope.actors, node) {
				continue
			}
			was, isDict := before.Meta.Get(node).(*graph.Dict)
			if !isDict && before.Meta.Has(node) {
				if !graph.PyEqual(before.Meta.Get(node), st.Meta.Get(node)) {
					t.Fatalf("seed %d: metadata of %s changed", seed, node)
				}
				continue
			}
			for key, v := range st.Meta.GetDict(node).All() {
				if key != "edge_labels" && !graph.PyEqual(v, was.Get(key)) {
					t.Fatalf("seed %d: %s of %s changed", seed, key, node)
				}
			}
			for key := range was.All() {
				if !st.Meta.GetDict(node).Has(key) {
					t.Fatalf("seed %d: %s of %s is gone", seed, key, node)
				}
			}
		}
		if got := graph.PyRepr(st.Meta.GetDict("aws_lb.a~1").GetList("edge_labels").Items[0]); got != "{'aws_fargate.f': 'mine'}" {
			t.Fatalf("seed %d: the user's label is %s", seed, got)
		}
		for key, v := range before.Annotations.All() {
			if !graph.PyEqual(v, st.Annotations.Get(key)) {
				t.Fatalf("seed %d: annotation %s changed", seed, key)
			}
		}
	}
	if actors < 100 || labels < 100 || flows < 100 {
		t.Errorf("only %d actors, %d labels and %d flows were applied; the test shows little", actors, labels, flows)
	}
	t.Logf("applied %d actors, %d labels, %d flows", actors, labels, flows)
}
