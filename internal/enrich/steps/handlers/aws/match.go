package awshandlers

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// matchResources is step 16 for AWS.
func matchResources(st *enrich.State, env enrich.Env) {
	st.Graph = matchSGToSubnets(st.Graph)
	spreadCopiesOverKeyedSubnets(st)
	st.Graph = linkEC2ToIAMRoles(st.Graph)
	placeResourcesInSubnets(st, env)
	placeGatewayEndpoints(st, env)
	placeDatabases(st, env)
	placeRegionalNATGateways(st, env)
	if st.Corrects(enrich.KW125) && st.Corrects(enrich.KW05) {
		linkBalancersToTargets(st, env)
	} else {
		linkLBToECSServices(st, env)
	}
	if st.Corrects(enrich.KW203) {
		bridgeEventSources(st, env)
	}
	dedupePlaceholderNodes(st, env)
	removeConsolidatedSubnetRefs(st)
	if st.Corrects(enrich.KW133) {
		moveGroupsToSubnets(st)
	}
	fillEmptyGroupsWithSpace(st.Graph)
}

// The patterns of match_sg_to_subnets and _spread_copies_over_keyed_subnets. A
// $ in Python also matches before a final newline, which re.sub keeps.
var (
	indexedCopy = regexp.MustCompile(`\[\p{Nd}+\]~\p{Nd}+(\n?)\z`)
	anyCopy     = regexp.MustCompile(`~\p{Nd}+(\n?)\z`)
	keyedSubnet = regexp.MustCompile(`\A(.*aws_subnet\.[^.\[]+)\["[^"]*"\]~(\p{Nd}+)\n?\z`)
	copyOfBase  = regexp.MustCompile(`\A(.*)~\p{Nd}+\n?\z`)
)

// matchSGToSubnets is match_sg_to_subnets: if one subnet of a count holds copy N
// of a security group, every subnet of it holds the copy with its own number, if
// there is one. The result is a new graph with the same lists.
func matchSGToSubnets(g *graph.Graph) *graph.Graph {
	type group struct{ subnets, bases []string }
	result := g.CloneShallow()
	groups := map[string]*group{}
	var names []string
	for _, node := range sorted(g.Keys()) {
		if !strings.Contains(strings.ToLower(node), "aws_subnet") {
			continue
		}
		name := indexedCopy.ReplaceAllString(node, "$1")
		if groups[name] == nil {
			groups[name] = &group{}
			names = append(names, name)
		}
		groups[name].subnets = append(groups[name].subnets, node)
		for _, link := range g.Get(node).All() {
			if strings.Contains(link, "aws_security_group") {
				groups[name].bases = append(groups[name].bases, anyCopy.ReplaceAllString(link, "$1"))
			}
		}
	}
	for _, name := range sorted(names) {
		bases := slices.Compact(sorted(groups[name].bases))
		for _, subnet := range groups[name].subnets {
			m := copyAtEnd.FindStringSubmatch(subnet)
			if m == nil {
				continue
			}
			for _, base := range bases {
				if sg := base + "~" + m[1]; g.Has(sg) {
					result.Get(subnet).AppendNew(sg)
				}
			}
		}
	}
	return result
}

// spreadCopiesOverKeyedSubnets is _spread_copies_over_keyed_subnets: subnets
// made with for_each all have copy number 1, so the n-th of a set is given copy
// ~n of what it holds, where there is one.
//
// Upstream quirk (KW-20, KW-25): "n-th" is by sorted name, so a resource in only some of the
// subnets can get the copies of the wrong ones (KW-20, KW-25).
func spreadCopiesOverKeyedSubnets(st *enrich.State) {
	g := st.Graph
	sets := &graph.Map[[]string]{}
	for node := range g.All() {
		if m := keyedSubnet.FindStringSubmatch(node); m != nil {
			sets.Set(m[1], append(sets.Get(m[1]), node))
		}
	}
	for _, subnets := range sets.All() {
		numbers := map[string]bool{}
		for _, s := range subnets {
			numbers[s[strings.LastIndex(s, "~")+1:]] = true
		}
		if len(subnets) < 2 || len(numbers) == len(subnets) {
			continue
		}
		st.SortNodes(subnets)
		for i, subnet := range subnets {
			children := graph.NewNames()
			for _, child := range g.Get(subnet).All() {
				if m := copyOfBase.FindStringSubmatch(child); m != nil {
					if c := fmt.Sprintf("%s~%d", m[1], i+1); g.Has(c) {
						child = c
					}
				}
				children.AppendNew(child)
			}
			g.Set(subnet, children)
		}
	}
}

