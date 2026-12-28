package awshandlers

import (
	"slices"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
)

const securityGroup = "aws_security_group."

// handleIndirectSGRules replaces a security group's link to a rule by one to
// the first thing the rule points at.
//
// Upstream quirk (KW-133): the rule is the first node whose name contains the link, so
// rule "a" may be read from node "a_b".
func handleIndirectSGRules(st *enrich.State, _ enrich.Env) {
	for _, sg := range sorted(keysContaining(st, securityGroup)) {
		for _, link := range sorted(st.Graph.Get(sg).Slice()) {
			if !hasType(link, "aws_security_group_rule") {
				continue
			}
			rule, ok := graph.FindResourceContaining(st.Graph.Keys(), link)
			if st.Corrects(enrich.KW133) && rule != link && st.Graph.Has(link) {
				rule, ok = link, true
				st.MarkCorrected(enrich.KW133)
			}
			if !ok || st.Graph.Get(rule).Len() == 0 {
				continue
			}
			st.RemoveLink(sg, link)
			if st.Graph.Get(rule).Len() == 0 {
				handlers.Raise("%s has no links left", rule)
			}
			st.Graph.Get(sg).Append(st.Graph.Get(rule).At(0))
		}
	}
}

// handleSGRelationships turns "resource points at its security group" into
// "security group contains the resource", with a copy of the group for each
// resource it protects, and puts the group in the boxes the resource was in.
func handleSGRelationships(st *enrich.State, env enrich.Env) {
	groupNodes := env.Rules.Tables.GroupNodes
	var bound []string
	for _, node := range parentsOf(st, "aws_security_group.*") {
		if !hasType(node, "aws_security_group") {
			bound = append(bound, node)
		}
	}
	for _, target := range sorted(bound) {
		var purged []string
		// The filter above leaves no rules, so the original's branch for a
		// target of type aws_security_group_rule can never run
		if !slices.Contains(groupNodes, graph.TypeOf(target)) {
			purged = protect(st, target)
		}
		references := sorted(parentsOf(st, target))
		for _, purge := range purged {
			if i := slices.Index(references, purge); i >= 0 {
				references = slices.Delete(references, i, i+1)
			}
		}
		for _, sg := range references {
			if !hasType(sg, "aws_security_group") {
				continue
			}
			for _, node := range references {
				links := handlers.Links(st, node)
				if links.Contains(target) && !hasType(node, "aws_security_group") &&
					slices.Contains(groupNodes, graph.TypeOf(node)) && !hasType(node, "aws_vpc") &&
					!links.Contains(sg) {
					links.Remove(target)
					links.Append(sg)
				}
			}
		}
		if st.Corrects(enrich.KW199) && !strings.HasPrefix(graph.TypeOf(target), "aws_vpc_security_group_") {
			nestGroups(st, target)
		}
	}
}

// nestGroups corrects KW-199: of several security groups of one resource the
// boxes go into each other, so that the resource is in all of them. A group that
// holds something else too can only be the outermost.
//
// Upstream quirk (KW-199): the first group takes the resource's place in its
// subnet, and the others are in nothing and are removed.
func nestGroups(st *enrich.State, target string) {
	var shared, own []string
	for _, sg := range sorted(graph.Parents(st.Graph, target)) {
		switch {
		case graph.TypeOf(sg) != "aws_security_group":
		case st.Graph.Get(sg).Len() > 1:
			shared = append(shared, sg)
		default:
			own = append(own, sg)
		}
	}
	if len(shared) > 0 {
		own = append(shared[:1], own...)
	}
	if len(own) < 2 {
		return
	}
	// The outermost is where the resource was.
	homes := map[string][]string{}
	for box, links := range st.Graph.All() {
		for _, sg := range own {
			if links.Contains(sg) && graph.TypeOf(box) != "aws_security_group" {
				homes[sg] = append(homes[sg], box)
			}
		}
	}
	for i, sg := range own[1:] {
		outer := st.Graph.Get(own[i])
		outer.Remove(target)
		outer.AppendNew(sg)
		for _, box := range homes[sg] {
			st.RemoveLink(box, sg)
			if graph.TypeOf(box) != "aws_vpc" || len(homes[own[0]]) == 0 {
				st.Graph.Get(box).AppendNew(own[0])
			}
		}
	}
	st.MarkCorrected(enrich.KW199)
}

