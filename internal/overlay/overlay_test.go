package overlay_test

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay"
	"github.com/0xnyn/gocasso/internal/overlay/redact"
)

const fixtures = "../../testdata/overlay/"

func read(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(fixtures, name)) //nolint:gosec // a fixture
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func dict(t *testing.T, s string) *graph.Dict {
	t.Helper()
	v, err := graph.DecodeJSON([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v.(*graph.Dict)
}

// state makes a state of names: nodes in the graph, and resources of the code
// by the names that the reference gives them.
func state(t *testing.T, resources, drawn []string, into string) *enrich.State {
	t.Helper()
	st := &enrich.State{Graph: graph.NewGraph(), Meta: &graph.Dict{}, OriginalMeta: &graph.Dict{}, ConsolidatedInto: dict(t, into)}
	for _, n := range drawn {
		st.Graph.SetLinks(n)
	}
	for _, r := range resources {
		st.OriginalMeta.Set(r, &graph.Dict{})
	}
	return st
}

func golden(t *testing.T, name string) *enrich.State {
	t.Helper()
	cases, err := paritytest.Cases()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if c.Name == name {
			st, err := c.State(paritytest.LastStep + 1)
			if err != nil {
				t.Fatal(err)
			}
			return st
		}
	}
	t.Fatalf("no case %s", name)
	return nil
}

func equal(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

func TestAddress(t *testing.T) {
	t.Parallel()
	for node, want := range map[string]string{
		"aws_subnet.p":                  "aws_subnet.p",
		"aws_subnet.p[0]~1":             "aws_subnet.p[0]",
		"aws_subnet.p~12":               "aws_subnet.p",
		`module.a["x"].aws_y.z["k"][k]`: `module.a["x"].aws_y.z["k"]`,
		`aws_y.z["a~b"][a~b]~1`:         `aws_y.z["a~b"]`,
		`aws_y.z["a~b"]`:                `aws_y.z["a~b"]`,
		"aws_sg.a[0]~1_web":             "aws_sg.a[0]",
	} {
		if got := overlay.Address(node); got != want {
			t.Errorf("%s: got %s, want %s", node, got, want)
		}
	}
}

func TestIndex(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		resources, drawn []string
		into             string
		want             map[string][]string // address to nodes
	}{
		"count": { // the reference's --state compares x[0] with x[0]~1
			resources: []string{"aws_subnet.p[0]~1", "aws_subnet.p[1]~2"},
			drawn:     []string{"aws_subnet.p[0]~1", "aws_subnet.p[1]~2"},
			want:      map[string][]string{"aws_subnet.p[0]": {"aws_subnet.p[0]~1"}, "aws_subnet.p[1]": {"aws_subnet.p[1]~2"}},
		},
		"count without index": {
			resources: []string{"aws_instance.w[0]~1", "aws_instance.w[1]~2"},
			drawn:     []string{"aws_instance.w~1", "aws_instance.w~2"},
			want:      map[string][]string{"aws_instance.w[0]": {"aws_instance.w~1"}, "aws_instance.w[1]": {"aws_instance.w~2"}},
		},
		"for_each": {
			resources: []string{`aws_subnet.p["a.b"][a.b]`, `aws_subnet.p["c"]`},
			drawn:     []string{`aws_subnet.p["a.b"][a.b]~1`, `aws_subnet.p["c"]~2`},
			want:      map[string][]string{`aws_subnet.p["a.b"]`: {`aws_subnet.p["a.b"][a.b]~1`}, `aws_subnet.p["c"]`: {`aws_subnet.p["c"]~2`}},
		},
		"one node for all instances": {
			resources: []string{"aws_instance.w[0]~1", "aws_instance.w[1]~2"},
			drawn:     []string{"aws_instance.w"},
			want:      map[string][]string{"aws_instance.w[0]": {"aws_instance.w"}, "aws_instance.w[1]": {"aws_instance.w"}},
		},
		"copies of one resource": {
			resources: []string{"aws_ecs_x.a"},
			drawn:     []string{"aws_ecs_x.a~1", "aws_ecs_x.a~2"},
			want:      map[string][]string{"aws_ecs_x.a": {"aws_ecs_x.a~1", "aws_ecs_x.a~2"}},
		},
		"modules": {
			resources: []string{`module.a["x"].module.b[0].aws_vpc.this[0]~1`, `module.a["y"].module.b[0].aws_vpc.this[0]~1`},
			drawn:     []string{`module.a["x"].module.b[0].aws_vpc.this[0]~1`},
			want:      map[string][]string{`module.a["x"].module.b[0].aws_vpc.this[0]`: {`module.a["x"].module.b[0].aws_vpc.this[0]~1`}, `module.a["y"].module.b[0].aws_vpc.this[0]`: nil},
		},
		"merged, redrawn and copied": {
			resources: []string{"aws_lb.main", "module.m.aws_lb_listener.https[0]~1", "aws_ecs_service.s", "aws_ecs_cluster.c"},
			drawn:     []string{"aws_lb.elb", "aws_alb.elb~1", "aws_alb.elb~2", "aws_fargate.ecs~1", "aws_ecs_cluster.ecs"},
			into:      `{"aws_lb.main":"aws_lb.elb","module.m.aws_lb_listener.https[0]~1":"aws_lb.elb","module.m.aws_lb_listener.https[0]":"aws_lb.elb","aws_ecs_service.s":"aws_ecs_service.ecs","aws_ecs_cluster.c":"aws_ecs_service.ecs"}`,
			want: map[string][]string{
				"aws_lb.main":                       {"aws_alb.elb~1", "aws_alb.elb~2", "aws_lb.elb"},
				"module.m.aws_lb_listener.https[0]": {"aws_alb.elb~1", "aws_alb.elb~2", "aws_lb.elb"},
				"aws_ecs_service.s":                 {"aws_fargate.ecs~1"},
				"aws_ecs_cluster.c":                 {"aws_ecs_cluster.ecs"},
			},
		},
		"variants": {
			resources: []string{"aws_rds_cluster.this", "aws_db_instance.pg", "aws_eks_cluster.auto"},
			drawn:     []string{"aws_rds_aurora_mysql.this~1", "aws_rds_aurora_mysql.this~2", "aws_rds_postgres.pg", "aws_eks_cluster_auto.auto_1"},
			want: map[string][]string{
				"aws_rds_cluster.this": {"aws_rds_aurora_mysql.this~1", "aws_rds_aurora_mysql.this~2"},
				"aws_db_instance.pg":   {"aws_rds_postgres.pg"},
				"aws_eks_cluster.auto": {"aws_eks_cluster_auto.auto_1"},
			},
		},
		"variants with module, key and number": { // as gocasso's corrections name them
			resources: []string{`module.m["a.b"].aws_db_instance.pg["x.y"]`, "aws_lb.one[0]~1", "module.m.aws_lb.two"},
			drawn:     []string{`module.m["a.b"].aws_rds_postgres.pg["x.y"]~1`, `module.m["a.b"].aws_rds_postgres.pg["x.y"]~2`, "aws_alb.one~1", "aws_alb.one~2", "module.m.aws_nlb.two"},
			want: map[string][]string{
				`module.m["a.b"].aws_db_instance.pg["x.y"]`: {`module.m["a.b"].aws_rds_postgres.pg["x.y"]~1`, `module.m["a.b"].aws_rds_postgres.pg["x.y"]~2`},
				"aws_lb.one[0]": {"aws_alb.one~1", "aws_alb.one~2"}, "module.m.aws_lb.two": {"module.m.aws_nlb.two"},
			},
		},
		"merged into an instance": {
			resources: []string{"module.m.aws_acm_certificate.c[0]~1", "module.m.aws_acm_certificate_validation.c[0]~1", "aws_lb.w[0]~1", "aws_lb_listener.w[0]~1"},
			drawn:     []string{"module.m.aws_acm_certificate.c[0]~1", "aws_lb.w~1", "aws_lb.w~2"},
			into:      `{"module.m.aws_acm_certificate_validation.c[0]~1":"module.m.aws_acm_certificate.c[0]~1","aws_lb_listener.w[0]~1":"aws_lb.w[0]~1"}`,
			want: map[string][]string{
				"module.m.aws_acm_certificate.c[0]":            {"module.m.aws_acm_certificate.c[0]~1"},
				"module.m.aws_acm_certificate_validation.c[0]": {"module.m.aws_acm_certificate.c[0]~1"},
				"aws_lb.w[0]": {"aws_lb.w~1", "aws_lb.w~2"}, "aws_lb_listener.w[0]": {"aws_lb.w~1", "aws_lb.w~2"},
			},
		},
		"copies of security groups": {
			resources: []string{"aws_security_group.web", "aws_security_group.web_db", "aws_security_group.other"},
			drawn:     []string{"aws_security_group.web_elb~1", "aws_security_group.web_db", "aws_security_group.web_db_main"},
			want: map[string][]string{
				"aws_security_group.web": {"aws_security_group.web_elb~1"}, "aws_security_group.web_db": {"aws_security_group.web_db", "aws_security_group.web_db_main"},
				"aws_security_group.other": nil,
			},
		},
		"not the only one of its type": { // the reference would mark b for a
			resources: []string{"aws_instance.a", "aws_instance.b"},
			drawn:     []string{"aws_instance.b"},
			want:      map[string][]string{"aws_instance.a": nil, "aws_instance.b": {"aws_instance.b"}},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if tt.into == "" {
				tt.into = "{}"
			}
			x := overlay.NewIndex(state(t, tt.resources, tt.drawn, tt.into), nil)
			if got := len(x.Addresses()); got != len(tt.want) {
				t.Errorf("%d resources: %q", got, x.Addresses())
			}
			for address, nodes := range tt.want {
				equal(t, address, x.Nodes(address), nodes...)
				for _, n := range nodes {
					if !slices.Contains(x.Sources(n), address) {
						t.Errorf("%s is not a source of %s", address, n)
					}
				}
			}
		})
	}
}

