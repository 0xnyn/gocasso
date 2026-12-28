package expand

import (
	"context"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// CleanupCrossSubnetConnections is cleanup_cross_subnet_connections: it removes
// the links from a numbered copy in one subnet to a resource without copies that
// is only in others. [CreateMultipleResources] does the same halfway through.
//
// Upstream quirk (KW-113): only AWS subnets are known, and anything with "aws_subnet" in
// its name is one.
func CleanupCrossSubnetConnections(_ context.Context, st *enrich.State, _ enrich.Env) error {
	cleanupCrossSubnet(st)
	return nil
}

func cleanupCrossSubnet(st *enrich.State) {
	subnetsOf := map[string][]string{} // only looked up, never iterated
	for node, links := range st.Graph.All() {
		if byType(st, strings.Contains(node, "aws_subnet"), graph.IsSubnet(node)) {
			for _, resource := range links.All() {
				subnetsOf[resource] = append(subnetsOf[resource], node)
			}
		}
	}
	for node, links := range st.Graph.All() {
		from := subnetsOf[node]
		if !isCopy(node) || len(from) == 0 {
			continue
		}
		for _, link := range links.Slice() {
			if isCopy(link) || strings.HasPrefix(link, "aws_group.") || strings.HasPrefix(link, "aws_az.") {
				continue
			}
			to := subnetsOf[link]
			shared := slices.ContainsFunc(to, func(s string) bool { return slices.Contains(from, s) })
			if len(to) > 0 && !shared {
				links.Remove(link)
			}
		}
	}
}

// isSecurityGroup is the reference's test for a security group. Upstream quirk (KW-113):
// rules and attachments, whose types start the same, pass too.
func isSecurityGroup(st *enrich.State, node string) bool {
	return byType(st, strings.HasPrefix(graph.NoModuleName(node), "aws_security_group"), graph.TypeOf(node) == "aws_security_group")
}
