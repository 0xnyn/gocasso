package adjust

import (
	"context"
	"math"
	"slices"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/scene"
)

// Finish returns the complete geometry for what an engine returned; g is not
// changed. The steps are exported for tests and depend on this order.
func Finish(ctx context.Context, s *scene.Scene, g *layout.Geometry) (*layout.Geometry, error) {
	out := clone(g)
	PlaceTitles(s, out)
	if err := Untangle(ctx, s, out); err != nil {
		return nil, err
	}
	PlaceLabels(ctx, s, out)
	if err := MakeRoom(ctx, s, out); err != nil {
		return nil, err
	}
	Touch(s, out)
	PlaceLabels(ctx, s, out) // those that a longer end is in the way of now
	Furnish(s, out)
	out.Hurried = out.Hurried || layout.Late(ctx)
	return out, out.Check(s)
}

func clone(g *layout.Geometry) *layout.Geometry {
	out := *g
	out.Boxes = slices.Clone(g.Boxes)
	out.Titles = slices.Clone(g.Titles)
	out.Badges = slices.Clone(g.Badges)
	out.Routes = slices.Clone(g.Routes)
	for i := range out.Routes {
		out.Routes[i].Points = slices.Clone(out.Routes[i].Points)
	}
	return &out
}

// PlaceTitles puts the caption and badge of each container where its style
// says: AWS and Google Cloud at the top, Azure at the bottom.
func PlaceTitles(s *scene.Scene, g *layout.Geometry) {
	for i, b := range s.Boxes {
		if b.Kind != scene.Container {
			continue
		}
		r := g.Boxes[i]
		if t := b.Title; !t.Empty() {
			at := scene.Rect{X: r.X + t.Inset, Y: r.Y + t.Inset, W: t.W, H: t.H}
			switch t.Align {
			case scene.Center:
				at.X = r.X + float64((r.W-t.W)/2)
			case scene.Right:
				at.X = r.Right() - t.Inset - t.W
			case scene.Left:
			}
			if t.Side == scene.Bottom {
				at.Y = r.Bottom() - t.Inset - t.H
			}
			g.Titles[i] = at
		}
		if !b.Badge.Empty() {
			g.Badges[i] = scene.Rect{X: r.Right() - b.Badge.W - 8, Y: r.Y + 8, W: b.Badge.W, H: b.Badge.H}
		}
	}
}

// body is the part of a node that lines should touch, on the page.
func body(s *scene.Scene, g *layout.Geometry, i int) scene.Rect {
	b, r := &s.Boxes[i], g.Boxes[i]
	if b.Kind == scene.Container {
		return r
	}
	return b.Body.Moved(r.X, r.Y)
}

// Touch extends the ends of the lines through the blank space of a node, beside
// or above its icon, up to the icon or card itself.
func Touch(s *scene.Scene, g *layout.Geometry) {
	for i, e := range s.Edges {
		p := g.Routes[i].Points
		if len(p) < 2 {
			continue
		}
		p[0] = touch(p[1], p[0], g.Boxes[e.From], body(s, g, e.From))
		n := len(p)
		p[n-1] = touch(p[n-2], p[n-1], g.Boxes[e.To], body(s, g, e.To))
	}
}

// touch moves the end of a segment onto the body if going on reaches it.
func touch(from, end scene.Point, box, body scene.Rect) scene.Point {
	const slack = 1
	inX := end.X >= body.X-slack && end.X <= body.Right()+slack
	inY := end.Y >= body.Y-slack && end.Y <= body.Bottom()+slack
	switch {
	case math.Abs(from.X-end.X) < slack && inX && from.Y < box.Y+slack && end.Y < body.Y:
		end.Y = body.Y
	case math.Abs(from.Y-end.Y) < slack && inY && from.X < box.X+slack && end.X < body.X:
		end.X = body.X
	case math.Abs(from.Y-end.Y) < slack && inY && from.X > box.Right()-slack && end.X > body.Right():
		end.X = body.Right()
	}
	return end
}