func TestWhyNotDrawn(t *testing.T) {
	t.Parallel()
	st := state(t, []string{"aws_a.drawn", "aws_a.rest", "module.m.aws_b.x[0]~1", "aws_c.x", "aws_route.r", "aws_rds_pg.d~1"},
		[]string{"aws_a.drawn", "aws_route.r"}, `{"aws_c.x":"aws_c.all"}`)
	st.NodeList = graph.NewNames("aws_a.drawn", "aws_a.rest", "module.m.aws_b.x[0]~1", "aws_c.x", "aws_route.r")
	st.Hidden = graph.NewStrList("aws_route")
	st.Annotations = dict(t, `{"remove":["aws_b.*", "aws_x.y"]}`)
	x := overlay.NewIndex(st, overlay.Visible(st))
	equal(t, "resources", x.Addresses(), "aws_a.drawn", "aws_a.rest", "aws_c.x", "aws_route.r", "module.m.aws_b.x[0]")
	for address, want := range map[string]string{
		"aws_a.drawn":         "",
		"aws_a.rest":          "it is left out as a detail of other resources",
		"module.m.aws_b.x[0]": "the annotations remove it",
		"aws_c.x":             "it is part of aws_c.all, which is not drawn",
		"aws_route.r":         "resources of this type are not drawn",
		"aws_a.gone":          "its block is not in the code",
	} {
		if got := x.WhyNotDrawn(address); got != want {
			t.Errorf("%s: %q, want %q", address, got, want)
		}
	}
}

