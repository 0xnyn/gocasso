package adjust

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/scene"
)

// The router draws lines of horizontal and vertical segments along a grid: the
// tracks beside each box, and the places on nodes where lines may end. It looks
// for the cheapest way through the grid, one edge at a time. Boxes that an edge
// has nothing to do with are closed to it; what else is in the way costs.
const (
	clearance  = 10.0 // from a box to the nearest line
	firstTrack = 12.0
	tracks     = 3

	bendCost   = 45.0
	crossCost  = 40.0   // another line
	titleCost  = 5000.0 // a caption: only if there is no other way
	borderCost = 6.0    // per point along a border, closer than layout.BorderGap
	shareCost  = 9.0    // per point on, or too close to, another line
	closeBy    = 9.0    // how close that is
	touchCost  = 200.0  // a bend on another line, or a line over another's bend
	touchBy    = 3.0    // how close a bend is to a line that it seems to be on
	stubCost   = 90.0   // an arrowhead right after a bend
	rounds     = 2      // how often edges are routed again, knowing all others

	crowd = 300 // boxes, from which on time matters more

	tooClose = layout.BorderGap - 0.5 // to the border of a container, for a line along it
	inLine   = 20.0                   // for so long it is not seen as one
)

// Reroute gives a route to every edge that has none, and a new one to those
// that run through a node, a container or a caption they have nothing to do
// with. An edge for which there is no way keeps the route it had; one without
// gets a straight line; so do those that are left when the time is over. Then it tries to do better for the lines that cross
// others or turn right before their arrowhead: see [improver].
func Reroute(ctx context.Context, s *scene.Scene, g *layout.Geometry) error {
	return new(Router).Reroute(ctx, s, g)
}

// Router keeps the memory of one call for the next, for engines that route many
// arrangements. The zero value is ready; it is not safe for concurrent use.
type Router struct{ router }

// Reroute is the function of the same name.
func (r *Router) Reroute(ctx context.Context, s *scene.Scene, g *layout.Geometry) error {
	return reroute(ctx, &r.router, s, g, false)
}

// Untangle does the same, and then draws lines that cross again two at a time.
// That takes several times as long, so it is for the picture that is shown, not
// for those that an engine compares.
func Untangle(ctx context.Context, s *scene.Scene, g *layout.Geometry) error {
	return reroute(ctx, new(router), s, g, true)
}

func reroute(ctx context.Context, r *router, s *scene.Scene, g *layout.Geometry, pairs bool) error {
	if err := layout.Stopped(ctx); err != nil {
		return fmt.Errorf("route lines: %w", err)
	}
	if layout.Late(ctx) {
		// Laying the grid alone takes a while for a large scene.
		for i := range s.Edges {
			if len(g.Routes[i].Points) < 2 {
				g.Routes[i] = layout.Route{Points: straight(s, g, i)}
			}
		}
		return nil
	}
	var list []int
	captions := map[int]bool{}
	boxes := newIndex(g.Boxes)
	for i := range s.Edges {
		switch through, title := trespasses(s, g, boxes, i); {
		case len(g.Routes[i].Points) < 2 || through:
			list = append(list, i)
		case title:
			list = append(list, i)
			captions[i] = true
		}
	}
	slices.SortStableFunc(list, func(a, b int) int {
		return cmp.Compare(apart(s, g, a), apart(s, g, b))
	})
	again := make([]bool, len(s.Edges))
	for _, i := range list {
		again[i] = !captions[i]
	}
	better := newImprover(s, g, boxes)
	for i := range s.Edges {
		if !again[i] {
			better.put(i)
		}
	}
	better.may = slices.Clone(again)
	for _, i := range append(better.troubled(), list...) {
		better.may[i] = true
	}
	if !slices.Contains(better.may, true) {
		return nil
	}
	r.prepare(s, g, boxes, better.may)
	for i := range s.Edges {
		if !again[i] {
			r.occupy(g.Routes[i].Points, 1)
		}
	}
	rounds := rounds
	if len(s.Boxes) > crowd {
		rounds = 1 // the improver has to do
	}
	for round := range rounds {
		for _, i := range list {
			if err := layout.Stopped(ctx); err != nil {
				return fmt.Errorf("route lines: %w", err)
			}
			old := g.Routes[i].Points
			if layout.Late(ctx) {
				if len(old) < 2 {
					g.Routes[i] = layout.Route{Points: straight(s, g, i)}
					better.put(i)
				}
				continue
			}
			if round > 0 {
				// A line that meets no other is as good as it was when it was
				// found: what came later is not in its way.
				if better.clashes(i, old, -1) == (clash{}) {
					continue
				}
			}
			if round > 0 || captions[i] {
				r.occupy(old, -1)
				better.take(i)
			}
			points := r.route(i)
			switch {
			case points != nil:
				g.Routes[i] = layout.Route{Points: points}
			case len(old) < 2:
				g.Routes[i] = layout.Route{Points: straight(s, g, i)}
			}
			r.occupy(g.Routes[i].Points, 1)
			better.put(i)
		}
	}
	return better.run(ctx, r, pairs)
}

