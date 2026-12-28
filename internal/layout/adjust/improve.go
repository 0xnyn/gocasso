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

// The improver takes lines that cross others, run along a border, or squash their
// arrowhead, one at a time and keeps a new route only if the picture as a whole gets better by
// it. Crossings weigh more here than in the router's search: there they are
// weighed against a detour that may not be needed, here both ways are known.
const (
	improveRounds = 3
	improveTries  = 200 // searches at most, so that large diagrams do not take long
	improveEffort = 8e6 // places that these take up at most: about a third of a second
	pairRounds    = 3
	pairTries     = 300  // the same for two lines at a time
	swapTries     = 8000 // the same for places on the sides of boxes
	pairEffort    = 3e6  // places that these searches take up at most: a tenth of a second
	crossWeight   = 150.0
	touchWeight   = 1000.0 // a bend on another line
	squashWeight  = 1000.0
	portSlack     = 60.0 // what the router adds to a score for the places where a line ends
	hardly        = 20.0 // gains smaller than this are not worth another picture
)

type improver struct {
	s     *scene.Scene
	g     *layout.Geometry
	boxes *index
	// lines finds the edges near a place, by the tiles their segments are in.
	lines *index
	// may says which edges the router can route: the grid has no places for the
	// ends of others.
	may []bool
	// swaps counts the pairs of ends that exchange has compared.
	swaps int
}

func newImprover(s *scene.Scene, g *layout.Geometry, boxes *index) *improver {
	lines := newIndex(g.Boxes)
	for t := range lines.tiles {
		lines.tiles[t] = nil
	}
	lines.seen, lines.query = make([]int32, len(s.Edges)), 0
	return &improver{s: s, g: g, boxes: boxes, lines: lines}
}

// put adds the route of an edge to what other lines have to get along with;
// take removes it.
func (m *improver) put(edge int) {
	p := m.g.Routes[edge].Points
	for k := 1; k < len(p); k++ {
		m.lines.add(edge, span(p[k-1], p[k]))
	}
}

func (m *improver) take(edge int) {
	p := m.g.Routes[edge].Points
	for k := 1; k < len(p); k++ {
		m.lines.remove(edge, span(p[k-1], p[k]))
	}
}

// crosses reports whether two segments cross, and for how long they run beside
// each other, too close.
func crosses(a, b, c, d scene.Point) (cross bool, along float64) {
	p, q := span(a, b), span(c, d)
	if (p.H < p.W) != (q.H < q.W) {
		if p.H > p.W {
			p, q = q, p
		}
		// p is horizontal, q vertical.
		return q.X > p.X && q.X < p.Right() && p.Y > q.Y && p.Y < q.Bottom(), 0
	}
	if p.H > p.W {
		p, q = scene.Rect{X: p.Y, Y: p.X, W: p.H}, scene.Rect{X: q.Y, Y: q.X, W: q.H}
	}
	if math.Abs(p.Y-q.Y) < closeBy {
		along = max(0, min(p.Right(), q.Right())-max(p.X, q.X))
	}
	return false, along
}

// touches counts the bends at the ends of two segments that are on the other one:
// p[k] and q[j], if they are bends. Such a bend hides a crossing, or makes one line
// of two.
func touches(p, q []scene.Point, k, j int) int {
	on := func(at, a, b scene.Point) bool {
		const width = touchBy
		return scene.Rect{X: at.X - width, Y: at.Y - width, W: 2 * width, H: 2 * width}.Hits(a, b)
	}
	n := 0
	if k < len(p)-1 && on(p[k], q[j-1], q[j]) {
		n++
	}
	if j < len(q)-1 && on(q[j], p[k-1], p[k]) {
		n++
	}
	return n
}

// clash is how a route gets along with others.
type clash struct {
	crossings int     // lines that it crosses
	touches   int     // bends of either on the other
	along     float64 // the length for which it runs too close to others
}

func (c clash) cost() float64 {
	return float64(crossWeight*float64(c.crossings)) + float64(touchWeight*float64(c.touches)) + float64(shareCost*c.along)
}

