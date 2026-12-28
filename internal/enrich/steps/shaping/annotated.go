package shaping

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// PlaceAnnotationGroups is place_annotation_groups, step 18: a logical group
// that the user declared holds its members and nothing else does.
//
//   - A member leaves automatic groups, and one that is empty then goes.
//   - A group that is in no box goes into the innermost box that holds all its
//     members, and they leave the boxes around it.
//   - A member that is also in a box not around the group stays there and leaves
//     the group, with a warning.
func PlaceAnnotationGroups(_ context.Context, st *enrich.State, env enrich.Env) error {
	p := placer{st: st, boxes: map[string]bool{}, logical: map[string]bool{}, emptied: map[string]bool{}}
	for _, t := range env.Rules.Tables.LogicalGroupNodes {
		p.logical[t] = true
	}
	for _, t := range env.Rules.Tables.GroupNodes {
		p.boxes[t] = true
	}
	p.groups = p.annotationGroups()
	for _, group := range p.groups {
		p.place(group, env)
	}
	for _, box := range slices.Sorted(maps.Keys(p.emptied)) {
		if links, ok := st.Graph.Lookup(box); ok && links.Len() == 0 {
			st.DeleteNode(box, true, false)
		}
	}
	return nil
}

type placer struct {
	st      *enrich.State
	boxes   map[string]bool // types drawn as boxes
	logical map[string]bool // types of logical groups
	groups  []string        // the user's groups
	emptied map[string]bool // automatic groups that lost a member
}

// annotationGroups is _annotation_groups: the logical groups in the graph that
// the annotations add or connect from.
func (p *placer) annotationGroups() []string {
	var groups []string
	for _, section := range []string{"add", "connect"} {
		var names []string
		switch entries := p.st.Annotations.Get(section).(type) {
		case *graph.Dict:
			names = entries.Keys()
		case *graph.List:
			for _, item := range entries.Items {
				if s, ok := item.(graph.Str); ok {
					names = append(names, string(s))
				}
			}
		}
		for _, name := range names {
			if !strings.Contains(name, "*") && p.logical[graph.TypeOf(name)] &&
				p.st.Graph.Has(name) && !slices.Contains(groups, name) {
				groups = append(groups, name)
			}
		}
	}
	return groups
}

// containers returns the boxes that list a node, sorted, except group.
func (p *placer) containers(node, group string) []string {
	var found []string
	for box, links := range p.st.Graph.All() {
		if box != group && p.boxes[graph.TypeOf(box)] && links.Contains(node) {
			found = append(found, box)
		}
	}
	slices.Sort(found)
	return found
}

// addAncestors adds the boxes around a box to found. A box in a cycle is its
// own ancestor.
func (p *placer) addAncestors(found map[string]bool, box, group string) {
	seen := map[string]bool{}
	pending := []string{box}
	for len(pending) > 0 {
		last := len(pending) - 1
		next := pending[last]
		pending = pending[:last]
		for _, parent := range p.containers(next, group) {
			if !seen[parent] {
				seen[parent] = true
				pending = append(pending, parent)
			}
		}
	}
	maps.Copy(found, seen)
}

// keepInFirst is the correction of KW-101: of two of the user's groups with one
// member, the one that comes first in the annotations keeps it. Groups in each
// other can both have it.
func (p *placer) keepInFirst(group string, env enrich.Env) {
	if !p.st.Corrects(enrich.KW101) {
		return
	}
	outside := map[string]bool{}
	p.addAncestors(outside, group, "")
	for _, later := range p.groups[slices.Index(p.groups, group)+1:] {
		around := map[string]bool{}
		p.addAncestors(around, later, "")
		if around[group] || outside[later] {
			continue
		}
		for _, m := range p.st.Graph.Get(group).Slice() {
			if !p.st.RemoveLink(later, m) {
				continue
			}
			p.emptied[later] = true
			p.st.MarkCorrected(enrich.KW101)
			env.Warnf("place_annotation_groups",
				"%s is in two groups of the annotations. It is drawn in %s, which comes first, and not in %s.", m, group, later)
		}
	}
}

func (p *placer) place(group string, env enrich.Env) {
	p.keepInFirst(group, env)
	members := p.st.Graph.Get(group).Slice()
	if len(members) == 0 {
		return
	}
	direct := map[string][]string{} // the boxes each member is in
	for _, m := range members {
		direct[m] = p.containers(m, group)
	}
	for _, m := range members {
		direct[m] = slices.DeleteFunc(direct[m], func(box string) bool {
			if !p.logical[graph.TypeOf(box)] || slices.Contains(p.groups, box) {
				return false
			}
			p.st.RemoveLink(box, m)
			p.emptied[box] = true
			return true
		})
	}
	if len(p.containers(group, group)) == 0 {
		if inner, ok := p.innermostCommon(group, members, direct); ok {
			p.st.Graph.Get(inner).Append(group)
		}
	}
	around := map[string]bool{}
	for _, box := range p.containers(group, group) {
		around[box] = true
		p.addAncestors(around, box, group)
	}
	for _, m := range members {
		outside := slices.IndexFunc(direct[m], func(box string) bool { return !around[box] })
		if outside < 0 {
			for _, box := range direct[m] {
				p.st.RemoveLink(box, m)
			}
			continue
		}
		// Upstream quirk (KW-101): a member in two boxes, one of them around the group,
		// stays in both. Of two user groups with the same member, the one that
		// comes later in the annotations keeps it.
		p.st.RemoveLink(group, m)
		env.Warnf("place_annotation_groups",
			"%s is not drawn in %s: it sits in %s, which %s is not inside. "+
				"Put only resources that share a container in one group.",
			m, group, direct[m][outside], group)
	}
}

// innermostCommon returns the box that holds all members, directly or not, and
// has the most boxes around it; of several, the first by name.
func (p *placer) innermostCommon(group string, members []string, direct map[string][]string) (string, bool) {
	var common map[string]bool
	for _, m := range members {
		reach := map[string]bool{}
		for _, box := range direct[m] {
			reach[box] = true
			p.addAncestors(reach, box, group)
		}
		if common == nil {
			common = reach
			continue
		}
		maps.DeleteFunc(common, func(box string, _ bool) bool { return !reach[box] })
	}
	inner, most := "", -1
	for _, box := range slices.Sorted(maps.Keys(common)) {
		above := map[string]bool{}
		p.addAncestors(above, box, group)
		if len(above) > most {
			inner, most = box, len(above)
		}
	}
	return inner, most >= 0
}