// bridgeEventSources corrects KW-203. The handler of event source mappings only
// knows queues, streams and tables that a mapping points at by itself. A mapping
// that is left has no icon and says nothing: whatever else is at its other end is
// linked to the function, and the mapping goes.
//
// Upstream quirk (KW-203): such a mapping stays, with a log group of its own.
func bridgeEventSources(st *enrich.State, env enrich.Env) {
	const mapping, function = "aws_lambda_event_source_mapping", "aws_lambda_function"
	for _, node := range st.Graph.Keys() {
		if graph.TypeOf(node) != mapping {
			continue
		}
		var functions, sources []string
		for _, end := range slices.Concat(st.Graph.Get(node).Slice(), graph.ListOfParents(st.Graph, node, true)) {
			switch t := graph.TypeOf(end); {
			case slices.Contains(functions, end) || slices.Contains(sources, end):
			case t == function:
				functions = append(functions, end)
			case t == mapping, t == "aws_iam_role", strings.HasPrefix(end, "tv_"),
				slices.Contains(env.Rules.Tables.GroupNodes, t), slices.Contains(env.Rules.Tables.SharedServices, t):
			default:
				sources = append(sources, end)
			}
		}
		if len(functions) == 1 || len(sources) == 1 {
			for _, source := range sources {
				st.Graph.Get(source).AppendNew(functions...)
				for _, f := range functions {
					st.RemoveLink(f, source)
				}
			}
		} else if len(sources) > 0 {
			env.Warnf("match_resources", "%s connects one of several sources with one of several functions, and which cannot be told; it is not drawn", node)
		}
		st.DeleteNode(node, true, true)
		st.MarkCorrected(enrich.KW203)
	}
}

// linkEC2ToIAMRoles is link_ec2_to_iam_roles: a role whose instance profile
// points at an instance points at it too. The result is a new graph with the
// same lists.
func linkEC2ToIAMRoles(g *graph.Graph) *graph.Graph {
	result := g.CloneShallow()
	profileToRole := map[string]string{}
	nodes := sorted(g.Keys())
	for _, node := range nodes {
		if !strings.Contains(node, "aws_iam_role") {
			continue
		}
		for _, link := range g.Get(node).All() {
			if strings.Contains(link, "aws_iam_instance_profile") {
				profileToRole[link] = node
			}
		}
	}
	for _, node := range nodes {
		role, ok := profileToRole[node]
		if !ok || !strings.Contains(node, "aws_iam_instance_profile") {
			continue
		}
		for _, link := range g.Get(node).All() {
			if strings.Contains(link, "aws_instance") {
				result.Get(role).AppendNew(link)
			}
		}
	}
	return result
}

// linkLBToECSServices is link_lb_to_ecs_services: it links load balancers to ECS
// services that name one of their target groups by ARN. Numbered copies are
// paired by the zone of their subnets.
//
// Upstream quirk (KW-125): one such service is enough to link every load balancer with
// the target group, or all if none has it, to every ECS service in the graph.
func linkLBToECSServices(st *enrich.State, env enrich.Env) {
	view := planFirst(st)
	nodes := metadataNodes(st)
	groupByARN := map[string]string{}
	for _, node := range nodes {
		if strings.Contains(graph.NoModuleName(node), "aws_lb_target_group") {
			if arn, ok := view(node, "arn").(graph.Str); ok && strings.HasPrefix(string(arn), "arn:") {
				groupByARN[string(arn)] = node
			}
		}
	}
	if len(groupByARN) == 0 {
		return
	}
	for _, node := range nodes {
		if !strings.Contains(graph.NoModuleName(node), "aws_ecs_service") {
			continue
		}
		balancers, _ := view(node, "load_balancer").(*graph.List)
		if balancers == nil {
			continue
		}
		for _, entry := range balancers.Items {
			d, _ := entry.(*graph.Dict)
			arn, _ := d.GetStr("target_group_arn")
			if group := groupByARN[arn]; group != "" {
				linkTargetGroup(st, env, group)
			}
		}
	}
}

