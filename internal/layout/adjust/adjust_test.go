package adjust_test

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/layout/adjust"
	"github.com/0xnyn/gocasso/internal/layout/measure"
	"github.com/0xnyn/gocasso/internal/scene"
)

func block(w, h float64) scene.Block {
	return scene.Block{W: w, H: h, Items: []scene.Item{scene.Panel{R: scene.Rect{W: w, H: h}}}}
}

// build makes a scene and geometry of boxes at given places. A box with a
// parent that is not a container makes it one.
type placed struct {
	parent    int
	container bool
	at        scene.Rect
}

func setup(boxes []placed, edges ...scene.Edge) (*scene.Scene, *layout.Geometry) {
	s := &scene.Scene{Provider: "aws", Edges: edges}
	for i, b := range boxes {
		x := scene.Box{ID: string(rune('a' + i)), Name: string(rune('a' + i)), Parent: b.parent, W: b.at.W, H: b.at.H, Body: scene.Rect{W: b.at.W, H: b.at.H}, Icon: -1}
		if b.container {
			x.Kind = scene.Container
		}
		s.Boxes = append(s.Boxes, x)
		if b.parent >= 0 {
			s.Boxes[b.parent].Children = append(s.Boxes[b.parent].Children, i)
		}
	}
	g := layout.New("test", s)
	for i, b := range boxes {
		g.Boxes[i] = b.at
	}
	return s, g
}

func finish(t *testing.T, s *scene.Scene, g *layout.Geometry) *layout.Geometry {
	t.Helper()
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	out, err := adjust.Finish(t.Context(), s, g)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPlaceTitles(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		side  scene.Side
		align scene.Align
		inset float64
		want  scene.Rect
	}{
		"aws corner":   {scene.Top, scene.Left, 0, scene.Rect{X: 100, Y: 200, W: 80, H: 40}},
		"aws zone":     {scene.Top, scene.Center, 10, scene.Rect{X: 360, Y: 210, W: 80, H: 40}},
		"azure group":  {scene.Bottom, scene.Left, 12, scene.Rect{X: 112, Y: 448, W: 80, H: 40}},
		"azure vnet":   {scene.Bottom, scene.Right, 12, scene.Rect{X: 608, Y: 448, W: 80, H: 40}},
		"azure zone":   {scene.Bottom, scene.Center, 12, scene.Rect{X: 360, Y: 448, W: 80, H: 40}},
		"google cloud": {scene.Top, scene.Left, 12, scene.Rect{X: 112, Y: 212, W: 80, H: 40}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, g := setup([]placed{{-1, true, scene.Rect{X: 100, Y: 200, W: 600, H: 300}}})
			s.Boxes[0].Title = scene.Title{Block: block(80, 40), Side: tt.side, Align: tt.align, Inset: tt.inset}
			s.Boxes[0].Badge = block(50, 30)
			adjust.PlaceTitles(s, g)
			if g.Titles[0] != tt.want {
				t.Errorf("title at %v, want %v", g.Titles[0], tt.want)
			}
			if want := (scene.Rect{X: 642, Y: 208, W: 50, H: 30}); g.Badges[0] != want {
				t.Errorf("badge at %v, want %v", g.Badges[0], want)
			}
		})
	}
}

// Two zones with a node each, a node between them, and an edge from zone to
// zone that the engine did not route.
func obstacleCourse() (*scene.Scene, *layout.Geometry) {
	return setup([]placed{
		{-1, true, scene.Rect{X: 0, Y: 0, W: 300, H: 300}},
		{0, false, scene.Rect{X: 100, Y: 100, W: 100, H: 100}},
		{-1, true, scene.Rect{X: 400, Y: 0, W: 200, H: 300}},
		{2, false, scene.Rect{X: 450, Y: 100, W: 100, H: 100}},
		{-1, true, scene.Rect{X: 700, Y: 0, W: 300, H: 300}},
		{4, false, scene.Rect{X: 800, Y: 100, W: 100, H: 100}},
	}, scene.Edge{ID: "e1", From: 1, To: 5, Width: 2})
}

