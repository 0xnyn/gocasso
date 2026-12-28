package drawio

import (
	"math"

	"github.com/0xnyn/gocasso/internal/scene"
)

// edge adds a line. It joins the cells of its ends, whatever happens to them,
// and is a child of the smallest container around both: draw.io does the same
// with a line drawn by hand, and the way points move with that container.
func (b *builder) edge(i int) {
	e, route := &b.s.Edges[i], b.g.Routes[i]
	parent, origin := layer, scene.Point{}
	if p := b.around(e.From, e.To); p >= 0 {
		parent, origin = b.ids[p], scene.Point{X: b.drawn[p].X, Y: b.drawn[p].Y}
	}
	c := cell{
		id: b.id("edge:" + b.ids[e.From] + "->" + b.ids[e.To]), parent: parent,
		edge: true, source: b.ids[e.From], target: b.ids[e.To],
	}
	// The reference draws every line in one grey (KW-54); here a line has the
	// colour and width of the other formats.
	st := styles{
		"edgeStyle=orthogonalEdgeStyle", "rounded=0", "orthogonalLoop=1", "jettySize=auto", "html=1",
		"strokeColor=" + e.Color, set("strokeWidth", round(e.Width*b.scale)), "endArrow=classic", "endFill=1",
	}
	if e.Both {
		st = append(st, "startArrow=classic", "startFill=1")
	}
	if e.Dashed {
		st = append(st, "dashed=1", "dashPattern=4 3")
	}
	line := make([]scene.Point, len(route.Points))
	for j, p := range route.Points {
		line[j] = b.point(p)
	}
	if n := len(line); n >= 2 {
		st = append(st, anchor("exit", line[0], b.drawn[e.From])...)
		st = append(st, anchor("entry", line[n-1], b.drawn[e.To])...)
		for _, p := range line[1 : n-1] {
			c.points = append(c.points, scene.Point{X: round(p.X - origin.X), Y: round(p.Y - origin.Y)})
		}
	}
	var texts []scene.Text
	var others []scene.Item
	area := scene.Rect{}
	corner := scene.Point{X: route.Label.X + float64((route.Label.W-e.Label.W)/2), Y: route.Label.Y + float64((route.Label.H-e.Label.H)/2)}
	for j := 0; j < len(e.Label.Items); j++ {
		switch it := e.Label.Items[j].(type) {
		case scene.Disc: // and the number in it
			others = append(others, it)
			if j+1 < len(e.Label.Items) {
				if t, ok := e.Label.Items[j+1].(scene.Text); ok {
					others = append(others, t)
					j++
				}
			}
		case scene.Picture:
			others = append(others, it)
		case scene.Text:
			texts = append(texts, it)
			area = area.Union(textArea(it))
		case scene.Panel:
			st = append(st, "labelBackgroundColor="+orNone(it.Style.Fill))
		}
	}
	at := along(line)
	if len(texts) > 0 {
		c.value = markup(texts)
		st = append(append(st, b.font(texts)...), "align=center", "verticalAlign=middle")
		at(&c, b.px(area.Moved(corner.X, corner.Y)))
		// The position of a label is that of its middle, not of its corner.
		c.offset = scene.Point{X: round(c.offset.X + float64(c.at.W/2)), Y: round(c.offset.Y + float64(c.at.H/2))}
	}
	c.style = st.String()
	b.add(c)
	b.items(c.id, c.id, others, corner, at)
	if area := e.MarkArea(route.Label); !area.Empty() {
		b.sign(c.id, e.Mark, area, at)
	}
}

// around returns the smallest container with both boxes in it, or -1.
func (b *builder) around(i, j int) int {
	for p := b.s.Boxes[i].Parent; p >= 0; p = b.s.Boxes[p].Parent {
		if b.s.Within(j, p) {
			return p
		}
	}
	return -1
}

// anchor fixes the end of a line to a point of a cell, as "exit" or "entry".
// Below a picture the point is under the label, so that the line does not run
// through it.
func anchor(end string, p scene.Point, r scene.Rect) styles {
	x, y := (p.X-r.X)/r.W, (p.Y-r.Y)/r.H
	fx, fy := min(1, max(0, x)), min(1, max(0, y))
	fraction := func(v float64) float64 { return math.Round(v*1e4) / 1e4 }
	fx, fy = fraction(fx), fraction(fy)
	dx, dy := round(p.X-r.X-float64(fx*r.W)), round(p.Y-r.Y-float64(fy*r.H))
	// A picture can be smaller than the space the layout gave it: a line from
	// the side or from above goes on until it meets it.
	switch {
	case y >= 0 && y <= 1:
		dx = 0
	case y < 0 && x >= 0 && x <= 1:
		dy = 0
	}
	return styles{
		set(end+"X", fx), set(end+"Y", fy), end + "Perimeter=0",
		set(end+"Dx", dx), set(end+"Dy", dy),
	}
}

// along is a position on a line: at the point nearest to the middle of the
// area, with the rest as an offset. It moves with the line.
func along(line []scene.Point) place {
	return func(c *cell, r scene.Rect) {
		m := r.Center()
		total, best, distance, at := 0.0, 0.0, math.Inf(1), m
		for i := 1; i < len(line); i++ {
			a, b := line[i-1], line[i]
			dx, dy := b.X-a.X, b.Y-a.Y
			length := scene.Length(dx, dy)
			if length == 0 {
				continue
			}
			t := min(1, max(0, (float64((m.X-a.X)*dx)+float64((m.Y-a.Y)*dy))/(length*length)))
			p := scene.Point{X: a.X + float64(t*dx), Y: a.Y + float64(t*dy)}
			if d := scene.Length(m.X-p.X, m.Y-p.Y); d < distance-1e-9 {
				best, distance, at = total+float64(t*length), d, p
			}
			total += length
		}
		c.relative = true
		c.at = scene.Rect{W: r.W, H: r.H}
		if total > 0 {
			// draw.io rounds the distance along the line to whole pixels.
			best = min(math.Round(best), total)
			c.at.X = math.Round((2*best/total-1)*1e5) / 1e5
			at = pointAt(line, best)
		}
		c.offset = scene.Point{X: round(r.X - at.X), Y: round(r.Y - at.Y)}
	}
}

// pointAt is the point at a distance from the start of a line.
func pointAt(line []scene.Point, distance float64) scene.Point {
	for i := 1; i < len(line); i++ {
		a, b := line[i-1], line[i]
		length := scene.Length(b.X-a.X, b.Y-a.Y)
		if distance <= length && length > 0 {
			t := distance / length
			return scene.Point{X: a.X + float64(t*(b.X-a.X)), Y: a.Y + float64(t*(b.Y-a.Y))}
		}
		distance -= length
	}
	return line[len(line)-1]
}
