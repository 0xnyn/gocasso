package measure

import (
	"slices"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/scene"
)

// zones compares the zones of each row that hold the same things.
func (r *Report) zones(s *scene.Scene, g *layout.Geometry) {
	for _, row := range layout.Rows(s) {
		if !layout.Named(s, row) {
			continue
		}
		content, kind := make([][]int, len(row)), make([]string, len(row))
		for i, zone := range row {
			content[i], kind[i] = layout.Content(s, zone)
		}
		for i := range row {
			for j := range i {
				if kind[i] != kind[j] || len(content[i]) < 2 {
					continue
				}
				r.ZonePairs++
				if !alike(s, g, content[i], content[j]) {
					r.ZoneMixed++
				}
			}
		}
	}
}

// alike reports whether two lists of boxes, of which those at the same index
// correspond, have the same arrangement or one that is its mirror image: what is
// above, below or beside what.
func alike(s *scene.Scene, g *layout.Geometry, a, b []int) bool {
	same, mirrored := true, true
	for i := range a {
		for j := range i {
			if s.Within(a[i], a[j]) || s.Within(a[j], a[i]) {
				continue
			}
			x, y := side(g.Boxes[a[i]], g.Boxes[a[j]])
			u, v := side(g.Boxes[b[i]], g.Boxes[b[j]])
			if y != v {
				return false
			}
			same, mirrored = same && x == u, mirrored && x == -u
		}
	}
	return same || mirrored
}

// side is where b is, seen from a: -1 left or above, 1 right or below, 0 neither.
// Boxes in one row have only the first, others only the second.
func side(a, b scene.Rect) (x, y int) {
	switch {
	case b.Y >= a.Bottom():
		return 0, 1
	case b.Bottom() <= a.Y:
		return 0, -1
	case b.X >= a.Right():
		return 1, 0
	case b.Right() <= a.X:
		return -1, 0
	}
	return 0, 0
}

// upstream counts the nodes all of whose lines lead out of their container and
// down past its lower border, while there is something below them in it that is
// not such a node; and the same upwards.
func upstream(s *scene.Scene, g *layout.Geometry) int {
	const above, below = 1, 2
	leads := make([]int, len(s.Boxes)) // where all lines lead; -1 is not all to one side
	for _, e := range s.Edges {
		for _, x := range [][2]int{{e.From, e.To}, {e.To, e.From}} {
			i, other := x[0], g.Boxes[x[1]]
			p := s.Boxes[i].Parent
			to := -1
			switch {
			case p < 0 || s.Within(x[1], p):
			case other.Y >= g.Boxes[p].Bottom():
				to = below
			case other.Bottom() <= g.Boxes[p].Y:
				to = above
			}
			if leads[i] == 0 {
				leads[i] = to
			} else if leads[i] != to {
				leads[i] = -1
			}
		}
	}
	n := 0
	for i, b := range s.Boxes {
		if b.Kind != scene.Node || leads[i] <= 0 {
			continue
		}
		if slices.ContainsFunc(s.Boxes[b.Parent].Children, func(j int) bool {
			if j == i || leads[j] == leads[i] {
				return false
			}
			if leads[i] == below {
				return g.Boxes[j].Y >= g.Boxes[i].Bottom()
			}
			return g.Boxes[j].Bottom() <= g.Boxes[i].Y
		}) {
			n++
		}
	}
	return n
}
