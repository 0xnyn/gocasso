package engine_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/enrich/steps/pipeline"
	"github.com/0xnyn/gocasso/internal/layout/measure"
	"github.com/0xnyn/gocasso/internal/scene"
)

const stackExample = "../../examples/16-multi-unit-stack"

// supplied is the example with plans that exist, without those of some units.
func supplied(t *testing.T, without ...string) engine.Input {
	t.Helper()
	plans := filepath.Join(stackExample, "plans")
	if len(without) > 0 {
		all := os.DirFS(plans)
		plans = t.TempDir()
		if err := fs.WalkDir(all, ".", func(name string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || slices.Contains(without, filepath.Dir(name)) {
				return err
			}
			data, err := fs.ReadFile(all, name)
			if err == nil {
				err = os.MkdirAll(filepath.Join(plans, filepath.Dir(name)), 0o700)
			}
			if err == nil {
				err = os.WriteFile(filepath.Join(plans, name), data, 0o600)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	return engine.Input{Stack: filepath.Join(stackExample, "live"), StackPlans: plans}
}

func TestStackLinksUnits(t *testing.T) {
	t.Parallel()
	st, report := compile(t, supplied(t), engine.DefaultOptions())
	for _, link := range [][2]string{
		{"aws_lambda_function.api", "aws_sqs_queue.shipments"},   // app uses messaging
		{"aws_subnet.private_a", "aws_rds_postgres.orders~1"},    // database is in network
		{"aws_vpc.main", "aws_security_group.api_api"},           // app is in network
		{"aws_lambda_function.api", "aws_rds_postgres.orders~2"}, // app uses database
	} {
		if !st.Graph.Get(link[0]).Contains(link[1]) {
			t.Errorf("no link %s -> %s in\n%s", link[0], link[1], pipeline.Export(st))
		}
	}
	if report.Kind != engine.KindStack || report.Engine != "" || report.MockCreds {
		t.Errorf("%+v", report)
	}
	if !slices.Contains(report.Corrections.Changed, "KW-74") || !slices.Contains(report.Corrections.Active, "KW-74") {
		t.Errorf("%+v", report.Corrections)
	}
	want := []string{"1 connection between units could not be followed to a resource at each end: alarms -> app: no resource is known to use an output of the unit"}
	if got := report.Messages(false); !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if got := report.Units.Of["aws_sqs_queue.shipments"]; got != "messaging" {
		t.Errorf("the queue is of %q", got)
	}
}

// A dump of the merged graph is replayed to the same one, links between units
// included (KW-192).
func TestStackReplay(t *testing.T) {
	t.Parallel()
	for name, opt := range map[string]engine.Options{"default": engine.DefaultOptions(), "terravision": compat()} {
		opt.DebugDir = t.TempDir()
		st, report := compile(t, supplied(t), opt)
		again := opt
		again.DebugDir = ""
		replayed, _ := compile(t, engine.Input{Source: report.DebugFile}, again)
		if got, want := string(pipeline.Export(replayed)), string(pipeline.Export(st)); got != want {
			t.Errorf("%s: got\n%s\nwant\n%s", name, got, want)
		}
	}
}

func TestStackAnnotationsAndDetail(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "a.yml")
	if err := os.WriteFile(file, []byte("format: 0.3\ntitle: Mine\nconnect:\n  aws_sqs_queue.shipments:\n    - aws_sns_topic.alarms: Late\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	opt := engine.DefaultOptions()
	opt.Annotations, opt.Simplified, opt.GroupBy = file, true, engine.GroupByUnit
	st, _ := compile(t, supplied(t), opt)
	// Arrows start at a topic, whichever way they are written.
	if title, _ := st.Annotations.GetStr("title"); title != "Mine" || !st.Graph.Get("aws_sns_topic.alarms").Contains("aws_sqs_queue.shipments") {
		t.Errorf("the annotations are not used:\n%s", pipeline.Export(st))
	}
	if st.Graph.Has("aws_vpc.main") || !st.Graph.Get("aws_group.unit-app").Contains("aws_lambda_function.api") {
		t.Errorf("not simplified, or not grouped:\n%s", pipeline.Export(st))
	}
}

func TestStackExplain(t *testing.T) {
	t.Parallel()
	opt := engine.DefaultOptions()
	opt.Explain = true
	_, report := compile(t, supplied(t), opt)
	for query, want := range map[string]string{
		"aws_lambda_function.api -> aws_sqs_queue.shipments": "app: aws_lambda_function.api -> messaging: aws_sqs_queue.shipments (environment). Wired by app var.settings <- messaging output.queue_url (terragrunt app/terragrunt.hcl:32)",
		"aws_db_subnet_group.orders":                         "database: aws_db_subnet_group.orders -> network: aws_subnet.private_a (subnet_ids)",
	} {
		text, err := engine.Explain(report, query)
		if err != nil || !strings.Contains(text, "Between units:\n") || !strings.Contains(text, want) {
			t.Errorf("%s: %v\n%s", query, err, text)
		}
	}
}

func TestStackErrors(t *testing.T) {
	t.Parallel()
	live := filepath.Join(stackExample, "live")
	manifest := filepath.Join(stackExample, "remote-state", "stack.yml")
	plan := plans("hybrid_network")
	for name, c := range map[string]struct {
		in   engine.Input
		text string
	}{
		"nothing there":       {engine.Input{Stack: "/no/such/stack.yml"}, "the units: "},
		"plans of a manifest": {engine.Input{Stack: manifest, StackPlans: live}, "names the plans itself"},
		"no units":            {engine.Input{Source: filepath.Join(stackExample, "modules"), StackPlans: live}, "no Terragrunt units found"},
		"one plan":            {engine.Input{Stack: live, PlanFile: plan.PlanFile, GraphFile: plan.GraphFile}, "about one root module"},
		"no plan at all":      {engine.Input{Stack: live, StackPlans: t.TempDir()}, "no unit of the stack can be drawn: alarms: there is no plan for it"},
	} {
		if _, _, err := engine.Compile(t.Context(), c.in, engine.DefaultOptions()); err == nil || !strings.Contains(err.Error(), c.text) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A folder of units is a stack by itself, but not in the profile terravision
	// or without the correction. There is no engine here, so that is where it ends.
	off := engine.DefaultOptions()
	off.Steps.Corrections = off.Steps.Corrections.Without(kw74)
	for _, c := range []struct {
		opt  engine.Options
		kind engine.Kind
	}{{engine.DefaultOptions(), engine.KindStack}, {compat(), engine.KindTerraform}, {off, engine.KindTerraform}} {
		c.opt.Ingest.Env = []string{"PATH=/nonexistent"}
		if _, report, err := engine.Compile(t.Context(), engine.Input{Source: live}, c.opt); err == nil || report.Kind != c.kind {
			t.Errorf("%s: %s, %v", c.kind, report.Kind, err)
		}
	}
}

// TestStackDrawing checks both views, with and without units that have no plan:
// the structure holds as for every picture, and all that is known by unit alone
// is there, as a line between boxes or in the legend.
func TestStackDrawing(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, groupBy string
		without       []string
		lines         []string // from box to box
		legend        []string
		missing       []string
	}{
		{
			"networks", "", nil, nil,
			[]string{"Unit dependencies without a line", "alarms → app"},
			nil,
		},
		{
			"networks, two missing", "",
			[]string{"database", "messaging"},
			nil,
			[]string{"Placeholder: this unit could not be planned or drawn", "alarms → app", "app → database: aws_lambda_function.api", "database → network"},
			[]string{"database (not drawn)", "messaging (not drawn)"},
		},
		{
			"units", engine.GroupByUnit, nil,
			[]string{"alarms -> app", "app -> network", "database -> network"},
			[]string{"Declared dependency: the unit uses the one that the arrow points to"},
			nil,
		},
		{
			"units, two missing", engine.GroupByUnit,
			[]string{"database", "messaging"},
			[]string{
				"alarms -> app", "app -> database (not drawn)", "app -> messaging (not drawn)", "app -> network", "database (not drawn) -> network",
			},
			[]string{"Placeholder: this unit could not be planned or drawn"},
			[]string{"database (not drawn)", "messaging (not drawn)"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			opt := engine.DefaultOptions()
			opt.GroupBy = c.groupBy
			st, report := compile(t, supplied(t, c.without...), opt)
			var warnings []string
			r, err := engine.Render(t.Context(), st, engine.RenderOptions{
				Formats: []string{"svg", "drawio", "html"}, Units: report.Units, Warn: func(m string) { warnings = append(warnings, m) },
			})
			if err != nil {
				t.Fatal(err)
			}
			checkStructure(t, engine.DefaultLayout, measure.Of(r.Scene, r.Geometry))
			if len(warnings) > 0 {
				t.Errorf("%q", warnings)
			}
			var lines, missing []string
			for _, e := range r.Scene.Edges {
				if e.Kind == scene.UnitLink {
					lines = append(lines, r.Scene.Boxes[e.From].Label+" -> "+r.Scene.Boxes[e.To].Label)
				}
			}
			for _, b := range r.Scene.Boxes {
				if b.Missing {
					missing = append(missing, b.Label)
					for format, data := range r.Files {
						if !strings.Contains(string(data), "neither tfplan.json nor plan.json") {
							t.Errorf("%s does not say why %s is missing", format, b.Label)
						}
					}
				}
			}
			slices.Sort(lines)
			slices.Sort(missing)
			if !slices.Equal(lines, c.lines) || !slices.Equal(missing, c.missing) {
				t.Errorf("lines %q, missing %q", lines, missing)
			}
			var legend []string
			for _, it := range r.Scene.Legend.Items {
				if text, ok := it.(scene.Text); ok {
					legend = append(legend, text.S)
				}
			}
			for _, want := range c.legend {
				if !slices.Contains(legend, want) {
					t.Errorf("the legend lacks %q: %q", want, legend)
				}
			}
		})
	}
}