// add counts what one segment of a route has to do with another route.
func (c *clash) add(p, q []scene.Point, k int) {
	area := span(p[k-1], p[k]).Grown(closeBy)
	for j := 1; j < len(q); j++ {
		a, b := q[j-1], q[j]
		// Most are elsewhere, and this is where the time goes in dense diagrams.
		if a.X < area.X && b.X < area.X || a.Y < area.Y && b.Y < area.Y ||
			a.X > area.X+area.W && b.X > area.X+area.W || a.Y > area.Y+area.H && b.Y > area.Y+area.H {
			continue
		}
		cross, along := crosses(p[k-1], p[k], a, b)
		if cross {
			c.crossings++
		}
		c.along += along
		c.touches += touches(p, q, k, j)
	}
}

// clashes returns how a route gets along with all others but one.
func (m *improver) clashes(edge int, p []scene.Point, except int) clash {
	var c clash
	for k := 1; k < len(p); k++ {
		for _, o := range m.lines.near(span(p[k-1], p[k]).Grown(closeBy)) {
			if int(o) == edge || int(o) == except {
				continue
			}
			c.add(p, m.g.Routes[o].Points, k)
		}
	}
	return c
}

// squashed reports whether an arrowhead has no room.
func squashed(e *scene.Edge, p []scene.Point) bool {
	n := len(p)
	room := e.HeadRoom() - 0.1
	return n > 2 && (dist(p[n-1], p[n-2]) < room || e.Both && dist(p[0], p[1]) < room)
}

// score is how bad a route is, in points of length.
func (m *improver) score(edge int, p []scene.Point, except int) float64 {
	cost := m.clashes(edge, p, except).cost() + float64(bendCost*float64(len(p)-2))
	for k := 1; k < len(p); k++ {
		cost += dist(p[k-1], p[k])
		for _, i := range m.boxes.near(span(p[k-1], p[k])) {
			if m.g.Titles[i].Hits(p[k-1], p[k]) || m.g.Badges[i].Hits(p[k-1], p[k]) {
				cost += titleCost
			}
		}
	}
	cost += float64(borderCost * m.bordered(p))
	if squashed(&m.s.Edges[edge], p) {
		cost += squashWeight
	}
	return cost
}

// bordered is the length for which a route runs along the borders of containers,
// too close to them.
func (m *improver) bordered(p []scene.Point) float64 {
	sum := 0.0
	for k := 1; k < len(p); k++ {
		for _, i := range m.boxes.near(span(p[k-1], p[k]).Grown(tooClose)) {
			if b := &m.s.Boxes[i]; b.Kind == scene.Container && b.Style.Visible() {
				if along := layout.AlongBorder(m.g.Boxes[i], p[k-1], p[k], tooClose); along > inLine {
					sum += along
				}
			}
		}
	}
	return sum
}

// allowed reports whether a route keeps out of everything it must not touch.
func (m *improver) allowed(edge int, p []scene.Point) bool {
	e := &m.s.Edges[edge]
	for k := 1; k < len(p); k++ {
		a, b := p[k-1], p[k]
		for _, i := range m.boxes.near(span(a, b).Grown(clearance)) {
			i := int(i)
			if m.g.Titles[i].Hits(a, b) || m.g.Badges[i].Hits(a, b) {
				return false
			}
			r := m.g.Boxes[i].Grown(-1)
			own := i == e.From || i == e.To
			if !own && !m.s.Within(e.From, i) && !m.s.Within(e.To, i) {
				r = m.g.Boxes[i].Grown(clearance - 1)
			}
			if (own || !m.s.Within(e.From, i) && !m.s.Within(e.To, i)) && r.Hits(a, b) {
				return false
			}
		}
	}
	return true
}

// troubled returns the edges that could be better, the worst first.
func (m *improver) troubled() []int {
	bad := map[int]int{}
	var list []int
	for i := range m.s.Edges {
		p := m.g.Routes[i].Points
		if len(p) < 2 {
			continue
		}
		c := m.clashes(i, p, -1)
		n := c.crossings + 5*c.touches
		if c.along > closeBy {
			n += 2
		}
		if squashed(&m.s.Edges[i], p) {
			n += 2
		}
		if m.bordered(p) > 0 {
			n += 2
		}
		if n > 0 {
			bad[i] = n
			list = append(list, i)
		}
	}
	slices.SortStableFunc(list, func(a, b int) int { return cmp.Compare(bad[b], bad[a]) })
	return list
}

