// Package measure counts what is wrong with a layout and how readable it is. It
// is the scoreboard of spike S1, used by tests and tools/gallery to judge
// layouts and compare engines.
//
// Allowed imports from this module: scene, layout.
package measure

import (
	"math"
	"slices"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/scene"
)

// Report is the score of one layout. The first group should be zero.
type Report struct {
	// Escapes is the number of boxes not inside their container; Overlaps that
	// of overlapping siblings; TitleOver that of captions wider than their box.
	Escapes, Overlaps, TitleOver int
	// Unrouted is the number of edges without a route, Detached that of route
	// ends that are not at their box, Diagonal that of slanted segments.
	Unrouted, Detached, Diagonal int
	// ThroughNode counts edges through nodes that are not their ends.
	ThroughNode int
	// ThroughBox counts edges through containers that hold neither end.
	ThroughBox int
	// LabelOnNode counts edge labels over a node or a caption, LabelOnLabel
	// overlapping pairs of labels.
	LabelOnNode, LabelOnLabel int
	// Stacked counts pairs of sibling zones one below the other.
	Stacked int

	// ThroughTitle counts edges across the caption of a container.
	ThroughTitle int
	Crossings    int
	// Shared counts pairs of edges without a common end that run on the same
	// line for a while.
	Shared int
	Bends  int
	Length float64
	// Squashed counts arrowheads that follow a bend without the room of
	// [scene.Edge.HeadRoom].
	Squashed int
	// LinkLength is the part of Length that joins networks: peerings.
	LinkLength float64
	// Tall counts pages more than 1.6 times as high as wide.
	Tall int
	// Bordered counts edges that run along the border of a container, closer to it
	// than [layout.BorderGap], for more than 20 points.
	Bordered int
	W, H     float64
	// Density is the share of the page that nodes take.
	Density float64

	// LabelOnLine counts edge labels that another edge runs through.
	LabelOnLine int
	// LabelOnHead counts edge labels over an arrowhead, of any edge; SignOnLine
	// counts ends of edges that lead through a flow step or badge of their node.
	LabelOnHead, SignOnLine int
	// Touching counts the bends of edges that are on another edge, where a reader
	// cannot tell which goes where. That is neither a crossing nor, if it is short,
	// Shared.
	Touching int
	// SharedBend counts the pairs of edges that turn at the same place, so that
	// each seems to go on as the other. Touching counts their bends too.
	SharedBend int
	// Overlaid counts the pairs of edges that run on the same line for a while, like
	// Shared, but also those with a common end.
	Overlaid int
	// ZonePairs counts the pairs of zones or regions side by side that hold the
	// same things; ZoneMixed those of them that arrange these differently: neither
	// alike nor mirrored.
	ZonePairs, ZoneMixed int
	// Upstream counts nodes that are not at the side of their container where
	// all their lines lead; see [upstream].
	Upstream int
}

// Add sums two reports; the density is then that of all pages together only
// after division by their number.
func (r *Report) Add(o Report) Report {
	return Report{
		r.Escapes + o.Escapes, r.Overlaps + o.Overlaps, r.TitleOver + o.TitleOver,
		r.Unrouted + o.Unrouted, r.Detached + o.Detached, r.Diagonal + o.Diagonal,
		r.ThroughNode + o.ThroughNode, r.ThroughBox + o.ThroughBox,
		r.LabelOnNode + o.LabelOnNode, r.LabelOnLabel + o.LabelOnLabel, r.Stacked + o.Stacked,
		r.ThroughTitle + o.ThroughTitle, r.Crossings + o.Crossings, r.Shared + o.Shared, r.Bends + o.Bends,
		r.Length + o.Length, r.Squashed + o.Squashed, r.LinkLength + o.LinkLength, r.Tall + o.Tall, r.Bordered + o.Bordered, r.W + o.W, r.H + o.H, r.Density + o.Density,
		r.LabelOnLine + o.LabelOnLine, r.LabelOnHead + o.LabelOnHead, r.SignOnLine + o.SignOnLine, r.Touching + o.Touching, r.SharedBend + o.SharedBend, r.Overlaid + o.Overlaid,
		r.ZonePairs + o.ZonePairs, r.ZoneMixed + o.ZoneMixed, r.Upstream + o.Upstream,
	}
}

