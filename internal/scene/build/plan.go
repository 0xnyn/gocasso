package build

import (
	"cmp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/icons"
	"github.com/0xnyn/gocasso/internal/rules"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// The containers that are not resources.
const (
	canvas = -1 // outside the cloud boundary
	cloud  = 0
)

// drawing is what _build_diagram knows while it draws, without Graphviz: the
// boxes and nodes in the order in which they are declared, and the arrows.
type drawing struct {
	st     *enrich.State
	g      *graph.Graph
	table  *icons.Table
	t      *model.Tables
	common *model.Common
	warn   func(format string, args ...any)
	// faithful repeats the reference's mistakes.
	faithful bool

	groups, logical, outer, hidden, shared, always, never, identity, linkTypes map[string]bool
	drawable                                                                   map[string]bool
	// parents lists the nodes that list a node.
	parents map[string][]string
	// logicalGroups are the nodes of the types in logical, in order.
	logicalGroups []string
	// badges maps a node without its copy number to the badge on it; badged
	// has the badges' own names.
	badges map[string]string
	badged map[string]bool
	// linkNodes are the peerings drawn as lines instead of icons.
	linkNodes map[string]bool
	boxLinks  []boxLink
	inBoxLink map[[2]string]bool
	// merged has the peerings that another one's line stands for.
	merged map[string]bool
	// cut has the links between boxes that are ignored because they close a
	// circle, and inCycle the boxes of such circles.
	cut     map[[2]string]bool
	inCycle map[string]bool
	// kept are boxes that are drawn although nothing is in them, also if faithful.
	kept map[string]bool

	boxes  []planBox // 0 is the cloud
	boxOf  map[string]int
	nodes  []planNode
	nodeOf map[string]int
	drawn  map[string]bool // boxes and nodes, as in drawn_resources
	arrows []planArrow
	joined map[[2]string]bool // connected_nodes
	later  [][2]string        // deferred_connections
}

type planBox struct {
	name   string // "" for the cloud
	parent int
	// order has the boxes and nodes declared in this box, for the layout.
	order []member
}

type member struct {
	box  bool
	name string
}

type planNode struct {
	name string
	// home is where the node was first declared, in the many boxes that list it.
	home int
	in   []int
	// parent is the box it ends up in.
	parent int
	edge   bool
}

type planArrow struct {
	from, to  string
	kind      arrowKind
	dashed    bool
	invisible bool
	both      bool
	text      string
	count     int
	link      *model.GroupLink
	name      string
}

type arrowKind int

const (
	nodeArrow arrowKind = iota
	groupLink
	boxLinkArrow
)

type boxLink struct {
	from, to string
	count    int
}

func setOf(lists ...[]string) map[string]bool {
	m := map[string]bool{}
	for _, l := range lists {
		for _, s := range l {
			m[s] = true
		}
	}
	return m
}

func typeOf(node string) string { return graph.TypeOf(node) }

func beforeCopy(name string) string {
	name, _, _ = strings.Cut(name, "~")
	return name
}

// plan is the part of _build_diagram that decides what to draw.
func plan(st *enrich.State, p *rules.Provider, common *model.Common, table *icons.Table, faithful bool, kept map[string]bool, warn func(string, ...any)) *drawing {
	t := &p.Tables
	d := &drawing{
		st: st, g: st.Graph, table: table, t: t, common: common, warn: warn, faithful: faithful, kept: kept,
		groups: setOf(t.GroupNodes), logical: setOf(t.LogicalGroupNodes), outer: setOf(t.OuterNodes),
		hidden: setOf(st.HiddenTypes(), t.HideNodes), shared: setOf(t.SharedServices),
		always: setOf(t.AlwaysDrawLine), never: setOf(t.NeverDrawLine), identity: setOf(t.PermissionSources),
		linkTypes: map[string]bool{}, drawable: map[string]bool{}, parents: map[string][]string{},
		badges: map[string]string{}, badged: map[string]bool{}, linkNodes: map[string]bool{},
		inBoxLink: map[[2]string]bool{}, merged: map[string]bool{},
		boxes: []planBox{{parent: canvas}}, boxOf: map[string]int{}, nodeOf: map[string]int{},
		drawn: map[string]bool{}, joined: map[[2]string]bool{},
	}
	for _, i := range table.Icons {
		d.drawable[i.Type] = true
	}
	for _, c := range table.ContainerTypes {
		d.drawable[c.Type] = true
	}
	for _, l := range t.GroupLinks {
		d.linkTypes[l.ResourceType] = true
	}
	for node, links := range d.g.All() {
		if d.logical[typeOf(node)] {
			d.logicalGroups = append(d.logicalGroups, node)
		}
		for _, l := range links.All() {
			d.parents[l] = append(d.parents[l], node)
		}
	}
	for node, v := range st.Badges.All() {
		if badge, ok := v.(graph.Str); ok {
			d.badges[beforeCopy(node)] = string(badge)
			d.badged[beforeCopy(string(badge))] = true
		}
	}
	for _, l := range d.linkEnds(d.groupNodes()) {
		d.linkNodes[l.name] = true
	}
	d.planBoxLinks()
	d.hideForeign(p.Name)
	d.cutCycles()

	for _, stage := range t.DrawOrder {
		d.drawStage(t.DrawPrefixes(stage))
	}
	// A group and a box that wait for each other are still not drawn.
	for node := range d.g.All() {
		if d.isBox(node) && !d.drawn[node] {
			d.drawBox(node, cloud)
		}
	}
	for _, l := range d.later {
		if d.isNode(l[0]) && d.isNode(l[1]) {
			d.connect(l[0], l[1])
		}
	}
	d.drawGroupLinks()
	d.drawBoxLinks()
	d.settle()
	return d
}

func (d *drawing) isNode(name string) bool {
	_, ok := d.nodeOf[name]
	return ok
}

// groupNodes returns the nodes with links whose type is a box.
func (d *drawing) groupNodes() []string {
	var found []string
	for node := range d.g.All() {
		if d.groups[typeOf(node)] {
			found = append(found, node)
		}
	}
	return found
}

// hideForeign hides the resources of other clouds: a diagram has the boxes and
// icons of one.
func (d *drawing) hideForeign(provider string) {
	foreign := map[string]bool{}
	for node := range d.g.All() {
		if p := string(graph.ProviderForResource(node)); p != provider && slices.Contains(d.common.Tables.SupportedProviders, p) {
			foreign[typeOf(node)] = true
			d.hidden[typeOf(node)] = true
		}
	}
	if len(foreign) > 0 {
		types := make([]string, 0, len(foreign))
		for t := range foreign {
			types = append(types, t)
		}
		slices.Sort(types)
		d.warn("skipping %d resource type(s) from other clouds (%s): a diagram shows one provider", len(types), strings.Join(types, ", "))
	}
}

// drawStage is draw_objects.
func (d *drawing) drawStage(prefixes []string) {
	for _, prefix := range prefixes {
		for node := range d.g.All() {
			typ := typeOf(node)
			if !strings.HasPrefix(typ, prefix) || d.drawn[node] {
				continue
			}
			target := cloud
			if d.outer[typ] {
				target = canvas
			}
			if !d.groups[typ] {
				d.drawNode(node, target)
			} else if d.drawable[typ] && !d.waits(node) {
				d.drawBox(node, target)
			}
		}
	}
}

// isBox is _is_drawable_group.
func (d *drawing) isBox(node string) bool {
	typ := typeOf(node)
	return d.groups[typ] && d.drawable[typ] && !d.hidden[typ] && (d.g.Get(node).Len() > 0 || d.keepsFrame(node))
}

// keepsFrame reports whether a box is drawn although nothing is in it. The
// reference leaves it out. But a subnet, a firewall or a node pool is a resource
// like any other, so here it gets an empty frame: what is in the graph is in the
// picture.
func (d *drawing) keepsFrame(node string) bool { return !d.faithful || d.kept[node] }

// waits is _waits_for_parent_group: whether a box that is not drawn yet will
// draw this one inside it.
func (d *drawing) waits(node string) bool {
	if a := d.adopter(node); a != "" && !d.drawn[a] {
		return true
	}
	return slices.ContainsFunc(d.parents[node], func(p string) bool {
		return p != node && !d.drawn[p] && d.isBox(p) && !d.cut[[2]string{p, node}]
	})
}

// adopter is _adopting_container: the smallest box that lists every member of
// a logical group which no box lists itself, or "".
func (d *drawing) adopter(node string) string {
	if !d.logical[typeOf(node)] || !d.isBox(node) {
		return ""
	}
	if slices.ContainsFunc(d.parents[node], func(p string) bool { return p != node }) {
		return ""
	}
	members := d.g.Get(node).Slice()
	if len(members) == 0 {
		return ""
	}
	var found []string
	for _, box := range d.parents[members[0]] {
		if box != node && d.isBox(box) && !slices.ContainsFunc(members, func(m string) bool { return !d.g.Get(box).Contains(m) }) {
			found = append(found, box)
		}
	}
	if len(found) == 0 {
		return ""
	}
	return slices.MinFunc(found, func(a, b string) int {
		return cmp.Or(cmp.Compare(d.g.Get(a).Len(), d.g.Get(b).Len()), cmp.Compare(a, b))
	})
}

// drawBox is handle_group. An empty box is drawn if it keeps its frame.
func (d *drawing) drawBox(node string, parent int) {
	typ := typeOf(node)
	if !d.drawable[typ] || d.hidden[typ] || d.g.Get(node).Len() == 0 && !d.keepsFrame(node) || d.drawn[node] {
		return
	}
	if d.outer[typ] && parent == cloud {
		parent = canvas
	}
	i := len(d.boxes)
	d.boxes = append(d.boxes, planBox{name: node, parent: parent})
	d.boxOf[node] = i
	d.drawn[node] = true
	if parent >= 0 {
		d.boxes[parent].order = append(d.boxes[parent].order, member{true, node})
	}
	// Logical groups that belong in here come first, or their members would
	// land beside them.
	for _, group := range d.logicalGroups {
		if !d.drawn[group] && d.adopter(group) == node {
			d.drawBox(group, i)
		}
	}
	for _, child := range d.g.Get(node).All() {
		typ := typeOf(child)
		switch {
		case d.groups[typ]:
			// The reference takes the boxes as they come, even if one contains
			// another. In a circle the outer one goes first and takes the other.
			if d.drawable[typ] && !d.hidden[typ] && !d.cut[[2]string{node, child}] && (!d.inCycle[child] || !d.waits(child)) {
				d.drawBox(child, i)
			}
		case !d.hidden[typ] && !d.linkNodes[child] && child != node:
			target := cloud
			if d.outer[typ] {
				target = canvas
			}
			if d.drawNode(child, target) {
				n := &d.nodes[d.nodeOf[child]]
				n.in = append(n.in, i)
				d.boxes[i].order = append(d.boxes[i].order, member{false, child})
			}
		}
	}
}

func (d *drawing) declare(node string, home int, edge bool) {
	d.nodeOf[node] = len(d.nodes)
	d.nodes = append(d.nodes, planNode{name: node, home: home, edge: edge})
	d.drawn[node] = true
	if typ := typeOf(node); !d.drawable[typ] {
		d.warn("no icon for %q, drawing a generic node", typ)
	}
}

// drawNode is handle_nodes: it draws a node and, recursively, what it has
// arrows to. It reports whether the node is drawn.
func (d *drawing) drawNode(node string, target int) bool {
	typ := typeOf(node)
	if d.hidden[typ] || d.linkNodes[node] || d.badged[beforeCopy(node)] {
		return false
	}
	if !d.isNode(node) {
		if d.outer[typ] {
			target = canvas
		}
		edge := slices.ContainsFunc(d.t.EdgeNodes, func(p string) bool { return strings.HasPrefix(typ, p) })
		d.declare(node, target, edge)
	}
	for _, to := range d.g.Get(node).All() {
		toType := typeOf(to)
		if d.groups[toType] || !d.drawable[toType] || to == node {
			continue
		}
		if !d.isNode(to) {
			home := cloud
			if d.outer[toType] {
				home = canvas
			}
			switch {
			case !d.g.Has(to) || d.st.AutoGrouped.Has(graph.Str(to)):
				d.later = append(d.later, [2]string{node, to})
				continue
			case !d.g.Get(to).Contains(node):
				if !d.drawNode(to, home) {
					d.later = append(d.later, [2]string{node, to})
					continue
				}
			default:
				// Two nodes that list each other: the other's arrows wait, so
				// that this does not go round in circles.
				//
				// Upstream draws the other one even if it is shown as a badge,
				// and declares it wherever the last node was, which can be
				// outside the cloud. Neither happens in any known graph.
				if d.hidden[toType] || d.linkNodes[to] || d.badged[beforeCopy(to)] {
					continue
				}
				d.declare(to, home, false)
				for _, next := range d.g.Get(to).All() {
					if next != node {
						d.later = append(d.later, [2]string{to, next})
					}
				}
			}
		}
		d.connect(node, to)
	}
	return true
}

// connect draws an arrow between two nodes, unless there is one already or
// the rules leave it out.
func (d *drawing) connect(from, to string) {
	key := [2]string{from, to}
	if from == to || d.joined[key] {
		return
	}
	fromType, toType := typeOf(from), typeOf(to)
	permission := d.isPermission(from, to)
	if !permission && !d.mayConnect(fromType, toType) || d.inBoxLink[key] || d.inBoxLink[[2]string{to, from}] {
		return
	}
	both := d.st.BidirectionalEdges.Has(graph.NewSet(graph.Str(from), graph.Str(to)))
	d.arrows = append(d.arrows, planArrow{
		from: from, to: to, dashed: permission, invisible: !permission && d.never[fromType],
		both: both, text: d.edgeText(from, to),
	})
	d.joined[key] = true
	if both {
		d.joined[[2]string{to, from}] = true
	}
}

// mayConnect is ok_to_connect: arrows from and to shared services are left out,
// unless one end is of a type in ALWAYS_DRAW_LINE.
//
// Upstream never draws one from a shared service, whatever ALWAYS_DRAW_LINE says,
// because of how Python reads "or" and "and" (KW-56).
func (d *drawing) mayConnect(from, to string) bool {
	if d.faithful && d.shared[from] {
		return false
	}
	return !d.shared[from] && !d.shared[to] || d.always[from] || d.always[to]
}

// isPermission is is_permission_edge.
func (d *drawing) isPermission(from, to string) bool {
	if d.identity[typeOf(from)] {
		return true
	}
	granted := false
	each(d.meta(from, "permission_edges"), func(target graph.Value) {
		if s, ok := target.(graph.Str); ok && beforeCopy(string(s)) == beforeCopy(to) {
			granted = true
		}
	})
	return granted
}

func each(v graph.Value, visit func(graph.Value)) {
	switch v := v.(type) {
	case *graph.List:
		for _, x := range v.Items {
			visit(x)
		}
	case *graph.Set:
		for _, x := range v.Items() {
			visit(x)
		}
	}
}

// meta is an attribute from _metadata_of: a node's own, or that of the node
// before handle_variants renamed it.
//
// Upstream loses it in two cases: the attributes of a node that lists its
// caller are overwritten while drawing, and those under a former name are
// never found, because the drawn node always has an entry of its own.
func (d *drawing) meta(node, attr string) graph.Value {
	if m := d.st.Meta.GetDict(node); m.Len() > 0 {
		return m.Get(attr)
	}
	for _, v := range d.t.NodeVariants {
		for _, c := range v.Choices {
			if c.Type != typeOf(node) || d.st.ProviderDetection.Len() == 0 {
				continue
			}
			if i := strings.LastIndex(node, "."+c.Type+"."); i >= 0 || strings.HasPrefix(node, c.Type+".") {
				former := node[:i+1] + v.Type + node[i+1+len(c.Type):]
				if m := d.st.Meta.GetDict(former); m.Len() > 0 {
					return m.Get(attr)
				}
			}
		}
	}
	return nil
}

// consolidatedPrefix is _consolidated_prefix: the prefix whose resources were
// merged into this node, or "".
func (d *drawing) consolidatedPrefix(node string) string {
	name := beforeCopy(graph.NoModuleName(node))
	for _, c := range d.t.ConsolidatedNodes {
		if strings.HasPrefix(name, c.Prefix) && name == c.ResourceName {
			return c.Prefix
		}
	}
	return ""
}

// edgeText is get_edge_labels.
func (d *drawing) edgeText(from, to string) string {
	labels := pairsOf(d.meta(from, "edge_labels"))
	if len(labels) == 0 {
		if prefix := d.consolidatedPrefix(from); prefix != "" {
			for _, node := range graph.KeysContaining(&d.st.Meta.Map, prefix) {
				if labels = pairsOf(d.st.Meta.GetDict(node).Get("edge_labels")); len(labels) > 0 {
					break
				}
			}
		}
	}
	find := func(match func(string) bool) (string, bool) {
		for _, l := range labels {
			if match(l.Key) {
				return l.Value, true
			}
		}
		return "", false
	}
	for _, name := range []string{to, beforeCopy(to)} {
		if text, ok := find(func(k string) bool { return k == name }); ok {
			return text
		}
	}
	if prefix := d.consolidatedPrefix(to); prefix != "" {
		text, _ := find(func(k string) bool { return strings.HasPrefix(k, prefix) })
		return text
	}
	return ""
}

func pairsOf(v graph.Value) []model.Pair {
	var out []model.Pair
	each(v, func(x graph.Value) {
		if m, ok := x.(*graph.Dict); ok && m.Len() > 0 {
			k := m.Keys()[0]
			text := ""
			if v := m.Get(k); graph.Truthy(v) {
				text = graph.PyStr(v)
			}
			out = append(out, model.Pair{Key: k, Value: text})
		}
	})
	return out
}

// settle decides in which box each node is. A node may be declared in many; as
// in Graphviz, going down from the canvas the first box that has it wins at
// each level, so it ends up in the innermost box of that branch.
func (d *drawing) settle() {
	children := make([][]int, len(d.boxes))
	var top []int
	for i, b := range d.boxes {
		if b.parent >= 0 {
			children[b.parent] = append(children[b.parent], i)
		} else {
			top = append(top, i)
		}
	}
	// The cloud is attached to the canvas last.
	top = append(top[1:len(top):len(top)], cloud)
	for i := range d.nodes {
		n := &d.nodes[i]
		has := map[int]bool{}
		for _, b := range append([]int{n.home}, n.in...) {
			for ; b >= 0; b = d.boxes[b].parent {
				has[b] = true
			}
		}
		n.parent = canvas
		for level := top; ; {
			k := slices.IndexFunc(level, func(b int) bool { return has[b] })
			if k < 0 {
				break
			}
			n.parent = level[k]
			level = children[level[k]]
		}
	}
}
