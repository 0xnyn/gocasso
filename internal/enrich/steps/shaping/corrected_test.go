package shaping_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/shaping"
	"github.com/0xnyn/gocasso/internal/graph"
)

// simplified returns the simplified graph with a correction, and as the
// reference has it.
func simplified(t *testing.T, id enrich.Correction, provider, nodes string) (corrected, compat *enrich.State) {
	t.Helper()
	run := func(set enrich.Corrections) *enrich.State {
		st, env, _ := newState(t, tfdata(t, provider, nodes, `{}`, `{}`))
		st.UseCorrections(set)
		if err := shaping.Simplify(st, env); err != nil {
			t.Fatal(err)
		}
		return st
	}
	corrected, compat = run(enrich.Corrections{}.With(id)), run(enrich.Corrections{})
	if !slices.Contains(corrected.CorrectionReport().Changed, id) {
		t.Errorf("the report does not name %s", id)
	}
	return corrected, compat
}

// KW-09: compute is linked to the NAT gateways of its own network, not to all.
func TestSimplifiedGatewaysOfTheNetwork(t *testing.T) {
	corrected, compat := simplified(t, enrich.KW09, "aws", `{
		"aws_vpc.a": ["aws_subnet.a"], "aws_subnet.a": ["aws_instance.a", "aws_nat_gateway.a"],
		"aws_vpc.b": ["aws_subnet.b"], "aws_subnet.b": ["aws_instance.b", "aws_nat_gateway.b"],
		"aws_instance.a": [], "aws_instance.b": [], "aws_nat_gateway.a": [], "aws_nat_gateway.b": [], "aws_lambda_function.outside": []}`)
	wantLinks(t, compat, "aws_instance.a", "aws_nat_gateway.a", "aws_nat_gateway.b")
	wantLinks(t, corrected, "aws_instance.a", "aws_nat_gateway.a")
	wantLinks(t, corrected, "aws_instance.b", "aws_nat_gateway.b")
	wantLinks(t, corrected, "aws_lambda_function.outside")
}

// KW-214: where the routes of a subnet are known, they decide, with and without
// KW-09. A machine in two subnets uses the gateways of both, and if the routes of
// one are not known, any of them may be used.
func TestSimplifiedGatewaysByRoute(t *testing.T) {
	const nodes = `{
		"aws_vpc.v": ["aws_subnet.a", "aws_subnet.b", "aws_subnet.pub", "aws_subnet.x"],
		"aws_subnet.a": ["aws_security_group.g", "aws_instance.count[0]~1"], "aws_security_group.g": ["aws_instance.a"], "aws_instance.a": [],
		"aws_subnet.b": ["aws_instance.count[1]~2"], "aws_instance.count[0]~1": [], "aws_instance.count[1]~2": [],
		"aws_subnet.pub": ["aws_nat_gateway.n[0]~1", "aws_nat_gateway.m", "aws_instance.pub", "aws_instance.both"], "aws_instance.pub": [], "aws_instance.both": [],
		"aws_subnet.x": ["aws_instance.x", "aws_instance.both"], "aws_instance.x": [], "aws_nat_gateway.n[0]~1": [], "aws_nat_gateway.m": []}`
	for _, set := range []enrich.Corrections{
		enrich.Corrections{}.With(enrich.KW214), enrich.Corrections{}.With(enrich.KW09, enrich.KW214),
	} {
		st, env, _ := newState(t, tfdata(t, "aws", nodes, `{}`, `{}`))
		st.UseCorrections(set)
		st.SetSubnetRoutes(map[string]enrich.SubnetRoutes{
			"aws_subnet.a": {Table: "aws_route_table.a", Gateways: []enrich.NATRoute{{Gateway: "aws_nat_gateway.n[0]"}}},
			"aws_subnet.b": {Gateways: []enrich.NATRoute{{Gateway: "aws_nat_gateway.m", Route: "aws_route.r"}}}, "aws_subnet.pub": {},
		})
		if err := shaping.Simplify(st, env); err != nil {
			t.Fatal(err)
		}
		wantLinks(t, st, "aws_instance.a", "aws_nat_gateway.n")
		wantLinks(t, st, "aws_instance.count", "aws_nat_gateway.n", "aws_nat_gateway.m")
		wantLinks(t, st, "aws_instance.pub")
		wantLinks(t, st, "aws_instance.x", "aws_nat_gateway.m", "aws_nat_gateway.n")
		wantLinks(t, st, "aws_instance.both", "aws_nat_gateway.m", "aws_nat_gateway.n")
		if !slices.Contains(st.CorrectionReport().Changed, enrich.KW214) {
			t.Error("the report does not name KW-214")
		}
		if got, want := st.LinkReason("aws_instance.count", "aws_nat_gateway.m"),
			"it is in aws_subnet.b, whose route table is the main route table of its network, and aws_route.r leads to aws_nat_gateway.m"; got != want {
			t.Errorf("reason %q", got)
		}
	}
}

