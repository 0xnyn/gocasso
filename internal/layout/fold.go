package layout

import (
	"cmp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/scene"
)

// A long chain of resources from top to bottom makes a page that is much higher
// than wide, and has to be shown small. As a text does, it can go on in a second
// column.

// Fold says that some children of a container, or of the page if Box is -1, go
// into a second column beside the others: on the right, or for an Aside where
// lines are shorter.
type Fold struct {
	Box int
	// Aside is set if the second column is not the continuation of the first, but
	// something that can as well be beside it, such as shared services.
	Aside  bool
	second map[int]bool
}

// Column returns 1 for the children in the second column, else 0.
func (f Fold) Column(child int) int {
	if f.second[child] {
		return 1
	}
	return 0
}

// Splits reports whether two boxes are in different columns.
func (f Fold) Splits(s *scene.Scene, a, b int) bool {
	a, b = s.Diverge(a, b)
	return a != b && s.Boxes[a].Parent == f.Box && f.second[a] != f.second[b]
}

// partsTiers reports whether a line leads from a tier in one column to one in the
// other. People read tiers in their order, from top to bottom.
func (f Fold) partsTiers(s *scene.Scene) bool {
	return slices.ContainsFunc(s.Edges, func(e scene.Edge) bool {
		a, b, ok := peers(s, e)
		return ok && tiered(s.Boxes[a].Class) && beforeCopy(s.Boxes[a].Name) != beforeCopy(s.Boxes[b].Name) && f.Splits(s, a, b)
	})
}

// Price is by how much a fold must make up for the lines that go from one column
// to the other, which are long and cross others.
func (f Fold) Price(s *scene.Scene) float64 {
	n := 0
	for _, e := range s.Edges {
		if f.Splits(s, e.From, e.To) {
			n++
		}
	}
	return 1 + float64(0.05*float64(n))
}

// Across returns unranked with the edges from one column to the other added.
func Across(s *scene.Scene, f Fold, unranked []bool) []bool {
	out := slices.Clone(unranked)
	for i, e := range s.Edges {
		if f.Splits(s, e.From, e.To) {
			out[i] = true
		}
	}
	return out
}

// The footer and the legend are side by side if they are not wider than the
// diagram or FurnitureRow, with FurnitureGap between them.
const (
	FurnitureGap = 60.0
	FurnitureRow = 1600.0
)

// Page returns about the size of the finished page: the layout with title,
// footer and legend.
func Page(s *scene.Scene, g *Geometry) (w, h float64) {
	below := s.Footer.W + s.Legend.W
	if !s.Footer.Empty() && !s.Legend.Empty() {
		if below += FurnitureGap; below > max(g.W, FurnitureRow) { // one below the other
			below = max(s.Footer.W, s.Legend.W)
			h += min(s.Footer.H, s.Legend.H) + FurnitureGap/2
		}
	}
	w, h = max(g.W, s.Title.W, below)+120, h+g.H+120
	if !s.Title.Empty() {
		h += s.Title.H + 50
	}
	if below := max(s.Footer.H, s.Legend.H); below > 0 {
		h += below + 60
	}
	return w, h
}

// Tall reports whether the page of a layout is much higher than wide.
func Tall(s *scene.Scene, g *Geometry) bool {
	w, h := Page(s, g)
	return h > 1.6*w
}

// foldable reports whether the content of a container may be in two columns:
// the cloud, projects, regions, networks and the like. Zones and subnets are
// small, and the places in them mean something.
func foldable(b *scene.Box) bool {
	if b.Kind != scene.Container || b.Class == "AvailabilityZone" {
		return false
	}
	return !tiered(b.Class) || strings.Contains(b.Class, "Generic")
}

// FoldTall finds the best place to fold a layout that is too high, if there is
// one that promises a clearly smaller page. A small page can be read as it is.
func FoldTall(s *scene.Scene, g *Geometry) (Fold, bool) {
	const high = 2400 // points; on a screen it is half as many pixels
	w, h := Page(s, g)
	if h <= high || !Tall(s, g) {
		return Fold{}, false
	}
	unit := units(s)
	best, found, bestSize := Fold{}, false, 0.85*max(w/proportions, h)
	for box := range s.Boxes {
		if !foldable(&s.Boxes[box]) {
			continue
		}
		groups := inRows(g, unit, s.Boxes[box].Children)
		for k := 1; k < len(groups); k++ {
			if f, size := split(s, box, groups, k, w, h); size > 0 && size < bestSize {
				best, found, bestSize = f, true, size
			}
		}
	}
	return best, found
}

