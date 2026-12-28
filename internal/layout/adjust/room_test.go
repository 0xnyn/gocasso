package adjust_test

import (
	"testing"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/layout/adjust"
	"github.com/0xnyn/gocasso/internal/layout/measure"
	"github.com/0xnyn/gocasso/internal/scene"
)

// Three lines run side by side, closer to each other than the label of the one in
// the middle is wide. The others move away.
func TestMakeRoom(t *testing.T) {
	t.Parallel()
	s, g := setup([]placed{
		{-1, false, scene.Rect{X: 100, Y: 0, W: 120, H: 100}},
		{-1, false, scene.Rect{X: 100, Y: 500, W: 120, H: 100}},
	}, scene.Edge{ID: "e1", From: 0, To: 1, Width: 2}, scene.Edge{ID: "e2", From: 0, To: 1, Width: 2, Label: block(90, 26)}, scene.Edge{ID: "e3", From: 0, To: 1, Width: 2})
	for i, x := range []float64{142, 160, 178} {
		g.Routes[i].Points = []scene.Point{{X: x, Y: 100}, {X: x, Y: 500}}
	}
	adjust.PlaceLabels(t.Context(), s, g)
	if m := measure.Of(s, g); m.LabelOnLine != 1 {
		t.Fatalf("%d labels on lines before; the test is of no use", m.LabelOnLine)
	}
	if err := adjust.MakeRoom(t.Context(), s, g); err != nil {
		t.Fatal(err)
	}
	if m := measure.Of(s, g); m.LabelOnLine+m.LabelOnHead+m.Shared+m.Unrouted+m.Detached > 0 {
		t.Errorf("%+v", m)
	}
}

// A label for which there is no room stays, and is counted.
func TestNoRoom(t *testing.T) {
	t.Parallel()
	wall := []placed{ // a shaft without another way
		{-1, true, scene.Rect{X: 0, Y: 0, W: 200, H: 600}},
		{0, false, scene.Rect{X: 40, Y: 20, W: 120, H: 100}},
		{0, false, scene.Rect{X: 40, Y: 200, W: 120, H: 100}},
	}
	s, g := setup(wall, scene.Edge{ID: "e1", From: 1, To: 2, Width: 2}, scene.Edge{ID: "e2", From: 1, To: 2, Width: 2, Label: block(190, 60)})
	g.Routes[0].Points = []scene.Point{{X: 90, Y: 120}, {X: 90, Y: 200}}
	g.Routes[1].Points = []scene.Point{{X: 110, Y: 120}, {X: 110, Y: 200}}
	adjust.PlaceLabels(t.Context(), s, g)
	if err := adjust.MakeRoom(t.Context(), s, g); err != nil {
		t.Fatal(err)
	}
	if g.Routes[1].Label.Empty() || len(g.Routes[0].Points) < 2 {
		t.Error("the label or a line is gone")
	}
}

// Lines end beside the flow steps and the badge of a node, not under them.
func TestLinesAvoidSigns(t *testing.T) {
	t.Parallel()
	for name, from := range map[string]scene.Rect{
		"from the left": {X: 0, Y: 300, W: 100, H: 100}, "from above": {X: 400, Y: 0, W: 100, H: 100},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, g := setup([]placed{{-1, false, from}, {-1, false, scene.Rect{X: 350, Y: 300, W: 200, H: 170}}}, scene.Edge{ID: "e1", From: 0, To: 1, Width: 2.5})
			to := &s.Boxes[1]
			to.Body = scene.Rect{X: 40, Y: 40, W: 120, H: 120}
			to.Items = []scene.Item{
				scene.Picture{R: to.Body},
				scene.Disc{Center: scene.Point{X: 20, Y: 100}, R: 18}, // beside the middle of the icon
				scene.Picture{R: scene.Rect{X: 80, Y: 0, W: 36, H: 36}, Image: 0},
			}
			s.Images = []scene.Image{{}}
			out := finish(t, s, g)
			if m := measure.Of(s, out); m.SignOnLine+m.Unrouted+m.Detached > 0 {
				t.Errorf("%+v, the line runs %v", m, out.Routes[0].Points)
			}
			// What the metric is worth: a line through the middle.
			out.Routes[0].Points = []scene.Point{{X: 0, Y: out.Boxes[1].Y + 100}, {X: out.Boxes[1].X + 40, Y: out.Boxes[1].Y + 100}}
			if m := measure.Of(s, out); m.SignOnLine != 1 {
				t.Errorf("a line through a step counts as %d", m.SignOnLine)
			}
		})
	}
}

// Two lines that cross, of which neither can do better while the other is where it
// is.
func TestUntangle(t *testing.T) {
	t.Parallel()
	boxes := []placed{
		{-1, false, scene.Rect{X: 0, Y: 0, W: 100, H: 100}},
		{-1, false, scene.Rect{X: 300, Y: 0, W: 100, H: 100}},
		{-1, false, scene.Rect{X: 0, Y: 400, W: 100, H: 100}},
		{-1, false, scene.Rect{X: 300, Y: 400, W: 100, H: 100}},
	}
	s, g := setup(boxes, scene.Edge{ID: "e1", From: 0, To: 3, Width: 2}, scene.Edge{ID: "e2", From: 1, To: 2, Width: 2})
	if err := adjust.Untangle(t.Context(), s, g); err != nil {
		t.Fatal(err)
	}
	// One line can go around everything, but that costs more than one crossing.
	if n := layout.Crossings(g); n > 1 {
		t.Errorf("%d crossings", n)
	}
	if m := measure.Of(s, g); m.Shared+m.Touching+m.Unrouted > 0 {
		t.Errorf("%+v", m)
	}
}