// KW-215: a machine whose subnet leads to an internet gateway points at it, unless
// another of its subnets leads to a NAT gateway or cannot be told.
func TestSimplifiedPublicMachines(t *testing.T) {
	const nodes = `{
		"aws_vpc.v": ["aws_subnet.pub", "aws_subnet.app", "aws_subnet.x", "aws_subnet.alone", "aws_internet_gateway.g"],
		"aws_subnet.pub": ["aws_nat_gateway.n", "aws_instance.pub", "aws_instance.both", "aws_instance.half"], "aws_subnet.app": ["aws_instance.app", "aws_instance.both"],
		"aws_subnet.x": ["aws_instance.x", "aws_instance.half"], "aws_subnet.alone": ["aws_instance.alone"], "aws_internet_gateway.g": [], "aws_nat_gateway.n": [],
		"aws_instance.pub": [], "aws_instance.both": [], "aws_instance.half": [], "aws_instance.app": [], "aws_instance.x": [], "aws_instance.alone": []}`
	const gateway, nat = "aws_internet_gateway.g", "aws_nat_gateway.n"
	for _, on := range []bool{true, false} {
		st, env, _ := newState(t, tfdata(t, "aws", nodes, `{}`, `{}`))
		set := enrich.Corrections{}.With(enrich.KW09, enrich.KW214)
		public := []string{}
		if on {
			set, public = set.With(enrich.KW215), []string{gateway}
		}
		st.UseCorrections(set)
		st.SetSubnetRoutes(map[string]enrich.SubnetRoutes{
			"aws_subnet.pub": {Table: "aws_route_table.p", Internet: []enrich.NATRoute{{Gateway: gateway}}},
			"aws_subnet.app": {Gateways: []enrich.NATRoute{{Gateway: nat}}}, "aws_subnet.alone": {},
		})
		if err := shaping.Simplify(st, env); err != nil {
			t.Fatal(err)
		}
		wantLinks(t, st, "aws_instance.pub", public...)
		wantLinks(t, st, "aws_instance.both", nat)
		wantLinks(t, st, "aws_instance.half", nat)
		wantLinks(t, st, "aws_instance.app", nat)
		wantLinks(t, st, "aws_instance.x", nat)
		wantLinks(t, st, "aws_instance.alone")
		if slices.Contains(st.CorrectionReport().Changed, enrich.KW215) != on {
			t.Errorf("KW-215 on: %t, reported otherwise", on)
		}
		if got := st.LinkReason("aws_instance.pub", gateway); on != strings.Contains(got, "and a route block in it leads to aws_internet_gateway.g") {
			t.Errorf("reason %q", got)
		}
	}
}