// apart is the distance between the ends of an edge.
func apart(s *scene.Scene, g *layout.Geometry, i int) float64 {
	return dist(g.Boxes[s.Edges[i].From].Center(), g.Boxes[s.Edges[i].To].Center())
}

// straight is the last resort: from border to border, on the line between the
// centres.
func straight(s *scene.Scene, g *layout.Geometry, i int) []scene.Point {
	from, to := body(s, g, s.Edges[i].From), body(s, g, s.Edges[i].To)
	a, b := from.Center(), to.Center()
	cut := func(r scene.Rect, c, other scene.Point) scene.Point {
		dx, dy := other.X-c.X, other.Y-c.Y
		t := 1.0
		if dx != 0 {
			t = min(t, r.W/2/math.Abs(dx))
		}
		if dy != 0 {
			t = min(t, r.H/2/math.Abs(dy))
		}
		return scene.Point{X: c.X + float64(dx*t), Y: c.Y + float64(dy*t)}
	}
	return []scene.Point{cut(from, a, b), cut(to, b, a)}
}

// trespasses reports whether a route runs through a box that has nothing to do
// with the edge, and whether it crosses a caption.
func trespasses(s *scene.Scene, g *layout.Geometry, boxes *index, edge int) (box, title bool) {
	e, p := &s.Edges[edge], g.Routes[edge].Points
	for k := 1; k < len(p); k++ {
		// Captions and badges are inside their boxes.
		for _, i := range boxes.near(span(p[k-1], p[k])) {
			i := int(i)
			if g.Boxes[i].Grown(-1).Hits(p[k-1], p[k]) && !s.Within(e.From, i) && !s.Within(e.To, i) {
				return true, title
			}
			if g.Titles[i].Hits(p[k-1], p[k]) || g.Badges[i].Hits(p[k-1], p[k]) {
				title = true
			}
		}
	}
	return false, title
}

// router is the grid and what is on it. Cell (x, y) is where line xs[x] meets
// line ys[y]; right[c] is about the piece from there to the next line on the
// right, down[c] about the piece below.
type router struct {
	s      *scene.Scene
	g      *layout.Geometry
	boxes  *index
	xs, ys []float64
	right  []piece
	down   []piece
	cells  []cell
	// walls are the groups of boxes that close pieces; group 0 is none.
	walls []wall
	// crossing is what it costs to cross a line: crossCost, or more in the end.
	crossing float64
	// ends is the number of lines that will end at a box.
	ends map[int]int

	// The search; valid holds the number of that in which an entry was written.
	places []place
	number int32
	queue  queue
	effort int  // places taken up in all searches
	cut    bool // it left out ways because of the limit
	// aside and below are, for each line of the grid, how far it is from the box
	// where the line is to end.
	aside, below []float64
}

// place is what the search knows about a cell and the direction in which a line
// goes there. What belongs to one is together, because the search spends its time
// waiting for memory.
type place struct {
	cost  float64
	from  int32
	valid int32
	goal  int32 // the number of the search in which a line may end there
}