const eps = 1.0

func through(points []scene.Point, r scene.Rect) bool {
	r = r.Grown(-eps)
	for i := 1; i < len(points); i++ {
		if r.Hits(points[i-1], points[i]) {
			return true
		}
	}
	return false
}

func isZone(t string) bool {
	switch t {
	case "aws_az", "tv_aws_az", "tv_azurerm_zone", "tv_gcp_zone":
		return true
	}
	return false
}

// Of scores a layout.
func Of(s *scene.Scene, g *layout.Geometry) Report {
	m := Report{W: g.W, H: g.H}
	area := 0.0
	for i, b := range s.Boxes {
		r := g.Boxes[i]
		if b.Parent >= 0 && !g.Boxes[b.Parent].Contains(r, eps) {
			m.Escapes++
		}
		if b.Kind == scene.Node {
			area += b.Body.W * b.Body.H
		} else if !g.Titles[i].Empty() && !r.Contains(g.Titles[i], eps) {
			m.TitleOver++
		}
		for j := i + 1; j < len(s.Boxes); j++ {
			if s.Boxes[j].Parent != b.Parent {
				continue
			}
			o := g.Boxes[j]
			if r.Overlaps(o, eps) {
				m.Overlaps++
			}
			if isZone(b.Type) && isZone(s.Boxes[j].Type) && min(r.Bottom(), o.Bottom())-max(r.Y, o.Y) < eps {
				m.Stacked++
			}
		}
	}
	for i, e := range s.Edges {
		m.edge(s, g, i, e)
	}
	m.zones(s, g)
	m.Upstream = upstream(s, g)
	m.Density = area / (g.W * g.H)
	if g.H > 1.6*g.W {
		m.Tall++
	}
	return m
}

func (r *Report) edge(s *scene.Scene, g *layout.Geometry, i int, e scene.Edge) {
	p, label := g.Routes[i].Points, g.Routes[i].Label
	if len(p) < 2 {
		r.Unrouted++
		return
	}
	if !atBorder(p[0], g.Boxes[e.From]) || !atBorder(p[len(p)-1], g.Boxes[e.To]) {
		r.Detached++
	}
	onNode := false
	for j, b := range s.Boxes {
		box := g.Boxes[j]
		if j != e.From && j != e.To {
			switch {
			case b.Kind == scene.Node:
				if through(p, box) {
					r.ThroughNode++
				}
			case !s.Within(e.From, j) && !s.Within(e.To, j) && through(p, box):
				r.ThroughBox++
			}
		}
		if !g.Titles[j].Empty() && through(p, g.Titles[j]) {
			r.ThroughTitle++
		}
		onNode = onNode || !label.Empty() && (b.Kind == scene.Node && label.Overlaps(box, eps) || label.Overlaps(g.Titles[j], eps))
	}
	if bordered(s, g, p) {
		r.Bordered++
	}
	if onNode {
		r.LabelOnNode++
	}
	for j, f := range s.Edges {
		if !label.Empty() && slices.ContainsFunc(f.Heads(g.Routes[j].Points), func(h scene.Rect) bool { return h.Overlaps(label, eps) }) {
			r.LabelOnHead++
			break
		}
	}
	for _, end := range []int{e.From, e.To} {
		if slices.ContainsFunc(s.Boxes[end].Signs(g.Boxes[end]), func(sign scene.Rect) bool {
			return through(p, sign) || slices.ContainsFunc(e.Heads(p), func(h scene.Rect) bool { return h.Overlaps(sign, eps) })
		}) {
			r.SignOnLine++
		}
	}
	for j := range s.Edges {
		if j != i && !label.Empty() && through(g.Routes[j].Points, label) {
			r.LabelOnLine++
			break
		}
	}
	r.Bends += len(p) - 2
	squashed := func(tip, from scene.Point) bool {
		return len(p) > 2 && scene.Length(tip.X-from.X, tip.Y-from.Y) < e.HeadRoom()-0.5
	}
	if squashed(p[len(p)-1], p[len(p)-2]) {
		r.Squashed++
	}
	if e.Both && squashed(p[0], p[1]) {
		r.Squashed++
	}
	for k := 1; k < len(p); k++ {
		dx, dy := math.Abs(p[k].X-p[k-1].X), math.Abs(p[k].Y-p[k-1].Y)
		r.Length += scene.Length(dx, dy)
		if e.Kind == scene.GroupLink {
			r.LinkLength += scene.Length(dx, dy)
		}
		if dx > 0.5 && dy > 0.5 {
			r.Diagonal++
		}
	}
	for j := range s.Edges {
		if j != i {
			r.Touching += touching(p, g.Routes[j].Points)
		}
	}
	for j := i + 1; j < len(s.Edges); j++ {
		f := s.Edges[j]
		c, shared := pair(p, g.Routes[j].Points)
		r.Crossings += c
		if shared && e.From != f.From && e.To != f.To && e.From != f.To && e.To != f.From {
			r.Shared++
		}
		if shared {
			r.Overlaid++
		}
		if turnTogether(p, g.Routes[j].Points) {
			r.SharedBend++
		}
		if !label.Empty() && label.Overlaps(g.Routes[j].Label, eps) {
			r.LabelOnLabel++
		}
	}
}

