package shaping

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// Simplify is simplify_graphdict, the --simplified transformation. It runs on
// the finished graph, after all steps and [enrich.Finish]:
//
//   - networks and other types that an overview can do without are removed, and
//     links through them joined, where one thing works through another; see the
//     package documentation;
//   - numbered and counted instances become one node;
//   - compute is linked to the NAT gateways that the routes of its subnet lead
//     to, or if they are not known, to those it was in one network with; and to
//     the internet gateway if its subnet is public;
//   - IAM roles and policies, and shared services of one type, become one icon
//     with a count, which is a label in the annotations.
//
// It returns an error if the annotations have no room for labels, where Python
// raises an AttributeError.
func Simplify(st *enrich.State, env enrich.Env) error {
	t := &env.Rules.Tables
	if len(t.SimplifiedRemoveNodes) == 0 {
		return nil
	}
	s := simplifier{
		st: st, env: env, g: st.Graph,
		removed:  typeSet(t.SimplifiedRemoveNodes),
		boxes:    typeSet(t.GroupNodes),
		gateways: typeSet(t.SimplifiedGatewayTypes),
		compute:  typeSet(t.SimplifiedComputeTypes),
		outside:  typeSet(t.OuterNodes),
	}
	summaries := s.countSummaries()
	links := s.summaryLinks(summaries)
	links = append(links, s.internetGatewayLinks()...)
	public, whyPublic := s.publicExits(links)
	links = append(links, public...)
	var exits []link
	var why map[enrich.Link]string
	if st.Corrects(enrich.KW09) || st.Corrects(enrich.KW214) {
		exits, why = s.networkExits()
	}
	s.bridge()
	s.mergeInstances()
	if why != nil {
		links = append(links, exits...)
	} else {
		s.linkGateways()
	}
	if maps.Copy(whyPublic, why); len(whyPublic) > 0 || why != nil {
		st.SetLinkReasons(whyPublic)
	}
	if err := s.collapseSharedServices(); err != nil {
		return err
	}
	if err := s.addSummaries(summaries); err != nil {
		return err
	}
	for _, l := range links {
		from, to := s.base(l.from), s.base(l.to)
		if s.g.Has(from) && s.g.Has(to) {
			s.g.Get(from).AppendNew(to)
		}
	}
	return nil
}

type simplifier struct {
	st  *enrich.State
	env enrich.Env
	g   *graph.Graph

	removed, boxes, gateways, compute, outside types
}

// base is the name of the node that the instances of a resource become.
//
// Upstream quirk (KW-102): count indexes of modules go too, so the same resource in all
// instances of a module becomes one, under an address that does not exist.
func (s *simplifier) base(node string) string {
	faithful := graph.RemoveNumberedSuffix(node)
	if !s.st.Corrects(enrich.KW102) {
		return faithful
	}
	a, err := graph.ParseAddress(node)
	if err != nil {
		return faithful
	}
	a.Copy = 0
	if a.Key.Kind == graph.IntKey {
		a.Key = graph.InstanceKey{}
	}
	if exact := a.String(); exact != faithful {
		s.st.MarkCorrected(enrich.KW102)
		return exact
	}
	return faithful
}

// types is a set of resource types.
type types map[string]bool

func typeSet(names []string) types {
	set := types{}
	for _, n := range names {
		set[n] = true
	}
	return set
}

// has reports whether a node is of one of the types.
func (t types) has(node string) bool { return t[graph.TypeOf(node)] }

type link struct{ from, to string }

// counted is a summary and the number of resources it stands for.
type counted struct {
	*model.SimplifiedSummary
	count int
}

// node is _summary_node.
func (c counted) node() string { return c.Types[0] + ".summary" }

// countSummaries is _count_summaries: the summaries that stand for anything.
// Resources that are only linked to count too, instances of one resource once.
func (s *simplifier) countSummaries() []counted {
	var found []counted
	summaries := s.env.Rules.Tables.SimplifiedSummary
	for i := range summaries {
		kinds := typeSet(summaries[i].Types)
		resources := map[string]bool{}
		note := func(node string) {
			if kinds.has(node) {
				resources[s.base(node)] = true
			}
		}
		for node, links := range s.g.All() {
			note(node)
			for _, l := range links.All() {
				note(l)
			}
		}
		if len(resources) > 0 {
			found = append(found, counted{&summaries[i], len(resources)})
		}
	}
	return found
}

