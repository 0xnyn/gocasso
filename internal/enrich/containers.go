package enrich

import (
	"slices"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
)

// oneContainer is the correction of KW-207: a node is listed by one box, the
// innermost that it is in.
//
//   - Of two boxes that list each other, the one that depends on the other is
//     inside: a node pool is in its cluster. If neither does, or both, the order
//     of nesting of the provider decides.
//   - A box around another does not list what is in that one.
//   - What is no place, such as a firewall or a logical group, goes into the
//     place that has all its members: shared services into their resource group.
//     If they are in several places, those have them.
//   - What is then still in boxes apart from each other goes into the innermost
//     box around them all, such as a subnet group of two subnets into the
//     network. Copies of one security group with the same content become one.
//
// Upstream quirk (KW-207): a node can be in many boxes, and the order of drawing
// decides which one shows it.
func oneContainer(st *State) {
	p, err := rules.Lookup(st.Provider())
	if err != nil {
		return
	}
	c := containers{st: st, p: p}
	c.untangle()
	c.listOnce()
	for _, node := range st.Graph.Keys() {
		if len(c.of(node)) > 1 {
			c.settle(node)
			c.listOnce()
		}
	}
}

type containers struct {
	st *State
	p  *rules.Provider
}

func (c *containers) isBox(node string) bool {
	return slices.Contains(c.p.Tables.GroupNodes, graph.TypeOf(node))
}

// of returns the boxes that list a node, sorted.
func (c *containers) of(node string) []string {
	var boxes []string
	for box, links := range c.st.Graph.All() {
		if box != node && c.isBox(box) && links.Contains(node) {
			boxes = append(boxes, box)
		}
	}
	slices.Sort(boxes)
	return boxes
}

// around returns the boxes around a node, near ones first.
func (c *containers) around(node string) []string {
	var found []string
	for next := []string{node}; len(next) > 0; next = next[1:] {
		for _, box := range c.of(next[0]) {
			if box != node && !slices.Contains(found, box) {
				found = append(found, box)
				next = append(next, box)
			}
		}
	}
	return found
}

func (c *containers) take(node, box string) {
	c.st.RemoveLink(box, node)
	c.st.MarkCorrected(KW207)
}

func (c *containers) put(node, box string) {
	c.st.Graph.Get(box).AppendNew(node)
	c.st.MarkCorrected(KW207)
}

// untangle ends that two boxes are in each other.
func (c *containers) untangle() {
	for a, links := range c.st.Graph.All() {
		if !c.isBox(a) {
			continue
		}
		for _, b := range links.Slice() {
			if a >= b || !c.isBox(b) || !c.st.Graph.Get(b).Contains(a) {
				continue
			}
			// The base graph has the link from what is needed to what needs it.
			ab, ba := c.st.OriginalGraph.Get(a).Contains(b), c.st.OriginalGraph.Get(b).Contains(a)
			outer, inner := a, b
			if ba && !ab || ab == ba && c.rank(b) < c.rank(a) {
				outer, inner = b, a
			}
			c.take(outer, inner)
		}
	}
}

// rank is the place of a box in the order of nesting, the outermost first.
func (c *containers) rank(node string) int {
	return slices.Index(c.p.Tables.GroupNodes, graph.TypeOf(node))
}

// listOnce takes every node out of the boxes around a box that has it.
func (c *containers) listOnce() {
	for _, node := range c.st.Graph.Keys() {
		boxes := c.of(node)
		if len(boxes) < 2 {
			continue
		}
		for _, outer := range boxes {
			if slices.ContainsFunc(boxes, func(inner string) bool {
				return inner != outer && slices.Contains(c.around(inner), outer) && !slices.Contains(c.around(outer), inner)
			}) {
				c.take(node, outer)
			}
		}
	}
}

// isPlace reports whether a box is where something runs, and not what it belongs
// to, such as a security group.
func isPlace(box string) bool {
	switch graph.TypeOf(box) {
	case "aws_vpc", "aws_az", "tv_aws_az", "aws_subnet", "tv_aws_region",
		"google_compute_network", "google_compute_subnetwork", "tv_gcp_region", "tv_gcp_zone",
		"azurerm_resource_group", "azurerm_virtual_network", "azurerm_subnet", "tv_azurerm_region", "tv_azurerm_zone":
		return true
	}
	return false
}

// settle leaves a node in one of the boxes that list it, none of which is
// around another.
func (c *containers) settle(node string) {
	boxes := c.of(node)
	for _, group := range boxes {
		if isPlace(group) {
			continue
		}
		for _, place := range boxes {
			if !isPlace(place) || slices.Contains(c.around(place), group) || !c.hasAll(place, c.st.Graph.Get(group)) {
				continue
			}
			for _, old := range c.of(group) {
				c.take(group, old)
			}
			c.put(group, place)
			return
		}
	}
	boxes = c.prefer(node, boxes, isPlace)
	boxes = c.prefer(node, boxes, func(box string) bool {
		return !slices.Contains(c.p.Tables.LogicalGroupNodes, graph.TypeOf(box))
	})
	if len(boxes) < 2 {
		return
	}
	home := boxes[0]
	for _, box := range c.around(boxes[0]) {
		if !slices.ContainsFunc(boxes[1:], func(other string) bool { return !slices.Contains(c.around(other), box) }) {
			home = box
			break
		}
	}
	if c.areCopies(boxes) {
		// One security group in two subnets, say, around the same: one box will do.
		for _, box := range boxes {
			for _, old := range c.of(box) {
				c.take(box, old)
			}
		}
		for _, box := range boxes[1:] {
			c.st.DeleteNode(box, true, false)
		}
		if home != boxes[0] {
			c.put(boxes[0], home)
		}
		return
	}
	for _, box := range boxes {
		if box != home {
			c.take(node, box)
		}
	}
	c.put(node, home)
}

// areCopies reports whether boxes are copies of one that is no place, all with
// the same content.
func (c *containers) areCopies(boxes []string) bool {
	content := c.st.Graph.Get(boxes[0]).Slice()
	slices.Sort(content)
	return !isPlace(boxes[0]) && !slices.ContainsFunc(boxes[1:], func(box string) bool {
		other := c.st.Graph.Get(box).Slice()
		slices.Sort(other)
		return resourceName(box) != resourceName(boxes[0]) || !slices.Equal(content, other)
	})
}

// prefer takes a node out of the boxes that are not of a kind, if some are, and
// returns the others. A box that is not in the plan goes when it is empty.
func (c *containers) prefer(node string, boxes []string, kind func(string) bool) []string {
	if !slices.ContainsFunc(boxes, kind) {
		return boxes
	}
	var kept []string
	for _, box := range boxes {
		if kind(box) {
			kept = append(kept, box)
			continue
		}
		c.take(node, box)
		if c.st.Graph.Get(box).Len() == 0 && !c.st.OriginalGraph.Has(box) {
			c.st.DeleteNode(box, true, false)
		}
	}
	return kept
}

// hasAll reports whether all nodes are in a box or in one inside it.
func (c *containers) hasAll(box string, nodes *graph.Names) bool {
	return !slices.ContainsFunc(nodes.Slice(), func(n string) bool { return !slices.Contains(c.around(n), box) })
}
