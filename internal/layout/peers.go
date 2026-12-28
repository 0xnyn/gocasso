package layout

import (
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/scene"
)

// An engine that ranks boxes by their edges puts the target of an edge below
// its source. Between containers that belong side by side, such as the zones of
// a region, that turns a row into a tower. Such edges are best left out of the
// ranking and routed afterwards, by package adjust.

// peers returns the sibling containers of one kind that an edge joins, or
// joins the content of.
func peers(s *scene.Scene, e scene.Edge) (a, b int, ok bool) {
	a, b = s.Diverge(e.From, e.To)
	x, y := &s.Boxes[a], &s.Boxes[b]
	return a, b, a != b && x.Kind == scene.Container && y.Kind == scene.Container && x.Class == y.Class
}

// tiered reports whether containers of a class can be the tiers of a system,
// for which one below the other is the usual picture: subnets and logical
// groups. Zones, regions, accounts and networks are not.
func tiered(class string) bool {
	for _, part := range []string{"Subnet", "SubNetwork", "Generic", "Logical", "Shared", "SecurityGroup", "NSG"} {
		if strings.Contains(class, part) {
			return true
		}
	}
	return false
}

func beforeCopy(name string) string {
	name, _, _ = strings.Cut(name, "~")
	return name
}

// Unranked returns, for each edge, whether it should be left out of the
// ranking: those within a row, and others between peers. With keepTiers, edges between tiers stay in as long as they do not
// go round in circles; without, all edges between containers of one kind are
// left out.
func Unranked(s *scene.Scene, keepTiers bool) []bool {
	out := make([]bool, len(s.Edges))
	next := map[int][]int{} // from tier to tier
	row := map[int]int{}
	for i, list := range Rows(s) {
		for _, box := range list {
			row[box] = i + 1
		}
	}
	for i, e := range s.Edges {
		a, b, ok := peers(s, e)
		if a != b && row[a] > 0 && row[a] == row[b] {
			out[i] = true
			continue
		}
		if !ok {
			continue
		}
		x, y := &s.Boxes[a], &s.Boxes[b]
		if keepTiers && tiered(x.Class) && beforeCopy(x.Name) != beforeCopy(y.Name) {
			next[a] = append(next[a], b)
		} else {
			out[i] = true
		}
	}
	reaches := func(from, to int) bool {
		seen := map[int]bool{from: true}
		for queue := []int{from}; len(queue) > 0; queue = queue[1:] {
			for _, n := range next[queue[0]] {
				if n == to {
					return true
				}
				if !seen[n] {
					seen[n] = true
					queue = append(queue, n)
				}
			}
		}
		return false
	}
	for i, e := range s.Edges {
		if a, b, ok := peers(s, e); ok && !out[i] && reaches(b, a) {
			out[i] = true
		}
	}
	return out
}

// Gap is the space to leave between the children of a container, or of the page
// for -1: more if there will be lines between them that the engine does not
// know, or labels on such lines.
func Gap(s *scene.Scene, unranked []bool) func(parent int) float64 {
	lines, label := map[int]int{}, map[int]float64{}
	for i, e := range s.Edges {
		if !unranked[i] && e.Kind == scene.Flow {
			continue
		}
		a, _ := s.Diverge(e.From, e.To)
		p := s.Boxes[a].Parent
		lines[p]++
		if e.Kind == scene.GroupLink {
			label[p] = max(label[p], e.Label.W, e.Label.H)
		}
	}
	return func(parent int) float64 {
		gap := NodeGap
		if n := lines[parent]; n > 2 {
			gap += float64(LineGap / 2 * float64(min(n-2, 8)))
		}
		if l := label[parent]; l > 0 {
			gap = max(gap, l+50)
		}
		return gap
	}
}

// mostInRow is the longest row; a larger group than fits on a page is left to
// the engine.
const mostInRow = 5

// Rows returns the groups of siblings that must be side by side whatever leads
// to them, in the order from left to right: the zones of a network, regions, and
// containers whose networks are joined by peerings.
func Rows(s *scene.Scene) [][]int {
	siblings := map[[2]string][]int{}
	var order [][2]string
	for i, b := range s.Boxes {
		if b.Kind != scene.Container || !inRow(b.Class) {
			continue
		}
		parent := ""
		if b.Parent >= 0 {
			parent = s.Boxes[b.Parent].ID
		}
		key := [2]string{parent, b.Class}
		if siblings[key] == nil {
			order = append(order, key)
		}
		siblings[key] = append(siblings[key], i)
	}
	var rows [][]int
	taken := map[int]bool{}
	for _, key := range order {
		if n := len(siblings[key]); n > 1 && n <= mostInRow {
			rows = append(rows, siblings[key])
			for _, i := range siblings[key] {
				taken[i] = true
			}
		}
	}
	for _, group := range linked(s) {
		if len(group) <= mostInRow && !slices.ContainsFunc(group, func(i int) bool { return taken[i] }) {
			rows = append(rows, group)
		}
	}
	return rows
}

// linked returns the groups of sibling containers that peerings join, directly
// or through what is in them. The one with the most peerings, the hub, is in
// the middle, so that every spoke of a small network is beside it or one
// further away.
func linked(s *scene.Scene) [][]int {
	next := map[int][]int{}
	for _, e := range s.Edges {
		if e.Kind != scene.GroupLink {
			continue
		}
		if a, b := s.Diverge(e.From, e.To); a != b && !slices.Contains(next[a], b) {
			next[a], next[b] = append(next[a], b), append(next[b], a)
		}
	}
	var groups [][]int
	seen := map[int]bool{}
	for i := range s.Boxes {
		if seen[i] || len(next[i]) == 0 {
			continue
		}
		seen[i] = true
		group, hub := []int{i}, i
		for k := 0; k < len(group); k++ {
			for _, n := range next[group[k]] {
				if !seen[n] {
					seen[n] = true
					group = append(group, n)
				}
			}
		}
		slices.Sort(group)
		for _, b := range group {
			if len(next[b]) > len(next[hub]) {
				hub = b
			}
		}
		if len(next[hub]) > 1 {
			group = slices.DeleteFunc(group, func(b int) bool { return b == hub })
			group = slices.Insert(group, (len(group)+1)/2, hub)
		}
		groups = append(groups, group)
	}
	return groups
}

func inRow(class string) bool {
	switch class {
	case "AvailabilityZone", "RegionGroup", "RegionZone":
		return true
	}
	return false
}
