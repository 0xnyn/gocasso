package explain_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/enrich/steps/pipeline"
	"github.com/0xnyn/gocasso/internal/explain"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
)

func cases(t *testing.T) []*paritytest.Case {
	t.Helper()
	all, err := paritytest.Cases()
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func golden(t *testing.T, name string) *paritytest.Case {
	t.Helper()
	for _, c := range cases(t) {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("no case %s", name)
	return nil
}

func trace(t *testing.T, c *paritytest.Case, change func(st *enrich.State)) (*explain.Report, *enrich.State) {
	t.Helper()
	st, err := c.Input(false)
	if err != nil {
		t.Fatal(err)
	}
	if change != nil {
		change(st)
	}
	env, err := paritytest.RecordedEnv(st)
	if err != nil {
		t.Fatal(err)
	}
	r, err := explain.Trace(t.Context(), st, env)
	if err != nil {
		t.Fatal(err)
	}
	return r, st
}

// Tracing gives the reference's graph, byte for byte, although two steps run in
// parts; and all of it, in every golden case, has an explanation.
func TestTraceGoldens(t *testing.T) {
	t.Parallel()
	nodes, edges, unexplained := 0, 0, 0
	for _, c := range cases(t) {
		r, st := trace(t, c, nil)
		if d, err := c.CheckExport(st); err != nil || !d.Equal() {
			t.Fatalf("%s: another graph than the reference's: %v\n%s", c.Name, err, d)
		}
		if got := r.Nodes(); !slices.Equal(got, slices.Sorted(slices.Values(st.Graph.Keys()))) {
			t.Errorf("%s: other nodes than the graph: %v", c.Name, got)
		}
		for _, node := range r.Nodes() {
			nodes++
			x := r.Node(node)
			if len(x.History) == 0 || x.Status == explain.Gone {
				t.Errorf("%s: %s is not explained", c.Name, node)
			}
			for _, life := range r.NodeLives(node) {
				if life.Birth.Because == "" && len(life.Birth.From) == 0 {
					t.Errorf("%s: %s came from nowhere in %s", c.Name, node, life.Birth.Place)
				}
			}
		}
		for _, e := range r.Edges() {
			edges++
			x := r.Link(e)
			if len(x.History) == 0 || x.Status != explain.InGraph {
				t.Errorf("%s: %s is not explained", c.Name, e)
			}
			last := r.EdgeLives(e)
			b := last[len(last)-1].Birth
			if b.Because == "" && len(b.Follows) == 0 {
				t.Errorf("%s: %s came from nowhere in %s", c.Name, e, b.Place)
			}
			if strings.HasPrefix(b.Because, "no attribute") {
				unexplained++
			}
		}
	}
	t.Logf("%d nodes and %d links explained, %d of them without the attribute", nodes, edges, unexplained)
}

// The same with the corrections of the reference's mistakes switched on: whatever
// the pipeline does then, tracing does not change it.
func TestTraceWithCorrections(t *testing.T) {
	t.Parallel()
	for _, c := range cases(t) {
		var exports [2]string
		for i := range exports {
			st, err := c.Input(false)
			if err != nil {
				t.Fatal(err)
			}
			env, err := paritytest.RecordedEnv(st)
			if err != nil {
				t.Fatal(err)
			}
			env.Options.Corrections = enrich.DefaultCorrections()
			var r *explain.Report
			if i == 0 {
				err = pipeline.Run(t.Context(), st, env)
			} else {
				r, err = explain.Trace(t.Context(), st, env)
			}
			if err != nil {
				t.Fatal(err)
			}
			exports[i] = string(pipeline.Export(st))
			if r == nil {
				continue
			}
			for _, e := range r.Edges() {
				if len(r.Link(e).History) == 0 {
					t.Errorf("%s: %s is not explained", c.Name, e)
				}
			}
		}
		if exports[0] != exports[1] {
			t.Errorf("%s: tracing gives another graph", c.Name)
		}
	}
}

// The record is checked against the oracle's dumps: what it says was there after
// each step is what the reference had.
func TestRecordIsThatOfTheOracle(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"aws/wordpress", "aws/waf-alb", "aws/eks-karpenter", "aws/agentcore", "aws/module-count-in-foreach",
		"azure/azure-appgw-lb", "gcp/gcp-three-tier-webapp", "gcp/gcp-us10-lb-http",
	} {
		c := golden(t, name)
		r, _ := trace(t, c, nil)
		for step := 0; step <= paritytest.LastStep; step++ {
			st, err := c.State(step)
			if err != nil {
				t.Fatal(err)
			}
			for node, links := range st.Graph.All() {
				if !there(r.NodeLives(node), step) {
					t.Errorf("%s: after step %d the oracle has %s, the record does not", name, step, node)
				}
				for _, to := range links.All() {
					if e := (explain.Edge{From: node, To: to}); !there(r.EdgeLives(e), step) {
						t.Errorf("%s: after step %d the oracle has %s, the record does not", name, step, e)
					}
				}
			}
			nodes, edges := r.At(step)
			for _, node := range nodes {
				if !st.Graph.Has(node) {
					t.Errorf("%s: after step %d the record has %s, the oracle does not", name, step, node)
				}
			}
			for _, e := range edges {
				if !st.Graph.Get(e.From).Contains(e.To) {
					t.Errorf("%s: after step %d the record has %s, the oracle does not", name, step, e)
				}
			}
		}
	}
}

func there(lives []explain.Life, step int) bool {
	return slices.ContainsFunc(lives, func(l explain.Life) bool {
		return l.Birth.Place.Step <= step && (l.Death == nil || l.Death.Place.Step > step)
	})
}

// The fixtures were checked by hand against testdata/golden/*/*/steps; see
// testdata/explain/README.md. The first two lines of each are the case and the
// query.
func TestFixtures(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("../../testdata/explain/*.txt")
	if err != nil || len(files) < 12 {
		t.Fatalf("%d fixtures, %v", len(files), err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file) //nolint:gosec // a fixture
		if err != nil {
			t.Fatal(err)
		}
		name, rest, _ := strings.Cut(string(data), "\n")
		query, want, _ := strings.Cut(rest, "\n")
		r, _ := trace(t, golden(t, name), nil)
		found, err := r.Explain(query)
		if err != nil {
			t.Errorf("%s: %v", file, err)
			continue
		}
		var got strings.Builder
		for _, x := range found {
			got.WriteString("\n" + x.Text())
		}
		if got.String() != want {
			t.Errorf("%s: got\n%s", file, got.String())
		}
	}
}

// A link that is turned round, and by a correction back again, is there for the
// reason that it was made, and not for the one it was turned round the first time.
func TestLinkTurnedTwice(t *testing.T) {
	t.Parallel()
	found := 0
	for _, c := range cases(t) {
		st, err := c.Input(false)
		if err != nil {
			t.Fatal(err)
		}
		env, err := paritytest.RecordedEnv(st)
		if err != nil {
			t.Fatal(err)
		}
		env.Options.Corrections = enrich.DefaultCorrections()
		r, err := explain.Trace(t.Context(), st, env)
		if err != nil {
			t.Fatal(err)
		}
		for _, node := range r.Nodes() {
			for _, l := range r.Node(node).Arrows {
				lives := r.EdgeLives(l.Edge)
				last := lives[len(lives)-1].Birth
				if len(lives) < 2 || !last.Turned {
					continue
				}
				found++
				if l.Since.Step >= last.Place.Step || strings.Contains(l.Because, "TerraVision has a rule") {
					t.Errorf("%s: %s is since %s: %s", c.Name, l.Edge, l.Since, l.Because)
				}
			}
		}
	}
	if found == 0 {
		t.Error("no link is turned round twice")
	}
}

// The copies of a cluster in auto mode are those of the cluster (_1, not ~1).
func TestNumberedCopies(t *testing.T) {
	t.Parallel()
	r, _ := trace(t, golden(t, "aws/eks-automode"), nil)
	x := r.Node("aws_eks_cluster.auto")
	if want := []string{"aws_eks_cluster_auto.auto_1", "aws_eks_cluster_auto.auto_2"}; x.Status != explain.Gone || !slices.Equal(x.NowAs, want) {
		t.Errorf("%s, now %v, want %v", x.Status, x.NowAs, want)
	}
	if x := r.Node("aws_eks_cluster_auto.auto_2"); !slices.Equal(x.Resources, []string{"aws_eks_cluster.auto"}) {
		t.Errorf("auto_2 stands for %v", x.Resources)
	}
}

func TestLookup(t *testing.T) {
	t.Parallel()
	r, _ := trace(t, golden(t, "gcp/gcp-us10-lb-http"), nil)
	const m = "module.gce-lb-http.google_compute_"
	for query, want := range map[string]string{
		m + "url_map.default[0]~1":                                          m + "url_map.default[0]~1", // the name itself
		m + "url_map.default[0]":                                            m + "url_map.default[0]~1", // an address
		m + `health_check.default["default"]`:                               m + `health_check.default["default"][default]~1`,
		m + "url_map.default":                                               m + "url_map.default[0]~1",
		"google_compute_url_map.default[0]":                                 m + "url_map.default[0]~1", // without the module
		"google_compute_url_map.default":                                    m + "url_map.default[0]~1",
		" google_compute_network.vpc ->  google_compute_firewall.firewall ": "google_compute_network.vpc -> google_compute_firewall.firewall",
	} {
		found, err := r.Explain(query)
		var got []string
		for _, x := range found {
			got = append(got, x.Name)
		}
		if err != nil || strings.Join(got, "|") != want {
			t.Errorf("%s: %q, %v", query, got, err)
		}
	}
	for query, near := range map[string]string{
		"google_compute_netwrok.vpc": "google_compute_network.vpc",
		"subnet":                     "google_compute_subnetwork.subnet",
		"google_compute_network.vpc -> google_compute_url_map.default": "google_compute_network.vpc -> google_compute_firewall.firewall",
		"nothing.like_this_at_all_anywhere":                            "",
	} {
		_, err := r.Explain(query)
		var missing *explain.NotFoundError
		if !errors.As(err, &missing) {
			t.Errorf("%s: %v", query, err)
			continue
		}
		if near == "" && len(missing.Near) > 0 || near != "" && !slices.Contains(missing.Near, near) {
			t.Errorf("%s: near %q", query, missing.Near)
		}
	}
}

// What the user's annotation file does is told apart from the automatic
// annotations, although both are one step.
func TestUserAnnotations(t *testing.T) {
	t.Parallel()
	r, st := trace(t, golden(t, "aws/s3-notification-lambda"), func(st *enrich.State) {
		v, err := graph.DecodeJSON([]byte(`{"format":"0.1","add":{"aws_sns_topic.mine":{}},
			"connect":{"aws_lambda_function.image_processor":["aws_sns_topic.mine"]},"remove":["aws_iam_role.lambda_role"]}`))
		if err != nil {
			t.Fatal(err)
		}
		st.Annotations = v.(*graph.Dict)
	})
	if !st.Graph.Has("aws_sns_topic.mine") || st.Annotations.Len() == 0 {
		t.Error("the annotations were not applied")
	}
	for query, want := range map[string]string{
		"aws_sns_topic.mine":                                        "your annotation file adds it",
		"aws_cloudwatch_log_group.cloudwatch":                       "added for each",
		"aws_lambda_function.image_processor -> aws_sns_topic.mine": "your annotation file adds it",
		"aws_iam_role.lambda_role":                                  "add_annotations (your annotations)\n       aws_iam_role.lambda_role is removed",
	} {
		found, err := r.Explain(query)
		if err != nil || !strings.Contains(found[0].Text(), want) {
			t.Errorf("%s: %v, %v", query, found, err)
		}
	}
}

// A graph file has no steps; what is done to a finished graph can be added.
func TestStaticAndObserve(t *testing.T) {
	t.Parallel()
	g := graph.NewGraph()
	g.SetLinks("aws_vpc.a", "aws_instance.b")
	g.SetLinks("aws_instance.b", "aws_instance.c")
	g.SetLinks("aws_instance.c")
	st := &enrich.State{Graph: g}
	p, err := rules.Lookup("aws")
	if err != nil {
		t.Fatal(err)
	}
	env := enrich.Env{Rules: p, Common: rules.Common()}
	r := explain.Static(st, env)
	x := r.Node("aws_instance.b")
	if len(x.Inside) != 1 || len(x.Arrows) != 1 || !strings.Contains(x.Text(), "written in the graph file") {
		t.Errorf("%s", x.Text())
	}
	st.DeleteNode("aws_instance.c", true, true)
	r.Observe("simplify", st, env)
	x = r.Node("aws_instance.c")
	if x.Status != explain.Gone || !strings.Contains(x.Text(), "19 simplify\n       aws_instance.c is removed") {
		t.Errorf("%s", x.Text())
	}
	if x := r.Link(explain.Edge{From: "aws_instance.b", To: "aws_instance.c"}); x.Status != explain.Gone {
		t.Errorf("%s", x.Text())
	}
}

// A secret in an attribute that makes a link does not get into its reason.
func TestReasonsHaveNoValues(t *testing.T) {
	t.Parallel()
	r, _ := trace(t, golden(t, "aws/s3-notification-lambda"), func(st *enrich.State) {
		for _, node := range st.Meta.Keys() {
			st.Meta.GetDict(node).Set("note", graph.Str("hunter2 aws_s3_bucket.uploads"))
		}
	})
	for _, e := range r.Edges() {
		if strings.Contains(r.Link(e).Text(), "hunter2") {
			t.Fatal(r.Link(e).Text())
		}
	}
}

// Names can be those that gocasso graph prints, and the answers have them, with
// the internal one beside it.
func TestExportedNames(t *testing.T) {
	t.Parallel()
	r, _ := trace(t, golden(t, "aws/wordpress"), nil)
	for query, want := range map[string]string{
		"tv_aws_fargate.ecs~1": "tv_aws_fargate.ecs~1 (aws_fargate.ecs~1)\n",
		"aws_fargate.ecs~1":    "tv_aws_fargate.ecs~1 (aws_fargate.ecs~1)\n",
		"tv_aws_fargate.ecs~1 -> tv_aws_rds_aurora_mysql.this~1": "tv_aws_fargate.ecs~1 (aws_fargate.ecs~1) -> " +
			"tv_aws_rds_aurora_mysql.this~1 (aws_rds_aurora_mysql.this~1)\n",
	} {
		found, err := r.Explain(query)
		if err != nil || len(found) != 1 || !strings.HasPrefix(found[0].Text(), want) {
			t.Errorf("%s: %v, %v", query, found, err)
		}
	}
	// Every name that the export has can be asked for.
	for _, name := range r.Nodes() {
		if found, err := r.Explain(graph.PublicName(name)); err != nil || found[0].Name != name {
			t.Errorf("%s: %v, %v", graph.PublicName(name), found, err)
		}
	}
	_, err := r.Explain("tv_aws_fargte.ecs~1")
	var missing *explain.NotFoundError
	if !errors.As(err, &missing) || missing.Query != "tv_aws_fargte.ecs~1" || !slices.Contains(missing.Near, "tv_aws_fargate.ecs~1") {
		t.Errorf("error %v", err)
	}
}

// A merged resource is followed to the nodes that stand for it in the end, past
// one that is still there.
func TestMergedResourceGoesOn(t *testing.T) {
	t.Parallel()
	r, _ := trace(t, golden(t, "aws/wordpress"), nil)
	found, err := r.Explain("module.alb.aws_lb.this[0]")
	if err != nil || len(found) != 1 {
		t.Fatalf("%v, %v", found, err)
	}
	if got, want := strings.Join(found[0].NowAs, " "), "aws_alb.elb~1 aws_alb.elb~2 aws_alb.elb~3 aws_lb.elb"; got != want {
		t.Errorf("now %s, want %s", got, want)
	}
	text := found[0].Text()
	for _, want := range []string{
		"goes on as aws_lb.elb", "aws_lb.elb is redrawn as aws_alb.elb", "aws_alb.elb is copied as aws_alb.elb~1, aws_alb.elb~2, aws_alb.elb~3",
	} {
		if strings.Count(text, want) != 1 {
			t.Errorf("not once %q in\n%s", want, text)
		}
	}
	for _, other := range []string{"_listener", "_target_group"} {
		if strings.Contains(text, other) {
			t.Errorf("the text is about %s, which was not asked for:\n%s", other, text)
		}
	}
}

// One unknown name does not hide the answers for the others.
func TestExplainAll(t *testing.T) {
	t.Parallel()
	r, _ := trace(t, golden(t, "aws/wordpress"), nil)
	answers, err := r.ExplainAll("aws_alb.elb~1", "aws_nope.x", "aws_lb.elb")
	if len(answers) != 3 || answers[0].Err != nil || answers[1].Err == nil || answers[2].Err != nil {
		t.Fatalf("answers %+v", answers)
	}
	var missing *explain.NotFoundError
	if !errors.As(err, &missing) || missing.Query != "aws_nope.x" {
		t.Errorf("error %v", err)
	}
	if answers[0].Found[0].Name != "aws_alb.elb~1" || answers[2].Found[0].Name != "aws_lb.elb" || answers[1].Query != "aws_nope.x" {
		t.Errorf("answers %+v", answers)
	}
	if _, err := r.ExplainAll("aws_alb.elb~1"); err != nil {
		t.Error(err)
	}
}

// A resource address without its index, or without that of a module, means all
// instances, also where a step had used just that name for a while.
func TestInstances(t *testing.T) {
	t.Parallel()
	for _, corrections := range []enrich.Corrections{{}, enrich.DefaultCorrections()} {
		for _, name := range []string{"aws/eks-basic", "gcp/gcp-us10-lb-http", "aws/module-count-in-foreach", "azure/azure-appgw-lb"} {
			st, err := golden(t, name).Input(false)
			if err != nil {
				t.Fatal(err)
			}
			env, err := paritytest.RecordedEnv(st)
			if err != nil {
				t.Fatal(err)
			}
			env.Options.Corrections = corrections
			r, err := explain.Trace(t.Context(), st, env)
			if err != nil {
				t.Fatal(err)
			}
			instances := map[string][]string{} // by address without any index
			for _, v := range st.PlannedResources.Items {
				rc, _ := v.(*graph.Dict)
				address, _ := rc.GetStr("address")
				a, err := graph.ParseAddress(address)
				if mode, _ := rc.GetStr("mode"); err != nil || mode != "managed" {
					continue
				}
				a = a.Resource()
				for i := range a.Module {
					a.Module[i].Key = graph.InstanceKey{}
				}
				if a.String() != address {
					instances[a.String()] = append(instances[a.String()], address)
				}
			}
			if len(instances) == 0 {
				t.Errorf("%s has no instances", name)
			}
			for query, want := range instances {
				answers, err := r.ExplainAll(query)
				if err != nil {
					t.Errorf("%s, %s: %v", name, query, err)
					continue
				}
				if slices.Contains(r.Nodes(), query) {
					continue // one node for all of them
				}
				got := slices.Sorted(slices.Values(answers[0].Planned))
				if slices.Sort(want); !slices.Equal(got, want) {
					t.Errorf("%s, %s: instances %q, want %q", name, query, got, want)
				}
				stands := map[string]bool{}
				for _, x := range answers[0].Found {
					for _, a := range x.Resources {
						stands[a] = true
					}
				}
				for _, w := range want {
					if !stands[w] {
						t.Errorf("%s, %s: nothing about %s", name, query, w)
					}
				}
				if len(want) > 1 && !strings.HasPrefix(answers[0].Text(nil), fmt.Sprintf("%s: %d instances in the plan\n", query, len(want))) {
					t.Errorf("%s, %s: no number in\n%s", name, query, answers[0].Text(nil))
				}
			}
		}
	}
}

func TestModule(t *testing.T) {
	t.Parallel()
	r, _ := trace(t, golden(t, "gcp/gcp-us10-lb-http"), nil)
	const m = "module.gce-lb-http"
	answers, err := r.ExplainAll(m)
	if err != nil || !answers[0].Module || len(answers[0].Planned) == 0 {
		t.Fatalf("%+v, %v", answers, err)
	}
	text := answers[0].Text(nil)
	for _, want := range []string{
		fmt.Sprintf("%s: %d resources in the plan\n", m, len(answers[0].Planned)),
		"  " + m + ".google_compute_url_map.default[0]: in the graph as " + m + ".google_compute_url_map.default[0]~1\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if strings.Count(text, "\n") != len(answers[0].Planned)+1 {
		t.Errorf("not a line for each:\n%s", text)
	}
	var missing *explain.NotFoundError
	if _, err := r.Explain("module.nope"); !errors.As(err, &missing) {
		t.Errorf("module.nope: %v", err)
	}
}