// linkBalancersToTargets corrects KW-125: a load balancer is linked to the ECS
// services that name one of its own target groups, and the reference of the
// service to the balancer goes. It takes the correction of KW-05 for that to
// matter: without it there is one node for all balancers and one for all
// services.
func linkBalancersToTargets(st *enrich.State, env enrich.Env) {
	isBalancer := func(node string) bool {
		return slices.Contains(env.Common.Tables.PlacementLoadBalancers, graph.TypeOf(node))
	}
	isService := func(node string) bool {
		return slices.Contains([]string{"aws_ecs_service", "aws_fargate", "aws_ec2ecs"}, graph.TypeOf(node))
	}
	type pair struct{ balancer, service string }
	var pairs []pair
	for node, links := range st.Graph.All() {
		for _, link := range links.All() {
			switch {
			case isBalancer(node) && isService(link):
				pairs = append(pairs, pair{node, link})
			case isService(node) && isBalancer(link):
				pairs = append(pairs, pair{link, node})
			}
		}
	}
	for _, p := range pairs {
		st.RemoveLink(p.service, p.balancer)
		st.RemoveLink(p.balancer, p.service)
	}
	sharesZone := func(p pair) bool { return zoneOf(st, p.balancer) == zoneOf(st, p.service) }
	for _, p := range pairs {
		// Copies are paired by zone if any of the balancer's copies is in the
		// service's.
		others := slices.ContainsFunc(pairs, func(o pair) bool { return o.service == p.service && sharesZone(o) })
		if strings.Contains(p.balancer, "~") && strings.Contains(p.service, "~") && others && !sharesZone(p) {
			continue
		}
		st.Graph.Get(p.balancer).AppendNew(p.service)
		st.MarkCorrected(enrich.KW125)
	}
}

func linkTargetGroup(st *enrich.State, env enrich.Env, group string) {
	var sources, variants, instances []string
	for node, links := range st.Graph.All() {
		if strings.Contains(node, "aws_lb") && links.Contains(group) {
			sources = append(sources, node)
		}
		ecs := strings.Contains(node, "aws_fargate") || strings.Contains(node, "aws_ec2ecs") ||
			strings.Contains(node, "aws_ecs_service")
		if ecs && !strings.Contains(node, "cluster") {
			instances = append(instances, node)
		}
	}
	if len(sources) == 0 {
		for node := range st.Graph.All() {
			if hasAnyType(node, env.Common.Tables.ECSLoadBalancers) {
				sources = append(sources, node)
			}
		}
	}
	for _, s := range sources {
		if hasAnyType(s, env.Common.Tables.ECSLoadBalancerVariants) {
			variants = append(variants, s)
		}
	}
	if len(variants) > 0 {
		sources = variants
	}

	numberedSources, numberedInstances := containing(sources, "~"), containing(instances, "~")
	if len(numberedSources) == 0 || len(numberedInstances) == 0 {
		for _, s := range sources {
			st.Graph.Get(s).AppendNew(instances...)
		}
		return
	}
	instanceIn := map[string]string{}
	for _, instance := range numberedInstances {
		if zone := zoneOf(st, instance); zone != "" && instanceIn[zone] == "" {
			instanceIn[zone] = instance
		}
	}
	for _, s := range numberedSources {
		instance := instanceIn[zoneOf(st, s)]
		if instance == "" {
			continue
		}
		links := st.Graph.Get(s)
		links.AppendNew(instance)
		if !st.Corrects(enrich.KW124) {
			continue
		}
		// A balancer that got its copies only in this step has links to every copy
		// of the service, as step 10 linked the two.
		for _, other := range numberedInstances {
			if other != instance && firstPart(other, "~") == firstPart(instance, "~") && links.Remove(other) {
				st.MarkCorrected(enrich.KW124)
			}
		}
	}
}

// zoneOf returns the zone of the first subnet that holds the node and has one.
func zoneOf(st *enrich.State, node string) string {
	for parent, links := range st.Graph.All() {
		if !links.Contains(node) || !hasType(parent, "aws_subnet.") {
			continue
		}
		zone := merged(st, parent, "availability_zone_id")
		if !graph.Truthy(zone) {
			zone = merged(st, parent, "availability_zone")
		}
		if text, ok := zone.(graph.Str); ok && text != "" {
			return string(text)
		}
	}
	return ""
}

