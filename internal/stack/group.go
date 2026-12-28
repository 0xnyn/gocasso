package stack

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
)

// ByUnit returns the finished graph drawn by unit: a box for each unit, with its
// resources in it, for --group-by unit. A box can only be in one other, so what
// a network holds of another unit leaves the network. What it holds of its own
// unit stays in it. A resource that had a copy in each of several such networks is
// drawn once: without them, the copies would stand side by side for no reason that
// anybody could see.
//
// Boxes of units without any node are empty; their labels say why. A node that
// stands for resources of several units, or for none, is in no box. State itself
// is not changed. The names of the boxes are returned by unit.
func (r *Result) ByUnit() (*enrich.State, map[UnitID]string, error) {
	st := r.State.Clone()
	provider, err := rules.Lookup(st.Provider())
	if err != nil {
		return nil, nil, err
	}
	if len(provider.Tables.LogicalGroupNodes) == 0 {
		return nil, nil, fmt.Errorf("the provider %s has no box for a group", st.Provider())
	}
	isBox := func(node string) bool { return slices.Contains(provider.Tables.GroupNodes, graph.TypeOf(node)) }
	owner := r.owners(isBox)

	boxes := map[UnitID]string{}
	for _, u := range r.stack.Units {
		name := strings.Trim(notInName.ReplaceAllString(string(u.ID), "-"), "-")
		box := provider.Tables.LogicalGroupNodes[0] + ".unit-" + name
		for n := 2; st.Graph.Has(box); n++ {
			box = fmt.Sprintf("%s.unit-%s-%d", provider.Tables.LogicalGroupNodes[0], name, n)
		}
		boxes[u.ID] = box
		st.Graph.SetLinks(box)
		label := string(u.ID)
		if reason := r.Placeholders[u.ID]; reason != "" {
			label += " (not drawn)"
		}
		meta := &graph.Dict{}
		meta.Set("label", graph.Str(label))
		st.Meta.Set(box, meta)
		setLabel(st, box, label)
	}
	inside, moved := map[string]bool{}, map[string]bool{}
	for node := range r.State.Graph.All() {
		if !isBox(node) {
			continue
		}
		for _, link := range r.State.Graph.Get(node).Slice() {
			if owner[node] == owner[link] {
				inside[link] = inside[link] || owner[node] != ""
				continue
			}
			st.RemoveLink(node, link)
			moved[link] = true
		}
	}
	for node := range r.State.Graph.All() {
		if box := boxes[owner[node]]; box != "" && !inside[node] {
			st.Graph.Get(box).AppendNew(node)
		}
	}
	joinCopies(st, moved, isBox)
	enrich.Finish(st)
	return st, boxes, nil
}

// joinCopies makes one node of the numbered copies of a resource that are in one
// box now, if all have left the boxes that they were made for. If they are boxes
// themselves, such as a security group in each subnet, so are the copies in them.
func joinCopies(st *enrich.State, moved map[string]bool, isBox func(string) bool) {
	pending := slices.DeleteFunc(st.Graph.Keys(), func(n string) bool { return !isBox(n) })
	for len(pending) > 0 {
		box := pending[0]
		pending = pending[1:]
		first := map[string]string{} // resource to the copy that stays
		as := map[string]string{}    // the others to that one
		for _, node := range st.Graph.Get(box).Slice() {
			resource, _, numbered := strings.Cut(node, "~")
			switch {
			case !numbered || !moved[node] || !st.Graph.Has(node):
			case first[resource] == "":
				first[resource] = node
			case first[resource] != node:
				as[node] = first[resource]
			}
		}
		if len(as) == 0 {
			continue
		}
		joined := map[string]bool{}
		for _, node := range st.Graph.Keys() {
			if one := as[node]; one != "" {
				st.Graph.Get(one).AppendNew(st.Graph.Get(node).Slice()...)
				joined[one] = true
				st.Graph.Delete(node)
			}
		}
		for node, links := range st.Graph.All() {
			names := graph.NewNames()
			for _, to := range links.Slice() {
				if one := as[to]; one != "" {
					to = one
				}
				if to != node {
					names.AppendNew(to)
				}
			}
			if names.Len() != links.Len() || !slices.Equal(names.Slice(), links.Slice()) {
				links.Replace(names.Slice())
			}
		}
		if st.BidirectionalEdges != nil {
			pairs := graph.NewSet()
			for _, pair := range st.BidirectionalEdges.Items() {
				ends, ok := pair.(*graph.Set)
				if !ok {
					continue
				}
				both := graph.NewSet()
				for _, end := range ends.Items() {
					if one := as[graph.PyStr(end)]; one != "" {
						end = graph.Str(one)
					}
					both.Add(end)
				}
				pairs.Add(both)
			}
			st.BidirectionalEdges = pairs
		}
		for _, one := range slices.Sorted(maps.Keys(joined)) {
			if isBox(one) {
				for _, node := range st.Graph.Get(one).Slice() {
					moved[node] = true
				}
				pending = append(pending, one)
			}
		}
	}
}

func setLabel(st *enrich.State, node, label string) {
	if st.Annotations == nil {
		st.Annotations = &graph.Dict{}
	}
	updates, ok := st.Annotations.SetDefault("update", &graph.Dict{}).(*graph.Dict)
	if !ok {
		return
	}
	attributes := &graph.Dict{}
	attributes.Set("label", graph.Str(label))
	updates.Set(node, attributes)
}

// owners returns the unit of each node, if it is one. A node that enrichment made
// up, such as the box of an availability zone, goes with what it holds if that is
// all of one unit, and else with the box around it.
func (r *Result) owners(isBox func(string) bool) map[string]UnitID {
	owner := map[string]UnitID{}
	made := map[string]bool{}
	for node := range r.State.Graph.All() {
		switch of := r.UnitsOf(node); len(of) {
		case 0:
			made[node] = true
		case 1:
			owner[node] = of[0]
		}
	}
	// The boxes around are only as many as there are nodes.
	for range r.State.Graph.Len() {
		changed := false
		for node := range r.State.Graph.All() {
			if !made[node] || owner[node] != "" {
				continue
			}
			if unit := r.madeFor(node, owner, isBox); unit != "" {
				owner[node] = unit
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	return owner
}

func (r *Result) madeFor(node string, owner map[string]UnitID, isBox func(string) bool) UnitID {
	units := map[UnitID]bool{}
	if isBox(node) {
		for _, link := range r.State.Graph.Get(node).Slice() {
			units[owner[link]] = true
		}
	}
	if len(units) != 1 || units[""] {
		clear(units)
		for box, links := range r.State.Graph.All() {
			if isBox(box) && links.Contains(node) {
				units[owner[box]] = true
			}
		}
	}
	if len(units) != 1 {
		return ""
	}
	for unit := range units {
		return unit
	}
	return ""
}
