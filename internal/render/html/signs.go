package html

import (
	"cmp"
	"math"
	"slices"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/scene"
	"github.com/0xnyn/gocasso/internal/scene/mark"
	"github.com/0xnyn/gocasso/internal/style"
)

// signs adds the marks of each overlay to its layer, where the other formats
// would draw them.
func (r Renderer) signs(d *page, s *scene.Scene, g *layout.Geometry) error {
	for i := range d.Overlays {
		l := &d.Overlays[i]
		own, ok := r.Signs[l.ID]
		if !ok {
			continue
		}
		by := map[string]scene.Mark{}
		for node, m := range own.Marks {
			by[node] = scene.Mark{Text: m.Text, Tone: string(m.Tone), Title: m.Title}
		}
		marked, _, err := mark.Apply(s, by)
		if err != nil {
			return err
		}
		l.Marks = map[string]sign{}
		used := map[legend]bool{}
		add := func(id string, m scene.Mark, at scene.Rect) {
			if at.Empty() {
				return
			}
			fill, ink := style.Tone(m.Tone)
			l.Marks[id] = sign{
				Text: m.Text, Title: m.Title, Fill: fill, Ink: ink,
				X: cent(at.X), Y: cent(at.Y), W: cent(at.W), H: cent(at.H), Size: cent(sizeOf(m.Block)),
			}
			text, meaning := mark.Meaning(m)
			used[legend{Text: text, Fill: fill, Ink: ink, Meaning: meaning}] = true
		}
		for i := range marked.Boxes {
			b := &marked.Boxes[i]
			add(b.ID, b.Mark, b.MarkArea(g.Boxes[i]))
		}
		for i := range marked.Edges {
			e := &marked.Edges[i]
			add(e.ID, e.Mark, e.MarkArea(g.Routes[i].Label))
		}
		for e := range used {
			l.Legend = append(l.Legend, e)
		}
		slices.SortFunc(l.Legend, func(a, b legend) int {
			return cmp.Or(cmp.Compare(mark.Rank(a.Text), mark.Rank(b.Text)), cmp.Compare(a.Text, b.Text))
		})
		for _, n := range own.NotDrawn {
			l.NotDrawn = append(l.NotDrawn, absent(n))
		}
	}
	return nil
}

func cent(v float64) float64 { return math.Round(v*100) / 100 }

func sizeOf(b scene.Block) float64 {
	for _, it := range b.Items {
		if t, ok := it.(scene.Text); ok {
			return t.Size
		}
	}
	return 0
}
