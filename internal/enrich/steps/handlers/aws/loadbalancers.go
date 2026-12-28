package awshandlers

import (
	"slices"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
)

// handleLB is aws_handle_lb: a load balancer's links move to a node of its kind,
// such as aws_alb.elb, that it then points at. Boxes hold that node instead, and
// it and whatever points at it get the highest count among its links.
//
// Upstream quirk (KW-05): all load balancers of one kind share one such node, which has
// the attributes of the first (KW-05).
//
// Upstream quirk (KW-124): types are read from the start of the whole name, so for a node
// in a module the type is "module", which is no box and no shared service.
//
// Upstream quirk (KW-124): the count only goes up from one already set, never from none.
//
// Upstream quirk (KW-124): boxes and callers are updated once per link of the load
// balancer, so for one without links not at all; and since parents are matched
// by prefix, a box can get the node several times.
func handleLB(st *enrich.State, env enrich.Env) {
	tables := &env.Rules.Tables
	for _, lb := range sorted(keysContaining(st, "aws_lb.")) {
		meta := st.NodeMeta(lb)
		if meta == nil {
			continue
		}
		views := &graph.Dict{}
		views.Set("plan", st.OriginalMeta.Get(lb))
		views.Set("hcl", meta)
		kind, ok := handlers.CheckVariant(env, lb, views)
		if !ok {
			kind = "aws_lb"
		}
		renamed := kind + ".elb"
		if st.Corrects(enrich.KW05) {
			a, err := graph.ParseAddress(lb)
			if err != nil {
				handlers.Raise("%v", err)
			}
			a.Type = kind
			if onlyInstance(st, lb) {
				// Without a number it gets a copy in each of its subnets later, as
				// one without a count does.
				a = a.Resource()
				meta.Delete("count")
				homes := subnetsAround(st, lb)
				if n, ok := pyInt(raisedCount(st, lb)); ok && greater(n, graph.Int(homes)) {
					meta.Set("count", n)
				} else if homes > 1 {
					meta.Set("count", graph.Int(homes))
				}
			}
			if renamed = a.String(); renamed != lb {
				st.RenameNode(lb, renamed, true, true)
				if v, ok := st.OriginalMeta.Lookup(lb); ok {
					st.OriginalMeta.Set(renamed, graph.DeepCopy(v))
				}
			}
			continue
		}
		if st.NodeMeta(renamed).Len() == 0 {
			st.Meta.Set(renamed, meta.DeepCopy())
		}
		if st.Graph.Get(renamed).Len() == 0 {
			st.Graph.SetLinks(renamed)
		}

		if st.Corrects(enrich.KW124) {
			moveBalancer(st, env, lb, renamed)
			continue
		}
		for _, link := range sorted(handlers.Links(st, lb).Slice()) {
			if !slices.Contains(tables.SharedServices, firstPart(link, ".")) {
				handlers.Links(st, renamed).Append(link)
				st.RemoveLink(lb, link)
				raiseCount(st, renamed, link)
			}
			for _, parent := range sorted(parentsOf(st, lb)) {
				t := firstPart(parent, ".")
				if slices.Contains(tables.SharedServices, t) {
					continue
				}
				if slices.Contains(tables.GroupNodes, t) {
					if t != "aws_vpc" {
						st.Graph.Get(parent).Append(renamed)
						st.RemoveLink(parent, lb)
					}
				} else if !slices.Contains(tables.EdgeNodes, t) {
					st.RemoveLink(parent, lb)
				}
			}
		}
		if !st.Graph.Has(lb) {
			st.Graph.SetLinks(lb)
		}
		st.Graph.Get(lb).AppendNew(renamed)
	}
}

// moveBalancer corrects KW-124: links and boxes are moved once, whether the load
// balancer has links or not, and types are those of the resources, in modules
// too. A service behind the load balancer is what that points at, although the
// service has the reference. What else points at the load balancer, such as an
// alarm or a function that calls it, keeps its arrow.
func moveBalancer(st *enrich.State, env enrich.Env, lb, renamed string) {
	tables := &env.Rules.Tables
	links := sorted(handlers.Links(st, lb).Slice())
	differs := false
	// Of a link both ways only the reference stays. For what only refers to the
	// load balancer that is the one to it.
	callers := map[string]bool{}
	for _, parent := range parentsOf(st, lb) {
		callers[parent] = slices.Contains(links, parent) && graph.TypeOf(parent) != "aws_ecs_service" &&
			!slices.Contains(tables.GroupNodes, graph.TypeOf(parent)) &&
			refersTo(st, parent, lb) && !refersTo(st, lb, parent)
	}
	for _, link := range links {
		if callers[link] {
			differs = true
			st.RemoveLink(lb, link)
			continue
		}
		shared := slices.Contains(tables.SharedServices, graph.TypeOf(link))
		differs = differs || shared != slices.Contains(tables.SharedServices, firstPart(link, "."))
		if !shared {
			handlers.Links(st, renamed).AppendNew(link)
			st.RemoveLink(lb, link)
			raiseCount(st, renamed, link)
		}
	}
	// What the reference and we do with a parent: leave its link, move it, drop
	// it, or turn it round.
	const (
		leave = iota
		move
		drop
		turn
	)
	for _, parent := range sorted(parentsOf(st, lb)) {
		action := leave
		switch t := graph.TypeOf(parent); {
		case t == "aws_vpc" || slices.Contains(tables.SharedServices, t):
		case slices.Contains(tables.GroupNodes, t):
			action = move
		case slices.Contains(links, parent):
			if !callers[parent] {
				action = drop
			}
		case t == "aws_ecs_service":
			action = turn
		}
		faithful := leave
		switch t := firstPart(parent, "."); {
		case len(links) == 0 || t == "aws_vpc" || slices.Contains(tables.SharedServices, t):
		case slices.Contains(tables.GroupNodes, t):
			faithful = move
		case !slices.Contains(tables.EdgeNodes, t):
			faithful = drop
		}
		differs = differs || action != faithful
		if action == leave {
			continue
		}
		st.RemoveLink(parent, lb)
		switch action {
		case move:
			st.Graph.Get(parent).AppendNew(renamed)
		case turn:
			handlers.Links(st, renamed).AppendNew(parent)
		}
	}
	handlers.Links(st, lb).AppendNew(renamed)
	if differs {
		st.MarkCorrected(enrich.KW124)
	}
}

