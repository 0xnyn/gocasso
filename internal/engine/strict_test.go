package engine_test

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/graph"
)

// planter puts random secrets into a plan and the code, in every place that somebody
// can fill, and remembers them with all the forms that they were written in.
type planter struct {
	t      *testing.T
	random *rand.Rand
	often  float64 // how many of the texts are replaced
	texts  []string
	codes  []string
}

func newPlanter(t *testing.T, seed uint64, often float64) *planter {
	return &planter{t: t, random: rand.New(rand.NewPCG(seed, 7)), often: often} //nolint:gosec // the same each time
}

// secret is 10 to 24 random characters, some with signs in between.
func (p *planter) secret() string {
	const letters = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnpqrstuvwxyz0123456789"
	n := 10 + p.random.IntN(15)
	b := make([]byte, n)
	for i := range b {
		b[i] = letters[p.random.IntN(len(letters))]
	}
	if p.random.IntN(3) == 0 { // the parts are still long enough to be found
		b[8] = "-_./:"[p.random.IntN(5)]
	}
	p.texts = append(p.texts, string(b))
	return string(b)
}

// written is a secret in one of the ways that people write one.
func (p *planter) written() string {
	s := p.secret()
	code := func(s string) string {
		p.codes = append(p.codes, s)
		return s
	}
	switch p.random.IntN(12) {
	case 0:
		return "PASSWORD=" + s
	case 1:
		return "the word is " + s + ", as agreed"
	case 2:
		data, _ := json.Marshal(map[string]any{"a": []any{s, 1}, p.secret(): map[string]any{"b": p.secret()}})
		return string(data)
	case 3:
		return "a:\n  - " + s + "\n" + p.secret() + ": |\n  " + p.secret() + "\n"
	case 4:
		return code(base64.StdEncoding.EncodeToString([]byte("#!/bin/sh\nexport X=" + s + "\n")))
	case 5:
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		_, _ = z.Write([]byte("#!/bin/sh\necho " + s + "\n"))
		_ = z.Close()
		return code(base64.StdEncoding.EncodeToString(b.Bytes()))
	case 6:
		return "https://app:" + s + "@" + p.secret() + ".example.com/" + p.secret() + "?q=" + p.secret()
	case 7:
		return "arn:aws:iam::123456789012:role/" + s
	case 8:
		return "${" + s + "}"
	case 9:
		return "aws_instance.web." + s + "[\"" + p.secret() + "\"]"
	}
	return s
}

// attributes changes some of the texts in a value, and adds keys to its maps.
func (p *planter) attributes(v graph.Value, top bool) graph.Value {
	switch v := v.(type) {
	case *graph.Dict:
		out := &graph.Dict{}
		for key, x := range v.All() {
			if key == "module" || strings.HasPrefix(key, "_") {
				out.Set(key, x)
				continue
			}
			out.Set(key, p.attributes(x, false))
		}
		if !top && p.random.Float64() < p.often {
			out.Set(p.secret(), graph.Str(p.written()))
		}
		if top {
			tags := &graph.Dict{}
			tags.Set(p.secret(), graph.Str(p.written()))
			tags.Set("Name", graph.Str(p.secret()))
			out.Set("tags", tags)
			out.Set("description", graph.Str(p.written()))
			out.Set("user_data", graph.Str(p.written()))
		}
		return out
	case *graph.List:
		out := graph.NewList()
		for _, x := range v.Items {
			out.Append(p.attributes(x, false))
		}
		if len(v.Items) > 0 && p.random.Float64() < p.often {
			if _, text := v.Items[0].(graph.Str); text {
				out.Append(graph.Str(p.written()))
			}
		}
		return out
	case graph.Str:
		if p.random.Float64() < p.often {
			return graph.Str(p.written())
		}
	}
	return v
}

