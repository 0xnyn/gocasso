package expand

import (
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// extendSecurityGroups is extend_sg_groups. A security group is drawn as a box,
// which can be in one place only, so a group that holds numbered copies, or that
// several subnets share, is itself split into numbered copies.
func extendSecurityGroups(st *enrich.State) {
	groups := st.Graph.Keys()
	if st.Corrects(enrich.KW199) {
		innerFirst(st, groups)
	}
	for _, group := range groups {
		if !isSecurityGroup(st, group) || isCopy(group) {
			continue
		}
		if splitByContent(st, group) {
			moveParentsToCopies(st, group)
			if keepUnnumbered(st, group) {
				continue
			}
			st.DeleteNode(group, false, false)
		} else {
			splitBySubnet(st, group)
		}
	}
	dropRedundantGroups(st)
}

// innerFirst puts a security group that is in another one before it, so that the
// outer one is split by the copies of the inner one (KW-199).
func innerFirst(st *enrich.State, nodes []string) {
	depth := map[string]int{}
	var measure func(group string) int
	measure = func(group string) int {
		if d, ok := depth[group]; ok {
			return d
		}
		depth[group] = 0 // ends a circle
		d := 0
		for _, link := range st.Graph.Get(group).All() {
			if graph.TypeOf(link) == "aws_security_group" {
				d = max(d, measure(link)+1)
			}
		}
		depth[group] = d
		return d
	}
	for _, node := range nodes {
		if graph.TypeOf(node) == "aws_security_group" {
			measure(node)
		}
	}
	slices.SortStableFunc(nodes, func(a, b string) int { return depth[a] - depth[b] })
}

// splitByContent moves each numbered copy in a group to the group's own copy of
// that number, and reports whether there was one.
//
// Upstream quirk (KW-114): each such copy *replaces* what the group's copy held, so of
// aws_instance.a~1 and aws_instance.b~1 only the last stays in a box. What is
// not numbered is lost with the original group.
func splitByContent(st *enrich.State, group string) bool {
	g := st.Graph
	split := false
	links := g.Get(group)
	for _, link := range links.Slice() {
		if isCopy(link) {
			split = true
			own := group + "~" + copySuffix(link)
			if held := g.Get(own); held.Len() > 0 && !held.Contains(link) && st.Corrects(enrich.KW114) {
				held.Append(link)
				st.MarkCorrected(enrich.KW114)
			} else {
				g.SetLinks(own, link)
			}
			links.Remove(link)
		}
	}
	return split
}

// keepUnnumbered corrects the other half of KW-114: if a group that was split
// still holds something, that stays in it, in the subnets it was in. It reports
// whether the group stays.
func keepUnnumbered(st *enrich.State, group string) bool {
	members := st.Graph.Get(group)
	if !st.Corrects(enrich.KW114) || members.Len() == 0 {
		return false
	}
	st.MarkCorrected(enrich.KW114)
	holders := []string{}
	for _, subnet := range st.GraphWithRelations.Keys() {
		if isSubnet(st, subnet) && st.Graph.Has(subnet) &&
			slices.ContainsFunc(members.Slice(), st.GraphWithRelations.Get(subnet).Contains) {
			holders = append(holders, subnet)
		}
	}
	for _, holder := range holders {
		st.Graph.Get(holder).AppendNew(group)
	}
	return true
}

// moveParentsToCopies replaces the links to a group that was split by content
// with links to its copies.
//
// Upstream quirk (KW-115): parents are found by prefix, so for aws_security_group.web
// those of aws_security_group.web_db are visited too. That matters only for
// numbered ones, see linkFurtherCopies.
func moveParentsToCopies(st *enrich.State, group string) {
	g := st.Graph
	parents := st.Parents(group, enrich.KW115)
	copies := copiesOf(st, group)
	subnets := unnumberedSubnets(st, parents)
	for _, parent := range parents {
		if isCopy(parent) {
			// Upstream quirk (KW-115): a parent gets the group's copy of its own number
			// even if there is none.
			own := group + "~" + copySuffix(parent)
			if st.Corrects(enrich.KW115) && !g.Has(own) {
				st.MarkCorrected(enrich.KW115)
				if st.RemoveLink(parent, group) {
					g.Get(parent).AppendNew(copies...)
				}
				continue
			}
			if st.RemoveLink(parent, group) {
				g.Get(parent).Append(own)
			}
			linkFurtherCopies(g, parent, group)
			continue
		}
		if !st.RemoveLink(parent, group) {
			continue
		}
		if !isSubnet(st, parent) {
			g.Get(parent).AppendNew(copies...)
			continue
		}
		// A subnet gets the copy for its position among those with the group,
		// or, if no copy has that number, the one at that position, or none.
		//
		// Upstream quirk (KW-20): positions are those of names sorted as text
		// (DEVIATIONS.md, KW-20).
		position := slices.Index(subnets, parent)
		if own := copyName(group, position+1); g.Has(own) {
			g.Get(parent).AppendNew(own)
		} else if position < len(copies) {
			g.Get(parent).AppendNew(copies[position])
		}
	}
}

// linkFurtherCopies links the copies 2, 3... of a parent whose first copy is
// linked to a group to the group's copy of the same number.
//
// Upstream quirk (KW-115): "~1" may be anywhere in the name, so copies 10 to 19 start
// this too, and so does a parent that only links to a group with a longer name.
func linkFurtherCopies(g *graph.Graph, parent, group string) {
	if !strings.Contains(parent, "~1") {
		return
	}
	for n := 2; ; n++ {
		links, ok := g.Lookup(copyName(original(parent), n))
		if !ok || !g.Has(copyName(group, n)) {
			return
		}
		links.AppendNew(copyName(group, n))
	}
}

// unnumberedSubnets returns the subnets among nodes that are not copies, sorted
// as text.
func unnumberedSubnets(st *enrich.State, nodes []string) []string {
	var subnets []string
	for _, node := range nodes {
		if isSubnet(st, node) && !isCopy(node) {
			subnets = append(subnets, node)
		}
	}
	st.SortNodes(subnets)
	return subnets
}

// splitBySubnet gives each of several subnets that share a group a copy of its
// own.
//
// Upstream quirk (KW-115): the subnets are found by prefix, so aws_security_group.web is
// also split over, and added to, subnets that only have aws_security_group.web_db.
func splitBySubnet(st *enrich.State, group string) {
	g := st.Graph
	parents := st.Parents(group, enrich.KW115)
	subnets := unnumberedSubnets(st, parents)
	if len(subnets) < 2 {
		return
	}
	members, variants := resolveMembers(st, g.Get(group).Slice())
	for i, subnet := range subnets {
		inCopy := graph.NewNames(members...)
		for _, names := range variants {
			inCopy.Append(names[min(i, len(names)-1)])
		}
		g.Set(copyName(group, i+1), inCopy)
		st.RemoveLink(subnet, group)
		g.Get(subnet).AppendNew(copyName(group, i+1))
	}
	copies := copiesOf(st, group)
	for _, parent := range parents {
		if !slices.Contains(subnets, parent) && st.RemoveLink(parent, group) {
			g.Get(parent).AppendNew(copies...)
		}
	}
	st.DeleteNode(group, false, false)
}

// resolveMembers separates the links of a group into those that every copy of
// it gets, and, for each link to a node that no longer exists, the nodes that
// took its place, sorted as text, of which each copy gets one.
//
// Upstream quirk (KW-115): those are all nodes whose name starts with the link's, so
// aws_instance.web_admin stands in for a missing aws_instance.web.
func resolveMembers(st *enrich.State, links []string) (members []string, variants [][]string) {
	g := st.Graph
	for _, link := range links {
		var names []string
		if !g.Has(link) {
			for node := range g.All() {
				if !strings.HasPrefix(node, link) {
					continue
				}
				if st.Corrects(enrich.KW115) && !graph.SameResource(node, link) {
					st.MarkCorrected(enrich.KW115)
				} else {
					names = append(names, node)
				}
			}
		}
		if len(names) == 0 {
			members = append(members, link)
			continue
		}
		st.SortNodes(names)
		variants = append(variants, names)
	}
	return members, variants
}

// dropRedundantGroups removes a security group if another one holds everything
// it holds and more.
//
// Upstream quirk (KW-116): this is meant for copies in one subnet, but the whole graph is
// searched, so a group in another network or module counts.
func dropRedundantGroups(st *enrich.State) {
	g := st.Graph
	var groups []string
	for node := range g.All() {
		if isSecurityGroup(st, node) && !strings.Contains(node, "rule") {
			groups = append(groups, node)
		}
	}
	for _, group := range groups {
		members := distinct(g.Get(group))
		if len(members) == 0 {
			continue
		}
		covered := slices.ContainsFunc(groups, func(other string) bool {
			if other == group || !g.Has(other) {
				return false
			}
			more := distinct(g.Get(other))
			for name := range members {
				if !more[name] {
					return false
				}
			}
			return len(more) > len(members)
		})
		if covered {
			st.DeleteNode(group, true, false)
		}
	}
}

func distinct(links *graph.Names) map[string]bool {
	set := make(map[string]bool, links.Len())
	for _, name := range links.All() {
		set[name] = true
	}
	return set
}
