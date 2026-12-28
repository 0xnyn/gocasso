package render

import (
	"context"
	"io"
	"strings"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/scene"
)

// Renderer writes one format. It must not change the scene or the geometry,
// which other formats use at the same time.
type Renderer interface {
	Render(ctx context.Context, w io.Writer, s *scene.Scene, g *layout.Geometry) error
}

// Class says what a group of shapes is.
type Class string

// The classes. The interactive page finds elements by them, under the names
// that Graphviz uses.
const (
	ClassCluster Class = "cluster"
	ClassNode    Class = "node"
	ClassEdge    Class = "edge"
	ClassMark    Class = "mark"
	ClassHalo    Class = "halo"
	ClassTitle   Class = "title"
	ClassFooter  Class = "footer"
	ClassLegend  Class = "legend"
	// ClassMarkLegend explains the marks.
	ClassMarkLegend Class = "mark-legend"
)

// Group is something that belongs together.
type Group struct {
	// ID is unique in the drawing.
	ID    string
	Class Class
	// Name is the resource, or "from->to" for an edge: what Graphviz puts in
	// the title element. It is empty for page furniture.
	Name string
	// Label is what a person would call it.
	Label string
}

// Canvas is what a format has to be able to draw. Coordinates are points from
// the top left corner of the page.
type Canvas interface {
	// Begin and End enclose the shapes of a group. Groups are not nested.
	Begin(g Group)
	End()
	Rect(r scene.Rect, st scene.Style)
	Disc(center scene.Point, r float64, fill string)
	Line(points []scene.Point, color string, width float64, dashed bool)
	Polygon(points []scene.Point, fill string)
	Text(t scene.Text)
	Image(r scene.Rect, image int)
}

const pageColor = "#FFFFFF"

// Draw draws everything, from back to front: containers, lines, nodes,
// captions, the labels of lines, marks and page furniture. A caption has an opaque
// ground, so a line that crosses it does not run through its text.
func Draw(c Canvas, s *scene.Scene, g *layout.Geometry) {
	c.Rect(scene.Rect{W: g.W, H: g.H}, scene.Style{Fill: pageColor})
	for i, b := range s.Boxes {
		if b.Kind == scene.Container {
			c.Begin(group(b))
			if b.Style.Visible() {
				c.Rect(g.Boxes[i], b.Style)
			}
			c.End()
		}
	}
	for i, e := range s.Edges {
		if e.Halo != "" {
			// It is a group of its own, as it is no part of what stands for the edge.
			// It also parts the lines drawn before, so that it is seen which of two
			// goes on where.
			c.Begin(Group{ID: e.ID + "-halo", Class: ClassHalo})
			halo(c, g.Routes[i].Points, e)
			c.End()
		}
		c.Begin(edgeGroup(s, e, ""))
		line(c, g.Routes[i].Points, e)
		c.End()
	}
	for i, b := range s.Boxes {
		if b.Kind != scene.Container || b.Title.Empty() && b.Badge.Empty() {
			continue
		}
		gr := group(b)
		gr.ID += "-title"
		c.Begin(gr)
		if ground := groundOf(s, i); !b.Title.Empty() {
			t := g.Titles[i]
			c.Rect(within(scene.Rect{X: t.X - 2, Y: t.Y - 2, W: t.W + 6, H: t.H + 4}, g.Boxes[i], b.Style), scene.Style{Fill: ground})
			Items(c, b.Title.Items, t.X, t.Y)
		}
		if !b.Badge.Empty() {
			c.Rect(g.Badges[i], scene.Style{Fill: groundOf(s, i)})
			Items(c, b.Badge.Items, g.Badges[i].X, g.Badges[i].Y)
		}
		c.End()
	}
	for i, b := range s.Boxes {
		if b.Kind == scene.Node {
			r := g.Boxes[i]
			c.Begin(group(b))
			if b.Style.Visible() {
				c.Rect(b.Body.Moved(r.X, r.Y), b.Style)
			}
			Items(c, b.Items, r.X, r.Y)
			c.End()
		}
	}
	for i, e := range s.Edges {
		if l := g.Routes[i].Label; !e.Label.Empty() && !l.Empty() {
			c.Begin(edgeGroup(s, e, "-label"))
			Items(c, e.Label.Items, l.X+float64((l.W-e.Label.W)/2), l.Y+float64((l.H-e.Label.H)/2))
			c.End()
		}
	}
	mark := func(id string, m scene.Mark, at scene.Rect) {
		if !at.Empty() {
			c.Begin(Group{ID: id + "-mark", Class: ClassMark, Name: m.Title})
			Items(c, m.Block.Items, at.X, at.Y)
			c.End()
		}
	}
	for i := range s.Boxes {
		mark(s.Boxes[i].ID, s.Boxes[i].Mark, s.Boxes[i].MarkArea(g.Boxes[i]))
	}
	for i := range s.Edges {
		mark(s.Edges[i].ID, s.Edges[i].Mark, s.Edges[i].MarkArea(g.Routes[i].Label))
	}
	for _, f := range []struct {
		block scene.Block
		at    scene.Rect
		class Class
	}{{s.Title, g.Title, ClassTitle}, {s.Footer, g.Footer, ClassFooter}, {s.Legend, g.Legend, ClassLegend}, {s.MarkLegend, g.MarkLegend, ClassMarkLegend}} {
		if !f.block.Empty() && !f.at.Empty() {
			c.Begin(Group{ID: string(f.class), Class: f.class})
			Items(c, f.block.Items, f.at.X, f.at.Y)
			c.End()
		}
	}
}