// wall is what closes a piece: the boxes that it is in or close to. Boxes around
// one of these are left out, as they are open whenever it is.
type wall struct {
	boxes []int32
	// open is valid in the search of the same number.
	open   bool
	number int32
}

type piece struct {
	wall    int32 // index of router.walls
	soft    float32
	crossed int32 // lines crossed
	shared  int32 // lines alongside, too close
}

// cell is what is at the place where two lines of the grid meet: how many routes
// pass it, and how many turn there. Where one turns on another, a reader cannot
// tell which goes where.
type cell struct{ passed, turned int32 }

// prepare lays the grid for a scene. The memory of the scene before is used again:
// asking the system for more took a sixth of the time of a large diagram.
func (r *router) prepare(s *scene.Scene, g *layout.Geometry, boxes *index, edges []bool) {
	r.s, r.g, r.boxes = s, g, boxes
	r.walls, r.crossing, r.ends, r.number = append(r.walls[:0], wall{}), crossCost, map[int]int{}, 0
	r.effort = 0
	for i, e := range s.Edges {
		if edges[i] {
			r.ends[e.From]++
			r.ends[e.To]++
		}
	}
	var px, py []float64
	for i := range s.Boxes {
		if r.ends[i] > 0 {
			for _, p := range r.ports(i) {
				if p.dx == 0 {
					px = append(px, p.at.X)
				} else {
					py = append(py, p.at.Y)
				}
			}
		}
	}
	for i := range s.Edges {
		if edges[i] {
			for _, p := range r.facing(i) {
				if p.dx == 0 {
					px = append(px, p.at.X)
				} else {
					py = append(py, p.at.Y)
				}
			}
		}
	}
	var tx, ty []float64
	for _, b := range g.Boxes {
		for t := range tracks {
			d := firstTrack + float64(float64(t)*layout.LineGap)
			tx = append(tx, b.X-d, b.Right()+d)
			ty = append(ty, b.Y-d, b.Bottom()+d)
		}
	}
	// Just inside of containers, where there may be no box to have a track beside.
	var ix, iy []float64
	for i, b := range g.Boxes {
		if s.Boxes[i].Kind == scene.Container {
			ix = append(ix, b.X+layout.BorderGap, b.Right()-layout.BorderGap)
			iy = append(iy, b.Y+layout.BorderGap, b.Bottom()-layout.BorderGap)
		}
	}
	r.xs, r.ys = lines(lines(px, ix), tx), lines(lines(py, iy), ty)
	n := len(r.xs) * len(r.ys)
	r.right, r.down = blank(r.right, n), blank(r.down, n)
	r.places, r.cells = blank(r.places, 2*n), blank(r.cells, n)
	r.aside, r.below = blank(r.aside, len(r.xs)), blank(r.below, len(r.ys))
	for i, b := range s.Boxes {
		r.wall(i)
		if b.Kind == scene.Container && b.Style.Visible() {
			r.borders(g.Boxes[i])
		}
		r.caption(g.Titles[i])
		r.caption(g.Badges[i])
	}
}

// blank returns a list of n zero values, in the memory of another if it is enough.
func blank[T any](list []T, n int) []T {
	if cap(list) < n {
		return make([]T, n)
	}
	list = list[:n]
	clear(list)
	return list
}

// lines merges the positions of grid lines. The first list is kept as it is;
// lines that would be very close to another are left out.
func lines(exact, more []float64) []float64 {
	const near = 5
	slices.Sort(exact)
	exact = slices.Compact(exact)
	out := slices.Clone(exact)
	slices.Sort(more)
	last := math.Inf(-1)
	for _, v := range more {
		i, _ := slices.BinarySearch(exact, v)
		if v-last < near || i < len(exact) && exact[i]-v < near || i > 0 && v-exact[i-1] < near {
			continue
		}
		out = append(out, v)
		last = v
	}
	slices.Sort(out)
	return out
}

// between returns the lines strictly inside an interval, as [i, j).
func between(list []float64, lo, hi float64) (i, j int) {
	i, _ = slices.BinarySearchFunc(list, lo, func(v, t float64) int {
		if v <= t {
			return -1
		}
		return 1
	})
	j, _ = slices.BinarySearch(list, hi)
	return i, max(i, j)
}