// planned puts secrets into the parts of a plan that have attributes.
func (p *planter) planned(plan *graph.Dict) {
	each := func(l *graph.List, visit func(*graph.Dict)) {
		if l != nil {
			for _, v := range l.Items {
				if d, ok := v.(*graph.Dict); ok {
					visit(d)
				}
			}
		}
	}
	fill := func(d *graph.Dict, key string) {
		if attrs := d.GetDict(key); attrs != nil {
			d.Set(key, p.attributes(attrs, true))
		}
	}
	for _, part := range []string{"resource_changes", "resource_drift"} {
		each(plan.GetList(part), func(rc *graph.Dict) {
			fill(rc.GetDict("change"), "after")
			fill(rc.GetDict("change"), "before")
		})
	}
	var module func(m *graph.Dict)
	module = func(m *graph.Dict) {
		each(m.GetList("resources"), func(r *graph.Dict) { fill(r, "values") })
		each(m.GetList("child_modules"), module)
	}
	for _, values := range []*graph.Dict{plan.GetDict("planned_values"), plan.GetDict("prior_state").GetDict("values")} {
		module(values.GetDict("root_module"))
		for name := range values.GetDict("outputs").All() {
			values.GetDict("outputs").GetDict(name).Set("value", graph.Str(p.written()))
		}
	}
	variable := &graph.Dict{}
	variable.Set("value", graph.Str(p.written()))
	variables := plan.GetDict("variables")
	if variables == nil {
		variables = &graph.Dict{}
		plan.Set("variables", variables)
	}
	variables.Set("planted", variable)
	var configured func(m *graph.Dict)
	configured = func(m *graph.Dict) {
		each(m.GetList("resources"), func(r *graph.Dict) {
			if e := r.GetDict("expressions"); e != nil {
				constant := &graph.Dict{}
				constant.Set("constant_value", graph.Str(p.written()))
				e.Set("description", constant)
			}
		})
		calls := m.GetDict("module_calls")
		for name := range calls.All() {
			configured(calls.GetDict(name).GetDict("module"))
		}
	}
	configured(plan.GetDict("configuration").GetDict("root_module"))
}

var instanceKeys = regexp.MustCompile(`\[\\"([^"\\]+)\\"\]`)

// keys gives the instances of a for_each other keys, in a whole document.
func (p *planter) keys(document string) string {
	for _, m := range instanceKeys.FindAllStringSubmatch(document, -1) {
		if slices.Contains(p.texts, m[1]) {
			continue
		}
		key := p.secret()
		document = strings.ReplaceAll(document, `[\"`+m[1]+`\"]`, `[\"`+key+`\"]`)
		document = regexp.MustCompile(`("index": ?)"`+regexp.QuoteMeta(m[1])+`"`).ReplaceAllString(document, `$1"`+key+`"`)
	}
	return document
}

var (
	markup  = regexp.MustCompile(`<[^>]*>`)
	noWord  = regexp.MustCompile(`[^a-z0-9]+`)
	scripts = regexp.MustCompile(`(?s)<script>.*?</script>|<style>.*?</style>`)
)

// check fails if 8 characters in a row of any secret are in an output, or 16 of an
// encoded one; and 10 without regard to case, signs and markup, as labels are
// written with capitals and in several lines.
func (p *planter) check(where, output string) {
	p.t.Helper()
	find := func(length int, needles []string, text string) {
		grams := map[string]string{}
		for _, n := range needles {
			for i := 0; i+length <= len(n); i++ {
				grams[n[i:i+length]] = n
			}
		}
		for i := 0; i+length <= len(text); i++ {
			if n, ok := grams[text[i:i+length]]; ok {
				p.t.Errorf("%s has %q of the secret %q: ...%s...", where, text[i:i+length], n, text[max(0, i-80):min(len(text), i+60)])
				return
			}
		}
	}
	output = scripts.ReplaceAllString(output, "") // our own
	find(8, p.texts, output)
	find(16, p.codes, output)
	plain := func(s string) string { return noWord.ReplaceAllString(strings.ToLower(s), "") }
	var words []string
	for _, s := range p.texts {
		words = append(words, plain(s))
	}
	find(10, words, plain(markup.ReplaceAllString(output, "")))
	find(10, words, plain(output))
}