// summaryLinks is _summary_links: the links that the counted icons keep. Two
// icons are linked in the order of the table, whatever the direction was, and
// one with LinkUsers points at each kept resource linked with its members.
//
// Upstream quirk (KW-03): so roles point at what uses them here as well. With the
// correction, a link has the direction that it has in the graph.
func (s *simplifier) summaryLinks(summaries []counted) []link {
	owner := map[string]int{} // node to its summary; the last one wins
	for i, c := range summaries {
		kinds := typeSet(c.Types)
		for node := range s.g.All() {
			if kinds.has(node) {
				owner[node] = i
			}
		}
	}
	if !s.st.Corrects(enrich.KW03) {
		return s.summaryLinksOf(owner, summaries)
	}
	var links []link
	add := func(from, to string) {
		if l := (link{from, to}); from != to && !slices.Contains(links, l) {
			links = append(links, l)
		}
	}
	faithful := s.summaryLinksOf(owner, summaries)
	for source, targets := range s.g.All() {
		for _, target := range targets.All() {
			from, to := source, target
			a, isA := owner[source]
			b, isB := owner[target]
			kept := func(node string) bool { return !s.isRemovedNode(node) && !s.boxes.has(node) }
			switch {
			case isA && isB:
				from, to = summaries[a].node(), summaries[b].node()
			case isA && summaries[a].LinkUsers && kept(target):
				from = summaries[a].node()
			case isB && summaries[b].LinkUsers && kept(source):
				to = summaries[b].node()
			default:
				continue
			}
			add(from, to)
		}
	}
	if slices.ContainsFunc(links, func(l link) bool { return !slices.Contains(faithful, l) }) {
		s.st.MarkCorrected(enrich.KW03)
	}
	return links
}

// summaryLinksOf is the rest of summaryLinks as the reference has it.
func (s *simplifier) summaryLinksOf(owner map[string]int, summaries []counted) []link {
	var links []link
	add := func(from, to string) {
		if l := (link{from, to}); from != to && !slices.Contains(links, l) {
			links = append(links, l)
		}
	}
	for source, targets := range s.g.All() {
		for _, target := range targets.All() {
			for _, l := range []link{{source, target}, {target, source}} {
				a, ok := owner[l.from]
				if !ok {
					continue
				}
				if b, ok := owner[l.to]; ok {
					add(summaries[min(a, b)].node(), summaries[max(a, b)].node())
				} else if summaries[a].LinkUsers && !s.isRemovedNode(l.to) && !s.boxes.has(l.to) {
					add(summaries[a].node(), l.to)
				}
			}
		}
	}
	return links
}

// isRemovedNode reports whether a node of the graph will be removed. Something
// that is only linked to is not a node.
func (s *simplifier) isRemovedNode(name string) bool { return s.g.Has(name) && s.removed.has(name) }

// internetGatewayLinks is _internet_gateway_links: links from compute to the
// internet gateway of its network, if that has no NAT gateway.
//
// Upstream quirk (KW-102): anything that lists an internet gateway counts as a network,
// a route table for example.
func (s *simplifier) internetGatewayLinks() []link {
	internet := typeSet(s.env.Rules.Tables.SimplifiedInternetGatewayTypes)
	var links []link
	for network, children := range s.g.All() {
		if s.st.Corrects(enrich.KW102) && !s.boxes.has(network) {
			if slices.ContainsFunc(children.Slice(), internet.has) {
				s.st.MarkCorrected(enrich.KW102)
			}
			continue
		}
		var gateways []string
		for _, c := range children.All() {
			if internet.has(c) {
				gateways = append(gateways, c)
			}
		}
		if len(gateways) == 0 {
			continue
		}
		nodes := s.inside(children)
		if slices.ContainsFunc(nodes, s.gateways.has) {
			continue
		}
		for _, node := range nodes {
			if s.compute.has(node) && !s.boxes.has(node) {
				for _, gateway := range gateways {
					links = append(links, link{node, gateway})
				}
			}
		}
	}
	return links
}

