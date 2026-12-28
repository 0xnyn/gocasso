package engine_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/pipeline"
)

// kw74 is the correction that only the engine knows.
const kw74 enrich.Correction = 74

func TestCorrectionsFrom(t *testing.T) {
	t.Parallel()
	def := enrich.DefaultCorrections().With(kw74)
	for _, c := range []struct {
		env      []string
		compat   string
		settings []string
		want     engine.Corrections
	}{
		{nil, "", nil, def},
		{nil, "terravision", nil, engine.Corrections{}},
		{nil, "", []string{"KW-03=on", "KW-10=off"}, def.With(enrich.KW03).Without(enrich.KW10)},
		{[]string{"GOCASSO_COMPAT=terravision"}, "", nil, engine.Corrections{}},
		{[]string{"GOCASSO_COMPAT=terravision"}, "", []string{"KW-08"}, engine.Corrections{}.With(enrich.KW08)},
		{[]string{"GOCASSO_CORRECTIONS= KW-03=on, KW-10=off ,"}, "", nil, def.With(enrich.KW03).Without(enrich.KW10)},
		{[]string{"GOCASSO_CORRECTIONS=KW-03=on"}, "", []string{"KW-03=off"}, def.Without(enrich.KW03)}, // a flag wins
		// With a profile that is asked for, nothing else has a say.
		{[]string{"GOCASSO_COMPAT=terravision", "GOCASSO_CORRECTIONS=KW-03=on"}, "default", nil, def},
		{[]string{"GOCASSO_CORRECTIONS=KW-03=on"}, "terravision", nil, engine.Corrections{}},
		// The one that is not about enrichment.
		{nil, "", []string{"kw74=off"}, enrich.DefaultCorrections()},
		{nil, "terravision", []string{"KW-74"}, engine.Corrections{}.With(kw74)},
	} {
		got, err := engine.CorrectionsFrom(c.env, c.compat, c.settings)
		if err != nil || got != c.want {
			t.Errorf("%q %q %q: %v, %v", c.env, c.compat, c.settings, got.IDs(), err)
		}
	}
	for text, env := range map[string]string{
		"GOCASSO_COMPAT: unknown profile": "GOCASSO_COMPAT=x", "GOCASSO_CORRECTIONS: there is no correction KW-999; there are KW-01, ": "GOCASSO_CORRECTIONS=KW-999",
	} {
		if _, err := engine.CorrectionsFrom([]string{env}, "", nil); err == nil || !strings.HasPrefix(err.Error(), text) {
			t.Errorf("%s: %v", env, err)
		}
	}
	// 118 in project/qa/ACCEPTANCE-2.md: one that is not among those of enrich.
	if _, err := engine.CorrectionsFrom(nil, "", []string{"KW-9999"}); err == nil || !strings.Contains(err.Error(), "KW-73, KW-74, KW-75") {
		t.Errorf("%v", err)
	}
	if engine.DefaultOptions().Steps.Corrections != def {
		t.Error("the engine does not start from the default corrections")
	}
}

// Every correction that is listed leads to an entry in the register.
func TestListCorrections(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../DEVIATIONS.md")
	if err != nil {
		t.Fatal(err)
	}
	list := engine.ListCorrections()
	if len(list) != len(enrich.AllCorrections())+1 {
		t.Errorf("%d corrections", len(list))
	}
	for _, c := range list {
		_, anchor, _ := strings.Cut(c.URL, "#")
		if strings.Count(string(data), `<a id="`+anchor+`"></a>`) != 1 {
			t.Errorf("DEVIATIONS.md has no anchor %s, or more than one", anchor)
		}
		if c.Summary == "" || c.ID != "KW-74" && c.Default != enrich.DefaultCorrections().Has(mustParse(t, c.ID)) {
			t.Errorf("%+v", c)
		}
	}
}

