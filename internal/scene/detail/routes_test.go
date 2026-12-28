package detail_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine/enginetest"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/scene/detail"
)

// routing reads the routes of subnets off the full view, where each table,
// association and route is a node, and from the ids in the plan. It is another
// way than that of the product, which goes by the references in the code.
type routing struct {
	*full
	st *enrich.State
}

func (r routing) id(node, attribute string) string {
	id, _ := r.st.OriginalMeta.GetDict(node).GetStr(attribute)
	return id
}

func (r routing) ofType(nodes []string, kinds ...string) []string {
	return slices.DeleteFunc(slices.Clone(nodes), func(n string) bool { return !slices.Contains(kinds, graph.TypeOf(n)) })
}

// names returns the nodes of some types that a node points at, or whose id an
// attribute of it has.
func (r routing) names(node, attribute string, kinds ...string) []string {
	out := r.ofType(r.g.Get(node).Slice(), kinds...)
	if id := r.id(node, attribute); id != "" {
		for _, other := range r.ofType(r.g.Keys(), kinds...) {
			if r.id(other, "id") == id && !slices.Contains(out, other) {
				out = append(out, other)
			}
		}
	}
	return out
}

// gateways returns the NAT gateways that the table of a subnet leads to, and
// whether the subnet has an association with a table.
func (r routing) gateways(subnet string) (nats []string, known bool) {
	return r.leads(subnet, "aws_nat_gateway", "nat_gateway_id")
}

// public reports whether a machine is in a subnet whose table leads to an internet
// gateway and to no NAT gateway: KW-215.
func (r routing) public(machine, gateway string) bool {
	if !r.is(r.env.Rules.Tables.SimplifiedComputeTypes, machine) || graph.TypeOf(gateway) != "aws_internet_gateway" {
		return false
	}
	for _, subnet := range r.ofType(r.g.Keys(), "aws_subnet") {
		if !r.contents(subnet)[machine] {
			continue
		}
		nats, _ := r.gateways(subnet)
		if internet, _ := r.leads(subnet, "aws_internet_gateway", "gateway_id"); len(nats) == 0 && slices.Contains(internet, gateway) {
			return true
		}
	}
	return false
}

// leads is gateways for any type, which routes name in an attribute.
func (r routing) leads(subnet, kind, attribute string) (to []string, known bool) {
	for _, association := range r.ofType(r.g.Get(subnet).Slice(), "aws_route_table_association") {
		for _, table := range r.names(association, "route_table_id", "aws_route_table", "aws_default_route_table") {
			known = true
			to = append(to, r.ofType(r.g.Get(table).Slice(), kind)...)
			for _, route := range r.ofType(r.g.Keys(), "aws_route") {
				if slices.Contains(r.names(route, "route_table_id", "aws_route_table"), table) {
					to = append(to, r.names(route, attribute, kind)...)
				}
			}
		}
	}
	return to, known
}

