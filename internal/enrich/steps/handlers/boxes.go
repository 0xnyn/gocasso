package handlers

import (
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// CreateGroupNode is create_group_node: it adds the children to a box, first
// making the box if there is none. A nil metadata means an empty one.
func CreateGroupNode(st *enrich.State, group string, children []string, metadata *graph.Dict) {
	if !st.Graph.Has(group) {
		st.Graph.SetLinks(group)
		if metadata.Len() == 0 { // "metadata or {}" replaces an empty dict too
			metadata = &graph.Dict{}
		}
		SetMeta(st, group, metadata)
	}
	st.Graph.Get(group).AppendNew(children...)
}

// MoveToParent is move_to_parent: it moves resources from every parent of one
// pattern to the first parent of another.
func MoveToParent(st *enrich.State, resourcePattern, fromParentPattern, toParentPattern string) {
	resources := st.NodesLike(resourcePattern)
	from := st.NodesLike(fromParentPattern)
	to := st.NodesLike(toParentPattern)
	if len(to) == 0 {
		return
	}
	for _, resource := range resources {
		for _, parent := range from {
			if st.RemoveLink(parent, resource) {
				Links(st, to[0]).AppendNew(resource)
			}
		}
	}
}

// MoveIntoGroup is move_into_group: it puts every resource whose type starts
// with one of the patterns into one box and takes it out of all others. With
// detachIncoming it also drops the links into them from outside, except those
// from the reference's own tv_ nodes. With skipHidden it leaves types alone
// that are not drawn. Both are false by default.
func MoveIntoGroup(st *enrich.State, env enrich.Env, patterns []string, group string, detachIncoming, skipHidden bool) {
	var hidden []string
	if skipHidden {
		hidden = st.HiddenTypes()
	}
	var resources []string
	members := map[string]bool{}
	for node := range st.Graph.All() {
		name := graph.NoModuleName(node)
		matches := slices.ContainsFunc(patterns, func(p string) bool { return strings.HasPrefix(name, p) })
		if matches && !slices.Contains(hidden, graph.TypeOf(node)) {
			resources = append(resources, node)
			members[node] = true
		}
	}
	if len(resources) == 0 {
		return
	}
	for parent, children := range st.Graph.All() {
		if parent == group {
			continue
		}
		detach := detachIncoming && !members[parent] && !strings.HasPrefix(graph.NoModuleName(parent), "tv_")
		if !detach && !isBox(env, parent) {
			continue
		}
		for _, resource := range resources {
			children.Remove(resource)
		}
	}
	CreateGroupNode(st, group, resources, nil)
}

// isBox reports whether the node's type is one of the provider's container
// types (_group_node_types).
func isBox(env enrich.Env, node string) bool {
	return slices.Contains(env.Rules.Tables.GroupNodes, graph.TypeOf(node))
}

// DeleteNodes is delete_nodes: it deletes the nodes and, by default, one link to
// each from every node. Links through a deleted node are not bridged.
func DeleteNodes(st *enrich.State, resourcePattern string, removeFromParents bool) {
	for _, resource := range st.NodesLike(resourcePattern) {
		if removeFromParents {
			for _, parent := range st.Parents(resource, enrich.KW10) {
				st.RemoveLink(parent, resource)
			}
		}
		st.DeleteNode(resource, false, true)
	}
}

// MoveToVPCParent is move_to_vpc_parent: it lifts resources from the boxes that
// match container to the boxes above them that match parent. The defaults are
// "aws_subnet", "aws_vpc" and "aws_az".
//
// Upstream quirk (KW-143): a resource whose container has no such box above leaves the
// container all the same.
func MoveToVPCParent(st *enrich.State, resourcePattern, containerPattern, parentPattern, throughPattern string) {
	for _, resource := range st.NodesLike(resourcePattern) {
		for _, container := range st.Parents(resource, enrich.KW10) {
			if !strings.Contains(container, containerPattern) {
				continue
			}
			boxes := BoxesAbove(st, container, parentPattern, throughPattern)
			if len(boxes) == 0 && st.Corrects(enrich.KW143) {
				if st.Graph.Get(container).Contains(resource) {
					st.MarkCorrected(enrich.KW143)
				}
				continue // it stays in the box it has
			}
			if !st.RemoveLink(container, resource) {
				continue
			}
			for _, above := range boxes {
				Links(st, above).AppendNew(resource)
			}
		}
	}
}

// BoxesAbove is _boxes_above: the nodes matching parent that hold the container,
// directly or through one node matching through.
func BoxesAbove(st *enrich.State, container, parentPattern, throughPattern string) []string {
	var found []string
	for _, parent := range st.Parents(container, enrich.KW10) {
		var candidates []string
		switch {
		case strings.Contains(parent, parentPattern):
			candidates = []string{parent}
		case throughPattern != "" && strings.Contains(parent, throughPattern):
			candidates = st.Parents(parent, enrich.KW10)
		}
		for _, c := range candidates {
			if strings.Contains(c, parentPattern) && !slices.Contains(found, c) {
				found = append(found, c)
			}
		}
	}
	return found
}

// RedirectToSecurityGroup is redirect_to_security_group: where a VPC holds a
// matching resource, one of whose links is also in a security group, the VPC
// holds the security group instead.
func RedirectToSecurityGroup(st *enrich.State, resourcePattern string) {
	resources := st.NodesLike(resourcePattern)
	vpcs := st.NodesLike("aws_vpc.")
	for _, resource := range resources {
		for _, link := range st.Graph.Get(resource).All() {
			groups := slices.DeleteFunc(st.Parents(link, enrich.KW10), func(p string) bool {
				return !strings.Contains(p, "aws_security_group")
			})
			if len(groups) == 0 {
				continue
			}
			for _, vpc := range vpcs {
				if st.RemoveLink(vpc, resource) {
					Links(st, vpc).AppendNew(groups...)
				}
			}
		}
	}
}

// GroupSharedServices is group_shared_services: it puts the nodes that match a
// pattern into one box, in sorted order, except those in another box of the same
// type, which a user must have made. With skipContained, nodes in any other box
// stay there too. Below minimum matches there is no box. alwaysInclude, if not
// empty, is added whatever happens. The defaults are "aws_group.shared_services",
// "aws_iam_group.of_services", false and 1.
//
// Upstream quirk (KW-08): alwaysInclude need not be a node, and the AWS default never
// is, so the box has a link to nothing (KW-08).
//
// Upstream quirk (KW-143): members are renamed to the node they are consolidated into,
// unless "cluster" occurs in the name, even if no such node exists.
func GroupSharedServices(st *enrich.State, env enrich.Env, servicePatterns []string, group, alwaysInclude string,
	skipContained bool, minimum int,
) {
	groupType := graph.TypeOf(group)
	grouped := map[string]bool{}
	for node, children := range st.Graph.All() {
		if node != group && (graph.TypeOf(node) == groupType || skipContained && isBox(env, node)) {
			for _, child := range children.All() {
				grouped[child] = true
			}
		}
	}
	var matches []string
	for node := range st.Graph.All() {
		matching := slices.ContainsFunc(servicePatterns, func(p string) bool { return strings.Contains(node, p) })
		if matching && !grouped[node] {
			matches = append(matches, node)
		}
	}
	slices.Sort(matches)
	if alwaysInclude != "" && st.Corrects(enrich.KW08) && !st.Graph.Has(alwaysInclude) {
		alwaysInclude = ""
		st.MarkCorrected(enrich.KW08)
	}
	if alwaysInclude == "" && (len(matches) == 0 || len(matches) < minimum) {
		return
	}
	CreateGroupNode(st, group, matches, nil)

	services := graph.NewNames()
	for _, service := range st.Graph.Get(group).All() {
		if into, ok := ConsolidatedNode(env, service); ok && !strings.Contains(service, "cluster") {
			if into != service && !st.Graph.Has(into) && st.Corrects(enrich.KW143) {
				st.MarkCorrected(enrich.KW143)
			} else {
				service = into
			}
		}
		services.AppendNew(service)
	}
	st.Graph.Set(group, services)
	if alwaysInclude != "" {
		services.AppendNew(alwaysInclude)
	}
}

// inAnyBox is _in_any_box: the nodes that a box lists, and those that point at a
// box, since reverse_relations has not run yet. skip is a node not to count.
//
// Once they have run, a link to a box says nothing of the kind: directed is set
// then (KW-100).
func inAnyBox(st *enrich.State, boxTypes []string, skip string, directed bool) map[string]bool {
	isBox := func(node string) bool { return node != skip && slices.Contains(boxTypes, graph.TypeOf(node)) }
	inside := map[string]bool{}
	for node, links := range st.Graph.All() {
		if isBox(node) {
			for _, link := range links.All() {
				inside[link] = true
			}
		} else if !directed && slices.ContainsFunc(links.Slice(), isBox) {
			inside[node] = true
		}
	}
	return inside
}

// typesWithMany is _types_with_many: the resource types with at least minimum
// drawn nodes outside any box, sorted.
func typesWithMany(st *enrich.State, boxTypes []string, minimum int, directed bool) []string {
	hidden := st.HiddenTypes()
	contained := inAnyBox(st, boxTypes, "", directed)
	counts := map[string]int{}
	var types []string
	for node := range st.Graph.All() {
		t := graph.TypeOf(node)
		if contained[node] || slices.Contains(boxTypes, t) || slices.Contains(hidden, t) || strings.HasPrefix(t, "tv_") {
			continue
		}
		if counts[t]++; counts[t] == minimum {
			types = append(types, t)
		}
	}
	slices.Sort(types)
	return types
}

// AutoGroupByType is auto_group_by_type: it puts the resources of one type that
// are in no box into a box of their own, <groupPrefix>.<type>, if there are at
// least threshold of a listed type, or anyTypeMinimum of any other; 0 means not
// to look at others. It records them in [enrich.State.AutoGrouped]. The defaults
// are 3, 0 and "aws_group".
//
// The step group_repeated_types calls it too.
func AutoGroupByType(st *enrich.State, env enrich.Env, resourceTypes []string, threshold, anyTypeMinimum int, groupPrefix string) {
	autoGroupByType(st, env, resourceTypes, threshold, anyTypeMinimum, groupPrefix, false)
}

// GroupRepeated is [AutoGroupByType] for any type, once arrows have their final
// direction. With the correction of KW-100 only what is in a box counts as that.
func GroupRepeated(st *enrich.State, env enrich.Env, minimum int, groupPrefix string) {
	autoGroupByType(st, env, nil, 3, minimum, groupPrefix, st.Corrects(enrich.KW100))
}

func autoGroupByType(st *enrich.State, env enrich.Env, resourceTypes []string, threshold, anyTypeMinimum int, groupPrefix string, directed bool) {
	type rule struct {
		resourceType string
		minimum      int
	}
	var rules []rule
	for _, t := range resourceTypes {
		rules = append(rules, rule{t, threshold})
	}
	boxTypes := append(slices.Clone(env.Rules.Tables.GroupNodes), groupPrefix)
	if anyTypeMinimum != 0 {
		for _, t := range typesWithMany(st, boxTypes, anyTypeMinimum, directed) {
			if !slices.Contains(resourceTypes, t) {
				rules = append(rules, rule{t, anyTypeMinimum})
			}
		}
	}
	for _, r := range rules {
		group := groupPrefix + "." + r.resourceType
		contained := inAnyBox(st, boxTypes, group, directed)
		var resources []string
		for node := range st.Graph.All() {
			if graph.TypeOf(node) == r.resourceType && !contained[node] {
				resources = append(resources, node)
			}
		}
		if directed && len(resources) >= r.minimum {
			faithful := inAnyBox(st, boxTypes, group, false)
			if slices.ContainsFunc(resources, func(n string) bool { return faithful[n] }) {
				st.MarkCorrected(enrich.KW100)
			}
		}
		if len(resources) < r.minimum {
			continue
		}
		CreateGroupNode(st, group, resources, nil)
		if st.AutoGrouped == nil {
			st.AutoGrouped = graph.NewSet()
		}
		for _, node := range resources {
			st.AutoGrouped.Add(graph.Str(node))
		}
	}
}
