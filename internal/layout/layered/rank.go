package layered

import (
	"slices"

	"github.com/0xnyn/gocasso/internal/scene"
)

// arc is what matters of the links between two kids for their layers.
type arc struct {
	from, to int
	weight   float64
}

// ranks puts the kids of a cell in layers, so that lines lead down and are short.
// It also returns which of them have such lines.
func (c *cell) ranks(wrap bool, s *scene.Scene) (ranks []int, placed []bool) {
	n := len(c.kids)
	arcs := c.arcs()
	out := make([][]int, n) // indexes of arcs
	in := make([][]int, n)
	for i, a := range arcs {
		out[a.from] = append(out[a.from], i)
		in[a.to] = append(in[a.to], i)
	}
	// Every arc leads to a kid with a higher number in this order.
	order := topological(n, arcs, out, in)
	rank := make([]int, n)
	for _, v := range order {
		for _, i := range in[v] {
			rank[v] = max(rank[v], rank[arcs[i].from]+1)
		}
	}
	// The longest way puts all that nothing leads to in the first layer. Move
	// each kid towards the side where it has more lines.
	most := slices.Max(rank)
	for range 2 * n {
		moved := false
		for _, v := range slices.Backward(order) {
			lo, hi, pull := 0, most, 0.0
			for _, i := range in[v] {
				lo = max(lo, rank[arcs[i].from]+1)
				pull -= arcs[i].weight
			}
			for _, i := range out[v] {
				hi = min(hi, rank[arcs[i].to]-1)
				pull += arcs[i].weight
			}
			to := rank[v]
			switch {
			case pull > 0 && len(out[v]) > 0:
				to = hi
			case pull < 0 && len(in[v]) > 0:
				to = lo
			}
			if to != rank[v] {
				rank[v], moved = to, true
			}
		}
		if !moved {
			break
		}
	}
	c.grid(rank, in, out, s)
	if wrap {
		wrapWide(rank, out)
	}
	placed = make([]bool, n)
	for v := range placed {
		placed[v] = len(in[v])+len(out[v]) > 0
	}
	return compact(rank), placed
}

// sink puts nodes whose lines all lead out of the cell in the last layer if they
// go down from there, and in the first if they go up, by where the boxes were the
// last time.
func (t *tree) sink(c *cell) {
	c.rank = c.usual
	if t.page == nil || c.box < 0 {
		return
	}
	const above, below = 1, 2
	leads := make([]int, len(c.kids)) // or -1: not all to one side
	area := t.page[c.box]
	for _, l := range c.links {
		if !l.hint {
			leads[l.from], leads[l.to] = -1, -1
		}
	}
	for _, e := range c.leaves {
		to, r := -1, t.page[e.other]
		switch {
		case r.Y >= area.Bottom():
			to = below
		case r.Bottom() <= area.Y:
			to = above
		}
		if leads[e.kid] == 0 {
			leads[e.kid] = to
		} else if leads[e.kid] != to {
			leads[e.kid] = -1
		}
	}
	var down []int
	rank := slices.Clone(c.usual)
	most := slices.Max(rank)
	alone := true // only such nodes and other nodes are in the last layer
	for v, k := range c.kids {
		node := k.box >= 0 && t.s.Boxes[k.box].Kind == scene.Node
		switch {
		case node && !c.placed[v] && leads[v] == below:
			down = append(down, v)
		case node && !c.placed[v] && leads[v] == above:
			rank[v] = 0
		case !node && rank[v] == most:
			alone = false
		}
	}
	if len(down) == 0 || len(down) == len(c.kids) {
		c.rank = compact(rank)
		return
	}
	if !alone {
		most++
	}
	for _, v := range down {
		rank[v] = most
	}
	c.rank = compact(rank)
}