// refersTo reports whether step 5 found a reference from a resource behind one
// node to one behind another. What the base graph links the same way is the
// dependency of the other.
func refersTo(st *enrich.State, from, to string) bool {
	behind := func(node string) []string {
		resources := []string{node}
		for part, v := range st.ConsolidatedInto.All() {
			if v == graph.Str(node) {
				resources = append(resources, part)
			}
		}
		return resources
	}
	targets := behind(to)
	return slices.ContainsFunc(behind(from), func(a string) bool {
		found, base := st.GraphWithRelations.Get(a), st.OriginalGraph.Get(a)
		return slices.ContainsFunc(targets, func(b string) bool { return found.Contains(b) && !base.Contains(b) })
	})
}

// raiseCount gives node, and what points at it, the count of a link of it if
// that is higher.
func raiseCount(st *enrich.State, node, link string) {
	count := st.NodeMeta(link).Get("count")
	own := st.NodeMeta(node).Get("count")
	if !graph.Truthy(count) || !graph.Truthy(own) {
		return
	}
	n := toInt(count)
	if !greater(n, toInt(own)) {
		return
	}
	st.NodeMeta(node).Set("count", n)
	for _, parent := range sorted(parentsOf(st, node)) {
		if meta := st.NodeMeta(parent); meta != nil {
			meta.Set("count", toInt(st.NodeMeta(link).Get("count")))
		}
	}
}

// onlyInstance reports whether a node is the one instance of its resource.
func onlyInstance(st *enrich.State, node string) bool {
	resource, instances := graph.WithoutOwnIndex(node), 0
	for other := range st.OriginalGraph.All() {
		if graph.WithoutOwnIndex(other) == resource {
			instances++
		}
	}
	return instances < 2
}

// unnumberBalancers takes the number off a load balancer that is the one
// instance of a count, with the correction of KW-05. Its number says nothing
// about subnets, but the copy of its security group would have it, and could be
// in one subnet only.
func unnumberBalancers(st *enrich.State) {
	for _, lb := range sorted(st.Graph.Keys()) {
		if graph.TypeOf(lb) != "aws_lb" || !onlyInstance(st, lb) {
			continue
		}
		a, err := graph.ParseAddress(lb)
		if err != nil {
			handlers.Raise("%v", err)
		}
		name := a.Resource().String()
		if name == lb || st.Graph.Has(name) {
			continue
		}
		st.RenameNode(lb, name, true, true)
		if v, ok := st.OriginalMeta.Lookup(lb); ok {
			st.OriginalMeta.Set(name, graph.DeepCopy(v))
		}
	}
}

// subnetsAround counts the subnets that a node is in, by itself or in the box of
// a security group.
func subnetsAround(st *enrich.State, node string) int {
	subnets, seen := 0, map[string]bool{node: true}
	for inside := []string{node}; len(inside) > 0; inside = inside[1:] {
		for _, parent := range graph.Parents(st.Graph, inside[0]) {
			if seen[parent] {
				continue
			}
			seen[parent] = true
			switch graph.TypeOf(parent) {
			case "aws_subnet":
				subnets++
			case "aws_security_group":
				inside = append(inside, parent)
			}
		}
	}
	return subnets
}

// raisedCount returns the highest count among the nodes that a load balancer is
// linked to, as the reference gives it to the merged node.
func raisedCount(st *enrich.State, lb string) graph.Value {
	var highest graph.Value = graph.Int(0)
	for _, link := range st.Graph.Get(lb).All() {
		if v := st.NodeMeta(link).Get("count"); graph.Truthy(v) {
			if n, ok := pyInt(v); ok && greater(n, highest) {
				highest = n
			}
		}
	}
	return highest
}
