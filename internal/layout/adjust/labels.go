package adjust

import (
	"context"
	"math"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/scene"
)

// PlaceLabels puts the labels of edges that have no place yet on their line,
// where they cover as little else as possible. Labels that the engine placed
// stay unless something is in their way. If the time is over, the others go to the
// middle of their line, whatever is there.
func PlaceLabels(ctx context.Context, s *scene.Scene, g *layout.Geometry) {
	var taken []scene.Rect // labels so far
	var open []int
	boxes := newIndex(g.Boxes)
	near := newImprover(s, g, boxes)
	for i := range s.Edges {
		near.put(i)
	}
	free := func(i int, r scene.Rect) bool {
		return blocked(s, g, boxes, i, r) == 0 && !hitsAny(r, taken) && near.under(i, r) == 0
	}
	for i, e := range s.Edges {
		r := &g.Routes[i]
		switch {
		case e.Label.Empty() || len(r.Points) < 2:
			r.Label = scene.Rect{}
		case !r.Label.Empty() && onLine(r.Label, r.Points) && free(i, r.Label):
			taken = append(taken, r.Label)
		default:
			open = append(open, i)
		}
	}
	if len(open) == 0 {
		return
	}
	for _, i := range open {
		r := &g.Routes[i]
		if layout.Late(ctx) {
			r.Label = halfway(s.Edges[i].Label, r.Points)
			continue
		}
		r.Label = bestSpot(near, i, taken)
		taken = append(taken, r.Label)
	}
}

// halfway is the place of a label in the middle of a line.
func halfway(label scene.Block, points []scene.Point) scene.Rect {
	left := 0.0
	for k := 1; k < len(points); k++ {
		left += float64(dist(points[k-1], points[k]) / 2)
	}
	at := points[0]
	for k := 1; k < len(points); k++ {
		a, b := points[k-1], points[k]
		d := dist(a, b)
		if d >= left && d > 0 {
			at = scene.Point{X: a.X + (b.X-a.X)*left/d, Y: a.Y + (b.Y-a.Y)*left/d}
			break
		}
		left -= d
	}
	return scene.Rect{X: at.X - float64(label.W/2), Y: at.Y - float64(label.H/2), W: label.W, H: label.H}
}

// lineUnder is what it costs a label to cover a piece of another line: more than
// any place on a free part of its own.
const lineUnder = 400.0

// labelGap is the space between a label and other lines.
const labelGap = 2.0

// under counts the pieces of other lines that a label at r would cover, or all
// but touch, and the arrowheads of any line.
func (m *improver) under(edge int, r scene.Rect) int {
	n := 0
	wide := r.Grown(labelGap)
	for _, i := range m.lines.near(r.Grown(headReach)) {
		i := int(i)
		q := m.g.Routes[i].Points
		for k := 1; k < len(q) && i != edge; k++ {
			if wide.Hits(q[k-1], q[k]) {
				n++
			}
		}
		n += m.onHead(i, q, wide)
	}
	return n
}

// headReach is more than an arrowhead sticks out from its line.
const headReach = 24.0

// onHead counts the arrowheads of a route in an area.
func (m *improver) onHead(edge int, route []scene.Point, area scene.Rect) int {
	n := 0
	for _, h := range m.s.Edges[edge].Heads(route) {
		if h.Overlaps(area, 0) {
			n++
		}
	}
	return n
}

func hitsAny(r scene.Rect, list []scene.Rect) bool {
	for _, o := range list {
		if r.Overlaps(o, 0) {
			return true
		}
	}
	return false
}

func onLine(r scene.Rect, points []scene.Point) bool {
	for k := 1; k < len(points); k++ {
		if r.Grown(2).Hits(points[k-1], points[k]) {
			return true
		}
	}
	return false
}

// blocked is how much of a label at r would be on something that it must not
// cover: nodes, captions, and containers that its edge does not enter.
func blocked(s *scene.Scene, g *layout.Geometry, boxes *index, edge int, r scene.Rect) float64 {
	e := &s.Edges[edge]
	bad := 0.0
	cover := func(o scene.Rect, weight float64) {
		if r.Overlaps(o, 0) {
			w := min(r.Right(), o.Right()) - max(r.X, o.X)
			h := min(r.Bottom(), o.Bottom()) - max(r.Y, o.Y)
			bad += float64(weight * (1 + w*h/(r.W*r.H)))
		}
	}
	for _, i := range boxes.near(r) { // captions and badges are in their boxes
		i, b := int(i), &s.Boxes[i]
		cover(g.Titles[i], 8)
		cover(g.Badges[i], 8)
		cover(b.MarkArea(g.Boxes[i]), 8)
		switch {
		case b.Kind == scene.Node:
			cover(g.Boxes[i], 10)
		case !s.Within(e.From, i) && !s.Within(e.To, i):
			cover(g.Boxes[i], 3)
		}
	}
	return bad
}