func (m *improver) run(ctx context.Context, r *router, pairs bool) error {
	if layout.Late(ctx) {
		return nil
	}
	replace := func(edge int, p []scene.Point) {
		r.occupy(m.g.Routes[edge].Points, -1)
		m.take(edge)
		m.g.Routes[edge] = layout.Route{Points: p}
		r.occupy(p, 1)
		m.put(edge)
	}
	// What a line scored when there was no better way for it. Another search is
	// only worth its time after something has changed for that line.
	tried, tries, begun := map[int]float64{}, 0, r.effort
	r.crossing = crossWeight
	for range improveRounds {
		changed := m.exchange(ctx, replace)
		for _, i := range m.troubled() {
			if err := layout.Stopped(ctx); err != nil {
				return fmt.Errorf("route lines: %w", err)
			}
			if layout.Late(ctx) {
				return nil
			}
			if !m.may[i] {
				continue
			}
			old := m.g.Routes[i].Points
			now := m.score(i, old, -1)
			if before, ok := tried[i]; ok && before == now {
				continue
			}
			if tries++; tries > improveTries || r.effort-begun > improveEffort {
				return nil
			}
			r.occupy(old, -1)
			p := r.within(i, now+portSlack)
			r.occupy(old, 1)
			if p != nil && m.score(i, p, -1) < now-hardly {
				replace(i, p)
				changed = true
			} else {
				tried[i] = now
			}
		}
		if !changed {
			break
		}
	}
	if pairs && len(m.s.Boxes) <= crowd {
		if err := m.untangle(ctx, r, replace); err != nil {
			return err
		}
	}
	m.exchange(ctx, replace)
	return nil
}

// crossers returns the edges that cross or touch an edge, those that do so most often
// first.
func (m *improver) crossers(edge int) []int {
	p := m.g.Routes[edge].Points
	times := map[int]int{}
	var list []int
	for k := 1; k < len(p); k++ {
		for _, o := range m.lines.near(span(p[k-1], p[k])) {
			o := int(o)
			if o == edge {
				continue
			}
			q := m.g.Routes[o].Points
			for j := 1; j < len(q); j++ {
				if cross, _ := crosses(p[k-1], p[k], q[j-1], q[j]); cross || touches(p, q, k, j) > 0 {
					if times[o] == 0 {
						list = append(list, o)
					}
					times[o]++
				}
			}
		}
	}
	slices.SortFunc(list, func(a, b int) int { return cmp.Or(cmp.Compare(times[b], times[a]), cmp.Compare(a, b)) })
	return list
}

// untangle takes two lines that cross off the page and draws both again, first the
// one and then the other. Each alone may be in the best place there is while the
// other is where it is.
func (m *improver) untangle(ctx context.Context, r *router, replace func(edge int, p []scene.Point)) error {
	tries, before := 0, r.effort
	done := map[[2]int]bool{}
	for range pairRounds {
		changed := false
		for _, a := range m.troubled() {
			if !m.may[a] {
				continue
			}
			for _, b := range m.crossers(a) {
				key := [2]int{min(a, b), max(a, b)}
				if !m.may[b] || done[key] {
					continue
				}
				done[key] = true
				if tries++; layout.Late(ctx) || tries > pairTries || r.effort-before > pairEffort {
					return nil
				}
				if err := layout.Stopped(ctx); err != nil {
					return fmt.Errorf("route lines: %w", err)
				}
				if m.both(r, a, b, replace) || m.both(r, b, a, replace) {
					changed = true
					break // the others that crossed it may not do so now
				}
			}
		}
		if !changed {
			return nil
		}
		clear(done)
	}
	return nil
}

