package build

import (
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// linkEnd is a peering and the two networks it joins.
type linkEnd struct {
	name, from, to string
	link           *model.GroupLink
}

// resolved is _resolved_metadata: an attribute from the plan if its value is
// known there, else from the source.
func (d *drawing) resolved(node, attr string) graph.Value {
	view := func(m *graph.Dict) *graph.Dict {
		if v := m.GetDict(node); v.Len() > 0 {
			return v
		}
		return m.GetDict(beforeCopy(node))
	}
	source, inSource := view(d.st.Meta).Lookup(attr)
	plan, inPlan := view(d.st.OriginalMeta).Lookup(attr)
	if inPlan && (!inSource || isConcrete(plan)) {
		return plan
	}
	return source
}

// linkEnds is _group_link_ends: for each peering listed in one of the boxes
// whose other end is one of them too, both ends.
func (d *drawing) linkEnds(groups []string) []linkEnd {
	if len(d.t.GroupLinks) == 0 || len(groups) < 2 {
		return nil
	}
	// How a peering may name a network: by address, id, link or name.
	identities := &graph.Map[string]{}
	for _, g := range groups {
		identities.Set(beforeCopy(g), g)
		for _, key := range []string{"id", "self_link", "name"} {
			if s, ok := d.resolved(g, key).(graph.Str); ok && s != "" && s != graph.Hidden {
				identities.Set(string(s), g)
			}
		}
	}
	named := func(link, attr string) string {
		v := d.resolved(link, attr)
		if v == nil {
			return ""
		}
		text := graph.PyStr(v)
		for identity, g := range identities.All() {
			if identity != "" && strings.Contains(text, identity) {
				return g
			}
		}
		return ""
	}
	var ends []linkEnd
	for _, owner := range groups {
		for _, child := range d.g.Get(owner).All() {
			i := slices.IndexFunc(d.t.GroupLinks, func(l model.GroupLink) bool { return l.ResourceType == typeOf(child) })
			if i < 0 {
				continue
			}
			link := &d.t.GroupLinks[i]
			remote := named(child, link.RemoteAttribute)
			// A graph file has no attributes: there the peering lists the other
			// network and is listed in its own.
			if remote == "" && d.st.Resources == nil {
				for _, g := range d.g.Get(child).All() {
					if slices.Contains(groups, g) {
						remote = g
						break
					}
				}
			}
			local := ""
			if link.LocalAttribute != "" {
				local = named(child, link.LocalAttribute)
			}
			if local == "" {
				local = owner
			}
			if remote != "" && remote != local {
				ends = append(ends, linkEnd{child, local, remote, link})
			}
		}
	}
	return ends
}

// nodeInside is _drawn_node_inside: whether any node is drawn in a box.
func (d *drawing) nodeInside(box string) bool {
	seen := map[string]bool{}
	queue := []string{box}
	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]
		if seen[node] {
			continue
		}
		seen[node] = true
		if node != box && d.isNode(node) {
			return true
		}
		if !d.linkTypes[typeOf(node)] {
			for _, m := range d.g.Get(node).All() {
				if !d.cut[[2]string{node, m}] {
					queue = append(queue, m)
				}
			}
		}
	}
	return false
}

// drawGroupLinks is _draw_group_links: one line for each pair of networks
// with a peering, however many declare it.
func (d *drawing) drawGroupLinks() {
	var drawn []string
	for _, b := range d.boxes[1:] {
		drawn = append(drawn, b.name)
	}
	linked := map[string]bool{}
	pairs := map[[2]string]bool{}
	for _, l := range d.linkEnds(drawn) {
		pair := [2]string{min(l.from, l.to), max(l.from, l.to)}
		if pairs[pair] {
			linked[l.name] = true
			d.merged[l.name] = true
			continue
		}
		// The reference has no place for a line at an empty box.
		if d.faithful && (!d.nodeInside(l.from) || !d.nodeInside(l.to)) || d.nested(l.from, l.to) {
			continue
		}
		linked[l.name] = true
		pairs[pair] = true
		d.arrows = append(d.arrows, planArrow{
			from: l.from, to: l.to, kind: groupLink, both: true, text: l.link.Label, link: l.link, name: l.name,
		})
	}
	// A peering that is not drawn as an icon must not vanish without a word.
	var all []string
	for node, links := range d.g.All() {
		all = append(append(all, node), links.Slice()...)
	}
	slices.Sort(all)
	for _, node := range slices.Compact(all) {
		if t := typeOf(node); !linked[node] && d.linkTypes[t] && (d.linkNodes[node] || d.hidden[t]) {
			d.warn("%s is not drawn: could not tell which two networks it connects", node)
		}
	}
}