func mustParse(t *testing.T, id string) enrich.Correction {
	t.Helper()
	c, err := enrich.ParseCorrection(id)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// Corrections reach the base graph, the steps and the export, and the report says
// which made a difference.
func TestCompileWithCorrections(t *testing.T) {
	t.Parallel()
	in := engine.Input{Source: filepath.Join("..", "..", "testdata", "golden", "aws", "sns-sqs-lambda", "input.tfdata.json")}
	exact, _ := compile(t, in, compat())
	corrected, report := compile(t, in, engine.DefaultOptions())
	if string(pipeline.Export(exact)) == string(pipeline.Export(corrected)) {
		t.Error("the default is the reference's graph")
	}
	if len(report.Corrections.Active) != enrich.DefaultCorrections().Len()+1 || !slices.Contains(report.Corrections.Changed, "KW-01") {
		t.Errorf("%+v", report.Corrections)
	}
	// Resources that are made up are not in the export if that is asked for.
	opt := engine.DefaultOptions()
	opt.Steps.Corrections = opt.Steps.Corrections.With(enrich.KW07)
	marked, _ := compile(t, in, opt)
	data, err := engine.ExportGraph(marked, false)
	if err != nil || strings.Contains(string(data), "aws_cloudwatch_log_group") || !marked.Graph.Has("aws_cloudwatch_log_group.cloudwatch") {
		t.Errorf("KW-07: %v\n%s", err, data)
	}
}

// The corrections of the simplified view are named too, and the reason for a link
// to a NAT gateway is a route.
func TestExplainNamesCorrectionsOfTheView(t *testing.T) {
	t.Parallel()
	const golden = "../../testdata/golden/aws/"
	const routed = "../../testdata/corrections/KW-214/input.json"
	for _, c := range []struct {
		source, query string
		want          []string
		none          string
	}{
		{routed, "aws_instance.app -> aws_nat_gateway.a", []string{
			"it is in aws_subnet.private_a, whose route table is aws_route_table.private_a (by aws_route_table_association.private_a), " +
				"and a route block in it leads to aws_nat_gateway.a",
		}, "KW-213"},
		{routed, "aws_instance.worker -> aws_nat_gateway.b", []string{"and aws_route.private_b leads to aws_nat_gateway.b"}, "KW-213"},
		{routed, "aws_instance.legacy -> aws_nat_gateway.a", []string{"both are in aws_vpc.main; which routes its subnet has is not known"}, "KW-214"},
		{routed, "aws_instance.bastion", []string{
			"KW-214, ", "without it there would be also aws_instance.bastion -> aws_nat_gateway.a, aws_instance.bastion -> aws_nat_gateway.b",
		}, "KW-213"},
		// A link that a correction keeps out of the view has no history.
		{routed, "aws_instance.bastion -> aws_nat_gateway.a", []string{
			"Status: not in the graph: removed by a correction of TerraVision's mistakes", "KW-214, ", ": without it this link would be there",
		}, "KW-213"},
		{golden + "nested-modules/input.tfdata.json", "module.s3_vpce_gw.aws_vpc_endpoint.this -> aws_nat_gateway.this", []string{
			"removed by a correction", "KW-213, ", ": without it this link would be there",
		}, "KW-214"},
		{routed, "aws_instance.bastion -> aws_internet_gateway.main", []string{
			"whose route table is aws_route_table.public (by aws_route_table_association.public_a), and a route block in it leads to aws_internet_gateway.main", "KW-215, ",
		}, "KW-213"},
		{golden + "nested-modules/input.tfdata.json", "module.s3_vpce_gw.aws_vpc_endpoint.this", []string{
			"KW-213, ", "without it there would be also module.s3_vpce_gw.aws_vpc_endpoint.this -> aws_nat_gateway.this",
		}, "KW-214"},
	} {
		opt := engine.DefaultOptions()
		opt.Explain, opt.Simplified = true, true
		_, report := compile(t, engine.Input{Source: filepath.FromSlash(c.source)}, opt)
		text, err := engine.Explain(report, c.query)
		if err != nil || strings.Contains(text, c.none) {
			t.Errorf("%s: %v\n%s", c.query, err, text)
		}
		for _, want := range c.want {
			if !strings.Contains(text, want) {
				t.Errorf("%s: no %q in\n%s", c.query, want, text)
			}
		}
	}
}

// The view of a graph file is corrected by the same rules, and Explain says so.
func TestExplainNamesCorrectionsOfAGraphFile(t *testing.T) {
	t.Parallel()
	var systems []string
	for i := range 10 {
		systems = append(systems, fmt.Sprintf(`"aws_efs_file_system.f%d"`, i))
	}
	file := filepath.Join(t.TempDir(), "two.tvg.json")
	if err := os.WriteFile(file, []byte(`{
		"aws_vpc.a": ["aws_subnet.a"], "aws_subnet.a": ["aws_instance.a", "aws_nat_gateway.a"], "aws_instance.a": [], "aws_nat_gateway.a": [],
		"aws_vpc.b": ["aws_subnet.b"], "aws_subnet.b": ["aws_instance.b", "aws_nat_gateway.b"], "aws_instance.b": [], "aws_nat_gateway.b": [],
		"aws_route53_zone.z": ["aws_vpc.a"],
		"aws_group.shared_services": [`+strings.Join(systems, ", ")+`], `+strings.Join(systems, ": [], ")+`: []}`), 0o600); err != nil {
		t.Fatal(err)
	}
	opt := engine.DefaultOptions()
	opt.Explain, opt.Simplified = true, true
	_, report := compile(t, engine.Input{Source: file}, opt)
	for query, want := range map[string]string{
		"aws_instance.a":                      "KW-09, compute goes to the NAT gateways of its own network in the simplified view: without it there would be also aws_instance.a -> aws_nat_gateway.b",
		"aws_instance.b -> aws_nat_gateway.b": "both are in aws_vpc.b; which routes its subnet has is not known",
		"aws_route53_zone.z":                  "KW-102, ",
		"aws_efs_file_system.summary":         "KW-103, ",
	} {
		if text, err := engine.Explain(report, query); err != nil || !strings.Contains(text, want) {
			t.Errorf("%s: no %q, %v\n%s", query, want, err, text)
		}
	}
}

// Explain names the corrections that a node or link depends on, and does not name
// others.
func TestExplainNamesCorrections(t *testing.T) {
	t.Parallel()
	in := engine.Input{Source: filepath.Join("..", "..", "testdata", "golden", "aws", "eks-basic", "input.tfdata.json")}
	for _, c := range []struct {
		opt               engine.Options
		query, want, none string
	}{
		{engine.DefaultOptions(), "aws_nat_gateway.main -> aws_eip.nat", "KW-05, each resource has a node of its own, which takes in only its own parts: without it this link would not be there", "KW-24"},
		{engine.DefaultOptions(), "aws_route_table_association.public[0]", "aws_subnet.public[0]~1 -> aws_route_table_association.public[0]~1", "KW-01"},
		{compat(), "aws_nat_gateway.main -> aws_eip.elastic_ip", "Status: in the ", "Corrections"},
	} {
		c.opt.Explain = true
		_, report := compile(t, in, c.opt)
		text, err := engine.Explain(report, c.query)
		if err != nil || !strings.Contains(text, c.want) || strings.Contains(text, c.none) {
			t.Errorf("%s: %v\n%s", c.query, err, text)
		}
	}
}
