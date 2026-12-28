package layout

import (
	"cmp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/scene"
)

// Named reports whether a row of [Rows] is one of zones or regions, which people
// expect in the order of their names. Other rows have a hub in the middle.
func Named(s *scene.Scene, row []int) bool { return len(row) > 0 && inRow(s.Boxes[row[0]].Class) }

// ByName returns the boxes in the order of their captions, with 2 before 10. Boxes
// with one name stay as they are.
func ByName(s *scene.Scene, row []int) []int {
	row = slices.Clone(row)
	slices.SortStableFunc(row, func(a, b int) int { return natural(s.Boxes[a].Label, s.Boxes[b].Label) })
	return row
}

// InOrder reports whether all zones and regions are in the order of their names
// from left to right.
func InOrder(s *scene.Scene, g *Geometry) bool {
	for _, row := range Rows(s) {
		if !Named(s, row) {
			continue
		}
		slices.SortStableFunc(row, func(a, b int) int { return cmp.Compare(g.Boxes[a].X, g.Boxes[b].X) })
		if !slices.Equal(row, ByName(s, row)) {
			return false
		}
	}
	return true
}

// natural compares texts, and the numbers in them by value.
func natural(a, b string) int {
	digits := func(s string) int {
		n := 0
		for n < len(s) && s[n] >= '0' && s[n] <= '9' {
			n++
		}
		return n
	}
	for a != "" && b != "" {
		if n, m := digits(a), digits(b); n > 0 && m > 0 {
			x, y := strings.TrimLeft(a[:n], "0"), strings.TrimLeft(b[:m], "0")
			if c := cmp.Or(cmp.Compare(len(x), len(y)), cmp.Compare(x, y)); c != 0 {
				return c
			}
			a, b = a[n:], b[m:]
			continue
		}
		if a[0] != b[0] {
			return cmp.Compare(a[0], b[0])
		}
		a, b = a[1:], b[1:]
	}
	return cmp.Compare(len(a), len(b))
}

// Crossings counts how often the routes of a geometry cross. Lines without a route
// are not counted.
func Crossings(g *Geometry) int {
	n := 0
	for i := range g.Routes {
		p := g.Routes[i].Points
		for j := range i {
			q := g.Routes[j].Points
			for k := 1; k < len(p); k++ {
				for l := 1; l < len(q); l++ {
					if cross(p[k-1], p[k], q[l-1], q[l]) {
						n++
					}
				}
			}
		}
	}
	return n
}

// cross reports whether a horizontal and a vertical segment cross.
func cross(a, b, c, d scene.Point) bool {
	if (a.Y == b.Y) == (c.Y == d.Y) {
		return false
	}
	if a.Y != b.Y {
		a, b, c, d = c, d, a, b
	}
	return c.X > min(a.X, b.X) && c.X < max(a.X, b.X) && a.Y > min(c.Y, d.Y) && a.Y < max(c.Y, d.Y)
}