func bordered(s *scene.Scene, g *layout.Geometry, p []scene.Point) bool {
	for j, b := range s.Boxes {
		if b.Kind != scene.Container || !b.Style.Visible() {
			continue
		}
		for k := 1; k < len(p); k++ {
			if layout.AlongBorder(g.Boxes[j], p[k-1], p[k], layout.BorderGap-0.5) > 20 {
				return true
			}
		}
	}
	return false
}

// atBorder reports whether a point is at the border of a box, or inside it,
// where lines touch the icon.
func atBorder(p scene.Point, r scene.Rect) bool {
	r = r.Grown(3)
	return p.X >= r.X && p.X <= r.Right() && p.Y >= r.Y && p.Y <= r.Bottom()
}

// touching counts the bends of p that are on q.
func touching(p, q []scene.Point) int {
	const width = 3
	n := 0
	for i := 1; i < len(p)-1; i++ {
		at := scene.Rect{X: p[i].X - width, Y: p[i].Y - width, W: 2 * width, H: 2 * width}
		for k := 1; k < len(q); k++ {
			if at.Hits(q[k-1], q[k]) {
				n++
				break
			}
		}
	}
	return n
}

// turnTogether reports whether two routes have a bend at the same place.
func turnTogether(p, q []scene.Point) bool {
	const width = 3
	for i := 1; i < len(p)-1; i++ {
		for k := 1; k < len(q)-1; k++ {
			if math.Abs(p[i].X-q[k].X) <= width && math.Abs(p[i].Y-q[k].Y) <= width {
				return true
			}
		}
	}
	return false
}

// pair counts the crossings of two routes and reports whether they share a
// stretch of more than 4 points.
func pair(p, q []scene.Point) (crossings int, shared bool) {
	side := func(a, b, c scene.Point) float64 { return (b.X-a.X)*(c.Y-a.Y) - (b.Y-a.Y)*(c.X-a.X) }
	overlap := func(a0, a1, b0, b1 float64) float64 {
		return min(max(a0, a1), max(b0, b1)) - max(min(a0, a1), min(b0, b1))
	}
	for i := 1; i < len(p); i++ {
		for j := 1; j < len(q); j++ {
			a, b, c, d := p[i-1], p[i], q[j-1], q[j]
			if side(a, b, c)*side(a, b, d) < -1e-6 && side(c, d, a)*side(c, d, b) < -1e-6 {
				crossings++
			}
			if math.Abs(a.X-b.X) < .5 && math.Abs(c.X-d.X) < .5 && math.Abs(a.X-c.X) < 1 && overlap(a.Y, b.Y, c.Y, d.Y) > 4 ||
				math.Abs(a.Y-b.Y) < .5 && math.Abs(c.Y-d.Y) < .5 && math.Abs(a.Y-c.Y) < 1 && overlap(a.X, b.X, c.X, d.X) > 4 {
				shared = true
			}
		}
	}
	return crossings, shared
}
