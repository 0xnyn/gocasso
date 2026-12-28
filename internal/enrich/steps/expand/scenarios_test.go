package expand_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/expand"
	"github.com/0xnyn/gocasso/internal/graph"
)

// The scenarios of the reference's own tests that concern copies, named after
// them, as far as they show through the exported steps. The same inputs go
// through the inner functions, against the reference's results, in
// TestDifferential (testdata/edge.jsonl.gz).

type nodes []string // "node: link, link"

// newState makes an AWS state from a graph and the counts of its nodes.
func newState(t *testing.T, g nodes, counts map[string]graph.Value) (*enrich.State, enrich.Env) {
	t.Helper()
	st := &enrich.State{
		Graph: graph.NewGraph(), Meta: &graph.Dict{}, OriginalMeta: &graph.Dict{}, Extras: &graph.Dict{},
		ProviderDetection: &graph.Dict{},
	}
	st.ProviderDetection.Set("primary_provider", graph.Str("aws"))
	for _, line := range g {
		name, list, _ := strings.Cut(line, ": ")
		var links []string
		if list != "" {
			links = strings.Split(list, ", ")
		}
		st.Graph.SetLinks(name, links...)
		meta := &graph.Dict{}
		meta.Set("module", graph.Str("main"))
		if count, ok := counts[name]; ok {
			meta.Set("count", count)
		}
		st.Meta.Set(name, meta)
	}
	env, err := enrich.NewEnv(st)
	if err != nil {
		t.Fatal(err)
	}
	return st, env
}

func source(resourceType, name string, attributes *graph.Dict) *graph.Dict {
	wrap := func(key string, v graph.Value) *graph.Dict {
		d := &graph.Dict{}
		d.Set(key, v)
		return d
	}
	return wrap("main.tf", graph.NewList(wrap(resourceType, wrap(name, attributes))))
}

