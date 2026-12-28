package layered

import (
	"slices"

	"github.com/0xnyn/gocasso/internal/layout"
)

// Zones that hold the same things are easier to compare if these are at the same
// places in each, or at those of the mirror image. One zone is arranged as its
// lines want it, and the others follow it.

// twins says how zones with the same content are arranged. The zero value leaves
// each to itself.
type twins struct {
	on     bool
	leader int  // which zone of a group the others follow
	mirror bool // those in the right half of the row are mirrored
}

// leader is the cell that another follows.
type leader struct {
	*cell
	kid      []int // the kid of the follower for each of the leader's
	mirrored bool
}

// ranks returns the layers of the leader's kids for those of the follower.
func (l leader) ranks() []int {
	rank := make([]int, len(l.kid))
	for v, w := range l.kid {
		rank[w] = l.rank[v]
	}
	return rank
}

// alike returns the groups of zones side by side that hold the same things, with
// what is in them: boxes at the same index correspond.
func alike(t *tree) (groups [][][]int) {
	for _, row := range layout.Rows(t.s) {
		if !layout.Named(t.s, row) {
			continue
		}
		if t.p.ordered {
			row = layout.ByName(t.s, row)
		}
		byKind := map[string]int{}
		for _, zone := range row {
			in, kind := layout.Content(t.s, zone)
			if len(in) < 2 {
				continue
			}
			i, ok := byKind[kind]
			if !ok {
				i = len(groups)
				byKind[kind] = i
				groups = append(groups, nil)
			}
			groups[i] = append(groups[i], append([]int{zone}, in...))
		}
	}
	return slices.DeleteFunc(groups, func(g [][]int) bool { return len(g) < 2 })
}

// follow finds the leader of each cell in the plan, and puts leaders first.
func (t *tree) follow() {
	if !t.p.twins.on {
		return
	}
	t.lead = map[*cell]leader{}
	for _, group := range alike(t) {
		first := t.p.twins.leader % len(group)
		for i, zone := range group {
			if i == first {
				continue
			}
			mirrored := t.p.twins.mirror && (2*i >= len(group)) != (2*first >= len(group))
			twin := map[*cell]*cell{}
			for k, box := range group[first] {
				twin[t.cells[box]] = t.cells[zone[k]]
			}
			for a, b := range twin {
				if l, ok := pairKids(a, b, twin); ok {
					l.mirrored = mirrored
					t.lead[b] = l
				}
			}
		}
	}
	// Leaders before followers, and otherwise as before: children before parents.
	depth := func(c *cell) int {
		n := 0
		for ; c != nil; c = c.parent {
			n++
		}
		return n
	}
	slices.SortStableFunc(t.order, func(a, b *cell) int {
		if d := depth(b) - depth(a); d != 0 {
			return d
		}
		_, x := t.lead[a]
		_, y := t.lead[b]
		switch {
		case x == y:
			return 0
		case y:
			return -1
		}
		return 1
	})
}

// pairKids says which kid of b corresponds to each of a. That is only of use for
// cells in layers that have no frames in them.
func pairKids(a, b *cell, twin map[*cell]*cell) (leader, bool) {
	if a.row || b.row || len(a.kids) == 0 || len(a.kids) != len(b.kids) {
		return leader{}, false
	}
	l := leader{cell: a, kid: make([]int, len(a.kids))}
	for i, k := range a.kids {
		if k.box < 0 || twin[k] == nil || twin[k].parent != b {
			return leader{}, false
		}
		l.kid[i] = twin[k].at
	}
	return l, true
}

// imitate sorts the kids in each layer like those of the leader. What else is in a
// layer, places for long lines to pass, stays where it is.
func (sh *sheet) imitate(l leader) {
	for i, layer := range sh.layers {
		want := make([]int, len(l.order[i]))
		for k, v := range l.order[i] {
			want[k] = l.kid[v]
		}
		if l.mirrored {
			slices.Reverse(want)
		}
		n := 0
		for k, v := range layer {
			if sh.v[v].kid >= 0 {
				layer[k] = want[n] // vertex i is kid i
				n++
			}
		}
		sh.pack(layer)
	}
}