// outputs draws a state of strict mode in every way and checks all of it.
func (p *planter) outputs(in engine.Input, opt engine.Options, page engine.PageOptions) {
	t := p.t
	t.Helper()
	opt.Redact = engine.RedactStrict
	st, report, err := engine.Compile(t.Context(), in, opt)
	if err != nil {
		t.Fatal(err)
	}
	p.check("a warning", strings.Join(report.Messages(true), "\n"))
	data, err := engine.ExportGraph(st, false)
	if err != nil {
		t.Fatal(err)
	}
	p.check("the graph", string(data))
	facts, notes, err := engine.NewPage(t.Context(), st, page)
	if err != nil {
		t.Fatal(err)
	}
	p.check("a note", strings.Join(notes, "\n"))
	for _, names := range []engine.Names{engine.PrettyNames, engine.AddressNames, engine.ResourceNames} {
		drawn, err := engine.Render(t.Context(), st, engine.RenderOptions{
			Formats: []string{"html", "svg", "drawio"}, Names: names, Page: facts, Marks: engine.NoMarks,
			Warn: func(m string) { p.check("a warning", m) },
		})
		if err != nil {
			t.Fatal(err)
		}
		for format, file := range drawn.Files {
			p.check(fmt.Sprintf("%s with names %d", format, names), string(file))
		}
		var labels []string
		for _, b := range drawn.Scene.Boxes {
			labels = append(labels, b.Name, b.Label)
		}
		for _, l := range labels {
			p.check("a label", l)
		}
	}
	opt.AI = engine.AIOptions{Backend: "ollama", Preview: true}
	_, report, err = engine.Compile(t.Context(), in, opt)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report.AIPreview, "Redaction: strict") {
		t.Error("the preview does not say which mode is in force")
	}
	p.check("the prompt", report.AIPreview)
}

// The check itself works: without strict mode, the same plan gives secrets away that
// nothing can recognise.
func TestStrictIsNeeded(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("..", "..", "examples", "07-modules-count-foreach", "infra")
	p := newPlanter(t, 1, 0.4)
	v, err := graph.DecodeJSON([]byte(read(t, filepath.Join(dir, "plan.json"))))
	if err != nil {
		t.Fatal(err)
	}
	plan := v.(*graph.Dict)
	p.planned(plan)
	file := writeFile(t, "plan.json", p.keys(string(graph.EncodeJSON(plan, graph.JSONFormat{}))))
	st, _ := compile(t, engine.Input{Source: dir, PlanFile: file, GraphFile: filepath.Join(dir, "graph.dot")}, engine.DefaultOptions())
	drawn, err := engine.Render(t.Context(), st, engine.RenderOptions{Formats: []string{"html", "svg", "drawio"}})
	if err != nil {
		t.Fatal(err)
	}
	for format, data := range drawn.Files {
		found := 0
		for _, s := range p.texts {
			if strings.Contains(string(data), s[:8]) {
				found++
			}
		}
		t.Logf("%s: %d of %d secrets without strict mode", format, found, len(p.texts))
		if found == 0 {
			t.Errorf("%s has none of the secrets", format)
		}
	}
}

// TestStrictHidesEverything is the guarantee of strict mode: secrets in any place of a
// plan, a state and the code, in any form, are in no output.
func TestStrictHidesEverything(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..")
	seeds := uint64(4)
	if testing.Short() {
		seeds = 1
	}
	for _, example := range []string{"04-terraform-azure", "05-plan-file-ci", "07-modules-count-foreach", "08-interactive-html-overlays"} {
		for seed := range seeds {
			t.Run(fmt.Sprintf("%s/%d", example, seed), func(t *testing.T) {
				p := newPlanter(t, seed, []float64{0.1, 0.4, 0.8, 1}[seed])
				from := filepath.Join(root, "examples", example, "infra")
				dir := filepath.Join(t.TempDir(), "src")
				if err := os.CopyFS(dir, os.DirFS(from)); err != nil {
					t.Fatal(err)
				}
				v, err := graph.DecodeJSON([]byte(read(t, filepath.Join(from, "plan.json"))))
				if err != nil {
					t.Fatal(err)
				}
				plan := v.(*graph.Dict)
				p.planned(plan)
				write := func(name, text string) string {
					file := filepath.Join(dir, name)
					if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
						t.Fatal(err)
					}
					return file
				}
				in := engine.Input{
					Source: dir, GraphFile: filepath.Join(dir, "graph.dot"),
					PlanFile: write("plan.json", p.keys(string(graph.EncodeJSON(plan, graph.JSONFormat{Indent: 1})))),
				}
				write("README.md", "# Shop\n\nThe word is "+p.secret()+".\n")
				write("planted.tf", "# "+p.secret()+"\nlocals {\n  planted = \""+p.secret()+"\"\n  map = { \""+p.secret()+"\" = \""+p.secret()+"\" }\n}\n"+
					"variable \"planted\" {\n  description = \""+p.secret()+"\"\n  default = \""+p.secret()+"\"\n}\n")
				write("terraform.tfvars", "planted = \""+p.secret()+"\"\n")
				// The state has the same resources with other secrets.
				state := &graph.Dict{}
				state.Set("format_version", graph.Str("1.0"))
				values, _ := graph.DeepCopy(plan.Get("planned_values")).(*graph.Dict)
				state.Set("values", values)
				p.planned(state)
				stateFile := write("state.json", string(graph.EncodeJSON(state, graph.JSONFormat{})))

				opt := engine.DefaultOptions()
				opt.Steps.WorkDir, opt.DebugDir = dir, dir
				p.outputs(in, opt, engine.PageOptions{Changes: true, StateFile: stateFile, Drift: true})
				p.check("the debug dump", read(t, filepath.Join(dir, "tfdata.json")))

				// The dump can be drawn, in both modes.
				for _, mode := range engine.RedactModes() {
					opt := engine.DefaultOptions()
					opt.Redact = mode
					st, _, err := engine.Compile(t.Context(), engine.Input{Source: filepath.Join(dir, "tfdata.json")}, opt)
					if err != nil {
						t.Fatalf("the dump, %s: %v", mode, err)
					}
					data, err := engine.ExportGraph(st, false)
					if err != nil {
						t.Fatal(err)
					}
					p.check("the graph of the dump", string(data))
				}
			})
		}
	}
}

