package layered

import (
	"slices"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/scene"
)

// plan is what is decided before boxes are placed.
type plan struct {
	unranked []bool        // edges that say nothing about what is above what
	folds    []layout.Fold // for different containers
	ordered  bool          // zones and regions are in the order of their names
	wrap     bool          // wide rows continue below
	median   bool          // rows are sorted by medians, not means
	pull     float64       // how much lines that leave a container count in it
	room     float64       // more space between boxes than usual
	start    uint64        // if not 0, the order from which sorting begins is another
	twins    twins         // how zones with the same content are arranged
}

// cell is a box, or a frame that only arranges boxes and is not drawn.
type cell struct {
	box    int // index in the scene, or -1 for a frame
	parent *cell
	at     int // index in parent.kids
	kids   []*cell
	row    bool // kids are side by side
	free   bool // and may change places

	x, y, w, h        float64 // relative to the parent
	least             float64 // width
	top, side, bottom float64 // around the content
	gap               float64 // between kids

	links  []link  // between kids
	leaves []exit  // lines from in here to elsewhere
	rank   []int   // the layer of each kid
	usual  []int   // the same as far as only lines between kids count
	placed []bool  // for each kid, whether such lines place it
	order  [][]int // the kids of each layer from left to right, once arranged
}

// link is a line between two kids of a cell, or between what is in them.
type link struct {
	from, to int // kids
	a, b     int // boxes at the ends, a in from
	ranked   bool
	hint     bool
	label    float64 // height
}

// exit is the end of a line that leaves a cell.
type exit struct {
	kid   int
	box   int // in the kid
	other int // elsewhere
}

type tree struct {
	s     *scene.Scene
	p     plan
	root  *cell
	cells []*cell          // by box
	order []*cell          // children before parents
	last  []float64        // the centre of each box on the page, the last time; or nil
	page  []scene.Rect     // where each box was then
	lead  map[*cell]leader // the cells that follow another
	late  func() bool      // whether the time is over
}

func newTree(s *scene.Scene, p plan) *tree {
	t := &tree{s: s, p: p, cells: make([]*cell, len(s.Boxes))}
	usual := layout.Gap(s, p.unranked)
	gap := func(parent int) float64 { return usual(parent) + p.room }
	t.root = &cell{box: -1, gap: gap(-1)}
	for i := range s.Boxes {
		b := &s.Boxes[i]
		c := &cell{box: i, w: b.W, h: b.H}
		if b.Kind == scene.Container {
			c.top, c.bottom = layout.Inside(*b)
			c.side, c.gap, c.least = b.Pad, gap(i), captionWidth(b)
		}
		t.cells[i] = c
	}
	put := func(parent, c *cell) {
		c.parent, c.at = parent, len(parent.kids)
		parent.kids = append(parent.kids, c)
	}
	// The columns of a fold are frames beside each other.
	columns := map[int][2]*cell{}
	for _, f := range p.folds {
		in := t.root
		if f.Box >= 0 {
			in = t.cells[f.Box]
		}
		both := &cell{box: -1, row: true, free: f.Aside, gap: in.gap}
		put(in, both)
		var two [2]*cell
		for i := range two {
			two[i] = &cell{box: -1, gap: in.gap}
			put(both, two[i])
		}
		columns[f.Box] = two
	}
	home := func(i int) *cell {
		parent := s.Boxes[i].Parent
		for _, f := range p.folds {
			if f.Box == parent {
				return columns[parent][f.Column(i)]
			}
		}
		if parent < 0 {
			return t.root
		}
		return t.cells[parent]
	}
	rows := map[int]*cell{}
	members := map[*cell][]int{}
	for _, list := range layout.Rows(s) {
		named := layout.Named(s, list)
		if named && p.ordered {
			list = layout.ByName(s, list)
		}
		r := &cell{box: -1, row: true, free: named && !p.ordered, gap: gap(s.Boxes[list[0]].Parent)}
		members[r] = list
		for _, i := range list {
			rows[i] = r
		}
	}
	for i := range s.Boxes {
		r := rows[i]
		if r == nil {
			put(home(i), t.cells[i])
			continue
		}
		if r.parent == nil {
			put(home(i), r)
			for _, m := range members[r] {
				put(r, t.cells[m])
			}
		}
	}
	for i, e := range s.Edges {
		t.link(e.From, e.To, e.Kind == scene.Flow && !p.unranked[i], false, e.Label.H)
	}
	for _, h := range s.Hints {
		t.link(h.Before, h.After, !slices.ContainsFunc(p.folds, func(f layout.Fold) bool { return f.Splits(s, h.Before, h.After) }), true, 0)
	}
	var walk func(c *cell)
	walk = func(c *cell) {
		for _, k := range c.kids {
			walk(k)
		}
		if len(c.kids) > 0 {
			t.order = append(t.order, c)
			if !c.row {
				c.usual, c.placed = c.ranks(p.wrap, s)
				c.rank = c.usual
			}
		} else if c.box >= 0 && s.Boxes[c.box].Kind == scene.Container {
			c.w, c.h = max(c.w, c.least, layout.NodeGap), max(c.h, c.top+c.bottom, layout.NodeGap)
		}
	}
	walk(t.root)
	t.follow()
	return t
}