// across visits the pieces that enter an area: horizontal ones on the lines
// through it, and vertical ones.
func (r *router) across(a scene.Rect, right, down func(cell int)) {
	x0, x1 := between(r.xs, a.X, a.Right())
	y0, y1 := between(r.ys, a.Y, a.Bottom())
	w := len(r.xs)
	for y := y0; y < y1; y++ {
		for x := max(0, x0-1); x < x1 && x < w-1; x++ {
			right(y*w + x)
		}
	}
	for x := x0; x < x1; x++ {
		for y := max(0, y0-1); y < y1 && y < len(r.ys)-1; y++ {
			down(y*w + x)
		}
	}
}

// wall closes the pieces in and close to a box. A box comes after those around
// it.
func (r *router) wall(box int) {
	var before, after []int32 // groups so far, and with this box
	with := func(group int32) int32 {
		if i := slices.Index(before, group); i >= 0 {
			return after[i]
		}
		w := wall{}
		for _, b := range r.walls[group].boxes {
			if !r.s.Within(box, int(b)) {
				w.boxes = append(w.boxes, b)
			}
		}
		w.boxes = append(w.boxes, int32(box)) //nolint:gosec // far fewer boxes
		r.walls = append(r.walls, w)
		before, after = append(before, group), append(after, int32(len(r.walls)-1)) //nolint:gosec // as above
		return after[len(after)-1]
	}
	add := func(list []piece) func(int) { return func(c int) { list[c].wall = with(list[c].wall) } }
	r.across(r.g.Boxes[box].Grown(clearance), add(r.right), add(r.down))
}

func (r *router) caption(a scene.Rect) {
	if !a.Empty() {
		add := func(list []piece) func(int) { return func(c int) { list[c].soft += titleCost } }
		r.across(a.Grown(2), add(r.right), add(r.down))
	}
}

// borders makes it expensive to run along the border of a container.
func (r *router) borders(b scene.Rect) {
	along := func(list []pieceRange) {
		for _, p := range list {
			p.each(func(c int, length float64) { p.of[c].soft += float32(borderCost * length) })
		}
	}
	for _, x := range []float64{b.X, b.Right()} {
		along(r.beside(scene.Point{X: x, Y: b.Y}, scene.Point{X: x, Y: b.Bottom()}, tooClose))
	}
	for _, y := range []float64{b.Y, b.Bottom()} {
		along(r.beside(scene.Point{X: b.X, Y: y}, scene.Point{X: b.Right(), Y: y}, tooClose))
	}
}

// pieceRange is a run of consecutive pieces on one line.
type pieceRange struct {
	of         []piece
	first, n   int
	step, base int
	at         []float64
}

func (p pieceRange) each(visit func(cell int, length float64)) {
	for k := p.first; k < p.first+p.n; k++ {
		visit(p.base+k*p.step, p.at[k+1]-p.at[k])
	}
}

// beside returns the pieces that run along a segment, closer to it than d.
func (r *router) beside(a, b scene.Point, d float64) []pieceRange {
	w := len(r.xs)
	var out []pieceRange
	span := func(list []float64, lo, hi float64) (first, n int) {
		// Pieces that overlap (lo, hi).
		i, j := between(list, lo, hi)
		first, last := max(0, i-1), min(j, len(list)-1)
		return first, max(0, last-first)
	}
	if a.X == b.X || math.Abs(a.X-b.X) < math.Abs(a.Y-b.Y) {
		x0, x1 := between(r.xs, a.X-d, a.X+d)
		first, n := span(r.ys, min(a.Y, b.Y), max(a.Y, b.Y))
		for x := x0; x < x1; x++ {
			out = append(out, pieceRange{r.down, first, n, w, x, r.ys})
		}
		return out
	}
	y0, y1 := between(r.ys, a.Y-d, a.Y+d)
	first, n := span(r.xs, min(a.X, b.X), max(a.X, b.X))
	for y := y0; y < y1; y++ {
		out = append(out, pieceRange{r.right, first, n, 1, y * w, r.xs})
	}
	return out
}