// publicExits is the correction of KW-215: links from compute to the internet
// gateway that the route table of its subnet leads to, besides those that there
// are. A machine with a subnet that leads to a NAT gateway, or of which that is not
// known, gets none. why has the reasons, by the names that the nodes get.
//
// Upstream quirk (KW-215): only a network without a NAT gateway has such links, so
// one for the private subnets takes away the arrow of a public machine.
func (s *simplifier) publicExits(present []link) (links []link, why map[enrich.Link]string) {
	why = map[enrich.Link]string{}
	if !s.st.Corrects(enrich.KW215) {
		return nil, why
	}
	drawn := map[string][]string{} // the copies of a gateway
	internet := typeSet(s.env.Rules.Tables.SimplifiedInternetGatewayTypes)
	for node := range s.g.All() {
		if internet.has(node) {
			name := enrich.SameInstance(node)
			drawn[name] = append(drawn[name], node)
		}
	}
	there := map[enrich.Link]bool{}
	for _, l := range present {
		there[enrich.Link{From: s.base(l.from), To: s.base(l.to)}] = true
	}
	exits, private := map[string][]exit{}, map[string]bool{}
	for subnet, children := range s.g.All() {
		if graph.TypeOf(subnet) != "aws_subnet" {
			continue
		}
		routes, known := s.st.RoutesOfSubnet(subnet)
		for _, node := range s.inside(children) {
			if !s.compute.has(node) || s.boxes.has(node) {
				continue
			}
			if !known || len(routes.Gateways) > 0 {
				private[node] = true
				continue
			}
			for _, to := range routes.Internet {
				for _, gateway := range drawn[enrich.SameInstance(to.Gateway)] {
					exits[node] = append(exits[node], exit{gateway, routeReason(subnet, routes, to)})
				}
			}
		}
	}
	for _, node := range slices.Sorted(maps.Keys(exits)) {
		for _, e := range exits[node] {
			l := enrich.Link{From: s.base(node), To: s.base(e.gateway)}
			if private[node] || there[l] {
				continue
			}
			there[l] = true
			links, why[l] = append(links, link{node, e.gateway}), e.reason
			s.st.MarkCorrected(enrich.KW215)
		}
	}
	return links, why
}

// inside returns what is among the content of a box or in a box in it, sorted.
func (s *simplifier) inside(children *graph.Names) []string {
	found := map[string]bool{}
	for queue := children.Slice(); len(queue) > 0; {
		node := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if found[node] {
			continue
		}
		found[node] = true
		if s.boxes.has(node) {
			queue = append(queue, s.g.Get(node).Slice()...)
		}
	}
	return slices.Sorted(maps.Keys(found))
}

// networkExits is the corrections of KW-09 and KW-214: links from compute to the
// NAT gateways of its own network, or that the routes of its subnet lead to. They
// have to be found while there are networks. why has the reasons, by the names
// that the nodes get.
//
// Upstream quirk (KW-214): a machine is linked to a gateway that the route table
// of its subnet does not lead to, such as one in a public subnet. With the
// correction the routes decide, if they are known.
func (s *simplifier) networkExits() (links []link, why map[enrich.Link]string) {
	why = map[enrich.Link]string{}
	add := func(node, gateway, reason string) {
		links = append(links, link{node, gateway})
		l := enrich.Link{From: s.base(node), To: s.base(gateway)}
		if why[l] == "" {
			why[l] = reason
		}
	}
	routed := s.routedExits()
	all := map[link]bool{} // what there would be without the routes
	near := func(node, gateway, reason string) {
		all[link{s.base(node), s.base(gateway)}] = true
		if _, known := routed[node]; !known {
			add(node, gateway, reason)
		}
	}
	for box, children := range s.g.All() {
		if !s.st.Corrects(enrich.KW09) {
			break
		}
		if !slices.Contains([]string{"aws_vpc", "azurerm_virtual_network", "google_compute_network"}, graph.TypeOf(box)) {
			continue
		}
		nodes := s.inside(children)
		for _, node := range nodes {
			if !s.compute.has(node) || s.boxes.has(node) {
				continue
			}
			for _, gateway := range nodes {
				if s.gateways.has(gateway) {
					near(node, gateway, "both are in "+box+"; which routes its subnet has is not known")
				}
			}
		}
	}
	if !s.st.Corrects(enrich.KW09) {
		gateways := slices.DeleteFunc(s.g.Keys(), func(n string) bool { return !s.gateways.has(n) })
		for node := range s.g.All() {
			if !s.compute.has(node) {
				continue
			}
			for _, gateway := range gateways {
				near(node, gateway, "TerraVision links compute to every NAT gateway")
			}
		}
	}
	for _, node := range slices.Sorted(maps.Keys(routed)) {
		for _, e := range routed[node] {
			add(node, e.gateway, e.reason)
		}
	}
	slices.SortStableFunc(links, func(a, b link) int { return cmp.Or(cmp.Compare(a.from, b.from), cmp.Compare(a.to, b.to)) })
	pairs := map[link]bool{}
	for _, l := range links {
		pairs[link{s.base(l.from), s.base(l.to)}] = true
	}
	if !maps.Equal(pairs, all) {
		s.st.MarkCorrected(enrich.KW214)
	}
	if s.st.Corrects(enrich.KW09) {
		compute, gateways := map[string]bool{}, map[string]bool{}
		for node := range s.g.All() {
			if s.compute.has(node) {
				compute[s.base(node)] = true
			}
			if s.gateways.has(node) {
				gateways[s.base(node)] = true
			}
		}
		if len(all) < len(compute)*len(gateways) {
			s.st.MarkCorrected(enrich.KW09)
		}
	}
	return links, why
}