// captionWidth is the least width of a container.
func captionWidth(b *scene.Box) float64 {
	w := b.Title.W + 2*b.Title.Inset
	if !b.Badge.Empty() {
		w += b.Badge.W + 30
	}
	return max(b.W, w)
}

// link enters a line where the ways to its ends part, and as one that leaves
// every cell on the way there.
func (t *tree) link(a, b int, ranked, hint bool, label float64) {
	path := func(i int) []*cell {
		var p []*cell
		for c := t.cells[i]; c != nil; c = c.parent {
			p = append(p, c)
		}
		slices.Reverse(p)
		return p
	}
	p, q := path(a), path(b)
	n := 0
	for n < min(len(p), len(q)) && p[n] == q[n] {
		n++
	}
	if n == len(p) || n == len(q) {
		return
	}
	c := p[n-1]
	c.links = append(c.links, link{p[n].at, q[n].at, a, b, ranked && !c.row, hint, label})
	if hint {
		return
	}
	for _, x := range p[n+1:] {
		x.parent.leaves = append(x.parent.leaves, exit{x.at, a, b})
	}
	for _, x := range q[n+1:] {
		x.parent.leaves = append(x.parent.leaves, exit{x.at, b, a})
	}
}

// offset is how far the middle of a box is from the left border of a cell that
// it is in.
func (t *tree) offset(box int, in *cell) float64 {
	b := &t.s.Boxes[box]
	c := t.cells[box]
	x := c.w / 2
	if b.Kind == scene.Node && !b.Body.Empty() {
		x = b.Body.X + float64(b.Body.W/2)
	}
	for ; c != in; c = c.parent {
		x += c.x
	}
	return x
}

// geometry returns where everything is.
func (t *tree) geometry() *layout.Geometry {
	g := layout.New(name, t.s)
	g.W, g.H = t.root.w, t.root.h
	var walk func(c *cell, x, y float64)
	walk = func(c *cell, x, y float64) {
		if c.box >= 0 {
			g.Boxes[c.box] = scene.Rect{X: x, Y: y, W: c.w, H: c.h}
		}
		for _, k := range c.kids {
			walk(k, x+k.x, y+k.y)
		}
	}
	walk(t.root, 0, 0)
	return g
}

// remember keeps the positions for the next time.
func (t *tree) remember() {
	t.page = t.geometry().Boxes
	t.last = make([]float64, len(t.s.Boxes))
	for i := range t.last {
		t.last[i] = t.offset(i, t.root)
	}
}

// left is where a cell was on the page the last time.
func (t *tree) left(c *cell) float64 {
	x := 0.0
	for ; c != nil; c = c.parent {
		x += c.x
	}
	return x
}