func TestResources(t *testing.T) {
	t.Parallel()
	x := overlay.NewIndex(state(t, []string{
		"aws_s3_bucket.a", "aws_subnet.p[0]~1", "aws_subnet.p[1]~2",
		`module.m["x"].aws_s3_bucket.a`, `module.m["y"].aws_s3_bucket.a`, `module.m["y"].aws_subnet.p["k"][k]`,
	}, nil, "{}"), nil)
	for _, tt := range []struct {
		address string
		match   overlay.Match
		want    []string
	}{
		{"aws_s3_bucket.a", overlay.ByInstance, []string{"aws_s3_bucket.a"}},
		{"aws_subnet.p[1]", overlay.ByInstance, []string{"aws_subnet.p[1]"}},
		{"aws_subnet.p[7]", overlay.ByInstance, nil},
		{"aws_subnet.p", overlay.ByInstance, nil}, // was deployed before it had a count
		{"aws_subnet.p", overlay.ByResource, []string{"aws_subnet.p[0]", "aws_subnet.p[1]"}},
		{"aws_subnet.p[7]", overlay.ByResource, nil},
		{"module.m.aws_s3_bucket.a", overlay.ByResource, []string{`module.m["x"].aws_s3_bucket.a`, `module.m["y"].aws_s3_bucket.a`}},
		{`module.m["y"].aws_subnet.p`, overlay.ByResource, []string{`module.m["y"].aws_subnet.p["k"]`}},
		{"aws_s3_bucket.a", overlay.ByName, []string{"aws_s3_bucket.a", `module.m["x"].aws_s3_bucket.a`, `module.m["y"].aws_s3_bucket.a`}},
		{"data.aws_s3_bucket.a", overlay.ByName, nil},
		{"not an address", overlay.ByName, nil},
	} {
		equal(t, tt.address, x.Resources(tt.address, tt.match), tt.want...)
	}
}

