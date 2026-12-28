package adjust

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/scene"
)

// A label is wider than the space between two lines, so in a bundle there may be
// no place for it that is not on another line, which it then seems to belong to.
// MakeRoom moves such lines out of the way.

const (
	roomSpots = 12    // places tried for a label
	roomCost  = 800.0 // what lines may get worse by, for one label
	labelCost = 800.0 // for a line through a label, in the search
)

// MakeRoom gives a place to the labels for which PlaceLabels found none that is
// free of other lines: it looks for one that only lines are in the way of, and
// for other ways for these. A label without such a place stays where it is.
func MakeRoom(ctx context.Context, s *scene.Scene, g *layout.Geometry) error {
	if layout.Late(ctx) {
		return nil
	}
	boxes := newIndex(g.Boxes)
	m := newImprover(s, g, boxes)
	for i := range s.Edges {
		m.put(i)
	}
	var crowded []int
	for i := range s.Edges {
		if l := g.Routes[i].Label; !l.Empty() && m.under(i, l) > 0 {
			crowded = append(crowded, i)
		}
	}
	if len(crowded) == 0 {
		return nil
	}
	may := make([]bool, len(s.Edges))
	for i := range may {
		may[i] = len(g.Routes[i].Points) > 1
	}
	r := new(router)
	r.prepare(s, g, boxes, may)
	r.crossing = crossWeight
	for i := range s.Edges {
		r.occupy(g.Routes[i].Points, 1)
		r.block(g.Routes[i].Label, labelCost)
	}
	for _, i := range crowded {
		if err := layout.Stopped(ctx); err != nil {
			return fmt.Errorf("place labels: %w", err)
		}
		if layout.Late(ctx) {
			return nil
		}
		m.makeRoom(r, i)
	}
	return nil
}

// block makes the pieces through an area more expensive.
func (r *router) block(a scene.Rect, cost float32) {
	if !a.Empty() {
		add := func(list []piece) func(int) { return func(c int) { list[c].soft += cost } }
		r.across(a.Grown(2), add(r.right), add(r.down))
	}
}

// others returns the labels of all edges but one.
func (m *improver) others(edge int) []scene.Rect {
	var out []scene.Rect
	for i := range m.g.Routes {
		if l := m.g.Routes[i].Label; i != edge && !l.Empty() {
			out = append(out, l)
		}
	}
	return out
}

func (m *improver) makeRoom(r *router, edge int) {
	if m.under(edge, m.g.Routes[edge].Label) == 0 {
		return // by what was done for another
	}
	var list []spot
	spots(m, edge, m.others(edge), func(p spot, rest func(*spot)) {
		if rest(&p); p.clear {
			list = append(list, p)
		}
	})
	slices.SortStableFunc(list, func(a, b spot) int { return cmp.Compare(a.cost, b.cost) })
	var tried []spot
	for _, p := range list {
		if len(tried) == roomSpots {
			return
		}
		if slices.ContainsFunc(tried, func(o spot) bool { return dist(o.Center(), p.Center()) < 40 }) {
			continue
		}
		tried = append(tried, p)
		if m.clearSpot(r, edge, p.Rect) {
			return
		}
	}
}

// clearSpot puts the label of an edge in a place and routes the lines there again.
// If one of them has no good other way, nothing changes.
func (m *improver) clearSpot(r *router, edge int, at scene.Rect) bool {
	swap := func(i int, to layout.Route) {
		r.occupy(m.g.Routes[i].Points, -1)
		r.block(m.g.Routes[i].Label, -labelCost)
		m.take(i)
		m.g.Routes[i] = to
		r.occupy(to.Points, 1)
		r.block(to.Label, labelCost)
		m.put(i)
	}
	before := map[int]layout.Route{edge: m.g.Routes[edge]}
	order := []int{edge}
	undo := func() bool {
		for _, i := range slices.Backward(order) {
			swap(i, before[i])
		}
		return false
	}
	swap(edge, layout.Route{Points: m.g.Routes[edge].Points, Label: at})
	worse := 0.0
	for _, i := range m.covered(edge, at) {
		old := m.g.Routes[i]
		was := m.score(i, old.Points, -1)
		beside := m.clashes(i, old.Points, -1)
		before[i], order = old, append(order, i)
		swap(i, layout.Route{})
		p := r.within(i, was+roomCost+portSlack)
		if p == nil {
			return undo()
		}
		if c := m.clashes(i, p, -1); c.along > beside.along+closeBy || c.touches > beside.touches {
			return undo() // two lines that look like one are no better
		}
		to := layout.Route{Points: p}
		swap(i, to)
		if worse += max(0, m.score(i, p, -1)-was); worse > roomCost || !m.allowed(i, p) || m.overLabel(i, p) || squashed(&m.s.Edges[i], p) && !squashed(&m.s.Edges[i], old.Points) {
			return undo()
		}
		if !m.s.Edges[i].Label.Empty() {
			to.Label = bestSpot(m, i, m.others(i))
			if m.under(i, to.Label) > 0 || blocked(m.s, m.g, m.boxes, i, to.Label) > 0 || hitsAny(to.Label, m.others(i)) {
				return undo()
			}
			swap(i, to)
		}
	}
	if m.under(edge, at) > 0 {
		return undo()
	}
	return true
}

// covered returns the edges that a label covers, or whose arrowhead it does.
func (m *improver) covered(edge int, at scene.Rect) []int {
	var out []int
	at = at.Grown(labelGap)
	for _, i := range m.lines.near(at.Grown(headReach)) {
		i := int(i)
		if i != edge && (hitsAny(at, m.s.Edges[i].Heads(m.g.Routes[i].Points)) || crossed(at, m.g.Routes[i].Points)) {
			out = append(out, i)
		}
	}
	return out
}

// overLabel reports whether a route runs through the label of another edge.
func (m *improver) overLabel(edge int, p []scene.Point) bool {
	return slices.ContainsFunc(m.others(edge), func(l scene.Rect) bool {
		l = l.Grown(labelGap)
		return crossed(l, p) || m.onHead(edge, p, l) > 0
	})
}

// crossed reports whether a route runs through an area.
func crossed(r scene.Rect, p []scene.Point) bool {
	for k := 1; k < len(p); k++ {
		if r.Hits(p[k-1], p[k]) {
			return true
		}
	}
	return false
}
