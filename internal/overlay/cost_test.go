package overlay_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/overlay"
	"github.com/0xnyn/gocasso/internal/overlay/redact"
)

func TestReadCosts(t *testing.T) {
	t.Parallel()
	c, err := overlay.ReadCosts("f", read(t, "infracost-eks-basic.json"), &redact.Redactor{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range c.Overlay.Facts {
		for _, r := range f.Rows {
			got = append(got, f.Address+" "+r.Label+": "+r.Text)
		}
	}
	equal(t, "rows", got,
		"aws_cloudwatch_log_group.eks Monthly: unknown",
		"aws_cloudwatch_log_group.eks Data ingested: depends on usage",
		"aws_eip.nat Monthly: $0.00",
		"aws_eip.nat IP address: price not found",
		"aws_eks_cluster.main Monthly: $73.00",
		"aws_eks_cluster.main EKS cluster: $73.00 (730 hours)",
		"aws_eks_node_group.main Monthly: $64.80",
		"aws_eks_node_group.main Instance usage (Linux/UNIX, on-demand, t3.medium): $60.74 (1460 hours)",
		"aws_eks_node_group.main CPU credits: depends on usage",
		"aws_eks_node_group.main root_block_device: Storage (general purpose SSD, gp3): $4.06 (50.8 GB)",
		"aws_nat_gateway.main Monthly: $41.85",
		"aws_nat_gateway.main Of that by usage: $9.00",
		"aws_nat_gateway.main NAT gateway: $32.85 (730 hours)",
		"aws_nat_gateway.main Data processed: $9.00 (200 GB)",
		"aws_vpc.main Monthly: unknown",
		"module.old.aws_instance.gone[0] Monthly: $7.59", // from its parts
		"module.old.aws_instance.gone[0] Instance usage: $7.59 (730 hours)",
	)
	equal(t, "notes", c.Notes,
		"Infracost found no price for parts of 1 resource(s); the totals do not have them",
		"parts of 2 resource(s) are billed by usage and none was given; the totals do not have them",
		"Infracost does not support 1 resource type(s) of this project",
	)
}

func TestReadCostsForms(t *testing.T) {
	t.Parallel()
	costs := func(in string) (overlay.Costs, error) {
		return overlay.ReadCosts("f", []byte(in), &redact.Redactor{})
	}
	for in, want := range map[string]string{
		`{`:                               "cannot read the costs in f",
		`[]`:                              "cannot read the costs in f",
		`{"resources":[]}`:                "not the output of infracost breakdown",
		`{"version":"1.0","projects":[]}`: "format version is 1.0",
		`{"version":"0.2","projects":[{"breakdown":{"resources":[{"name":"a.b","monthlyCost":"1e999999999"}]}}]}`: "is not an amount",
		`{"version":"0.2","projects":[{"breakdown":{"resources":[{"name":"a.b","monthlyCost":"cheap"}]}}]}`:       "is not an amount",
	} {
		if _, err := costs(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", in, err)
		}
	}
	// Two projects, numbers instead of texts, another currency, an unknown
	// version, no total, a project that failed.
	c, err := costs(`{"version":"0.3","currency":"EUR","projects":[{"name":"broken","breakdown":null},
		{"breakdown":{"resources":[{"name":"a_b.c","monthlyCost":1234567.891}]}},
		{"breakdown":{"resources":[{"name":"a_b.c","monthlyCost":"0.1"},{"name":"a_b.d","monthlyCost":"0.001"},{"name":"a_b.e","monthlyCost":"-1234.5"}]}}]}`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range c.Overlay.Facts {
		got = append(got, f.Rows[0].Text)
	}
	equal(t, "costs", got, "1,234,567.99 EUR", "less than 0.01 EUR", "-1,234.50 EUR")
	if c.Total.FloatString(3) != "1233333.492" || len(c.Notes) != 3 {
		t.Errorf("total %s, notes %q", c.Total.FloatString(3), c.Notes)
	}
	// Nothing to pay for is no mistake.
	if c, err := costs(`{"version":"0.2","projects":[]}`); err != nil || c.Total != nil || len(c.Overlay.Facts) != 0 {
		t.Errorf("%+v, %v", c, err)
	}
	if slices.Contains(c.Notes, "") {
		t.Error("an empty note")
	}
}