// Both forms of a state give the same facts, and no secret gets through.
func TestReadState(t *testing.T) {
	t.Parallel()
	var texts []string
	for _, name := range []string{"state-show.json", "state-v4.json"} {
		o, err := overlay.ReadState(name, read(t, name), &redact.Redactor{})
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		for _, f := range o.Facts {
			b.WriteString(f.Address + "\n")
			for _, r := range f.Rows {
				b.WriteString("  " + r.Label + " = " + graph.PyRepr(r.Value) + "\n")
			}
		}
		texts = append(texts, b.String())
	}
	const want = `aws_db_instance.main
  description = 'see (sensitive)'
  endpoint = 'db.example.internal:5432'
  password = '(sensitive)'
  replicas = [{'host': 'r1', 'key': '(sensitive)'}]
  tags = {'team': 'data'}
aws_subnet.p[0]
  id = 'subnet-0'
aws_subnet.p[1]
  id = 'subnet-1'
module.app["web"].aws_s3_bucket.site["eu.west"]
  arn = 'arn:aws:s3:::site'
`
	for i, got := range texts {
		if got != want {
			t.Errorf("form %d:\n%s", i, got)
		}
	}
}

func TestReadStateErrors(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		`{"resource_changes":[],"planned_values":{}}`: "is a plan, not a state",
		`{"version":3,"modules":[]}`:                  "format version 3",
		`{"a":1}`:                                     "is not a Terraform state",
		`[]`:                                          "is not a Terraform state",
		`{`:                                           "is not a Terraform state",
		`{"version":4,"resources":[{"mode":"managed"}]}`: "no type or name",
	} {
		if _, err := overlay.ReadState("f", []byte(in), &redact.Redactor{}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", in, err)
		}
	}
	// Nothing deployed is not a mistake.
	o, err := overlay.ReadState("f", []byte(`{"format_version":"1.0"}`), &redact.Redactor{})
	if err != nil || len(o.Facts) != 0 || !o.Complete {
		t.Errorf("empty state: %+v, %v", o, err)
	}
}