func TestRerouteAvoidsBoxes(t *testing.T) {
	t.Parallel()
	for name, given := range map[string][]scene.Point{
		"no route":            nil,
		"route through boxes": {{X: 200, Y: 150}, {X: 800, Y: 150}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, g := obstacleCourse()
			g.Routes[0].Points = given
			out := finish(t, s, g)
			if m := measure.Of(s, out); m.ThroughBox+m.ThroughNode+m.Unrouted+m.Detached+m.Diagonal > 0 {
				t.Errorf("route %v: %+v", out.Routes[0].Points, m)
			}
			if len(g.Routes[0].Points) != len(given) {
				t.Error("the engine's geometry was changed")
			}
		})
	}
}

func TestRerouteLeavesGoodRoutes(t *testing.T) {
	t.Parallel()
	s, g := obstacleCourse()
	route := []scene.Point{{X: 150, Y: 200}, {X: 150, Y: 350}, {X: 850, Y: 350}, {X: 850, Y: 200}}
	g.Routes[0].Points = route
	if err := adjust.Reroute(t.Context(), s, g); err != nil {
		t.Fatal(err)
	}
	for i, p := range g.Routes[0].Points {
		if p != route[i] {
			t.Fatalf("the route became %v", g.Routes[0].Points)
		}
	}
}

func TestRerouteAvoidsCaption(t *testing.T) {
	t.Parallel()
	s, g := setup([]placed{
		{-1, false, scene.Rect{X: 100, Y: 0, W: 100, H: 100}},
		{-1, true, scene.Rect{X: 0, Y: 200, W: 400, H: 300}},
		{1, false, scene.Rect{X: 100, Y: 320, W: 100, H: 100}},
	}, scene.Edge{ID: "e1", From: 0, To: 2, Width: 2})
	s.Boxes[1].Title = scene.Title{Block: block(220, 40)}
	g.Routes[0].Points = []scene.Point{{X: 150, Y: 100}, {X: 150, Y: 320}}
	if m := measure.Of(s, finish(t, s, g)); m.ThroughTitle > 0 {
		t.Errorf("%+v", m)
	}
}

// Boxed in on all sides there is no way, but the edge must not vanish.
func TestRerouteWithoutWay(t *testing.T) {
	t.Parallel()
	s, g := setup([]placed{
		{-1, false, scene.Rect{X: 200, Y: 200, W: 100, H: 100}},
		{-1, false, scene.Rect{X: 100, Y: 195, W: 98, H: 110}},
		{-1, false, scene.Rect{X: 302, Y: 195, W: 98, H: 110}},
		{-1, false, scene.Rect{X: 100, Y: 90, W: 300, H: 100}},
		{-1, false, scene.Rect{X: 100, Y: 310, W: 300, H: 100}},
		{-1, false, scene.Rect{X: 700, Y: 200, W: 100, H: 100}},
	}, scene.Edge{ID: "e1", From: 0, To: 5, Width: 2})
	if p := finish(t, s, g).Routes[0].Points; len(p) != 2 {
		t.Errorf("route %v, want a straight line", p)
	}
}

// Peerings run from border to border of the two networks.
func TestGroupLink(t *testing.T) {
	t.Parallel()
	s, g := obstacleCourse()
	s.Edges = []scene.Edge{{ID: "e1", Kind: scene.GroupLink, From: 0, To: 2, Both: true, Width: 4, Label: block(60, 80)}}
	out := finish(t, s, g)
	p, a, b := out.Routes[0].Points, out.Boxes[0], out.Boxes[2]
	if len(p) != 2 || p[0].X != a.Right() || p[1].X != b.X || p[0].Y != p[1].Y {
		t.Errorf("link %v between %v and %v is not a straight line across the gap", p, a, b)
	}
}

