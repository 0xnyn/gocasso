package detail_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine/enginetest"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/scene/detail"
)

// The removed types that an arrow may go through, as project/internals/rendering.md
// has them. This is written down again here, and not taken from the code.
var (
	carriers = regexp.MustCompile(`^(aws_(eip|network_interface|lambda_layer_version)|` +
		`aws_bedrockagentcore_(agent_runtime_endpoint|memory_strategy|gateway_target|gateway_rule|browser_profile|token_vault_cmk)|` +
		`azurerm_(public_ip|nat_gateway|network_interface)|google_compute_(router|router_nat|address|global_address))$`)
	identities = regexp.MustCompile(`^(aws_iam_(role|instance_profile|group)|azurerm_user_assigned_identity|google_service_account)$`)
	grants     = regexp.MustCompile(`^(aws_iam_(policy|role_policy|role_policy_attachment|policy_attachment)|aws_bedrockagentcore_(policy|resource_policy)|` +
		`aws_s3vectors_vector_bucket_policy|azurerm_role_assignment|google_(project_iam_(member|binding)|service_account_iam_member))$`)
	addresses  = regexp.MustCompile(`^(aws_eip|azurerm_public_ip|google_compute_(global_)?address)$`)
	interfaces = regexp.MustCompile(`^(aws|azurerm)_network_interface$`)
	networks   = regexp.MustCompile(`^(aws_vpc|azurerm_virtual_network|google_compute_network)$`)

	copyNumber = regexp.MustCompile(`~\d+$`)
	countIndex = regexp.MustCompile(`\[\d+\]$`)
)

// full answers questions about the graph with everything in it.
type full struct {
	g      *graph.Graph
	env    enrich.Env
	reach  map[string]map[string]bool // where arrows of a node may end
	inside map[string]map[string]bool // what is in a box, or in a box in it
}

func (f *full) is(kinds []string, node string) bool {
	return slices.Contains(kinds, graph.TypeOf(node))
}
func (f *full) box(node string) bool     { return f.is(f.env.Rules.Tables.GroupNodes, node) }
func (f *full) removed(node string) bool { return f.is(f.env.Rules.Tables.SimplifiedRemoveNodes, node) }
func (f *full) outside(node string) bool { return f.is(f.env.Rules.Tables.OuterNodes, node) }

// ends returns where the arrows of a node lead: to its own targets, and through
// removed nodes as far as allowed.
func (f *full) ends(node string) map[string]bool {
	if known := f.reach[node]; known != nil {
		return known
	}
	out := map[string]bool{}
	f.reach[node] = out
	seen := map[[2]string]bool{}
	var walk func(from, at string)
	walk = func(from, at string) {
		if seen[[2]string{from, at}] {
			return
		}
		seen[[2]string{from, at}] = true
		before, kind := graph.TypeOf(from), graph.TypeOf(at)
		switch {
		case carriers.MatchString(kind):
		case identities.MatchString(kind) && !grants.MatchString(before):
		case grants.MatchString(kind) && (identities.MatchString(before) || grants.MatchString(before)):
		default:
			return
		}
		for _, next := range f.g.Get(at).All() {
			if f.removed(next) {
				walk(at, next)
			} else if !f.outside(node) || !f.outside(next) {
				out[next] = true
			}
		}
	}
	for _, l := range f.g.Get(node).All() {
		out[l] = true
		if !f.removed(l) {
			continue
		}
		walk(node, l)
		if f.outside(node) && addresses.MatchString(graph.TypeOf(l)) {
			for holder, links := range f.g.All() {
				if f.removed(holder) || f.box(holder) || f.outside(holder) {
					continue
				}
				if slices.ContainsFunc(links.Slice(), func(has string) bool {
					return has == l || interfaces.MatchString(graph.TypeOf(has)) && f.g.Get(has).Contains(l)
				}) {
					out[holder] = true
				}
			}
		}
	}
	return out
}

func (f *full) contents(box string) map[string]bool {
	if known := f.inside[box]; known != nil {
		return known
	}
	out := map[string]bool{}
	for queue := f.g.Get(box).Slice(); len(queue) > 0; queue = queue[1:] {
		if out[queue[0]] {
			continue
		}
		out[queue[0]] = true
		if f.box(queue[0]) {
			queue = append(queue, f.g.Get(queue[0]).Slice()...)
		}
	}
	f.inside[box] = out
	return out
}