// spot is a place for a label and what it costs.
type spot struct {
	scene.Rect
	cost  float64
	clear bool // it covers no box, caption or label
	under int  // pieces of other lines below it
}

// bestSpot tries places all along the line, on it and just beside it.
func bestSpot(m *improver, edge int, taken []scene.Rect) scene.Rect {
	best := spot{cost: math.Inf(1)}
	spots(m, edge, taken, func(place spot, rest func(*spot)) {
		if place.cost >= best.cost {
			return
		}
		rest(&place)
		if place.cost < best.cost {
			best = place
		}
	})
	return best.Rect
}

// spots visits the places for a label with what they cost by where on the line
// they are; rest adds what is in the way there, which takes longer to find.
func spots(m *improver, edge int, taken []scene.Rect, visit func(place spot, rest func(*spot))) {
	s, g := m.s, m.g
	label, points := s.Edges[edge].Label, g.Routes[edge].Points
	total := 0.0
	for k := 1; k < len(points); k++ {
		total += dist(points[k-1], points[k])
	}
	rest := func(p *spot) {
		bad := blocked(s, g, m.boxes, edge, p.Rect)
		p.clear = bad == 0
		p.cost += float64(100 * bad)
		for _, o := range taken {
			if p.Overlaps(o, -4) {
				p.cost += 1500
				p.clear = false
			}
		}
		p.under = m.under(edge, p.Rect)
		p.cost += float64(lineUnder * float64(p.under))
		for k := 1; k < len(points); k++ {
			if grazes(p.Rect, points[k-1], points[k]) {
				p.cost += 50
			}
		}
		for _, i := range m.boxes.near(p.Rect) { // borders
			if s.Boxes[i].Kind == scene.Container && p.Overlaps(g.Boxes[i], 0) && !g.Boxes[i].Contains(p.Rect, 0) {
				p.cost += 25
			}
		}
	}
	try := func(x, y, cost float64) {
		visit(spot{Rect: scene.Rect{X: x - float64(label.W/2), Y: y - float64(label.H/2), W: label.W, H: label.H}, cost: cost}, rest)
	}
	walked := 0.0
	const step = 10.0
	for k := 1; k < len(points); k++ {
		a, b := points[k-1], points[k]
		length := dist(a, b)
		vertical := math.Abs(a.X-b.X) < math.Abs(a.Y-b.Y)
		for d := min(step, length) / 2; d < length; d += step {
			t := d / length
			x, y := a.X+float64((b.X-a.X)*t), a.Y+float64((b.Y-a.Y)*t)
			// The middle of the line is best, the ends worst.
			off := float64(40 * math.Abs((walked+d)/total-0.5))
			if end := min(walked+d, total-walked-d); end < 40 {
				off += 40 - end // room for the arrowhead
			}
			try(x, y, off)
			// Off its middle, a label can still be on its line, or beside it.
			for _, part := range []float64{0.25, 0.4} {
				if vertical {
					try(x+float64(part*label.W), y, off+8)
					try(x-float64(part*label.W), y, off+8)
				} else {
					try(x, y+float64(part*label.H), off+8)
					try(x, y-float64(part*label.H), off+8)
				}
			}
			if vertical {
				try(x+float64(label.W/2)+6, y, off+12)
				try(x-float64(label.W/2)-6, y, off+12)
			} else {
				try(x, y-float64(label.H/2)-5, off+12)
				try(x, y+float64(label.H/2)+5, off+12)
			}
		}
		walked += length
	}
}

// grazes reports whether a segment runs along the border of a label, which would
// cover half of the line's width.
func grazes(r scene.Rect, a, b scene.Point) bool {
	const line = 4
	return r.Grown(line).Hits(a, b) && layout.AlongBorder(r, a, b, line) > line
}

func dist(a, b scene.Point) float64 { return math.Abs(a.X-b.X) + math.Abs(a.Y-b.Y) }