// nested reports whether one box is inside the other.
func (d *drawing) nested(a, b string) bool {
	within := func(i, of int) bool {
		for ; i >= 0; i = d.boxes[i].parent {
			if i == of {
				return true
			}
		}
		return false
	}
	return within(d.boxOf[a], d.boxOf[b]) || within(d.boxOf[b], d.boxOf[a])
}

// planBoxLinks is _plan_box_links: where many members of a logical group have
// arrows to one other end, a single line from the group replaces them.
func (d *drawing) planBoxLinks() {
	minimum, skipped := d.t.BoxLinkMinimum, setOf(d.t.BoxLinkSkip)
	if minimum == 0 {
		minimum = d.common.Tables.BoxLinkMinimum
	}
	if d.t.BoxLinkSkip == nil {
		skipped = setOf(d.common.Tables.BoxLinkSkip)
	}
	boxOf := map[string]string{}
	for box, members := range d.g.All() {
		if !d.logical[typeOf(box)] || skipped[box[strings.LastIndex(box, ".")+1:]] {
			continue
		}
		for _, m := range members.All() {
			if !d.groups[typeOf(m)] {
				boxOf[m] = box
			}
		}
	}
	end := func(node string) string {
		if box := boxOf[node]; box != "" {
			return box
		}
		return node
	}
	edges := map[[2]string][][2]string{}
	for from, targets := range d.g.All() {
		if t := typeOf(from); d.groups[t] || d.hidden[t] {
			continue
		}
		for _, to := range targets.All() {
			if t := typeOf(to); d.groups[t] || d.hidden[t] {
				continue
			}
			tail, head := end(from), end(to)
			if tail == head || tail == from && head == to {
				continue
			}
			key := [2]string{tail, head}
			edges[key] = append(edges[key], [2]string{from, to})
		}
	}
	keys := make([][2]string, 0, len(edges))
	for k, list := range edges {
		if len(list) >= minimum {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(a, b [2]string) int { return slices.Compare(a[:], b[:]) })
	for _, k := range keys {
		d.boxLinks = append(d.boxLinks, boxLink{k[0], k[1], len(edges[k])})
		for _, e := range edges[k] {
			d.inBoxLink[e] = true
		}
	}
}

// drawBoxLinks is _draw_box_links.
func (d *drawing) drawBoxLinks() {
	exists := func(name string) bool {
		if _, ok := d.boxOf[name]; ok {
			return d.nodeInside(name)
		}
		return d.isNode(name)
	}
	done := map[[2]string]bool{}
	for _, l := range d.boxLinks {
		pair := [2]string{min(l.from, l.to), max(l.from, l.to)}
		if done[pair] || !exists(l.from) || !exists(l.to) {
			continue
		}
		done[pair] = true
		both := slices.ContainsFunc(d.boxLinks, func(o boxLink) bool { return o.from == l.to && o.to == l.from })
		d.arrows = append(d.arrows, planArrow{from: l.from, to: l.to, kind: boxLinkArrow, both: both, count: l.count})
	}
}

// isConcrete is _is_concrete: whether a value is a text that Terraform has
// resolved, not an expression or a stand-in for an unknown value.
func isConcrete(v graph.Value) bool {
	s, ok := v.(graph.Str)
	if !ok || strings.Contains(string(s), "${") {
		return false
	}
	text := graph.PyStrip(strings.Trim(graph.PyStrip(string(s)), `"'`))
	return text != "" && text != "True"
}