// The same for the recorded runs, which have far more types of resources: some of
// their attributes become names of nodes.
func TestStrictOnGoldenCases(t *testing.T) {
	t.Parallel()
	cases, err := paritytest.Cases()
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range cases {
		if os.Getenv("GOCASSO_ALL_DUMPS") == "" && i%6 != 0 {
			continue
		}
		t.Run(c.Name, func(t *testing.T) {
			dump, err := c.Dump()
			if err != nil {
				t.Fatal(err)
			}
			p := newPlanter(t, uint64(i), 0.25) //nolint:gosec // G115: a small number
			dump = dump.DeepCopy()
			p.planned(dump.GetDict("plandata"))
			if l := dump.GetList("tf_resources_created"); l != nil {
				one := &graph.Dict{}
				one.Set("resource_changes", l)
				p.planned(one)
			}
			for _, key := range []string{"original_metadata", "meta_data"} {
				nodes := dump.GetDict(key)
				for node := range nodes.All() {
					nodes.Set(node, p.attributes(nodes.Get(node), true))
				}
			}
			for file := range dump.GetDict("all_resource").All() {
				for _, b := range dump.GetDict("all_resource").GetList(file).Items {
					block, _ := b.(*graph.Dict)
					for typ := range block.All() {
						for name := range block.GetDict(typ).All() {
							if attrs := block.GetDict(typ).GetDict(name); attrs != nil {
								attrs.Set("description", graph.Str(p.written()))
								attrs.Set("tags", p.attributes(&graph.Dict{}, true))
							}
						}
					}
				}
			}
			comments := &graph.Dict{}
			comments.Set("aws_x.y", graph.Str(p.secret()))
			dump.Set("tf_comments", comments)
			file := writeFile(t, "tfdata.json", p.keys(string(graph.EncodeJSON(dump, graph.JSONFormat{Indent: 1}))))
			p.outputs(engine.Input{Source: file}, engine.DefaultOptions(), engine.PageOptions{Changes: true})
		})
	}
}

// Strict mode draws the same boxes and arrows, under the same names but for the keys
// of instances and names that were made from values.
func TestStrictKeepsTheDiagram(t *testing.T) {
	t.Parallel()
	cases, err := paritytest.Cases()
	if err != nil {
		t.Fatal(err)
	}
	key := regexp.MustCompile(`\["[^"]*"\]`)
	for i, c := range cases {
		if os.Getenv("GOCASSO_ALL_DUMPS") == "" && i%6 != 1 {
			continue
		}
		t.Run(c.Name, func(t *testing.T) {
			dump, err := c.Dump()
			if err != nil {
				t.Fatal(err)
			}
			file := writeFile(t, "tfdata.json", string(graph.EncodeJSON(dump, graph.JSONFormat{})))
			for _, simplified := range []bool{false, true} {
				var names [2][]string
				var arrows [2]int
				for j, mode := range engine.RedactModes() {
					opt := engine.DefaultOptions()
					opt.Redact, opt.Simplified = mode, simplified
					st, _ := compile(t, engine.Input{Source: file}, opt)
					if simplified { // and what is made of it later, which has only what strict mode leaves
						view, err := engine.View(st, "services")
						if err != nil {
							t.Fatal(err)
						}
						names[j], arrows[j] = view.Graph.Keys(), view.Graph.EdgeCount()
						continue
					}
					drawn, err := engine.Render(t.Context(), st, engine.RenderOptions{})
					if err != nil {
						t.Fatal(err)
					}
					for _, b := range drawn.Scene.Boxes {
						names[j] = append(names[j], key.ReplaceAllString(b.Name, `[]`))
					}
					arrows[j] = len(drawn.Scene.Edges)
				}
				if arrows[0] != arrows[1] || len(names[0]) != len(names[1]) {
					t.Errorf("simplified %v: %d boxes and %d arrows became %d and %d", simplified, len(names[0]), arrows[0], len(names[1]), arrows[1])
					continue
				}
				if simplified {
					continue
				}
				slices.Sort(names[0])
				slices.Sort(names[1])
				for _, n := range names[0] {
					if _, ok := slices.BinarySearch(names[1], n); !ok {
						t.Logf("%s has another name", n)
					}
				}
			}
		})
	}
}