// occupy adds (1) or removes (-1) a line.
func (r *router) occupy(points []scene.Point, n int32) {
	w := len(r.xs)
	for k := 1; k < len(points); k++ {
		a, b := points[k-1], points[k]
		r.eachCell(a, b, func(c int) { r.cells[c].passed += n })
		if k > 1 {
			r.eachCell(a, a, func(c int) { r.cells[c].turned += n })
		}
		for _, p := range r.beside(a, b, closeBy) {
			p.each(func(c int, _ float64) { p.of[c].shared += n })
		}
		if math.Abs(a.X-b.X) < math.Abs(a.Y-b.Y) {
			// Horizontal pieces that cross it.
			i, _ := slices.BinarySearch(r.xs, a.X)
			y0, y1 := between(r.ys, min(a.Y, b.Y), max(a.Y, b.Y))
			for y := y0; i > 0 && i < w && y < y1; y++ {
				r.right[y*w+i-1].crossed += n
			}
		} else {
			i, _ := slices.BinarySearch(r.ys, a.Y)
			x0, x1 := between(r.xs, min(a.X, b.X), max(a.X, b.X))
			for x := x0; i > 0 && i < len(r.ys) && x < x1; x++ {
				r.down[(i-1)*w+x].crossed += n
			}
		}
	}
}

// eachCell visits the cells on a segment or point, or all but on it.
func (r *router) eachCell(a, b scene.Point, visit func(c int)) {
	at := span(a, b).Grown(touchBy)
	x0, x1 := between(r.xs, at.X, at.Right())
	y0, y1 := between(r.ys, at.Y, at.Bottom())
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			visit(y*len(r.xs) + x)
		}
	}
}

// port is a place where a line may start or end, and the direction it goes.
type port struct {
	at     scene.Point
	dx, dy float64
	cost   float64
}

// ahead reports whether a line leaves the port to the right or down.
func (p port) ahead() bool { return p.dx+p.dy > 0 }

// ports returns places around a box, spread so that every line gets its own.
func (r *router) ports(box int) []port {
	b := body(r.s, r.g, box)
	outer := r.g.Boxes[box]
	n := min(7, r.ends[box]+2)
	container := r.s.Boxes[box].Kind == scene.Container
	if container {
		n = 9
	}
	var out []port
	signs := r.s.Boxes[box].Signs(outer)
	put := func(p port, end scene.Point) {
		if !throughSign(signs, p.at, end) {
			out = append(out, p)
		}
	}
	spread := func(lo, hi float64, add func(v, cost float64)) {
		gap := layout.LineGap + 2
		if container {
			gap = max(gap, (hi-lo)/float64(n+1))
		}
		mid, fit := float64((lo+hi)/2), int(max(0, float64((hi-lo)/2)-12)/gap)
		for k := -min(n/2, fit); k <= min(n/2, fit); k++ {
			add(mid+float64(float64(k)*gap), float64(6*math.Abs(float64(k))))
		}
	}
	spread(b.X, b.Right(), func(x, cost float64) {
		put(port{scene.Point{X: x, Y: outer.Y}, 0, -1, cost}, scene.Point{X: x, Y: b.Y})
		put(port{scene.Point{X: x, Y: outer.Bottom()}, 0, 1, cost}, scene.Point{X: x, Y: b.Bottom()})
	})
	spread(b.Y, b.Bottom(), func(y, cost float64) {
		put(port{scene.Point{X: outer.X, Y: y}, -1, 0, cost + 10}, scene.Point{X: b.X, Y: y})
		put(port{scene.Point{X: outer.Right(), Y: y}, 1, 0, cost + 10}, scene.Point{X: b.Right(), Y: y})
	})
	return out
}

// throughSign reports whether the last piece of a line, from the border of a node
// to its icon, would run through one of its signs, or its arrowhead would touch one.
func throughSign(signs []scene.Rect, a, b scene.Point) bool {
	const half = 8 // of the width of an arrowhead, and a little
	return slices.ContainsFunc(signs, func(r scene.Rect) bool { return r.Grown(half).Hits(a, b) })
}