// proportions are those of a page that suits a screen.
const proportions = 1.5

// group is what stays together in a fold: a box, or a row of [Rows].
type group struct {
	at      scene.Rect
	members []int
}

// units returns for the members of each row the first of them.
func units(s *scene.Scene) map[int]int {
	unit := map[int]int{}
	for _, row := range Rows(s) {
		for _, i := range row {
			unit[i] = row[0]
		}
	}
	return unit
}

// inRows returns the groups that some siblings form, from top to bottom.
func inRows(g *Geometry, unit map[int]int, siblings []int) []*group {
	byUnit := map[int]*group{}
	var groups []*group
	for _, c := range siblings {
		u, ok := unit[c]
		if !ok {
			u = c
		}
		if byUnit[u] == nil {
			byUnit[u] = &group{}
			groups = append(groups, byUnit[u])
		}
		byUnit[u].at = byUnit[u].at.Union(g.Boxes[c])
		byUnit[u].members = append(byUnit[u].members, c)
	}
	slices.SortStableFunc(groups, func(a, b *group) int { return cmp.Compare(a.at.Y, b.at.Y) })
	return groups
}

func fold(box int, second ...*group) Fold {
	f := Fold{Box: box, second: map[int]bool{}}
	for _, x := range second {
		for _, c := range x.members {
			f.second[c] = true
		}
	}
	return f
}

func around(groups []*group) scene.Rect {
	var r scene.Rect
	for _, x := range groups {
		r = r.Union(x.at)
	}
	return r
}

// split puts the groups from k on into the second column, and returns about the
// size of a page of w by h then, with the price of the fold. The size is 0 if
// that is not between two rows.
func split(s *scene.Scene, box int, groups []*group, k int, w, h float64) (Fold, float64) {
	all, top, bottom := around(groups), around(groups[:k]), around(groups[k:])
	if top.Bottom() > bottom.Y {
		return Fold{}, 0
	}
	wider := max(0, top.W+bottom.W+2*NodeGap-all.W)
	lower := all.H - max(top.H, bottom.H)
	f := fold(box, groups[k:]...)
	return f, max((w+wider)/proportions, h-lower) * f.Price(s)
}

// Columns returns the ways to put a part of a container, or of the page, beside
// the rest of it that promise a smaller page, the best first: folds, and single
// boxes that move to the side.
func Columns(s *scene.Scene, g *Geometry) []Fold {
	w, h := Page(s, g)
	unit := units(s)
	type choice struct {
		Fold
		size float64
	}
	var list []choice
	now := max(w/proportions, h)
	add := func(f Fold, size float64) {
		if size > 0 && size < now && !f.partsTiers(s) {
			list = append(list, choice{f, size})
		}
	}
	try := func(box int, children []int) {
		groups := inRows(g, unit, children)
		for k := 1; k < len(groups); k++ {
			f, size := split(s, box, groups, k, w, h)
			add(f, size)
		}
		if len(groups) < 3 {
			return // the same as a fold
		}
		for i, x := range groups {
			rest := around(slices.Concat(groups[:i], groups[i+1:]))
			// The rows of what is left close up.
			gone := 0.0
			for _, y := range groups {
				if y != x && y.at.Y < x.at.Bottom() && x.at.Y < y.at.Bottom() {
					gone = max(gone, min(x.at.Bottom(), y.at.Bottom())-max(x.at.Y, y.at.Y))
				}
			}
			all := around(groups)
			left := max(x.at.H, all.H-max(0, x.at.H-gone+LayerGap))
			f := fold(box, x)
			f.Aside = true
			add(f, max((w+max(0, rest.W+x.at.W+2*NodeGap-all.W))/proportions, h-(all.H-left))*f.Price(s))
		}
	}
	var top []int
	for i := range s.Boxes {
		if s.Boxes[i].Parent < 0 {
			top = append(top, i)
		}
		if foldable(&s.Boxes[i]) {
			try(i, s.Boxes[i].Children)
		}
	}
	try(-1, top)
	slices.SortStableFunc(list, func(a, b choice) int { return cmp.Compare(a.size, b.size) })
	out := make([]Fold, len(list))
	for i, c := range list {
		out[i] = c.Fold
	}
	return out
}