// both routes a and then b as if neither were there, and keeps that if it is
// better.
func (m *improver) both(r *router, a, b int, replace func(edge int, p []scene.Point)) bool {
	p, q := m.g.Routes[a].Points, m.g.Routes[b].Points
	now := m.pair(a, b, p, q)
	r.occupy(p, -1)
	r.occupy(q, -1)
	x := r.within(a, now+portSlack)
	var y []scene.Point
	// If the other line is not in the way of this one, there is nothing new for
	// the other either.
	if x != nil && !slices.Equal(x, p) {
		r.occupy(x, 1)
		y = r.within(b, now-m.score(a, x, b)+portSlack)
		r.occupy(x, -1)
	}
	r.occupy(p, 1)
	r.occupy(q, 1)
	if y == nil || m.pair(a, b, x, y) >= now-hardly {
		return false
	}
	replace(a, x)
	replace(b, y)
	return true
}

// end is where a line meets a box.
type end struct {
	edge int
	last bool // the end of the route, not its start
}

func (m *improver) at(e end) scene.Point {
	p := m.g.Routes[e.edge].Points
	if e.last {
		return p[len(p)-1]
	}
	return p[0]
}

// moved returns a route whose end is at another place on the same side of its
// box: the last segment moves sideways, and the one before it gets longer or
// shorter. A straight line cannot do that.
func (m *improver) moved(e end, to scene.Point) []scene.Point {
	p := slices.Clone(m.g.Routes[e.edge].Points)
	if len(p) < 3 {
		return nil
	}
	i, j, k := 0, 1, 2
	if e.last {
		i, j, k = len(p)-1, len(p)-2, len(p)-3
	}
	upright := func(a, b scene.Point) bool { return math.Abs(a.X-b.X) < math.Abs(a.Y-b.Y) }
	if upright(p[i], p[j]) == upright(p[j], p[k]) {
		return nil // no corner there, but a step too small to see
	}
	if upright(p[i], p[j]) {
		p[i].X, p[j].X = to.X, to.X
	} else {
		p[i].Y, p[j].Y = to.Y, to.Y
	}
	return layout.Straighten(p)
}

// exchange swaps the places of two lines on one side of a box where that
// untangles them.
func (m *improver) exchange(ctx context.Context, replace func(edge int, p []scene.Point)) bool {
	type side struct {
		box      int
		vertical bool
		at       float64
	}
	sides := map[side][]end{}
	var order []side
	for i, e := range m.s.Edges {
		p := m.g.Routes[i].Points
		if len(p) < 2 {
			continue
		}
		for _, x := range []struct {
			end
			box       int
			tip, next scene.Point
		}{{end{i, false}, e.From, p[0], p[1]}, {end{i, true}, e.To, p[len(p)-1], p[len(p)-2]}} {
			k := side{x.box, math.Abs(x.tip.X-x.next.X) < math.Abs(x.tip.Y-x.next.Y), 0}
			if k.at = math.Round(x.tip.X); k.vertical {
				k.at = math.Round(x.tip.Y)
			}
			if sides[k] == nil {
				order = append(order, k)
			}
			sides[k] = append(sides[k], x.end)
		}
	}
	changed := false
	for _, k := range order {
		if ctx.Err() != nil {
			return changed
		}
		list := sides[k]
		for i := range list {
			for j := range i {
				a, b := list[i], list[j]
				if a.edge == b.edge || dist(m.at(a), m.at(b)) < 1 {
					continue
				}
				if together(m.g.Routes[a.edge].Points, m.g.Routes[b.edge].Points) == (clash{}) {
					continue // nothing to untangle
				}
				if m.swaps++; m.swaps > swapTries {
					return changed
				}
				p, q := m.moved(a, m.at(b)), m.moved(b, m.at(a))
				if p == nil || q == nil || !m.allowed(a.edge, p) || !m.allowed(b.edge, q) {
					continue
				}
				now := m.pair(a.edge, b.edge, m.g.Routes[a.edge].Points, m.g.Routes[b.edge].Points)
				if m.pair(a.edge, b.edge, p, q) < now-hardly {
					replace(a.edge, p)
					replace(b.edge, q)
					changed = true
				}
			}
		}
	}
	return changed
}

// pair is the score of two routes together.
func (m *improver) pair(a, b int, p, q []scene.Point) float64 {
	return m.score(a, p, b) + m.score(b, q, a) + together(p, q).cost()
}

// together is how two routes get along with each other.
func together(p, q []scene.Point) clash {
	var c clash
	for k := 1; k < len(p); k++ {
		c.add(p, q, k)
	}
	return c
}