// facing returns the places at which a straight line can join the ends of an
// edge, as the start and the end of it, or nothing if they do not face each
// other.
func (r *router) facing(edge int) []port {
	f := r.face(edge)
	e := &r.s.Edges[edge]
	for i, box := range []int{e.From, e.To} {
		if f == nil {
			break
		}
		p, b := f[i], body(r.s, r.g, box)
		end := p.at
		if p.dx == 0 {
			end.Y = min(b.Bottom(), max(b.Y, end.Y))
		} else {
			end.X = min(b.Right(), max(b.X, end.X))
		}
		if throughSign(r.s.Boxes[box].Signs(r.g.Boxes[box]), p.at, end) {
			return nil
		}
	}
	return f
}

func (r *router) face(edge int) []port {
	e := &r.s.Edges[edge]
	a, b := body(r.s, r.g, e.From), body(r.s, r.g, e.To)
	from, to := r.g.Boxes[e.From], r.g.Boxes[e.To]
	const margin = 12
	if lo, hi := max(a.X, b.X)+margin, min(a.Right(), b.Right())-margin; lo <= hi {
		x := (lo + hi) / 2
		if from.Bottom() < to.Y {
			return []port{{scene.Point{X: x, Y: from.Bottom()}, 0, 1, 0}, {scene.Point{X: x, Y: to.Y}, 0, -1, 0}}
		}
		if to.Bottom() < from.Y {
			return []port{{scene.Point{X: x, Y: from.Y}, 0, -1, 0}, {scene.Point{X: x, Y: to.Bottom()}, 0, 1, 0}}
		}
	}
	if lo, hi := max(a.Y, b.Y)+margin, min(a.Bottom(), b.Bottom())-margin; lo <= hi {
		y := (lo + hi) / 2
		if from.Right() < to.X {
			return []port{{scene.Point{X: from.Right(), Y: y}, 1, 0, 0}, {scene.Point{X: to.X, Y: y}, -1, 0, 0}}
		}
		if to.Right() < from.X {
			return []port{{scene.Point{X: from.X, Y: y}, -1, 0, 0}, {scene.Point{X: to.Right(), Y: y}, 1, 0, 0}}
		}
	}
	return nil
}

// door returns the first cell in front of a port that is at least so far away,
// or -1.
func (r *router) door(p port, away float64) (cell int, length float64) {
	step := func(list []float64, v, d float64) int {
		i, _ := slices.BinarySearch(list, v)
		if d > 0 {
			for i < len(list) && list[i] < v+away {
				i++
			}
		} else {
			for i--; i >= 0 && list[i] > v-away; {
				i--
			}
		}
		if i < 0 || i >= len(list) {
			return -1
		}
		return i
	}
	var x, y int
	if p.dx == 0 {
		x, _ = slices.BinarySearch(r.xs, p.at.X)
		y = step(r.ys, p.at.Y, p.dy)
	} else {
		x = step(r.xs, p.at.X, p.dx)
		y, _ = slices.BinarySearch(r.ys, p.at.Y)
	}
	if x < 0 || y < 0 || x >= len(r.xs) || y >= len(r.ys) {
		return -1, 0
	}
	return y*len(r.xs) + x, math.Abs(r.xs[x]-p.at.X) + math.Abs(r.ys[y]-p.at.Y)
}

// clear reports whether nothing closed is between a port and its cell.
func (r *router) clear(p port, cell int, open func(int) bool) bool {
	c := scene.Point{X: r.xs[cell%len(r.xs)], Y: r.ys[cell/len(r.xs)]}
	for _, i := range r.boxes.near(span(p.at, c)) {
		if !open(int(i)) && r.g.Boxes[i].Hits(p.at, c) {
			return false
		}
	}
	return true
}

