package shaping

import (
	"slices"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
)

// mainTypes returns the types of a family that are resources of their own,
// where that is not the type of the family's name.
func mainTypes(family string) []string {
	switch family {
	case "aws_route53_record.route_53":
		return []string{"aws_route53_zone"}
	case "aws_api_gateway_integration.gateway":
		return []string{"aws_api_gateway_rest_api"}
	case "aws_ecs_service.ecs":
		return []string{"aws_ecs_service", "aws_ecs_cluster"}
	}
	return []string{graph.TypeOf(family)}
}

// consolidateParts is the correction of KW-05: each main resource of a family,
// such as a load balancer, stays a node of its own and takes in its own parts,
// such as its listeners and target groups. A part belongs to the one main
// resource that links lead to within the family, or of several to the one in its
// own module. If there is no such one, it stays a node too.
//
// The main resource keeps its own attributes, which corrects KW-95.
func consolidateParts(st *enrich.State, env enrich.Env) {
	families := &graph.Map[*graph.Names]{}
	for node := range st.Graph.All() {
		if family, ok := handlers.Family(env, node); ok {
			families.SetDefault(family, graph.NewNames()).Append(node)
		}
	}
	for family, members := range families.All() {
		main := mainTypes(family)
		isMain := func(node string) bool { return slices.Contains(main, graph.TypeOf(node)) }
		owner := map[string]string{}
		for _, part := range members.Slice() {
			if isMain(part) {
				continue
			}
			owners := mainNear(st.Graph, part, members, isMain)
			if len(owners) > 1 {
				// A keyword can link to resources of other modules as well.
				owners = slices.DeleteFunc(owners, func(o string) bool {
					return graph.ModuleAddress(o) != graph.ModuleAddress(part)
				})
			}
			if len(owners) == 1 {
				owner[part] = owners[0]
			}
		}
		if members.Len() > 1 || members.At(0) != family {
			st.MarkCorrected(enrich.KW05)
		}
		for _, part := range members.Slice() {
			if to := owner[part]; to != "" {
				mergePart(st, part, to)
			}
		}
	}
}

// mainNear returns the main resources that links lead to from a part, in either
// direction, over other parts of the family only: those at the least distance.
func mainNear(g *graph.Graph, part string, members *graph.Names, isMain func(string) bool) []string {
	seen := map[string]bool{part: true}
	for front := []string{part}; len(front) > 0; {
		var next, found []string
		for _, m := range members.All() {
			if seen[m] || !slices.ContainsFunc(front, func(f string) bool {
				return g.Get(f).Contains(m) || g.Get(m).Contains(f)
			}) {
				continue
			}
			next = append(next, m)
			if isMain(m) {
				found = append(found, m)
			}
		}
		if len(found) > 0 {
			return found
		}
		for _, n := range next {
			seen[n] = true
		}
		front = next
	}
	return nil
}

// mergePart moves the links of a part, and those to it, to its owner.
func mergePart(st *enrich.State, part, owner string) {
	recordMerge(st, part, owner)
	into := st.Graph.Get(owner)
	for _, link := range st.Graph.Get(part).Slice() {
		if link != owner {
			into.AppendNew(link)
		}
	}
	for node, links := range st.Graph.All() {
		if node == part || !links.Remove(part) || node == owner {
			continue
		}
		links.AppendNew(owner)
	}
	st.DeleteNode(part, false, false)
}