// TestNATLinksFollowTheRoutes looks at all compute in subnets in every input:
// KW-214. It points at the NAT gateways that the table of its subnet leads to,
// and at no other; and where the routes are not known, at those of its network.
func TestNATLinksFollowTheRoutes(t *testing.T) {
	t.Parallel()
	cases, err := enginetest.Cases(false)
	if err != nil {
		t.Fatal(err)
	}
	private, public, unknown := 0, 0, 0
	for _, c := range cases {
		st, err := c.State()
		if err != nil {
			t.Fatal(c.Name, err)
		}
		st.UseCorrections(enrich.DefaultCorrections())
		env := environment(t, st)
		r := routing{&full{g: st.Graph, env: env, reach: map[string]map[string]bool{}, inside: map[string]map[string]bool{}}, st}
		view := view(t, st, detail.Standard).Graph
		name := func(node string) string { // what the instances of a resource become
			return countIndex.ReplaceAllString(copyNumber.ReplaceAllString(node, ""), "")
		}
		if kind := strings.Split(c.Name, "/")[1]; kind == "azure" || kind == "gcp" {
			for node, links := range view.All() {
				if gateways := r.ofType(append(links.Slice(), node), "azurerm_nat_gateway", "google_compute_router_nat"); len(gateways) > 0 {
					t.Errorf("%s: %s in the view: this cloud needs the rule too", c.Name, gateways)
				}
			}
		}
		if len(r.ofType(st.Graph.Keys(), "aws_nat_gateway")) == 0 {
			continue
		}
		want, open := map[string]map[string]bool{}, map[string]bool{}
		for _, subnet := range r.ofType(st.Graph.Keys(), "aws_subnet") {
			nats, known := r.gateways(subnet)
			for node := range r.contents(subnet) {
				if !r.is(env.Rules.Tables.SimplifiedComputeTypes, node) {
					continue
				}
				switch {
				case !known:
					unknown++
					open[name(node)] = true
				case len(nats) == 0:
					public++
				default:
					private++
				}
				if want[name(node)] == nil {
					want[name(node)] = map[string]bool{}
				}
				for _, n := range nats {
					want[name(node)][name(n)] = true
				}
			}
		}
		for node, links := range view.All() {
			if got := r.ofType(links.Slice(), "aws_nat_gateway"); len(got) > 0 && want[node] == nil {
				t.Logf("%s: %s, in no subnet, -> %v", c.Name, node, got)
			}
		}
		for node, gateways := range want {
			got := r.ofType(view.Get(node).Slice(), "aws_nat_gateway")
			for _, g := range got {
				if !gateways[g] && !open[node] {
					t.Errorf("%s: %s points at %s, and no route of its subnet leads there", c.Name, node, g)
				}
			}
			for g := range gateways {
				if !slices.Contains(got, g) {
					t.Errorf("%s: %s has a route to %s and no link", c.Name, node, g)
				}
			}
			if open[node] && len(got) == 0 && slices.ContainsFunc(r.ofType(st.Graph.Keys(), "aws_nat_gateway"), func(g string) bool {
				return slices.ContainsFunc(r.standsFor(node), func(n string) bool { return r.gateway(n, g) })
			}) {
				t.Errorf("%s: %s lost its links, and its routes are not known", c.Name, node)
			}
			t.Logf("%s: %s -> %v (routes known: %t)", c.Name, node, got, !open[node])
		}
	}
	t.Logf("compute in subnets: %d with a route to a NAT gateway, %d without, %d not known", private, public, unknown)
	if private == 0 || public == 0 || unknown == 0 {
		t.Error("one of the three kinds is missing")
	}
}

// The check above finds what it is for: without the correction, the bastion in a
// public subnet points at the NAT gateway.
func TestBastionDoesNotUseTheNATGateway(t *testing.T) {
	t.Parallel()
	st := state(t, "golden/aws/bastion")
	const gateway = "module.private-vpc.aws_nat_gateway.nat_gw"
	before := st.Clone()
	before.UseCorrections(enrich.DefaultCorrections().Without(enrich.KW214))
	for _, c := range []struct {
		st   *enrich.State
		node string
		want bool
	}{
		{before, "module.bastion-host.aws_instance.bastion_host", true},
		{st, "module.bastion-host.aws_instance.bastion_host", false},
		{st, "module.ec2-instance.aws_instance.ec2_instance", true},
	} {
		if got := view(t, c.st, detail.Standard).Graph.Get(c.node); got.Contains(gateway) != c.want {
			t.Errorf("%s points at %v", c.node, got.Slice())
		}
	}
	// It goes to the internet by itself, as it does in a network without a NAT
	// gateway (KW-215); a machine in the private subnet does not.
	const internet = "module.private-vpc.aws_internet_gateway.vpc_gw"
	g := view(t, st, detail.Standard).Graph
	if !g.Get("module.bastion-host.aws_instance.bastion_host").Contains(internet) || g.Get("module.ec2-instance.aws_instance.ec2_instance").Contains(internet) {
		t.Error("not the bastion alone points at the internet gateway")
	}
}