// passage is what it costs to go straight from a cell to another one that is
// closer to a port, or -1 if something closed is between them.
func (r *router) passage(p port, from, to int, closed func(group int32) bool) float64 {
	of, step := r.down, len(r.xs)
	if p.dx != 0 {
		of, step = r.right, 1
	}
	cost := 0.0
	for c := min(from, to); c < max(from, to); c += step {
		if group := of[c].wall; group > 0 && closed(group) {
			return -1
		}
		cost += float64(r.crossing*float64(of[c].crossed)) + float64(of[c].soft)
		if c != to && r.cells[c].turned > 0 {
			cost += touchCost
		}
		if of[c].shared > 0 {
			list, i := r.ys, c/len(r.xs)
			if p.dx != 0 {
				list, i = r.xs, c%len(r.xs)
			}
			cost += float64(shareCost*(list[i+1]-list[i])) + r.crossing
		}
	}
	return cost
}

const (
	horizontal = 0
	vertical   = 1
)

// route returns the cheapest way for an edge, or nil if there is none. The line
// leads straight into its arrowheads, unless there is no room for that.
func (r *router) route(edge int) []scene.Point { return r.within(edge, math.Inf(1)) }

// within does the same for ways that cost less than a limit. If there is none, it
// knows that much sooner than which way is the cheapest.
func (r *router) within(edge int, limit float64) []scene.Point {
	if points := r.search(edge, r.s.Edges[edge].HeadRoom(), limit); points != nil {
		return points
	}
	if r.cut {
		// There are ways, but none that is good enough. One that squashes the
		// arrowhead has to be better by the price of that.
		limit -= squashWeight
	}
	if limit <= 0 {
		return nil
	}
	return r.search(edge, clearance, limit)
}

