package shaping

import (
	"slices"

	"github.com/0xnyn/gocasso/internal/graph"
)

// passage says what a removed node does to the links that end at it: whether
// what it leads to is something for what points at it.
type passage int

const (
	// helper is a node that others are entered in or only named by: a route
	// table, an association, a firewall rule, a network. Its users have nothing to
	// do with each other, so nothing goes through it.
	helper passage = iota
	// carrier is a node that its user works through: an address, a NAT gateway, a
	// network interface, the target of a gateway. The user reaches what it leads
	// to.
	carrier
	// identity is a role or an account of a service. Who has it may do what it is
	// granted.
	identity
	// grant is a policy or a binding. It counts for the identity that has it, and
	// for nobody else: two buckets in one policy are not linked, and nor are two
	// roles with it.
	grant
)

// passageOf returns the passage of a type that the simplified view removes. A
// type that is not listed is a helper: a link less is better than a wrong one.
func passageOf(kind string) passage {
	switch kind {
	case "aws_eip", "aws_network_interface", "aws_lambda_layer_version",
		"aws_bedrockagentcore_agent_runtime_endpoint", "aws_bedrockagentcore_memory_strategy",
		"aws_bedrockagentcore_gateway_target", "aws_bedrockagentcore_gateway_rule",
		"aws_bedrockagentcore_browser_profile", "aws_bedrockagentcore_token_vault_cmk",
		"azurerm_network_interface", "azurerm_public_ip", "azurerm_nat_gateway",
		"google_compute_router", "google_compute_router_nat", "google_compute_address", "google_compute_global_address":
		return carrier
	case "aws_iam_role", "aws_iam_instance_profile", "aws_iam_group",
		"azurerm_user_assigned_identity", "google_service_account":
		return identity
	case "aws_iam_policy", "aws_iam_role_policy", "aws_iam_role_policy_attachment", "aws_iam_policy_attachment",
		"aws_bedrockagentcore_policy", "aws_bedrockagentcore_resource_policy", "aws_s3vectors_vector_bucket_policy",
		"azurerm_role_assignment",
		"google_project_iam_member", "google_project_iam_binding", "google_service_account_iam_member":
		return grant
	default:
		return helper
	}
}

// passes reports whether an arrow that comes from one node goes on through a
// removed one.
func passes(from, through string) bool {
	before := passageOf(graph.TypeOf(from))
	switch passageOf(graph.TypeOf(through)) {
	case carrier:
		return true
	case identity:
		return before != grant
	case grant:
		return before == identity || before == grant
	case helper:
	}
	return false
}

// isAddress reports whether a node is a public address, or an address that can
// be one.
func isAddress(node string) bool {
	return slices.Contains([]string{
		"aws_eip", "azurerm_public_ip", "google_compute_address", "google_compute_global_address",
	}, graph.TypeOf(node))
}

// addressHolders returns, for each address, the kept resources that have it,
// themselves or through a network interface.
func (s *simplifier) addressHolders() map[string][]string {
	holders := map[string][]string{}
	for node, links := range s.g.All() {
		if s.removed.has(node) || s.boxes.has(node) || s.outside.has(node) {
			continue
		}
		for _, l := range links.All() {
			has := []string{l}
			if t := graph.TypeOf(l); t == "aws_network_interface" || t == "azurerm_network_interface" {
				has = s.g.Get(l).Slice()
			}
			for _, address := range has {
				if isAddress(address) && s.removed.has(address) && !slices.Contains(holders[address], node) {
					holders[address] = append(holders[address], node)
				}
			}
		}
	}
	return holders
}

// fromOutside corrects where an arrow from outside the cloud, such as one of
// users, goes on to from an address: to what has the address, and to nothing
// else outside.
func (s *simplifier) fromOutside(address string, found []string, holders map[string][]string) []string {
	inside := slices.DeleteFunc(slices.Clone(found), s.outside.has)
	for _, h := range holders[address] {
		if !slices.Contains(inside, h) {
			inside = append(inside, h)
		}
	}
	return inside
}