// exit is a gateway that a route leads to.
type exit struct{ gateway, reason string }

// routedExits returns the NAT gateways that compute uses by the routes of its
// subnets, for each node for which all of these are known. A node without any
// uses none.
func (s *simplifier) routedExits() map[string][]exit {
	routed := map[string][]exit{}
	if !s.st.Corrects(enrich.KW214) {
		return routed
	}
	drawn := map[string][]string{} // the copies of a gateway
	for node := range s.g.All() {
		if s.gateways.has(node) {
			name := enrich.SameInstance(node)
			drawn[name] = append(drawn[name], node)
		}
	}
	unclear := map[string]bool{}
	for subnet, children := range s.g.All() {
		if graph.TypeOf(subnet) != "aws_subnet" {
			continue
		}
		routes, known := s.st.RoutesOfSubnet(subnet)
		for _, node := range s.inside(children) {
			if !s.compute.has(node) || s.boxes.has(node) {
				continue
			}
			if !known {
				unclear[node] = true
				continue
			}
			exits := routed[node]
			for _, to := range routes.Gateways {
				for _, gateway := range drawn[enrich.SameInstance(to.Gateway)] {
					exits = append(exits, exit{gateway, routeReason(subnet, routes, to)})
				}
			}
			routed[node] = exits // also if there are none
		}
	}
	maps.DeleteFunc(routed, func(node string, _ []exit) bool { return unclear[node] })
	return routed
}

// routeReason says which route leads from a subnet to a gateway.
func routeReason(subnet string, routes enrich.SubnetRoutes, to enrich.NATRoute) string {
	table := routes.Table
	if table == "" {
		table = "the main route table of its network"
	}
	by := "the main one of its network"
	if routes.Association != "" {
		by = "by " + routes.Association
	}
	if routes.Table != "" {
		table += " (" + by + ")"
	}
	route := "a route block in it"
	if to.Route != "" {
		route = to.Route
	}
	return fmt.Sprintf("it is in %s, whose route table is %s, and %s leads to %s", subnet, table, route, to.Gateway)
}

// bridge takes out the nodes of the removed types. A link to one becomes links
// to what that one leads to; but a box takes over only the content of a removed
// box, not where a removed leaf points. Boxes that this empties go too.
//
// Upstream quirk (KW-102): a box that is empty because the only box in it was dropped
// for being empty stays. And what points at a network, as a private DNS zone does,
// then points at everything in it.
//
// Upstream quirk (KW-213): a link goes through every removed node, a route table too,
// so an endpoint that is entered in one points at the NAT gateway in another of
// its routes. With the correction, a link goes only through what [passes].
func (s *simplifier) bridge() {
	var holders map[string][]string
	if s.st.Corrects(enrich.KW213) {
		holders = s.addressHolders()
	}
	hadMembers := map[string]bool{}
	for node, links := range s.g.All() {
		hadMembers[node] = links.Len() > 0
	}
	for node, links := range s.g.All() {
		if s.removed.has(node) {
			continue
		}
		bridged := graph.NewNames()
		for _, l := range links.All() {
			switch {
			case !s.removed.has(l):
				bridged.AppendNew(l)
			case !s.boxes.has(node) || s.boxes.has(l):
				found := s.successors(node, l, !s.boxes.has(node), map[string]bool{})
				if s.st.Corrects(enrich.KW213) && s.outside.has(node) {
					if exact := s.fromOutside(l, found, holders); !slices.Equal(exact, found) {
						s.st.MarkCorrected(enrich.KW213)
						found = exact
					}
				}
				bridged.AppendNew(found...)
			}
		}
		s.g.Set(node, bridged)
	}
	for _, node := range s.g.Keys() {
		if s.removed.has(node) {
			s.g.Delete(node)
		}
	}
	for round := 1; ; round++ {
		var empty []string
		for node, links := range s.g.All() {
			if links.Len() == 0 && s.boxes.has(node) && hadMembers[node] {
				empty = append(empty, node)
			}
		}
		for _, node := range empty {
			s.st.DeleteNode(node, true, false)
		}
		if len(empty) == 0 || !s.st.Corrects(enrich.KW102) {
			return
		}
		if round > 1 {
			s.st.MarkCorrected(enrich.KW102)
		}
	}
}