// gateway reports whether compute uses a gateway of its network: the one for
// private subnets, or that to the internet if there is no other.
func (f *full) gateway(from, to string) bool {
	if !f.is(f.env.Rules.Tables.SimplifiedComputeTypes, from) {
		return false
	}
	private, internet := f.is(f.env.Rules.Tables.SimplifiedGatewayTypes, to), f.is(f.env.Rules.Tables.SimplifiedInternetGatewayTypes, to)
	for box := range f.g.All() {
		if !networks.MatchString(graph.TypeOf(box)) {
			continue
		}
		in := f.contents(box)
		if !in[from] || !in[to] {
			continue
		}
		if private {
			return true
		}
		other := false
		for node := range in {
			other = other || f.is(f.env.Rules.Tables.SimplifiedGatewayTypes, node)
		}
		if internet && !other {
			return true
		}
	}
	return false
}

// standsFor returns what a node of a reduced view may stand for. For a counted
// icon that is all of its types, wherever they are.
func (f *full) standsFor(node string) []string {
	kinds := []string{graph.TypeOf(node)}
	for _, s := range f.env.Rules.Tables.SimplifiedSummary {
		if node == s.Types[0]+".summary" {
			kinds = s.Types
		}
	}
	name := node[strings.LastIndex(node, ".")+1:]
	counted := name == "summary" || name == "services" || strings.HasPrefix(name, "in_")
	var out []string
	for full := range f.g.All() {
		plain := countIndex.ReplaceAllString(copyNumber.ReplaceAllString(full, ""), "")
		if full == node || plain == node || counted && slices.Contains(kinds, graph.TypeOf(full)) {
			out = append(out, full)
		}
	}
	return out
}

// TestNoLinkIsMadeUp checks each arrow and each content of a box in the reduced
// views of every input. An arrow has to be one of the full graph between the same
// two nodes, or between nodes that they stand for; or a chain of them through
// what is left out, of a kind that lets arrows through; or one from compute to
// the gateway of its network, or that the routes of its subnet lead to.
func TestNoLinkIsMadeUp(t *testing.T) {
	t.Parallel()
	cases, err := enginetest.Cases(false)
	if err != nil {
		t.Fatal(err)
	}
	arrows, contents := 0, 0
	for _, c := range cases {
		st, err := c.State()
		if err != nil {
			t.Fatal(c.Name, err)
		}
		st.UseCorrections(enrich.DefaultCorrections()) // graph files are read without
		env := environment(t, st)
		f := &full{g: st.Graph, env: env, reach: map[string]map[string]bool{}, inside: map[string]map[string]bool{}}
		r := routing{f, st}
		for _, level := range []detail.Level{detail.Standard, detail.Services} {
			reduced := view(t, st, level)
			stands := map[string][]string{}
			of := func(node string) []string {
				if _, ok := stands[node]; !ok {
					stands[node] = f.standsFor(node)
				}
				return stands[node]
			}
			for from, links := range reduced.Graph.All() {
				for _, to := range links.All() {
					sources, targets := of(from), of(to)
					ok := false
					for _, a := range sources {
						for _, b := range targets {
							if f.box(a) {
								ok = ok || f.contents(a)[b]
							} else {
								ok = ok || f.ends(a)[b] || f.gateway(a, b) || r.public(a, b)
							}
						}
					}
					if f.box(from) {
						contents++
						// Counted icons have a box of their own.
						for _, s := range f.env.Rules.Tables.SimplifiedSummary {
							ok = ok || s.Box == from && s.Types[0] == graph.TypeOf(to)
						}
					} else {
						arrows++
					}
					if !ok {
						t.Errorf("%s, %s: %s -> %s is not in the full view", c.Name, level, from, to)
					}
				}
			}
		}
	}
	t.Logf("%d inputs: %d arrows and %d contents of boxes", len(cases), arrows, contents)
	if len(cases) < 100 || arrows < 1000 {
		t.Errorf("only %d inputs with %d arrows", len(cases), arrows)
	}
}

// The check finds what it is for: with TerraVision's rule, the endpoint points
// at the NAT gateway.
func TestEndpointDoesNotUseTheNATGateway(t *testing.T) {
	t.Parallel()
	st := state(t, "golden/aws/nested-modules")
	const endpoint, gateway = "module.s3_vpce_gw.aws_vpc_endpoint.this", "aws_nat_gateway.this"
	compat := st.Clone()
	compat.UseCorrections(enrich.DefaultCorrections().Without(enrich.KW213))
	if got := view(t, compat, detail.Standard).Graph.Get(endpoint); !got.Contains(gateway) {
		t.Errorf("without the correction: %v", got.Slice())
	}
	corrected := view(t, st, detail.Standard).Graph
	if got := corrected.Get(endpoint); got.Len() != 0 {
		t.Errorf("the endpoint points at %v", got.Slice())
	}
	if !corrected.Get("module.pgadmin_ecs_service.aws_fargate.this").Contains(gateway) {
		t.Error("the service lost its NAT gateway")
	}
	if got := view(t, st, detail.Services).Graph.Get("aws_vpc_endpoint.services"); got.Len() != 0 {
		t.Errorf("the endpoints point at %v", got.Slice())
	}
}