// dedupePlaceholderNodes is _dedupe_placeholder_nodes: an ECR repository without
// links, outside any module, gives way to the others.
//
// Upstream quirk (KW-126): it need not be a placeholder. Of two repositories the user
// declared at the top level, the first is dropped.
func dedupePlaceholderNodes(st *enrich.State, _ enrich.Env) {
	const prefix = "aws_ecr_repository."
	for _, node := range st.Graph.Keys() {
		if !hasType(node, prefix) || strings.Contains(node, "module.") || st.Graph.Get(node).Len() > 0 {
			continue
		}
		if st.Corrects(enrich.KW126) && st.OriginalGraph.Has(firstPart(node, "~")) {
			st.MarkCorrected(enrich.KW126)
			continue // the user's own
		}
		var siblings []string
		for other := range st.Graph.All() {
			if other != node && hasType(other, prefix) {
				siblings = append(siblings, other)
			}
		}
		if len(siblings) == 0 {
			continue
		}
		for user, links := range st.Graph.All() {
			if links.Remove(node) {
				links.AppendNew(ownRepositories(st, user, links, siblings)...)
			}
		}
		st.DeleteNode(node, false, true)
	}
}

// ownRepositories returns the repositories that take the place of the implied one
// for a node: all, or with the correction of KW-06 none if it has a link to one
// already, and else those in its module.
func ownRepositories(st *enrich.State, user string, links *graph.Names, all []string) []string {
	if !st.Corrects(enrich.KW06) || user == "aws_group.shared_services" {
		return all
	}
	var near []string
	if !slices.ContainsFunc(all, links.Contains) {
		for _, r := range all {
			if graph.ModuleAddress(r) == graph.ModuleAddress(user) {
				near = append(near, r)
			}
		}
	}
	if len(near) < len(all) {
		st.MarkCorrected(enrich.KW06)
	}
	return near
}

// removeConsolidatedSubnetRefs is _remove_consolidated_subnet_refs: it removes a
// VPC's links to subnets with neither index nor copy number.
//
// Upstream quirk (KW-127): "VPC" is anything with "aws_vpc" in its name, endpoints
// included, and an ordinary subnet without a count counts as consolidated.
//
// Since no step merges subnets, the correction of KW-127 removes nothing. What
// it keeps is what a VPC holds in a module whose name has "aws_subnet" in it.
func removeConsolidatedSubnetRefs(st *enrich.State) {
	g := st.Graph
	for _, node := range graph.KeysContaining(&g.Map, "aws_vpc") {
		links := graph.NewNames()
		for _, link := range g.Get(node).All() {
			if !strings.Contains(link, "aws_subnet") || strings.ContainsAny(link, "~[") {
				links.Append(link)
			}
		}
		if links.Len() < g.Get(node).Len() && st.Corrects(enrich.KW127) {
			st.MarkCorrected(enrich.KW127)
			continue
		}
		g.Set(node, links)
	}
}

// fillEmptyGroupsWithSpace is _fill_empty_groups_with_space: each VPC and subnet
// without links gets a blank node, so that its box is drawn.
func fillEmptyGroupsWithSpace(g *graph.Graph) {
	counter := 0
	for _, node := range g.Keys() {
		if t := graph.TypeOf(node); t != "aws_subnet" && t != "aws_vpc" || g.Get(node).Len() > 0 {
			continue
		}
		counter++
		blank := fmt.Sprintf("tv_blank.empty~%d", counter)
		g.SetLinks(node, blank)
		if !g.Has(blank) {
			g.SetLinks(blank)
		}
	}
}

// removeRedundantBlanks is _remove_redundant_blanks: it drops blank nodes from
// subnets that hold something else, and those that nothing points at. Nothing
// calls it, upstream either.
func removeRedundantBlanks(g *graph.Graph) {
	isBlank := func(node string) bool { return hasType(node, "tv_blank.") }
	for node, links := range g.All() {
		others := slices.DeleteFunc(links.Slice(), isBlank)
		if hasType(node, "aws_subnet.") && len(others) > 0 {
			g.SetLinks(node, others...)
		}
	}
	referenced := map[string]bool{}
	for _, links := range g.All() {
		for _, link := range links.All() {
			referenced[link] = true
		}
	}
	for _, node := range g.Keys() {
		if isBlank(node) && !referenced[node] {
			g.Delete(node)
		}
	}
}