// successors is _resolve_successors: the kept nodes that a removed node leads
// to through other removed ones. arrow is set if a link that is not of a box led
// to it; such a one does not go on into a network. from is what led to it.
func (s *simplifier) successors(from, node string, arrow bool, visited map[string]bool) []string {
	if visited[node] {
		return nil
	}
	visited[node] = true
	if arrow && s.st.Corrects(enrich.KW102) && isNetwork(node) {
		if s.g.Get(node).Len() > 0 {
			s.st.MarkCorrected(enrich.KW102)
		}
		return nil
	}
	if s.st.Corrects(enrich.KW213) && s.stops(from, node, arrow) {
		if s.g.Get(node).Len() > 0 {
			s.st.MarkCorrected(enrich.KW213)
		}
		delete(visited, node) // it may be open on another way
		return nil
	}
	arrow = arrow || !s.boxes.has(node)
	var found []string
	for _, next := range s.g.Get(node).All() {
		if s.removed.has(next) {
			found = append(found, s.successors(node, next, arrow, visited)...)
		} else {
			found = append(found, next)
		}
	}
	return found
}

// stops reports whether the correction of KW-213 ends a way at a removed node.
// An arrow goes through what [passes]. What is in a box is in the box around
// it, but what a resource in the box points at is not. Networks are the matter
// of KW-102.
func (s *simplifier) stops(from, node string, arrow bool) bool {
	if arrow {
		return !isNetwork(node) && !passes(from, node)
	}
	return !s.boxes.has(node)
}

// isNetwork reports whether a node is a network or a part of one.
func isNetwork(node string) bool {
	return slices.Contains([]string{
		"aws_vpc", "aws_subnet", "aws_az", "tv_aws_az", "azurerm_virtual_network", "azurerm_subnet",
		"google_compute_network", "google_compute_subnetwork",
	}, graph.TypeOf(node))
}

// mergeInstances makes one node of the numbered copies and count instances of a
// resource, with the links of all. Instances with a for_each key stay apart.
func (s *simplifier) mergeInstances() {
	instances := graph.NewGraph()
	for node := range s.g.All() {
		instances.SetDefault(s.base(node), graph.NewNames()).Append(node)
	}
	for base, nodes := range instances.All() {
		if nodes.Len() == 1 && nodes.At(0) == base {
			continue
		}
		merged := graph.NewNames()
		for _, node := range nodes.All() {
			for _, l := range s.g.Get(node).All() {
				merged.AppendNew(s.base(l))
			}
			if node != base {
				s.g.Delete(node)
			}
		}
		s.g.Set(base, merged)
	}
	for node, links := range s.g.All() {
		plain := graph.NewNames()
		for _, l := range links.All() {
			if to := s.base(l); to != node {
				plain.AppendNew(to)
			}
		}
		s.g.Set(node, plain)
	}
}

// linkGateways links compute to NAT gateways, which removing the network took
// apart.
//
// Upstream quirk (KW-09): every compute node is linked to every NAT gateway, whatever
// networks they are in (KW-09).
func (s *simplifier) linkGateways() {
	var gateways []string
	for node := range s.g.All() {
		if s.gateways.has(node) {
			gateways = append(gateways, node)
		}
	}
	for node, links := range s.g.All() {
		if s.compute.has(node) {
			links.AppendNew(gateways...)
		}
	}
}