// KW-102: what the simplified view merges, removes and sums up.
func TestSimplifiedStructure(t *testing.T) {
	// The instances of a module stay apart.
	corrected, compat := simplified(t, enrich.KW102, "aws",
		`{"module.m[0].aws_sqs_queue.q[0]~1": [], "module.m[0].aws_sqs_queue.q[1]~2": [], "module.m[1].aws_sqs_queue.q[0]~1": []}`)
	wantGraph(t, compat, `{"module.m.aws_sqs_queue.q": []}`)
	wantGraph(t, corrected, `{"module.m[0].aws_sqs_queue.q": [], "module.m[1].aws_sqs_queue.q": []}`)

	// A route table is no network.
	const gateway = `{"aws_vpc.v": ["aws_subnet.s"], "aws_subnet.s": ["aws_instance.i"], "aws_instance.i": [],
		"aws_route_table.r": ["aws_internet_gateway.g", "aws_instance.i"], "aws_internet_gateway.g": []}`
	corrected, compat = simplified(t, enrich.KW102, "aws", gateway)
	if compat.Graph.Get("aws_instance.i").Len() != 1 || corrected.Graph.Get("aws_instance.i").Len() != 0 {
		t.Errorf("links to the gateway: %v and %v", compat.Graph.Get("aws_instance.i").Slice(), corrected.Graph.Get("aws_instance.i").Slice())
	}

	// A box around one that is dropped for being empty goes as well.
	corrected, compat = simplified(t, enrich.KW102, "aws",
		`{"aws_group.outer": ["aws_group.inner"], "aws_group.inner": ["aws_route_table.r"], "aws_route_table.r": [], "aws_sqs_queue.q": []}`)
	if !compat.Graph.Has("aws_group.outer") || corrected.Graph.Has("aws_group.outer") {
		t.Errorf("the outer box: %t and %t", compat.Graph.Has("aws_group.outer"), corrected.Graph.Has("aws_group.outer"))
	}

	// A zone of a network has no link to everything in it. A box still takes over
	// what is in the removed ones, and an arrow through a removed leaf stays.
	corrected, compat = simplified(t, enrich.KW102, "aws",
		`{"aws_route53_zone.z": ["aws_vpc.v", "aws_alb.b"], "aws_vpc.v": ["aws_subnet.s"], "aws_subnet.s": ["aws_instance.i", "aws_alb.b"],
			"aws_instance.i": ["aws_route_table.r"], "aws_route_table.r": ["aws_sqs_queue.q"], "aws_sqs_queue.q": [], "aws_alb.b": [], "aws_group.g": ["aws_subnet.s"]}`)
	wantLinks(t, compat, "aws_route53_zone.z", "aws_instance.i", "aws_alb.b")
	wantLinks(t, corrected, "aws_route53_zone.z", "aws_alb.b")
	for _, st := range []*enrich.State{corrected, compat} {
		wantLinks(t, st, "aws_group.g", "aws_instance.i", "aws_alb.b")
		wantLinks(t, st, "aws_instance.i", "aws_sqs_queue.q")
	}

	// Shared services are summed up for Azure too.
	corrected, compat = simplified(t, enrich.KW102, "azure",
		`{"azurerm_group.shared_services": ["azurerm_storage_account.a", "azurerm_storage_account.b"], "azurerm_storage_account.a": [], "azurerm_storage_account.b": []}`)
	wantLinks(t, compat, "azurerm_group.shared_services", "azurerm_storage_account.a", "azurerm_storage_account.b")
	wantLinks(t, corrected, "azurerm_group.shared_services", "azurerm_storage_account.summary")
}

