package build

import (
	"cmp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/scene"
)

// Boxes that list each other, such as a cluster and its node pools, cannot both
// be inside the other. The reference draws the one it comes to first and an empty
// frame for the other. Here the links that close a circle are cut before
// anything is drawn, so that the outer kind of box contains the inner, and an
// inner box that has nothing else in it keeps its frame.

// rank is the place of a type of box in the order of nesting, the outermost
// first.
func (d *drawing) rank(node string) int {
	typ := typeOf(node)
	// These contain a network, although GROUP_NODES, which is otherwise in the
	// order of nesting, has them after it.
	outermost := []string{"aws_account", "tv_aws_region"}
	if i := slices.Index(outermost, typ); i >= 0 {
		return i - len(outermost)
	}
	// A cluster runs in a subnet. GROUP_NODES has them the other way round.
	switch typ {
	case "google_compute_subnetwork":
		typ = "google_container_cluster"
	case "google_container_cluster":
		typ = "google_compute_subnetwork"
	}
	return slices.Index(d.t.GroupNodes, typ)
}

// cutCycles finds the links between boxes that must be ignored so that no box
// is inside itself. Links from an outer to an inner kind of box are kept first;
// among equals the order of the graph decides.
func (d *drawing) cutCycles() {
	d.cut = map[[2]string]bool{}
	d.inCycle = map[string]bool{}
	at := map[string]int{}
	for node := range d.g.All() {
		if d.isBox(node) {
			at[node] = len(at)
		}
	}
	inside := func(box string) []string {
		return slices.DeleteFunc(d.g.Get(box).Slice(), func(m string) bool {
			_, ok := at[m]
			return !ok || m == box
		})
	}
	before := func(a, b string) bool {
		return cmp.Or(cmp.Compare(d.rank(a), d.rank(b)), cmp.Compare(at[a], at[b])) < 0
	}
	for _, circle := range circles(slices.SortedFunc(keysOf(at), func(a, b string) int { return cmp.Compare(at[a], at[b]) }), inside) {
		in := setOf(circle)
		slices.SortFunc(circle, func(a, b string) int { return cmp.Compare(at[a], at[b]) })
		var good, bad [][2]string
		for _, box := range circle {
			d.inCycle[box] = true
			for _, m := range inside(box) {
				switch {
				case !in[m]:
				case before(box, m):
					good = append(good, [2]string{box, m})
				default:
					bad = append(bad, [2]string{box, m})
				}
			}
		}
		kept := map[string][]string{}
		reaches := func(from, to string) bool {
			seen, pending := map[string]bool{from: true}, []string{from}
			for len(pending) > 0 {
				last := pending[len(pending)-1]
				pending = pending[:len(pending)-1]
				if last == to {
					return true
				}
				for _, m := range kept[last] {
					if !seen[m] {
						seen[m] = true
						pending = append(pending, m)
					}
				}
			}
			return false
		}
		for _, l := range good { // these cannot make a circle
			kept[l[0]] = append(kept[l[0]], l[1])
		}
		for _, l := range bad {
			if reaches(l[1], l[0]) {
				d.cut[l] = true
			} else {
				kept[l[0]] = append(kept[l[0]], l[1])
			}
		}
	}
}

func keysOf[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// circles returns the groups of two and more nodes that can all reach each other.
func circles(nodes []string, next func(string) []string) [][]string {
	return slices.DeleteFunc(graph.Groups(nodes, next), func(group []string) bool { return len(group) < 2 })
}

// reportMissing warns of every node that should be in the picture and is not:
// nothing may vanish without a word. What is a badge or a line is there; what
// is of a hidden type is left out on purpose.
func (b *builder) reportMissing() {
	d := b.plan
	lines := map[string]bool{}
	for _, e := range b.out.Edges {
		if e.Kind == scene.GroupLink {
			lines[e.Name] = true
		}
	}
	var empty, other, unjoined []string
	for node := range d.g.All() {
		typ := typeOf(node)
		_, drawn := b.index[node]
		switch {
		case drawn, lines[node], d.merged[node], b.shownBadges[beforeCopy(node)]:
		case d.linkNodes[node], d.linkTypes[typ] && !b.opt.Reference: // drawGroupLinks has warned
			unjoined = append(unjoined, graph.PublicName(node))
		case d.hidden[typ]:
		case d.groups[typ]:
			empty = append(empty, graph.PublicName(node))
		default:
			other = append(other, graph.PublicName(node))
		}
	}
	if all := slices.Concat(unjoined, empty, other); len(all) > 0 && b.opt.Omitted != nil {
		b.opt.Omitted(all)
	}
	if len(empty) > 0 {
		b.warn("not drawn, because nothing is drawn in them: " + strings.Join(empty, ", "))
	}
	if len(other) > 0 {
		b.warn("not drawn: " + strings.Join(other, ", "))
	}
}