// protect moves the target into its security groups and returns the groups that
// it got a copy of.
//
// Upstream quirk (KW-132): the name of a copy ends in the part of the target's name after
// its last dot, so targets of different types with one name share a copy, which
// then holds only the last.
//
// Upstream quirk (KW-132): a copy ~N made for a numbered target replaces one made for
// another target with that number, and has no metadata.
func protect(st *enrich.State, target string) (purged []string) {
	for _, link := range sorted(handlers.Links(st, target).Slice()) {
		sg, ok := st.Graph.Lookup(link)
		if !ok || !hasType(link, securityGroup) {
			continue
		}
		if sg.Len() == 0 {
			st.RemoveLink(target, link)
			sg.Append(target)
			continue
		}
		if parts := strings.Split(target, "~"); len(parts) > 1 {
			own := link + "~" + parts[1]
			if held := st.Graph.Get(own); held.Len() > 0 && !held.Contains(target) && st.Corrects(enrich.KW132) {
				held.Append(target)
				st.MarkCorrected(enrich.KW132)
			} else {
				st.Graph.SetLinks(own, target)
			}
		} else {
			unique := link + "_" + lastPart(st, target)
			if held := st.Graph.Get(unique); held.Len() > 0 && !held.Contains(target) && st.Corrects(enrich.KW132) {
				unique = link + "_" + graph.TypeOf(target) + "_" + lastPart(st, target)
				st.MarkCorrected(enrich.KW132)
			}
			st.Graph.SetLinks(unique, target)
			if meta := st.NodeMeta(link); meta != nil {
				st.Meta.Set(unique, meta.DeepCopy())
			}
			if st.Corrects(enrich.KW133) {
				// The copy is where the group was. handleSG takes it out of the VPC
				// if it is in something smaller too.
				for vpc, held := range st.Graph.All() {
					if graph.TypeOf(vpc) == "aws_vpc" && held.Contains(link) {
						held.AppendNew(unique)
					}
				}
			}
			purged = append(purged, link)
			st.RemoveLink(link, target)
		}
		left := st.Graph.Get(target).Clone()
		left.Remove(link)
		st.Graph.Set(target, left)
	}
	return purged
}

// duplicateSGConnections renames what two security groups share. No handler
// entry and no other function uses it.
//
// Upstream quirk (KW-133): the new names, such as "aws_instance.web0", are not nodes.
func duplicateSGConnections(st *enrich.State, _ enrich.Env) {
	for i, common := range graph.FindCommonElements(st.Graph, securityGroup) {
		if st.RemoveLink(common.Key2, common.Element) {
			st.Graph.Get(common.Key2).Append(common.Element + strconv.Itoa(i))
		}
	}
}

// onlyInVPC reports whether a security group protects something and is in a VPC
// and in nothing else.
func onlyInVPC(st *enrich.State, sg string) bool {
	parents := graph.ListOfParents(st.Graph, sg, true)
	protects := slices.ContainsFunc(st.Graph.Get(sg).Slice(), func(n string) bool {
		t := graph.TypeOf(n)
		return !strings.HasPrefix(t, "aws_security_group_rule") && !strings.HasPrefix(t, "aws_vpc_security_group_")
	})
	return protects && len(parents) > 0 &&
		!slices.ContainsFunc(parents, func(p string) bool { return graph.TypeOf(p) != "aws_vpc" })
}

// handleSG is aws_handle_sg: security groups become boxes in the subnets of what
// they protect, leave the VPC level, and go if they protect nothing or are in
// nothing.
//
// Upstream quirk (KW-133): "in nothing" is judged after links from the VPC were removed,
// so a group in no subnet disappears, and what it protects is then in no box.
func handleSG(st *enrich.State, env enrich.Env) {
	if st.Corrects(enrich.KW05) {
		unnumberBalancers(st)
	}
	handleIndirectSGRules(st, env)
	handleSGRelationships(st, env)
	groups := keysContaining(st, securityGroup)
	for _, sg := range groups {
		for _, link := range sorted(st.Graph.Get(sg).Slice()) {
			parents := sorted(parentsOf(st, link))
			for _, parent := range parents {
				if hasType(parent, "aws_subnet") && !st.Graph.Get(parent).Contains(sg) &&
					!slices.Contains(parents, sg+"~1") {
					st.Graph.Get(parent).Append(sg)
					st.RemoveLink(parent, link)
				}
			}
		}
	}
	for _, sg := range groups {
		if st.Corrects(enrich.KW133) && onlyInVPC(st, sg) {
			st.MarkCorrected(enrich.KW133)
			continue
		}
		for _, parent := range sorted(parentsOf(st, sg)) {
			if hasType(parent, "aws_vpc") {
				st.RemoveLink(parent, sg)
			}
		}
	}
	for _, sg := range sorted(groups) {
		if st.Graph.Has(sg) && st.Graph.Get(sg).Len() == 0 {
			st.DeleteNode(sg, true, false)
		}
		if st.Graph.Has(sg) && len(graph.ListOfParents(st.Graph, sg, true)) == 0 {
			st.DeleteNode(sg, true, false)
		}
	}
}

// moveGroupsToSubnets finishes the correction of KW-133: a security group that
// was left in its VPC, and whose members this step has put in subnets, belongs
// there too. If they are in one subnet the group goes there with them. If they
// are in several, or some in none, the group goes, as one box cannot be in two
// places, and they stay where they are.
func moveGroupsToSubnets(st *enrich.State) {
	for _, sg := range keysContaining(st, securityGroup) {
		if !onlyInVPC(st, sg) {
			continue
		}
		members := st.Graph.Get(sg).Slice()
		var homes []string
		inside := 0
		for subnet, links := range st.Graph.All() {
			if graph.TypeOf(subnet) != "aws_subnet" {
				continue
			}
			held := 0
			for _, m := range members {
				if links.Contains(m) {
					held++
				}
			}
			if held > 0 {
				homes = append(homes, subnet)
				inside += held
			}
		}
		switch {
		case len(homes) == 0:
		case len(homes) == 1 && inside == len(members):
			for _, m := range members {
				st.RemoveLink(homes[0], m)
			}
			for _, parent := range graph.ListOfParents(st.Graph, sg, true) {
				st.RemoveLink(parent, sg)
			}
			st.Graph.Get(homes[0]).AppendNew(sg)
		default:
			st.DeleteNode(sg, true, false)
		}
	}
}