// Sensitive paths that do not fit the attributes hide the whole attribute.
func TestSensitivePaths(t *testing.T) {
	t.Parallel()
	const in = `{"version":4,"resources":[{"mode":"managed","type":"a_b","name":"c","instances":[{"attributes":
		{"set":[{"x":"one"}],"map":{"k":"two","l":"three"},"plain":"four"},
		"sensitive_attributes":[[{"type":"get_attr","value":"set"},{"type":"index","value":{"value":{"x":"one"},"type":"object"}}],
			[{"type":"get_attr","value":"map"},{"type":"index","value":{"value":"k","type":"string"}}]]}]}]}`
	o, err := overlay.ReadState("f", []byte(in), &redact.Redactor{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range o.Facts[0].Rows {
		got = append(got, r.Label+"="+graph.PyRepr(r.Value))
	}
	equal(t, "rows", got, "map={'k': '(sensitive)', 'l': 'three'}", "plain='four'", "set='(sensitive)'")
}

// The reference reports counted resources as "in the state but not in the
// code" and gives them no values.
func TestPlaceState(t *testing.T) {
	t.Parallel()
	st := state(t, []string{
		"aws_db_instance.main", "aws_subnet.p[0]~1", "aws_subnet.p[1]~2", `module.app["web"].aws_s3_bucket.site["eu.west"][eu.west]`,
		"aws_s3_bucket.new", "aws_az.zone_a", "tv_aws_internet.internet", "data.aws_ami.x", "aws_iam_policy.hidden",
	}, []string{"aws_db_instance.main~1", "aws_db_instance.main~2", "aws_subnet.p[0]~1", "aws_subnet.p[1]~2", `module.app["web"].aws_s3_bucket.site["eu.west"][eu.west]~1`, "aws_s3_bucket.new"}, "{}")
	o, err := overlay.ReadState("s", read(t, "state-show.json"), &redact.Redactor{})
	if err != nil {
		t.Fatal(err)
	}
	o.Facts = append(o.Facts, overlay.Fact{Address: "aws_s3_bucket.gone"}, overlay.Fact{Address: "aws_iam_policy.hidden"})
	p := overlay.NewIndex(st, nil).Place(o)
	for node, address := range map[string]string{
		"aws_db_instance.main~2": "aws_db_instance.main", "aws_subnet.p[0]~1": "aws_subnet.p[0]", "aws_subnet.p[1]~2": "aws_subnet.p[1]",
		`module.app["web"].aws_s3_bucket.site["eu.west"][eu.west]~1`: `module.app["web"].aws_s3_bucket.site["eu.west"]`,
	} {
		if f := p.Nodes[node]; len(f) != 1 || f[0].Address != address || len(f[0].Rows) == 0 {
			t.Errorf("%s: %+v", node, f)
		}
	}
	equal(t, "missing", p.Missing, "aws_s3_bucket.new")
	equal(t, "undrawn", p.Undrawn, "aws_iam_policy.hidden")
	if len(p.Unknown) != 1 || p.Unknown[0].Address != "aws_s3_bucket.gone" {
		t.Errorf("unknown: %+v", p.Unknown)
	}
}

func rows(facts []overlay.Fact) []string {
	var out []string
	for _, f := range facts {
		for _, r := range f.Rows {
			out = append(out, r.Label+" "+r.Severity.String())
		}
	}
	return out
}

func TestCheckov(t *testing.T) {
	t.Parallel()
	o, err := overlay.ReadFindings("f", read(t, "scan-checkov-wordpress.json"), &redact.Redactor{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if o.Source != "checkov" || o.Rows() != 48 {
		t.Errorf("%d findings from %s", o.Rows(), o.Source)
	}
	p := overlay.NewIndex(golden(t, "aws/wordpress"), nil).Place(o)
	if len(p.Unknown) > 0 {
		t.Errorf("not in the code: %+v", p.Unknown)
	}
	// The scanner writes [0], the graph [0]~1.
	for _, a := range []string{"module.alb.aws_lb.this[0]", "module.vpc.aws_eip.nat[2]", "aws_rds_cluster.this"} {
		f := p.Resources[a]
		if len(f) != 1 || f[0].Badge.Severity != overlay.Unrated || f[0].Badge.Count != len(f[0].Rows) {
			t.Errorf("%s: %+v", a, f)
		}
	}
	for _, node := range []string{"aws_lb.elb", "aws_alb.elb~2", "aws_eip.elastic_ip", "aws_rds_aurora_mysql.this~1", "aws_fargate.ecs~3"} {
		if p.Badge(node).Count == 0 {
			t.Errorf("%s has no badge", node)
		}
	}
	// Three addresses, three findings each of their own.
	if b := p.Badge("aws_eip.elastic_ip"); b.Count != len(rows(p.Nodes["aws_eip.elastic_ip"])) {
		t.Errorf("badge %+v for %q", b, rows(p.Nodes["aws_eip.elastic_ip"]))
	}
}

// The scenarios of the reference's test_security_scan.py.
func TestTrivy(t *testing.T) {
	t.Parallel()
	o, err := overlay.ReadFindings("f", read(t, "scan-trivy-wordpress.json"), &redact.Redactor{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := overlay.NewIndex(golden(t, "aws/wordpress"), nil).Place(o)
	if o.Source != "trivy" || len(p.Unknown) > 0 {
		t.Errorf("source %s, unknown %+v", o.Source, p.Unknown)
	}
	for node, id := range map[string]string{
		"aws_cloudfront_distribution.this":    "AWS-0010",
		"aws_cloudwatch_log_group.cloudwatch": "AWS-0017",
		"aws_rds_aurora_mysql.this~1":         "AWS-0077",
		"aws_security_group.alb_elb~1":        "AWS-0104",
		"aws_ecs_cluster.ecs":                 "AWS-0034",
		"module.vpc.aws_vpc.this[0]~1":        "AWS-0178",
	} {
		if !slices.ContainsFunc(rows(p.Nodes[node]), func(s string) bool { return strings.HasPrefix(s, id+" ") }) {
			t.Errorf("%s lacks %s: %q", node, id, rows(p.Nodes[node]))
		}
	}
	// The name with a hash finds the resource in its module.
	if len(p.Resources["module.alb.aws_lb.this[0]"]) == 0 {
		t.Error("nothing on the load balancer")
	}
	sg := p.Resources["aws_security_group.alb"]
	if len(sg) != 1 || sg[0].Rows[0].Severity != overlay.Critical || p.Badge("aws_security_group.alb_elb~1").Severity != overlay.Critical {
		t.Errorf("the worst does not come first: %q", rows(sg))
	}
	seen := map[overlay.Severity]bool{}
	for _, f := range o.Facts {
		for _, r := range f.Rows {
			seen[r.Severity] = true
		}
	}
	if len(seen) != 4 {
		t.Errorf("severities %v", seen)
	}
}

// One finding by name on two resources of one node counts once.
func TestBadgeByName(t *testing.T) {
	t.Parallel()
	st := state(t, []string{"module.a.aws_eip.x", "module.b.aws_eip.x"}, []string{"aws_eip.elastic_ip"},
		`{"module.a.aws_eip.x":"aws_eip.elastic_ip","module.b.aws_eip.x":"aws_eip.elastic_ip"}`)
	o, err := overlay.ReadFindings("f", []byte(`{"Results":[{"Target":"x","Misconfigurations":[
		{"ID":"A","Title":"t","Severity":"LOW","Status":"FAIL","CauseMetadata":{"Resource":"aws_eip.x"}},
		{"ID":"B","Title":"t","Severity":"HIGH","Status":"PASS","CauseMetadata":{"Resource":"aws_eip.x"}},
		{"ID":"C","Title":"t","Severity":"HIGH","CauseMetadata":{}}]}]}`), &redact.Redactor{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := overlay.NewIndex(st, nil).Place(o)
	if b := p.Badge("aws_eip.elastic_ip"); b != (overlay.Badge{Count: 1, Severity: overlay.Low}) {
		t.Errorf("badge %+v", b)
	}
	// The reference drops findings without a resource.
	if len(o.Loose) != 1 || o.Loose[0].Label != "C" {
		t.Errorf("loose %+v", o.Loose)
	}
}

func TestSARIF(t *testing.T) {
	t.Parallel()
	o, err := overlay.ReadFindings("f", read(t, "findings.sarif"), &redact.Redactor{}, overlay.SourceLocator(fixtures+"source"))
	if err != nil {
		t.Fatal(err)
	}
	type line struct {
		address string
		match   overlay.Match
		row     overlay.Row
	}
	var got []line
	for _, f := range o.Facts {
		for _, r := range f.Rows {
			got = append(got, line{f.Address, f.Match, r})
		}
	}
	for _, r := range o.Loose {
		got = append(got, line{"", 0, r})
	}
	want := []line{
		{"aws_instance.web", overlay.ByName, overlay.Row{Label: "EX-3", Text: "Old instance type", Severity: overlay.High, Where: "modules/web/main.tf:3"}},
		{"aws_s3_bucket.logs", overlay.ByResource, overlay.Row{Label: "EX-2", Text: "NoLogging: logs has no logging", Severity: overlay.Low, Where: "main.tf:3"}},
		{"aws_subnet.p", overlay.ByResource, overlay.Row{Label: "EX-4", Text: "Subnet is public", Severity: overlay.Medium}},
		{`module.app["web"].aws_s3_bucket.site["eu.west"]`, overlay.ByResource, overlay.Row{Label: "EX-1", Text: "Bucket is public", Severity: overlay.Critical, Link: "https://example.com/ex-1"}},
		{"", 0, overlay.Row{Label: "EX-5", Text: "About a file", Severity: overlay.Unrated, Where: "main.tf:6"}},
	}
	if o.Source != "Example" || !slices.Equal(got, want) {
		t.Errorf("%s:\n got %+v\nwant %+v", o.Source, got, want)
	}
}

// What Trivy 0.77.0 and Checkov 3.4.16 write about examples/02-terraform-aws. Both
// formats of a scanner must say the same: the same rules on the same blocks, as
// severe in one as in the other.
func TestRealScanners(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		file, source string
		findings     int // each once for a block, whatever its count
		severities   map[overlay.Severity]int
	}{
		{"trivy", "trivy", 39, map[overlay.Severity]int{overlay.Critical: 3, overlay.High: 14, overlay.Medium: 7, overlay.Low: 15}},
		{"checkov", "checkov", 53, map[overlay.Severity]int{overlay.Unrated: 53}},
	} {
		var forms []map[string]overlay.Severity
		for _, ending := range []string{".json", ".sarif"} {
			name := filepath.Join("scanners", c.file+ending)
			o, err := overlay.ReadFindings(name, read(t, name), &redact.Redactor{}, overlay.SourceLocator(filepath.Join(fixtures, "scanners", "source")))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.EqualFold(o.Source, c.source) || len(o.Loose) > 0 {
				t.Errorf("%s: from %s, without a resource: %+v", name, o.Source, o.Loose)
			}
			found, severities := map[string]overlay.Severity{}, map[overlay.Severity]int{}
			for _, f := range o.Facts {
				block, _, _ := strings.Cut(f.Address, "[")
				for _, r := range f.Rows {
					where := block + " " + r.Label + " " + r.Where
					if ending == ".json" {
						where = block + " " + r.Label
					}
					found[where] = r.Severity
				}
			}
			forms = append(forms, found)
			for _, s := range found {
				severities[s]++
			}
			if ending == ".sarif" && (len(found) != c.findings || !maps.Equal(severities, c.severities)) {
				t.Errorf("%s: %d findings, %v", name, len(found), severities)
			}
		}
		short := map[string]overlay.Severity{}
		for where, s := range forms[1] {
			parts := strings.Fields(where)
			short[parts[0]+" "+parts[1]] = s
		}
		if !maps.Equal(forms[0], short) {
			t.Errorf("%s: JSON and SARIF differ:\n%v\n%v", c.file, forms[0], short)
		}
	}
}

func TestReadFindingsForms(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		`{"passed":0,"failed":0,"skipped":0,"parsing_errors":0,"resource_count":0,"checkov_version":"3.2.0"}`: "checkov",
		`[{"check_type":"terraform_plan","results":{"failed_checks":[{"check_id":"X","resource":"a_b.c"}]}}]`: "checkov",
		`{"SchemaVersion":2,"ArtifactName":"plan.json"}`:                                                      "trivy",
		`{"runs":[]}`: "SARIF",
	} {
		o, err := overlay.ReadFindings("f", []byte(in), &redact.Redactor{}, nil)
		if err != nil || o.Source != want {
			t.Errorf("%s: %s, %v", in, o.Source, err)
		}
	}
	for _, in := range []string{`{}`, `{`, `"x"`, `{"foo":1}`, ``} {
		if _, err := overlay.ReadFindings("f", []byte(in), &redact.Redactor{}, nil); err == nil {
			t.Errorf("%q was accepted", in)
		}
	}
}

// A scanner's text may quote the secret it found.
func TestFindingsAreRedacted(t *testing.T) {
	t.Parallel()
	r := &redact.Redactor{}
	r.LearnText("hunter2-do-not-show")
	o, err := overlay.ReadFindings("f", []byte(`{"runs":[{"tool":{"driver":{"name":"x"}},"results":[{"ruleId":"R","message":{"text":"found hunter2-do-not-show in user data"}}]}]}`), r, nil)
	if err != nil || len(o.Loose) != 1 || strings.Contains(o.Loose[0].Text, "hunter2") {
		t.Errorf("%+v, %v", o, err)
	}
}

// Every resource of every golden case is found under its Terraform address, and
// nodes and sources agree in both directions.
func TestGoldenIndexes(t *testing.T) {
	t.Parallel()
	cases, err := paritytest.Cases()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			st, err := c.State(paritytest.LastStep + 1)
			if err != nil {
				t.Fatal(err)
			}
			x := overlay.NewIndex(st, nil)
			for address := range overlay.PlanMarks(st) {
				if a, err := graph.ParseAddress(address); err != nil || a.Mode == graph.Data {
					continue
				}
				if x.Key(address) == "" {
					t.Errorf("%s is in the plan, but not in the index", address)
				}
			}
			for _, a := range x.Addresses() {
				for _, n := range x.Nodes(a) {
					if !slices.Contains(x.Sources(n), a) {
						t.Errorf("%s shows %s, but not the reverse", n, a)
					}
				}
				if into := x.MergedInto(a); into != "" && st.Graph.Has(into) && len(x.Nodes(a)) == 0 {
					t.Errorf("%s was merged into %s, but has no node", a, into)
				}
			}
		})
	}
}