// Facts from other files are hidden as well, and what they say about whole resources
// stays: actions, amounts, severities.
func TestStrictOverlays(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("..", "..", "examples", "08-interactive-html-overlays")
	in := engine.Input{Source: filepath.Join(dir, "infra"), PlanFile: filepath.Join(dir, "infra", "plan.json"), GraphFile: filepath.Join(dir, "infra", "graph.dot")}
	p := newPlanter(t, 3, 1)
	inTexts := func(name string) string {
		text := regexp.MustCompile(`"text": ?"(?:[^"\\]|\\.)*"`).ReplaceAllStringFunc(read(t, filepath.Join(dir, name)), func(m string) string {
			return m[:strings.Index(m, ":")+1] + ` "about ` + p.secret() + `"`
		})
		return writeFile(t, name, text)
	}
	costs, err := graph.DecodeJSON([]byte(read(t, filepath.Join(dir, "costs.json"))))
	if err != nil {
		t.Fatal(err)
	}
	var parts func(v graph.Value)
	parts = func(v graph.Value) { // the names of the parts, not those of the resources
		switch v := v.(type) {
		case *graph.Dict:
			if l := v.GetList("costComponents"); l != nil {
				for _, x := range l.Items {
					x.(*graph.Dict).Set("name", graph.Str(p.secret()))
				}
			}
			for _, x := range v.All() {
				parts(x)
			}
		case *graph.List:
			for _, x := range v.Items {
				parts(x)
			}
		}
	}
	parts(costs)
	page := engine.PageOptions{
		Changes: true, StateFile: filepath.Join(dir, "state.json"), Drift: true,
		CostFile:      writeFile(t, "costs.json", string(graph.EncodeJSON(costs, graph.JSONFormat{}))),
		FindingsFiles: []string{inTexts("findings.sarif")},
	}
	p.outputs(in, engine.DefaultOptions(), page)

	notes := map[string][]string{}
	for _, mode := range engine.RedactModes() {
		opt := engine.DefaultOptions()
		opt.Redact = mode
		st, report := compile(t, in, opt)
		if report.Redact != mode {
			t.Errorf("the report says %s, not %s", report.Redact, mode)
		}
		_, found, err := engine.NewPage(t.Context(), st, page)
		if err != nil {
			t.Fatal(err)
		}
		notes[mode] = slices.DeleteFunc(found, func(n string) bool {
			return strings.Contains(n, "deployed values") || strings.Contains(n, "compare")
		})
		_, _, err = engine.NewPage(t.Context(), st, engine.PageOptions{ShowSensitive: true})
		if (err != nil) != (mode == engine.RedactStrict) {
			t.Errorf("%s with --show-sensitive: %v", mode, err)
		}
	}
	if a, b := strings.Join(notes["standard"], "\n"), strings.Join(notes["strict"], "\n"); a != b {
		t.Errorf("the facts differ:\n%s\n\n%s", a, b)
	}
}