func group(b scene.Box) Group {
	class := ClassNode
	if b.Kind == scene.Container {
		class = ClassCluster
	}
	name := b.Name
	if name == "" {
		name = b.ID
	}
	label := b.Label
	if b.Inferred {
		label = strings.TrimSpace(label + " (inferred)")
	}
	if b.Missing {
		name = b.Note // why there is nothing to see
	}
	return Group{ID: b.ID, Class: class, Name: name, Label: label}
}

func edgeGroup(s *scene.Scene, e scene.Edge, suffix string) Group {
	from, to := s.Boxes[e.From], s.Boxes[e.To]
	return Group{
		ID: e.ID + suffix, Class: ClassEdge, Name: from.Name + "->" + to.Name,
		Label: strings.TrimSpace(from.Label + " to " + to.Label + " " + e.Text),
	}
}

// groundOf is the colour behind the caption of a container: its own, or that
// of the nearest one around it that has any.
func groundOf(s *scene.Scene, i int) string {
	for ; i >= 0; i = s.Boxes[i].Parent {
		if f := s.Boxes[i].Style.Fill; f != "" {
			return f
		}
	}
	return pageColor
}

// within cuts r so that it does not cover the border of its container.
func within(r, box scene.Rect, st scene.Style) scene.Rect {
	box = box.Grown(-st.Width / 2)
	x, y := max(r.X, box.X), max(r.Y, box.Y)
	return scene.Rect{X: x, Y: y, W: max(0, min(r.Right(), box.Right())-x), H: max(0, min(r.Bottom(), box.Bottom())-y)}
}

// Items draws the content of a block at a position.
func Items(c Canvas, items []scene.Item, x, y float64) {
	for _, it := range items {
		switch it := it.(type) {
		case scene.Text:
			it.X += x
			it.Y += y
			c.Text(it)
		case scene.Picture:
			c.Image(it.R.Moved(x, y), it.Image)
		case scene.Disc:
			c.Disc(scene.Point{X: it.Center.X + x, Y: it.Center.Y + y}, it.R, it.Fill)
		case scene.Panel:
			c.Rect(it.R.Moved(x, y), it.Style)
		}
	}
}

// line draws an edge with its arrowheads. The line ends inside the head, not at
// its point, which it would blunt.
func line(c Canvas, points []scene.Point, e scene.Edge) {
	p, heads := shapes(points, e, 0)
	if p == nil {
		return
	}
	c.Line(p, e.Color, e.Width, e.Dashed)
	for _, h := range heads {
		c.Polygon(h, e.Color)
	}
}

// halo draws the same, a little larger, for the line to lie on.
func halo(c Canvas, points []scene.Point, e scene.Edge) {
	p, heads := shapes(points, e, scene.HaloWidth)
	if p == nil {
		return
	}
	c.Line(p, e.Halo, e.Width+2*scene.HaloWidth, false)
	for _, h := range heads {
		c.Polygon(h, e.Halo)
	}
}

// shapes returns the line and the arrowheads of an edge, the latter with sides
// that are further out by so much.
func shapes(points []scene.Point, e scene.Edge, by float64) (p []scene.Point, heads [][]scene.Point) {
	if len(points) < 2 {
		return nil, nil
	}
	p = append([]scene.Point(nil), points...)
	n := len(p)
	length, half := e.Arrowhead()
	head := func(tip, from scene.Point) (end scene.Point) {
		way := scene.Length(tip.X-from.X, tip.Y-from.Y)
		if way < 1 {
			return tip
		}
		dx, dy := (tip.X-from.X)/way, (tip.Y-from.Y)/way
		l := min(length, way)
		end = scene.Point{X: tip.X - float64(dx*l*0.8), Y: tip.Y - float64(dy*l*0.8)}
		// A side moves out by as much as its corners do at right angles to it.
		slant := scene.Length(l, half) / half
		h, tip := half+float64(by*(half/l+slant*half/l)), scene.Point{X: tip.X + float64(dx*by*slant), Y: tip.Y + float64(dy*by*slant)}
		l += float64(by * (slant + 1))
		base := scene.Point{X: tip.X - float64(dx*l), Y: tip.Y - float64(dy*l)}
		heads = append(heads, []scene.Point{tip, {X: base.X - float64(dy*h), Y: base.Y + float64(dx*h)}, {X: base.X + float64(dy*h), Y: base.Y - float64(dx*h)}})
		return end
	}
	p[n-1] = head(points[n-1], points[n-2])
	if e.Both {
		p[0] = head(points[0], points[1])
	}
	return p, heads
}