func TestCancelled(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	s, g := obstacleCourse()
	if _, err := adjust.Finish(ctx, s, g); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v", err)
	}
}

func TestTouch(t *testing.T) {
	t.Parallel()
	s, g := setup([]placed{
		{-1, false, scene.Rect{X: 0, Y: 0, W: 200, H: 200}},
		{-1, false, scene.Rect{X: 0, Y: 400, W: 200, H: 200}},
	}, scene.Edge{ID: "e1", From: 0, To: 1}, scene.Edge{ID: "e2", From: 0, To: 1})
	s.Boxes[1].Body = scene.Rect{X: 40, Y: 30, W: 120, H: 120}
	g.Routes[0].Points = []scene.Point{{X: 100, Y: 200}, {X: 100, Y: 400}}
	g.Routes[1].Points = []scene.Point{{X: 10, Y: 200}, {X: 10, Y: 400}}
	adjust.Touch(s, g)
	if p := g.Routes[0].Points[1]; p != (scene.Point{X: 100, Y: 430}) {
		t.Errorf("the line ends at %v, not at the icon", p)
	}
	if p := g.Routes[1].Points[1]; p != (scene.Point{X: 10, Y: 400}) {
		t.Errorf("a line beside the icon was moved to %v", p)
	}
}

func TestPlaceLabels(t *testing.T) {
	t.Parallel()
	s, g := setup([]placed{
		{-1, false, scene.Rect{X: 0, Y: 0, W: 100, H: 100}},
		{-1, false, scene.Rect{X: 900, Y: 0, W: 100, H: 100}},
		{-1, false, scene.Rect{X: 450, Y: 55, W: 100, H: 100}}, // just below the middle of the line
	}, scene.Edge{ID: "e1", From: 0, To: 1, Label: block(90, 30)}, scene.Edge{ID: "e2", From: 0, To: 1, Label: block(90, 30)})
	for i := range g.Routes {
		g.Routes[i].Points = []scene.Point{{X: 100, Y: 50}, {X: 900, Y: 50}}
	}
	adjust.PlaceLabels(t.Context(), s, g)
	a, b := g.Routes[0].Label, g.Routes[1].Label
	if a.Empty() || b.Empty() || a.Overlaps(b, 0) || a.Overlaps(g.Boxes[2], 0) || b.Overlaps(g.Boxes[2], 0) {
		t.Errorf("labels at %v and %v", a, b)
	}
}

func TestFurnish(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ footer, legend float64 }{
		"side by side": {500, 600}, "stacked": {900, 1200}, "footer alone": {500, 0}, "none": {},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, g := setup([]placed{{-1, false, scene.Rect{X: -50, Y: -20, W: 100, H: 100}}})
			s.Title = block(400, 60)
			if tt.footer > 0 {
				s.Footer = block(tt.footer, 80)
			}
			if tt.legend > 0 {
				s.Legend = block(tt.legend, 300)
			}
			adjust.Furnish(s, g)
			page := scene.Rect{W: g.W, H: g.H}
			for _, r := range []scene.Rect{g.Title, g.Footer, g.Legend, g.Boxes[0]} {
				if !r.Empty() && !page.Contains(r, 0) {
					t.Errorf("%v is off the page %v", r, page)
				}
			}
			box := g.Boxes[0]
			if g.Title.Bottom() >= box.Y || math.Abs(g.Title.Center().X-box.Center().X) > 0.1 {
				t.Errorf("title at %v, box at %v", g.Title, box)
			}
			if g.Footer.Empty() != (tt.footer == 0) || g.Legend.Empty() != (tt.legend == 0) || g.Footer.Overlaps(g.Legend, 0) {
				t.Errorf("footer at %v, legend at %v", g.Footer, g.Legend)
			}
			if !g.Footer.Empty() && g.Footer.Y <= box.Bottom() {
				t.Errorf("footer at %v, box at %v", g.Footer, box)
			}
		})
	}
}