// The mode comes from the option, or else from the gocasso.yml in the source folder.
func TestStrictSetting(t *testing.T) {
	t.Parallel()
	from := filepath.Join("..", "..", "examples", "07-modules-count-foreach", "infra")
	dir := filepath.Join(t.TempDir(), "src")
	if err := os.CopyFS(dir, os.DirFS(from)); err != nil {
		t.Fatal(err)
	}
	in := engine.Input{Source: dir, PlanFile: filepath.Join(dir, "plan.json"), GraphFile: filepath.Join(dir, "graph.dot")}
	setting := func(text string) {
		if err := os.WriteFile(filepath.Join(dir, "gocasso.yml"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct {
		file, option, want string
		compat             bool
	}{
		{"title: x\n", "", "standard", false},
		{"title: x\nredact: strict\n", "", "strict", false},
		{"redact: Strict\n", "", "strict", false},
		{"redact: strict\n", "standard", "standard", false},
		{"redact: standard\n", "strict", "strict", false},
		{"redact: strict\n", "", "strict", true},
	} {
		setting(tt.file)
		opt := engine.DefaultOptions()
		opt.Redact = tt.option
		if tt.compat {
			opt.Steps.Corrections = engine.Corrections{}
		}
		st, report := compile(t, in, opt)
		if report.Redact != tt.want {
			t.Errorf("%q with %q: %s", tt.file, tt.option, report.Redact)
		}
		for _, m := range report.Messages(true) {
			if strings.Contains(m, "redact") {
				t.Errorf("%q: %s", tt.file, m)
			}
		}
		if got := strings.Contains(strings.Join(st.Graph.Keys(), " "), `aws_s3_bucket.store["key-1"]`); got != (tt.want == "strict") {
			t.Errorf("%q with %q: the graph has %v", tt.file, tt.option, st.Graph.Keys())
		}
	}
	setting("redact: everything\n")
	opt := engine.DefaultOptions()
	opt.DebugDir = t.TempDir()
	if _, _, err := engine.Compile(t.Context(), in, opt); err == nil || !strings.Contains(err.Error(), `unknown redaction "everything"`) {
		t.Errorf("got %v", err)
	}
	if _, err := os.Stat(filepath.Join(opt.DebugDir, "tfdata.json")); err == nil {
		t.Error("there is a dump although the mode is not known")
	}
	setting("redact: strict\n")
	opt.DebugUnredacted = true
	if _, _, err := engine.Compile(t.Context(), in, opt); err == nil || !strings.Contains(err.Error(), "use one of the two") {
		t.Errorf("got %v", err)
	}
	if _, err := engine.RedactFrom([]string{"GOCASSO_REDACT=x"}); err == nil {
		t.Error("a wrong variable is taken")
	}
	if mode, err := engine.RedactFrom([]string{"GOCASSO_REDACT=strict"}); err != nil || mode != engine.RedactStrict {
		t.Errorf("got %s, %v", mode, err)
	}
}

// The same resource has the same name in every output, and explain understands it.
// The user's annotations stay, whatever names they use.
func TestStrictNames(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("..", "..", "examples", "07-modules-count-foreach", "infra")
	in := engine.Input{Source: dir, PlanFile: filepath.Join(dir, "plan.json"), GraphFile: filepath.Join(dir, "graph.dot")}
	opt := engine.DefaultOptions()
	opt.Redact, opt.DebugDir = engine.RedactStrict, t.TempDir()
	opt.Annotations = writeFile(t, "mine.yml", `format: 0.3
title: Tangerine works
update:
  aws_s3_bucket.store["documents"]: {label: Tangerine papers}
connect:
  module.service["orders"].aws_instance.app[0]~1:
    - module.service["orders"].aws_sqs_queue.jobs: Sends tangerines
`)
	st, _ := compile(t, in, opt)
	page, err := engine.Render(t.Context(), st, engine.RenderOptions{Formats: []string{"html", "svg"}})
	if err != nil {
		t.Fatal(err)
	}
	dump := read(t, filepath.Join(opt.DebugDir, "tfdata.json"))
	const queue = `module.service["key-4"].aws_sqs_queue.jobs`
	quoted := strings.ReplaceAll(queue, `"`, `\"`)
	if !strings.Contains(string(page.Files["html"]), quoted) || !strings.Contains(dump, quoted) || !st.Graph.Has(queue) {
		t.Errorf("%s is not the name everywhere; the graph has %v", queue, st.Graph.Keys())
	}
	picture := markup.ReplaceAllString(string(page.Files["svg"]), " ")
	for _, own := range []string{"Tangerine works", "Tangerine papers", "Sends tangerines"} {
		if !strings.Contains(strings.Join(strings.Fields(picture), " "), own) {
			t.Errorf("the picture lost %q", own)
		}
	}
	for _, mode := range engine.RedactModes() {
		opt := engine.DefaultOptions()
		opt.Redact, opt.Explain = mode, true
		_, report := compile(t, in, opt)
		for _, query := range []string{queue, `module.service["orders"].aws_sqs_queue.jobs`} {
			text, err := engine.Explain(report, query)
			if err != nil || !strings.Contains(text, "aws_sqs_queue.jobs") {
				t.Errorf("%s, %s: %v", mode, query, err)
			}
			if got := strings.Contains(text, "orders"); got != (mode == engine.RedactStandard) {
				t.Errorf("%s: the answer has the key: %v\n%s", mode, got, text)
			}
		}
	}
}

// A stack has names for its units and nothing else from the plans.
func TestStrictStack(t *testing.T) {
	t.Parallel()
	in := engine.Input{Stack: filepath.Join(stackExample, "live"), StackPlans: filepath.Join(stackExample, "plans")}
	for _, groupBy := range []string{"", engine.GroupByUnit} {
		var boxes, arrows []int
		for _, mode := range engine.RedactModes() {
			opt := engine.DefaultOptions()
			opt.GroupBy, opt.Redact, opt.DebugDir = groupBy, mode, t.TempDir()
			st, report := compile(t, in, opt)
			drawn, err := engine.Render(t.Context(), st, engine.RenderOptions{Formats: []string{"html", "svg"}, Units: report.Units})
			if err != nil {
				t.Fatal(err)
			}
			boxes, arrows = append(boxes, len(drawn.Scene.Boxes)), append(arrows, len(drawn.Scene.Edges))
			if groupBy != "" && !strings.Contains(string(drawn.Files["svg"]), "messaging") {
				t.Errorf("%s: the unit messaging has no name", mode)
			}
		}
		if boxes[0] != boxes[1] || arrows[0] != arrows[1] {
			t.Errorf("group by %q: boxes %v, arrows %v", groupBy, boxes, arrows)
		}
	}
}

// The model sees placeholders, and what it says about them is drawn.
func TestStrictSuggestions(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("..", "..", "examples", "07-modules-count-foreach", "infra")
	in := engine.Input{Source: dir, PlanFile: filepath.Join(dir, "plan.json"), GraphFile: filepath.Join(dir, "graph.dot")}
	const from, to = `module.service["key-4"].aws_instance.app[0]~1`, `module.service["key-4"].aws_sqs_queue.jobs`
	prompts := make(chan string, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		if !strings.HasSuffix(r.URL.Path, "/chat") {
			return
		}
		prompts <- string(data)
		reply := "```yaml\nformat: \"0.2\"\ntitle: \"Papaya\"\nconnect:\n  '" + from + "':\n    - '" + to + "': \"Mango jobs\"\n```"
		_ = json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"role": "assistant", "content": reply}, "done": true})
	}))
	t.Cleanup(server.Close)
	opt := engine.DefaultOptions()
	opt.Redact, opt.Steps.WorkDir = engine.RedactStrict, t.TempDir()
	opt.AI = engine.AIOptions{Backend: "ollama", OllamaHost: server.URL, Strict: true}
	in.Source, _ = filepath.Abs(in.Source)
	in.PlanFile, _ = filepath.Abs(in.PlanFile)
	in.GraphFile, _ = filepath.Abs(in.GraphFile)
	for _, asked := range []bool{true, false} { // then from the file that was saved
		if !asked {
			opt.AI = engine.AIOptions{}
		}
		st, report := compile(t, in, opt)
		drawn, err := engine.Render(t.Context(), st, engine.RenderOptions{Formats: []string{"svg"}})
		if err != nil {
			t.Fatal(err)
		}
		if text := string(drawn.Files["svg"]); !strings.Contains(text, "Papaya") || !strings.Contains(text, "Mango jobs") {
			t.Errorf("asked %v: the suggestions are not drawn: %v", asked, report.Messages(true))
		}
	}
	prompt := <-prompts
	if strings.Contains(prompt, "orders") || !strings.Contains(prompt, "key-4") {
		t.Errorf("the prompt has a key: %s", prompt)
	}
	if saved := read(t, filepath.Join(opt.Steps.WorkDir, "gocasso.ai.yml")); strings.Contains(saved, "orders") {
		t.Errorf("the saved file has a key:\n%s", saved)
	}
}
