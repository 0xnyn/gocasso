package graph

import "slices"

// Groups returns the groups of names that can all reach each other over next, the
// strongly connected components, a name alone being a group of one. A group comes
// after all that its members lead to. Names that next returns and that are not in
// names are left out.
//
// It takes time and memory in proportion to the names and links, and does not
// call itself, so no graph is too deep for it (Tarjan's algorithm).
func Groups(names []string, next func(string) []string) [][]string {
	at := make(map[string]int, len(names))
	for i, n := range names {
		at[n] = i
	}
	const unseen = -1
	number, low := make([]int, len(names)), make([]int, len(names))
	for i := range number {
		number[i] = unseen
	}
	open := make([]bool, len(names))
	type visit struct {
		node  int
		links []string
	}
	var found [][]string
	var stack []int
	var path []visit
	count := 0
	enter := func(i int) {
		number[i], low[i], open[i] = count, count, true
		count++
		stack = append(stack, i)
		path = append(path, visit{i, next(names[i])})
	}
	for start := range names {
		if number[start] != unseen || at[names[start]] != start {
			continue
		}
		enter(start)
		for len(path) > 0 {
			v := &path[len(path)-1]
			if len(v.links) > 0 {
				to, ok := at[v.links[0]]
				v.links = v.links[1:]
				switch {
				case !ok:
				case number[to] == unseen:
					enter(to)
				case open[to]:
					low[v.node] = min(low[v.node], number[to])
				}
				continue
			}
			node := v.node
			path = path[:len(path)-1]
			if len(path) > 0 {
				around := path[len(path)-1].node
				low[around] = min(low[around], low[node])
			}
			if low[node] != number[node] {
				continue
			}
			var group []string
			for {
				last := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				open[last] = false
				group = append(group, names[last])
				if last == node {
					break
				}
			}
			slices.Reverse(group)
			found = append(found, group)
		}
	}
	return found
}

// ancestorChunk is how many boxes [OuterBoxes] looks at in one round: more take
// more memory, fewer more rounds.
const ancestorChunk = 64 * 64

// OuterBoxes finds, for the nodes that several boxes list, those of their boxes
// that are around another of them, directly or not. parents has the boxes that
// list each node. Boxes that contain each other are all around each other.
//
// Following every box outwards anew takes time and memory by the square of the
// depth. Here the boxes around are passed on inwards, some thousand at a time, as
// bits.
func OuterBoxes(parents *Graph) map[string]map[string]bool {
	var several, boxes []string
	isBox := map[string]bool{}
	for node, in := range parents.All() {
		if in.Len() > 1 {
			several = append(several, node)
		}
		for _, box := range in.All() {
			if !isBox[box] {
				isBox[box] = true
				boxes = append(boxes, box)
			}
		}
	}
	outer := map[string]map[string]bool{}
	if len(several) == 0 {
		return outer
	}
	groups := Groups(boxes, func(box string) []string { return parents.Get(box).Slice() })
	groupOf := make(map[string]int, len(boxes))
	inOrder := make([]string, 0, len(boxes))
	place := make(map[string]int, len(boxes))
	circle := make([]bool, len(groups))
	links := make([][]int, len(groups)) // groups directly around a group
	for i, group := range groups {
		for _, box := range group {
			groupOf[box] = i
			place[box] = len(inOrder)
			inOrder = append(inOrder, box)
		}
	}
	for i, group := range groups {
		circle[i] = len(group) > 1
		for _, box := range group {
			for _, p := range parents.Get(box).All() {
				if g := groupOf[p]; g != i {
					links[i] = append(links[i], g)
				} else {
					circle[i] = true
				}
			}
		}
		slices.Sort(links[i])
		links[i] = slices.Compact(links[i])
	}
	buffer := make([]uint64, 2*len(groups)*((min(ancestorChunk, len(inOrder))+63)/64))
	for from := 0; from < len(inOrder); from += ancestorChunk {
		chunk := inOrder[from:min(from+ancestorChunk, len(inOrder))]
		words := (len(chunk) + 63) / 64
		all := buffer[:2*words*len(groups)]
		clear(all)
		own := func(g int) []uint64 { return all[2*g*words : (2*g+1)*words] }        // the members of a group
		around := func(g int) []uint64 { return all[(2*g+1)*words : (2*g+2)*words] } // what is around it
		for i, box := range chunk {
			own(groupOf[box])[i/64] |= 1 << (i % 64)
		}
		for g := range groups { // the outer ones come first
			bitsOf := around(g)
			if circle[g] {
				merge(bitsOf, own(g))
			}
			for _, p := range links[g] {
				merge(bitsOf, own(p))
				merge(bitsOf, around(p))
			}
		}
		sum := make([]uint64, words)
		for _, node := range several {
			clear(sum)
			for _, box := range parents.Get(node).All() {
				merge(sum, around(groupOf[box]))
			}
			for _, box := range parents.Get(node).All() {
				i := place[box] - from
				if i < 0 || i >= len(chunk) || sum[i/64]&(1<<(i%64)) == 0 {
					continue
				}
				if outer[node] == nil {
					outer[node] = map[string]bool{}
				}
				outer[node][box] = true
			}
		}
	}
	return outer
}

func merge(into, from []uint64) {
	for i, w := range from {
		into[i] |= w
	}
}

// Depth returns how many boxes are inside each other at most, and the innermost
// of them. Of two boxes that list each other the outer kind of the provider is
// around the other, or else the first; boxes in a longer circle all count.
func Depth(g *Graph) (depth int, innermost string) {
	rank := map[string]int{}
	for _, types := range groupNodes {
		for i, t := range types {
			rank[t] = i + 1
		}
	}
	var boxes []string
	kind, at := map[string]int{}, map[string]int{}
	for node, links := range g.All() {
		if r := rank[TypeOf(node)]; r > 0 {
			kind[node], at[node] = r, len(boxes)
			if links.Len() > 0 {
				boxes = append(boxes, node)
			}
		}
	}
	lists := make(map[[2]string]bool, len(boxes))
	inside := make(map[string][]string, len(boxes))
	for _, box := range boxes {
		for _, m := range g.Get(box).All() {
			if kind[m] > 0 && m != box {
				lists[[2]string{box, m}] = true
			}
		}
	}
	for _, box := range boxes {
		for _, m := range g.Get(box).All() {
			if kind[m] == 0 || m == box {
				continue
			}
			first := kind[box] < kind[m] || kind[box] == kind[m] && at[box] < at[m]
			if !first && lists[[2]string{m, box}] {
				continue // the other one is around this
			}
			inside[box] = append(inside[box], m)
		}
	}
	names := boxes
	for _, box := range boxes {
		for _, m := range inside[box] {
			if _, ok := inside[m]; !ok && g.Get(m).Len() == 0 {
				inside[m] = nil
				names = append(names, m)
			}
		}
	}
	type level struct {
		depth int
		name  string
	}
	levels := make(map[string]level, len(names))
	var most level
	for _, group := range Groups(names, func(n string) []string { return inside[n] }) {
		below := level{0, group[0]}
		for _, box := range group { // what is inside comes first
			for _, m := range inside[box] {
				if l := levels[m]; l.depth > below.depth {
					below = l
				}
			}
		}
		below.depth += len(group)
		for _, box := range group {
			levels[box] = below
		}
		if below.depth > most.depth {
			most = below
		}
	}
	return most.depth, most.name
}