func (r *router) search(edge int, room, limit float64) []scene.Point {
	e := &r.s.Edges[edge]
	// Open the containers around either end. The ends themselves stay closed:
	// a line starts at the border and goes away from it.
	open := func(i int) bool { return i == e.From || i == e.To || r.s.Within(e.From, i) || r.s.Within(e.To, i) }
	r.number++
	closed := func(group int32) bool {
		w := &r.walls[group]
		if w.number != r.number {
			w.number = r.number
			w.open = !slices.ContainsFunc(w.boxes, func(i int32) bool {
				return int(i) == e.From || int(i) == e.To || !open(int(i))
			})
		}
		return !w.open
	}

	w := len(r.xs)
	type goal struct {
		port   port
		length float64
	}
	goals := map[int32]goal{} // by state
	target := r.g.Boxes[e.To]
	enter := func(p port, away float64) (cell int, cost float64) {
		c, length := r.door(p, away)
		if c < 0 || !r.clear(p, c, open) {
			return -1, 0
		}
		if first, _ := r.door(p, clearance); first != c {
			toll := r.passage(p, first, c, closed)
			if toll < 0 {
				return -1, 0
			}
			length += toll
		}
		if r.cells[c].turned > 0 {
			length += touchCost
		}
		return c, length + p.cost + r.busy(p)
	}
	leave, arrive := r.ports(e.From), r.ports(e.To)
	if f := r.facing(edge); f != nil {
		leave, arrive = append(leave, f[0]), append(arrive, f[1])
	}
	for _, p := range arrive {
		c, length := enter(p, room)
		if c < 0 {
			continue
		}
		state := int32(2*c + direction(p)) //nolint:gosec // the grid is far smaller
		if old, ok := goals[state]; !ok || length < old.length {
			goals[state] = goal{p, length}
			r.places[state].goal = r.number
		}
	}
	r.queue.reset(0)
	r.cut = false
	starts := map[int32]port{}
	for i, x := range r.xs {
		r.aside[i] = max(0, target.X-x, x-target.Right())
	}
	for i, y := range r.ys {
		r.below[i] = max(0, target.Y-y, y-target.Bottom())
	}
	guess := func(state int32, x, y int) float64 { // never more than the way that is left
		dx, dy := r.aside[x], r.below[y]
		// Without a turn it leads past the box.
		if state%2 == vertical && dx > 0 || state%2 == horizontal && dy > 0 {
			return dx + dy + bendCost
		}
		return dx + dy
	}
	best, bestCost := int32(-1), limit
	push := func(state int32, x, y int, cost float64, from int32) {
		p := &r.places[state]
		if p.valid == r.number && p.cost <= cost {
			return
		}
		p.valid, p.cost, p.from = r.number, cost, from
		if total := cost + guess(state, x, y); total < bestCost {
			r.queue.push(cost, total, state)
		} else if best < 0 {
			r.cut = true
		}
	}
	start := clearance
	if e.Both {
		start = room
	}
	for _, p := range leave {
		c, cost := enter(p, start)
		if c < 0 {
			continue
		}
		state := int32(2*c + direction(p)) //nolint:gosec // the grid is far smaller
		if at := &r.places[state]; at.valid != r.number || cost < at.cost {
			push(state, c%w, c/w, cost, -1)
			starts[state] = p
		}
	}
	for r.queue.size > 0 {
		top := r.queue.pop()
		r.effort++
		if r.queue.least() >= bestCost {
			break
		}
		if top.guess >= bestCost {
			continue
		}
		at := &r.places[top.state]
		if top.cost > at.cost {
			continue
		}
		if at.goal == r.number {
			end := goals[top.state]
			cost := top.cost + end.length
			// A bend right before the end leaves no room for the arrowhead.
			if room <= clearance && at.from == top.state^1 {
				cost += stubCost
			}
			if cost < bestCost {
				best, bestCost = top.state, cost
			}
		}
		c, dir := int(top.state/2), int(top.state%2)
		x, y := c%w, c/w
		turn := bendCost
		if r.cells[c].passed > 0 {
			turn += touchCost
		}
		push(int32(2*c+1-dir), x, y, top.cost+turn, top.state) //nolint:gosec // as above
		move := func(p *piece, next, x, y int, length float64) {
			if group := p.wall; group > 0 && closed(group) {
				return
			}
			// Neither away from the box at the end, nor back to that at the
			// start: the line would turn round on itself, and what is left of
			// it would be too short.
			ahead := next > c
			if state := int32(2*next + dir); r.places[state].goal == r.number && goals[state].port.ahead() == ahead { //nolint:gosec // as above
				return
			}
			if at.from < 0 && starts[top.state].ahead() != ahead {
				return
			}
			cost := top.cost + length + float64(r.crossing*float64(p.crossed)) + float64(p.soft)
			if p.shared > 0 {
				cost += float64(shareCost*length) + r.crossing
			}
			if r.cells[next].turned > 0 {
				cost += touchCost
			}
			push(int32(2*next+dir), x, y, cost, top.state) //nolint:gosec // as above
		}
		if dir == horizontal {
			if x+1 < w {
				move(&r.right[c], c+1, x+1, y, r.xs[x+1]-r.xs[x])
			}
			if x > 0 {
				move(&r.right[c-1], c-1, x-1, y, r.xs[x]-r.xs[x-1])
			}
		} else {
			if y+1 < len(r.ys) {
				move(&r.down[c], c+w, x, y+1, r.ys[y+1]-r.ys[y])
			}
			if y > 0 {
				move(&r.down[c-w], c-w, x, y-1, r.ys[y]-r.ys[y-1])
			}
		}
	}
	if best < 0 {
		return nil
	}
	points := []scene.Point{goals[best].port.at}
	state := best
	for ; ; state = r.places[state].from {
		c := int(state / 2)
		points = append(points, scene.Point{X: r.xs[c%w], Y: r.ys[c/w]})
		if r.places[state].from < 0 {
			break
		}
	}
	points = append(points, starts[state].at)
	slices.Reverse(points)
	return layout.Straighten(points)
}

func direction(p port) int {
	if p.dx == 0 {
		return vertical
	}
	return horizontal
}

// busy is the cost of a port where another line ends already.
func (r *router) busy(p port) float64 {
	c, _ := r.door(p, clearance)
	if c < 0 {
		return 0
	}
	x, y := c%len(r.xs), c/len(r.xs)
	right, of, piece := false, r.down, c
	switch {
	case p.dy > 0:
		piece = c - len(r.xs)
	case p.dx > 0:
		right, of, piece = true, r.right, c-1
	case p.dx < 0:
		right, of = true, r.right
	}
	if piece < 0 || right && x == len(r.xs)-1 && p.dx < 0 || y == len(r.ys)-1 && p.dy < 0 {
		return 0
	}
	if of[piece].shared > 0 {
		return 200
	}
	return 0
}