// arcs sums the ranked links between each two kids. Of two directions, the one
// with more lines wins, or the one that comes first.
func (c *cell) arcs() []arc {
	at := map[[2]int]int{}
	var arcs []arc
	for _, l := range c.links {
		if !l.ranked {
			continue
		}
		key := [2]int{l.from, l.to}
		i, ok := at[key]
		if !ok {
			i = len(arcs)
			at[key] = i
			arcs = append(arcs, arc{from: l.from, to: l.to})
		}
		if l.hint {
			arcs[i].weight += 0.25
		} else {
			arcs[i].weight++
		}
	}
	return slices.DeleteFunc(slices.Clone(arcs), func(a arc) bool {
		i := at[[2]int{a.from, a.to}]
		j, both := at[[2]int{a.to, a.from}]
		return both && (arcs[j].weight > arcs[i].weight || arcs[j].weight == arcs[i].weight && j < i)
	})
}

// topological sorts the kids along the arcs and turns round those that close a
// circle.
func topological(n int, arcs []arc, out, in [][]int) []int {
	const (
		fresh = iota
		open
		done
	)
	state := make([]int, n)
	var order []int
	var visit func(v int)
	visit = func(v int) {
		state[v] = open
		for _, i := range slices.Clone(out[v]) {
			w := arcs[i].to
			switch state[w] {
			case fresh:
				visit(w)
			case open: // a circle
				arcs[i].from, arcs[i].to = w, v
				out[v] = slices.DeleteFunc(out[v], func(j int) bool { return j == i })
				in[w] = slices.DeleteFunc(in[w], func(j int) bool { return j == i })
				out[w], in[v] = append(out[w], i), append(in[v], i)
			}
		}
		state[v] = done
		order = append(order, v)
	}
	for v := range n { // sources first, so that circles open where one enters
		if len(in[v]) == 0 && state[v] == fresh {
			visit(v)
		}
	}
	for v := range n {
		if state[v] == fresh {
			visit(v)
		}
	}
	slices.Reverse(order)
	return order
}

// How many kids that no line in the cell places are in a row, at least.
const (
	nodesPerRow  = 3
	groupsPerRow = 2
)

// grid spreads the kids without lines in this cell over several layers. Package
// scene/build asks for rows where nothing at all leads to a box; these have lines
// from or to elsewhere.
func (c *cell) grid(rank []int, in, out [][]int, s *scene.Scene) {
	var nodes, groups []int
	for v, k := range c.kids {
		if len(in[v])+len(out[v]) > 0 {
			continue
		}
		if k.box >= 0 && s.Boxes[k.box].Kind == scene.Node {
			nodes = append(nodes, v)
		} else {
			groups = append(groups, v)
		}
	}
	for _, x := range []struct {
		list  []int
		width int
	}{{nodes, nodesPerRow}, {groups, groupsPerRow}} {
		width := x.width
		for width*width < len(x.list) {
			width++
		}
		for i, v := range x.list {
			rank[v] = i / width
		}
	}
}

// wrapWide moves some of the ends of lines out of a layer that has many, into one
// of their own below it.
func wrapWide(rank []int, out [][]int) {
	const wide = 5
	for layer := 0; layer <= slices.Max(rank); layer++ {
		var ends []int
		all := 0
		for v := range rank {
			if rank[v] == layer {
				all++
				if len(out[v]) == 0 {
					ends = append(ends, v)
				}
			}
		}
		if all < wide || len(ends) < 2 {
			continue
		}
		for v := range rank {
			if rank[v] > layer {
				rank[v]++
			}
		}
		keep := (all+1)/2 - (all - len(ends))
		for i, v := range ends {
			if i >= max(keep, 0) {
				rank[v]++
			}
		}
		layer++
	}
}

// compact leaves no layer empty.
func compact(rank []int) []int {
	used := slices.Clone(rank)
	slices.Sort(used)
	used = slices.Compact(used)
	for v, r := range rank {
		rank[v], _ = slices.BinarySearch(used, r)
	}
	return rank
}