// collapseSharedServices takes out of the shared services box what bridging
// brought in, and makes one counted icon of several services of a type.
//
// Upstream quirk (KW-102): the box is looked up as "<provider>_group.shared_services",
// which only AWS has; Azure's is called azurerm_group, GCP's
// tv_gcp_logical_group.
func (s *simplifier) collapseSharedServices() error {
	box := s.env.Rules.Name + "_group.shared_services"
	if types := s.env.Rules.Tables.LogicalGroupNodes; len(types) > 0 && s.st.Corrects(enrich.KW102) {
		if exact := types[0] + ".shared_services"; exact != box && s.g.Has(exact) {
			box = exact
			s.st.MarkCorrected(enrich.KW102)
		}
	}
	links, ok := s.g.Lookup(box)
	if !ok {
		return nil
	}
	shared := typeSet(s.env.Rules.Tables.SharedServices)
	links.Replace(slices.DeleteFunc(links.Slice(), func(l string) bool {
		return s.removed.has(l) || !shared.has(l)
	}))

	// _collapse_box_by_type
	byType := graph.NewGraph()
	for _, member := range links.Slice() {
		byType.SetDefault(graph.TypeOf(member), graph.NewNames()).Append(member)
	}
	for kind, members := range byType.All() {
		distinct := map[string]bool{}
		for _, m := range members.All() {
			distinct[s.base(m)] = true
		}
		if len(distinct) < 2 {
			continue
		}
		if err := s.collapse(kind+".summary", members); err != nil {
			return err
		}
		label := s.withCount(typeLabel(kind, s.env), len(distinct))
		if err := s.setLabel(kind+".summary", label); err != nil {
			return err
		}
	}
	return nil
}

// collapse replaces members by one node, with their links and the links to
// them.
func (s *simplifier) collapse(node string, members *graph.Names) error {
	if members.Contains(node) {
		// Python raises a KeyError, or loses the node.
		return fmt.Errorf("cannot summarise %s: a resource has that name", node)
	}
	links := graph.NewNames()
	s.g.Set(node, links)
	for _, m := range members.All() {
		out, _ := s.g.Pop(m)
		links.AppendNew(out.Slice()...)
	}
	for source, targets := range s.g.All() {
		if !slices.ContainsFunc(targets.Slice(), members.Contains) {
			continue
		}
		kept := slices.DeleteFunc(targets.Slice(), members.Contains)
		if !slices.Contains(kept, node) && source != node {
			kept = append(kept, node)
		}
		s.g.SetLinks(source, kept...)
	}
	return nil
}

// addSummaries is _add_summaries: it draws each summary as a node in its box.
func (s *simplifier) addSummaries(summaries []counted) error {
	for _, c := range summaries {
		node := c.node()
		s.g.SetLinks(node)
		if err := s.setLabel(node, s.withCount(c.Label, c.count)); err != nil {
			return err
		}
		if c.Box != "" {
			s.g.SetDefault(c.Box, graph.NewNames()).AppendNew(node)
			s.st.Meta.SetDefault(c.Box, &graph.Dict{})
		}
	}
	return nil
}

// withCount puts a count after a label. With the correction of KW-103 the last
// line is still no wider than a card: the count goes on a second line, or the
// text before it gives way.
func (s *simplifier) withCount(label string, count int) string {
	times := fmt.Sprintf("×%d", count)
	faithful := label + " " + times
	width := cardChars(s.env.Rules.Name)
	lines := strings.Split(label, "\n")
	last := []rune(lines[len(lines)-1])
	room := width - 1 - utf8.RuneCountInString(times)
	if len(last) <= room || !s.st.Corrects(enrich.KW103) {
		return faithful
	}
	s.st.MarkCorrected(enrich.KW103)
	if len(lines) == 1 {
		return label + "\n" + times
	}
	lines[len(lines)-1] = strings.TrimRight(string(last[:room-3]), " .") + "... " + times
	return strings.Join(lines, "\n")
}

// setLabel is _set_label: it labels a node the way a user would, in the
// "update" section of the annotations. A label the user gave it is lost.
func (s *simplifier) setLabel(node, label string) error {
	if s.st.Annotations == nil {
		s.st.Annotations = &graph.Dict{}
	}
	if s.st.Meta == nil {
		s.st.Meta = &graph.Dict{}
	}
	updates, ok := s.st.Annotations.SetDefault("update", &graph.Dict{}).(*graph.Dict)
	if !ok {
		return fmt.Errorf("label %s: annotations: update is not a mapping", node)
	}
	attributes, ok := updates.SetDefault(node, &graph.Dict{}).(*graph.Dict)
	if !ok {
		return fmt.Errorf("label %s: annotations: update of it is not a mapping", node)
	}
	attributes.Set("label", graph.Str(label))
	s.st.Meta.SetDefault(node, &graph.Dict{})
	return nil
}