func checkGraph(t *testing.T, st *enrich.State, want nodes) {
	t.Helper()
	var got nodes
	for node, links := range st.Graph.All() {
		line := node
		if links.Len() > 0 {
			line += ": " + strings.Join(links.Slice(), ", ")
		}
		got = append(got, line)
	}
	if !slices.Equal(got, want) {
		t.Errorf("graph is\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func run(t *testing.T, st *enrich.State, env enrich.Env, steps ...enrich.Step) {
	t.Helper()
	for _, step := range steps {
		if err := step(t.Context(), st, env); err != nil {
			t.Fatal(err)
		}
	}
}

// graphmaker_unit_test.py, TestExtendSgGroups.
func TestSecurityGroupsAcrossSubnets(t *testing.T) {
	tests := []struct {
		name     string
		in, want nodes
	}{
		{
			"subnet refs updated when sg expanded",
			nodes{
				"aws_subnet.private_a: aws_security_group.ecs_sg",
				"aws_subnet.private_b: aws_security_group.ecs_sg",
				"aws_security_group.ecs_sg: aws_fargate.ecs~1", "aws_fargate.ecs~1",
			},
			nodes{
				"aws_subnet.private_a: aws_security_group.ecs_sg~1", "aws_subnet.private_b",
				"aws_fargate.ecs~1", "aws_security_group.ecs_sg~1: aws_fargate.ecs~1",
			},
		},
		{
			"multiple instances across subnets",
			nodes{
				"aws_subnet.a: aws_security_group.web_sg", "aws_subnet.b: aws_security_group.web_sg",
				"aws_security_group.web_sg: aws_instance.web~1, aws_instance.web~2",
				"aws_instance.web~1", "aws_instance.web~2",
			},
			nodes{
				"aws_subnet.a: aws_security_group.web_sg~1", "aws_subnet.b: aws_security_group.web_sg~2",
				"aws_instance.web~1", "aws_instance.web~2",
				"aws_security_group.web_sg~1: aws_instance.web~1",
				"aws_security_group.web_sg~2: aws_instance.web~2",
			},
		},
		{
			"shared sg without numbered children gets expanded",
			nodes{
				"aws_subnet.a: aws_security_group.efs", "aws_subnet.b: aws_security_group.efs",
				"aws_security_group.efs: aws_efs_mount_target.mt, aws_security_group_rule.efs_rule",
				"aws_efs_mount_target.mt", "aws_security_group_rule.efs_rule",
			},
			nodes{
				"aws_subnet.a: aws_security_group.efs~1", "aws_subnet.b: aws_security_group.efs~2",
				"aws_efs_mount_target.mt", "aws_security_group_rule.efs_rule",
				"aws_security_group.efs~1: aws_efs_mount_target.mt, aws_security_group_rule.efs_rule",
				"aws_security_group.efs~2: aws_efs_mount_target.mt, aws_security_group_rule.efs_rule",
			},
		},
		{
			"single subnet sg not expanded",
			nodes{
				"aws_subnet.a: aws_security_group.admin_sg",
				"aws_security_group.admin_sg: aws_instance.bastion", "aws_instance.bastion",
			},
			nodes{
				"aws_subnet.a: aws_security_group.admin_sg",
				"aws_security_group.admin_sg: aws_instance.bastion", "aws_instance.bastion",
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			st, env := newState(t, test.in, nil)
			run(t, st, env, expand.CreateMultipleResources)
			checkGraph(t, st, test.want)
		})
	}
}

// test_run_limits.py.
func TestNodeLimit(t *testing.T) {
	buckets := nodes{"aws_s3_bucket.b0", "aws_s3_bucket.b1", "aws_s3_bucket.b2"}
	counts := map[string]graph.Value{}
	for _, b := range buckets {
		counts[b] = graph.Int(150)
	}
	st, env := newState(t, buckets, counts)
	env.Options.MaxNodes = 100
	var limit *expand.NodeLimitError
	if err := expand.CreateMultipleResources(t.Context(), st, env); !errors.As(err, &limit) {
		t.Fatalf("error is %v, want a NodeLimitError", err)
	}
	if limit.Total.Int64() != 453 || limit.Limit != 100 || limit.Largest[0].Resource != "aws_s3_bucket.b0" {
		t.Errorf("limit error is %+v", limit)
	}
	for _, want := range []string{"453 nodes", "GOCASSO_MAX_NODES", "aws_s3_bucket.b0: 150"} {
		if !strings.Contains(limit.Error(), want) {
			t.Errorf("%q is not in %q", want, limit)
		}
	}
	checkGraph(t, st, buckets)

	env.Options.MaxNodes = 0 // no limit
	run(t, st, env, expand.CreateMultipleResources)
	if st.Graph.Len() != 450 {
		t.Errorf("%d nodes, want 450", st.Graph.Len())
	}
}

func TestCancelled(t *testing.T) {
	st, env := newState(t, nodes{"aws_s3_bucket.b"}, map[string]graph.Value{"aws_s3_bucket.b": graph.Int(1 << 40)})
	env.Options.MaxNodes = 0
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := expand.CreateMultipleResources(ctx, st, env); !errors.Is(err, context.Canceled) {
		t.Errorf("error is %v", err)
	}
}

// test_zone_spanning.py: subnets named through a for expression in a module.
func TestCopyInEachSubnetOfAForExpression(t *testing.T) {
	const tool = "module.sandbox.aws_bedrockagentcore_code_interpreter.vpc"
	st, env := newState(t, nodes{
		tool, `module.sandbox.aws_subnet.sandbox["az1"]`, `module.sandbox.aws_subnet.sandbox["az2"]`,
	}, nil)
	vpc, network := &graph.Dict{}, &graph.Dict{}
	vpc.Set("subnets", graph.Str("${[for s in aws_subnet.sandbox : s.id]}"))
	network.Set("network_configuration", graph.NewList(vpc))
	st.Resources = source("aws_bedrockagentcore_code_interpreter", tool, network)

	run(t, st, env, expand.DetectAndSetCounts)
	checkGraph(t, st, nodes{
		tool, `module.sandbox.aws_subnet.sandbox["az1"]: ` + tool, `module.sandbox.aws_subnet.sandbox["az2"]: ` + tool,
	})
	if got := st.NodeMeta(tool).Get("count"); got != graph.Int(2) {
		t.Errorf("count is %v, want 2", got)
	}
	run(t, st, env, expand.CreateMultipleResources, expand.CleanupCrossSubnetConnections)
	checkGraph(t, st, nodes{
		`module.sandbox.aws_subnet.sandbox["az1"]: ` + tool + "~1",
		`module.sandbox.aws_subnet.sandbox["az2"]: ` + tool + "~2", tool + "~1", tool + "~2",
	})
}

// test_hybrid_network.py: numbering one attachment must not number the other,
// although both have the same type.
func TestOnlyTheSpanningResourceIsCopied(t *testing.T) {
	const egress, production = "aws_ec2_transit_gateway_vpc_attachment.egress", "aws_ec2_transit_gateway_vpc_attachment.production"
	st, env := newState(t, nodes{
		"aws_subnet.a[0]", "aws_subnet.a[1]", "aws_subnet.p: " + production, egress, production,
	}, nil)
	attributes := &graph.Dict{}
	attributes.Set("subnet_ids", graph.Str("${aws_subnet.a[*].id}"))
	st.Resources = source("aws_ec2_transit_gateway_vpc_attachment", "egress", attributes)
	run(t, st, env, expand.DetectAndSetCounts, expand.CreateMultipleResources)
	checkGraph(t, st, nodes{
		"aws_subnet.a[0]: " + egress + "~1", "aws_subnet.a[1]: " + egress + "~2", "aws_subnet.p: " + production,
		production, egress + "~1", egress + "~2",
	})
}

// Upstream quirk (KW-20): names are sorted as text, so from ten subnets on the numbers
// run away from the subnets' own (DEVIATIONS.md, KW-20).
func TestPositionsAreSortedAsText(t *testing.T) {
	var g nodes
	for i := range 11 {
		g = append(g, fmt.Sprintf("aws_subnet.s[%d]: aws_instance.w", i))
	}
	st, env := newState(t, append(g, "aws_instance.w"), map[string]graph.Value{"aws_instance.w": graph.Int(11)})
	run(t, st, env, expand.CreateMultipleResources)
	for subnet, want := range map[string]string{"[0]": "~1", "[10]": "~2", "[1]": "~3", "[2]": "~4"} {
		if got := st.Graph.Get("aws_subnet.s" + subnet).Slice(); !slices.Equal(got, []string{"aws_instance.w" + want}) {
			t.Errorf("subnet %s holds %v, want copy %s", subnet, got, want)
		}
	}
}

func TestCopiesShareNoMetadata(t *testing.T) {
	st, env := newState(t, nodes{"aws_instance.w"}, map[string]graph.Value{"aws_instance.w": graph.Int(2)})
	st.NodeMeta("aws_instance.w").Set("tags", graph.NewStrList("a"))
	run(t, st, env, expand.CreateMultipleResources)
	st.NodeMeta("aws_instance.w~1").GetList("tags").Append(graph.Str("b"))
	for _, other := range []string{"aws_instance.w", "aws_instance.w~2"} {
		if n := len(st.NodeMeta(other).GetList("tags").Items); n != 1 {
			t.Errorf("%s changed with aws_instance.w~1: %d tags", other, n)
		}
	}
}

// Upstream quirk (KW-112): a "~" in a for_each key ends the run, as an unexpected
// exception does in the reference.
func TestCrash(t *testing.T) {
	st, env := newState(t, nodes{`aws_lb.elb: aws_instance.w["a~b"]`, `aws_instance.w["a~b"]`}, nil)
	var crash *expand.CrashError
	err := expand.CreateMultipleResources(t.Context(), st, env)
	if !errors.As(err, &crash) || crash.Exception != "ValueError" {
		t.Errorf("error is %v, want a ValueError", err)
	}
}