// KW-213: links are joined only through what a resource works through.
func TestSimplifiedPassages(t *testing.T) {
	for _, c := range []struct {
		name, provider, nodes string
		from                  string
		compat, corrected     []string
	}{
		{
			"an endpoint in a route table does not use the other routes", "aws",
			`{"aws_vpc_endpoint.s3": ["aws_route_table.r"], "aws_route_table.r": ["aws_nat_gateway.n"], "aws_nat_gateway.n": []}`,
			"aws_vpc_endpoint.s3",
			[]string{"aws_nat_gateway.n"},
			nil,
		},
		{
			"two buckets in one policy", "aws",
			`{"aws_s3_bucket.a": ["aws_iam_role_policy.p"], "aws_iam_role_policy.p": ["aws_s3_bucket.a", "aws_s3_bucket.b"], "aws_s3_bucket.b": []}`,
			"aws_s3_bucket.a",
			[]string{"aws_s3_bucket.b"},
			nil,
		},
		{
			"who has a role may use what its policy names, but not what another role with it may", "aws",
			`{"aws_batch_job_definition.j": ["aws_iam_role.r"], "aws_iam_role.r": ["aws_iam_role_policy.p"],
				"aws_iam_role_policy.p": ["aws_sqs_queue.q", "aws_iam_role.other"], "aws_iam_role.other": ["aws_s3_bucket.b"], "aws_sqs_queue.q": [], "aws_s3_bucket.b": []}`,
			"aws_batch_job_definition.j",
			[]string{"aws_sqs_queue.q", "aws_s3_bucket.b"},
			[]string{"aws_sqs_queue.q"},
		},
		{
			"an address is on the way", "aws",
			`{"aws_nat_gateway.n": ["aws_eip.e"], "aws_eip.e": ["aws_internet_gateway.g"], "aws_internet_gateway.g": [], "aws_security_group.s": ["aws_sqs_queue.q"], "aws_sqs_queue.q": []}`,
			"aws_nat_gateway.n",
			[]string{"aws_internet_gateway.g"},
			[]string{"aws_internet_gateway.g"},
		},
		{
			"what points at a security group", "aws",
			`{"aws_efs_file_system.f": ["aws_security_group.s"], "aws_security_group.s": ["aws_sqs_queue.q"], "aws_sqs_queue.q": []}`,
			"aws_efs_file_system.f",
			[]string{"aws_sqs_queue.q"},
			nil,
		},
		{
			"a box takes over what is in a removed one, not what that points at", "aws",
			`{"aws_group.g": ["aws_subnet.s"], "aws_subnet.s": ["aws_sqs_queue.q", "aws_route_table.r"], "aws_route_table.r": ["aws_nat_gateway.n"], "aws_sqs_queue.q": [], "aws_nat_gateway.n": []}`,
			"aws_group.g",
			[]string{"aws_sqs_queue.q", "aws_nat_gateway.n"},
			[]string{"aws_sqs_queue.q"},
		},
		{
			"users reach what has the address, not the internet", "azure",
			`{"tv_azurerm_users.u": ["azurerm_public_ip.p"], "azurerm_public_ip.p": ["tv_azurerm_internet.i"], "tv_azurerm_internet.i": [],
				"azurerm_lb.l": ["azurerm_public_ip.p"], "azurerm_linux_virtual_machine.m": ["azurerm_network_interface.n"], "azurerm_network_interface.n": ["azurerm_public_ip.p"]}`,
			"tv_azurerm_users.u",
			[]string{"tv_azurerm_internet.i"},
			[]string{"azurerm_lb.l", "azurerm_linux_virtual_machine.m"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			run := func(set enrich.Corrections) *enrich.State {
				st, env, _ := newState(t, tfdata(t, c.provider, c.nodes, `{}`, `{}`))
				st.UseCorrections(set)
				if err := shaping.Simplify(st, env); err != nil {
					t.Fatal(err)
				}
				return st
			}
			compat, corrected := run(enrich.Corrections{}), run(enrich.Corrections{}.With(enrich.KW213))
			wantLinks(t, compat, c.from, c.compat...)
			wantLinks(t, corrected, c.from, c.corrected...)
			marked := slices.Contains(corrected.CorrectionReport().Changed, enrich.KW213)
			if marked == slices.Equal(c.compat, c.corrected) {
				t.Errorf("the report names KW-213: %t", marked)
			}
		})
	}
}

// KW-03: roles and policies that are summed up have the arrows of the full view.
func TestSimplifiedRolesKeepDirections(t *testing.T) {
	corrected, compat := simplified(t, enrich.KW03, "aws", `{
		"aws_lambda_function.f": ["aws_iam_role.a"], "aws_iam_policy.p": ["aws_iam_role.a"], "aws_iam_role.a": [], "aws_iam_role.b": []}`)
	wantLinks(t, compat, "aws_iam_role.summary", "aws_lambda_function.f", "aws_iam_policy.summary")
	wantLinks(t, corrected, "aws_iam_role.summary")
	wantLinks(t, corrected, "aws_iam_policy.summary", "aws_iam_role.summary")
	wantLinks(t, corrected, "aws_lambda_function.f", "aws_iam_role.summary")
}

// KW-103: the count is part of the width of a label.
func TestSimplifiedLabelsFit(t *testing.T) {
	names := make([]string, 10)
	for i := range names {
		names[i] = fmt.Sprintf(`"aws_efs_file_system.f%d"`, i)
	}
	corrected, compat := simplified(t, enrich.KW103, "aws",
		`{"aws_group.shared_services": [`+strings.Join(names, ", ")+`], `+strings.Join(names, ": [], ")+`: []}`)
	widest := func(st *enrich.State) (most int) {
		for _, attributes := range st.Annotations.GetDict("update").All() {
			label, _ := attributes.(*graph.Dict).GetStr("label")
			if !strings.HasSuffix(label, "×10") {
				t.Errorf("no count: %q", label)
			}
			lines := strings.Split(label, "\n")
			if len(lines) > 2 {
				t.Errorf("more than two lines: %q", label)
			}
			for _, line := range lines {
				most = max(most, len([]rune(line)))
			}
		}
		return most
	}
	if a, b := widest(compat), widest(corrected); a <= 18 || b > 18 {
		t.Errorf("the widest line has %d characters, corrected %d", a, b)
	}
}
