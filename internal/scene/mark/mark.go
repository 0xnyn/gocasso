package mark

import (
	"math"
	"slices"

	"github.com/0xnyn/gocasso/internal/scene"
	"github.com/0xnyn/gocasso/internal/scene/text"
	"github.com/0xnyn/gocasso/internal/style"
)

// Apply returns the scene with marks on its boxes; by has Text, Tone and Title
// by name of the node, and the scene given is not changed. A mark without text
// is not drawn. The names that no box has come back sorted.
//
// Marks take no room of their own, see [scene.Box.MarkArea]. So the scene has
// the same arrangement with any marks, or none. MarkLegend is set to what explains
// them; it has a place only if the marks are there before the layout is finished.
func Apply(s *scene.Scene, by map[string]scene.Mark) (marked *scene.Scene, notDrawn []string, err error) {
	m, err := text.NewMeasurer()
	if err != nil {
		return nil, nil, err
	}
	out := *s
	out.Boxes, out.Edges = slices.Clone(s.Boxes), slices.Clone(s.Edges)
	found := map[string]bool{}
	for i := range out.Boxes {
		b := &out.Boxes[i]
		b.Mark = scene.Mark{}
		if x, ok := by[b.Name]; ok && b.Name != "" {
			found[b.Name] = true
			b.Mark = OnBox(m, b, x)
		}
	}
	for i := range out.Edges {
		e := &out.Edges[i]
		e.Mark = scene.Mark{}
		if x, ok := by[e.Name]; ok && e.Name != "" {
			if e.Mark = OnEdge(m, e, x); !e.Mark.Block.Empty() {
				found[e.Name] = true
			}
		}
	}
	for name, x := range by {
		if !found[name] && x.Text != "" {
			notDrawn = append(notDrawn, name)
		}
	}
	slices.Sort(notDrawn)
	out.MarkLegend = legend(m, &out)
	return &out, notDrawn, nil
}

// OnBox returns a mark with its block, for a box. The sign gets smaller if it
// would not fit the box's icon, or the margin of a container.
func OnBox(m *text.Measurer, b *scene.Box, x scene.Mark) scene.Mark {
	if b.Kind == scene.Container {
		// Its width is not known yet; there is always more than a mark needs,
		// because the content is wider.
		return draw(m, x, math.Inf(1), min(style.MarkBoxHeight, b.Pad-2*scene.MarkInset))
	}
	icon, ok := b.Picture()
	if !ok {
		icon = b.Body
	}
	return draw(m, x, min(icon.Right()+scene.MarkOverhang, b.W)-icon.X, icon.H)
}

// OnEdge is OnBox for an edge: a peering with an icon in its label. Others have
// no place for a mark, and get none.
func OnEdge(m *text.Measurer, e *scene.Edge, x scene.Mark) scene.Mark {
	icon, ok := e.Picture()
	if !ok {
		x.Block = scene.Block{}
		return x
	}
	return draw(m, x, icon.W+scene.MarkOverhang, icon.H)
}

// draw makes the block, at most so wide and high.
func draw(m *text.Measurer, x scene.Mark, most, high float64) scene.Mark {
	x.Block = scene.Block{}
	if x.Text == "" || high <= 0 || most <= 0 {
		return x
	}
	const height, size, border = style.MarkHeight, style.MarkText * style.MarkHeight, 2.5
	width := m.Width(x.Text, size, true)
	w := max(height, width+0.5*height)
	k := min(1, high/height, most/w)
	fill, ink := style.Tone(x.Tone)
	w, h := w*k, height*k
	x.Block = scene.Block{W: w, H: h, Items: []scene.Item{
		// The white border sets it off from the picture below it.
		scene.Panel{
			R:     scene.Rect{W: w, H: h}.Grown(float64(-border * k / 2)),
			Style: scene.Style{Fill: fill, Stroke: "#FFFFFF", Width: border * k, Radius: float64(h/2) - float64(border*k/2)},
		},
		scene.Text{
			X: w / 2, Y: float64(h/2) + float64(size*k*(text.Ascent-text.Descent)/2), Anchor: scene.Center,
			S: x.Text, Size: size * k, Bold: true, Color: ink, W: width * k,
		},
	}}
	return x
}