// The space around the diagram and between it and the page furniture.
const (
	pageMargin = 60.0
	titleGap   = 50.0
	footerGap  = 60.0
)

// Furnish puts the title above the diagram and the footer and legend below it,
// and moves everything so that the page starts at the origin.
func Furnish(s *scene.Scene, g *layout.Geometry) {
	area := Bounds(s, g)
	center := area.Center().X
	// The furniture belongs to the cloud, which is not always in the middle.
	for i, b := range s.Boxes {
		if b.Kind == scene.Container && b.Name == "" && b.Parent < 0 {
			center = g.Boxes[i].Center().X
		}
	}
	page := area
	at := func(b scene.Block, x, y float64) scene.Rect {
		if b.Empty() {
			return scene.Rect{}
		}
		r := scene.Rect{X: x, Y: y, W: b.W, H: b.H}
		page = page.Union(r)
		return r
	}
	g.Title = at(s.Title, center-float64(s.Title.W/2), area.Y-titleGap-s.Title.H)
	y := area.Bottom() + footerGap
	const gap = layout.FurnitureGap
	width := s.Footer.W + s.Legend.W
	if !s.Footer.Empty() && !s.Legend.Empty() {
		width += gap
	}
	if x := center - float64(width/2); width <= max(area.W, layout.FurnitureRow) || s.Footer.Empty() || s.Legend.Empty() {
		g.Footer = at(s.Footer, x, y)
		g.Legend = at(s.Legend, x+width-s.Legend.W, y)
	} else { // too wide for one row
		g.Legend = at(s.Legend, center-float64(s.Legend.W/2), y)
		g.Footer = at(s.Footer, center-float64(s.Footer.W/2), y+s.Legend.H+gap/2)
	}
	// The legend of the marks goes on in the row, if there is space, or below. What
	// is there without marks stays where it is.
	if below := g.Footer.Union(g.Legend); below.Empty() {
		g.MarkLegend = at(s.MarkLegend, center-float64(s.MarkLegend.W/2), y)
	} else if x := below.Right() + gap; x+s.MarkLegend.W <= max(area.Right(), page.Right()) {
		g.MarkLegend = at(s.MarkLegend, x, y)
	} else {
		g.MarkLegend = at(s.MarkLegend, center-float64(s.MarkLegend.W/2), below.Bottom()+gap/2)
	}
	page = page.Grown(pageMargin)
	shift(g, -page.X, -page.Y)
	g.W, g.H = page.W, page.H
}

// Bounds is the area of all boxes, lines and labels.
func Bounds(s *scene.Scene, g *layout.Geometry) scene.Rect {
	var area scene.Rect
	for _, r := range g.Boxes {
		area = area.Union(r)
	}
	for i, r := range g.Routes {
		area = area.Union(r.Label)
		w := s.Edges[i].Width
		for _, p := range r.Points {
			area = area.Union(scene.Rect{X: p.X - w, Y: p.Y - w, W: 2 * w, H: 2 * w})
		}
	}
	return area
}

func shift(g *layout.Geometry, dx, dy float64) {
	move := func(r *scene.Rect) {
		if !r.Empty() {
			*r = round(r.Moved(dx, dy))
		}
	}
	for _, list := range [][]scene.Rect{g.Boxes, g.Titles, g.Badges} {
		for i := range list {
			move(&list[i])
		}
	}
	for i := range g.Routes {
		move(&g.Routes[i].Label)
		for j, p := range g.Routes[i].Points {
			g.Routes[i].Points[j] = scene.Point{X: cent(p.X + dx), Y: cent(p.Y + dy)}
		}
	}
	move(&g.Title)
	move(&g.Footer)
	move(&g.Legend)
	move(&g.MarkLegend)
}

// cent rounds to 1/100 point, so that output does not depend on the last bits
// of a computation, which differ between processors.
func cent(v float64) float64 { return math.Round(v*100) / 100 }

func round(r scene.Rect) scene.Rect {
	return scene.Rect{X: cent(r.X), Y: cent(r.Y), W: cent(r.W), H: cent(r.H)}
}
