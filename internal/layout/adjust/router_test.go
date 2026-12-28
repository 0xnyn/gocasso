package adjust_test

import (
	"math"
	"testing"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/layout/adjust"
	"github.com/0xnyn/gocasso/internal/layout/measure"
	"github.com/0xnyn/gocasso/internal/scene"
)

func route(t *testing.T, s *scene.Scene, g *layout.Geometry) measure.Report {
	t.Helper()
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := adjust.Reroute(t.Context(), s, g); err != nil {
		t.Fatal(err)
	}
	return measure.Of(s, g)
}

// Every arrowhead has a straight piece of line before it, also at both ends of
// a line and for thick ones, whose heads are larger.
func TestHeadRoom(t *testing.T) {
	t.Parallel()
	for _, both := range []bool{false, true} {
		for _, width := range []float64{2.5, 4} {
			for x := 0.0; x <= 600; x += 37 {
				for y := 200.0; y <= 400; y += 50 {
					s, g := setup([]placed{
						{-1, false, scene.Rect{X: 0, Y: 0, W: 100, H: 100}},
						{-1, false, scene.Rect{X: x, Y: y, W: 100, H: 100}},
					}, scene.Edge{ID: "e1", From: 0, To: 1, Width: width, Both: both})
					m := route(t, s, g)
					if m.Squashed+m.Unrouted+m.Detached+m.Diagonal+m.ThroughNode > 0 {
						t.Errorf("both %t, width %g, box at %g, %g: %v", both, width, x, y, g.Routes[0].Points)
					}
				}
			}
		}
	}
}

// An engine's route with a bend just before the head gets a new one.
func TestSquashedRouteIsReplaced(t *testing.T) {
	t.Parallel()
	s, g := setup([]placed{
		{-1, false, scene.Rect{X: 0, Y: 0, W: 100, H: 100}},
		{-1, false, scene.Rect{X: 300, Y: 300, W: 100, H: 100}},
	}, scene.Edge{ID: "e1", From: 0, To: 1, Width: 2.5})
	g.Routes[0].Points = []scene.Point{{X: 50, Y: 100}, {X: 50, Y: 292}, {X: 350, Y: 292}, {X: 350, Y: 300}}
	if m := route(t, s, g); m.Squashed > 0 {
		t.Errorf("route %v", g.Routes[0].Points)
	}
}

// Boxes that face each other are joined by a straight line, though the middles
// of their sides are not at the same height.
func TestStraightWhereFacing(t *testing.T) {
	t.Parallel()
	for name, to := range map[string]scene.Rect{
		"right": {X: 300, Y: 40, W: 100, H: 130}, "left": {X: -300, Y: -45, W: 100, H: 100},
		"below": {X: 33, Y: 300, W: 160, H: 100}, "above": {X: -41, Y: -300, W: 100, H: 100},
	} {
		s, g := setup([]placed{{-1, false, scene.Rect{W: 100, H: 100}}, {-1, false, to}}, scene.Edge{ID: "e1", From: 0, To: 1, Width: 2.5})
		if route(t, s, g); len(g.Routes[0].Points) != 2 {
			t.Errorf("%s: %v", name, g.Routes[0].Points)
		}
	}
}

// Two lines that leave a box in the wrong order cross; changing places is enough.
func TestExchange(t *testing.T) {
	t.Parallel()
	s, g := setup([]placed{
		{-1, false, scene.Rect{X: 300, Y: 0, W: 100, H: 100}},
		{-1, false, scene.Rect{X: 0, Y: 400, W: 100, H: 100}},
		{-1, false, scene.Rect{X: 600, Y: 400, W: 100, H: 100}},
	}, scene.Edge{ID: "e1", From: 0, To: 1, Width: 2.5}, scene.Edge{ID: "e2", From: 0, To: 2, Width: 2.5})
	g.Routes[0].Points = []scene.Point{{X: 370, Y: 100}, {X: 370, Y: 250}, {X: 50, Y: 250}, {X: 50, Y: 400}}
	g.Routes[1].Points = []scene.Point{{X: 330, Y: 100}, {X: 330, Y: 220}, {X: 650, Y: 220}, {X: 650, Y: 400}}
	if m := measure.Of(s, g); m.Crossings != 1 {
		t.Fatalf("the test has %d crossings", m.Crossings)
	}
	if m := route(t, s, g); m.Crossings+m.Diagonal+m.Detached > 0 {
		t.Errorf("%+v: %v", m, g.Routes)
	}
}

// Many lines at once, with nothing routed by an engine.
func TestNetworks(t *testing.T) {
	t.Parallel()
	s, g := networks(4)
	m := route(t, s, g)
	if m.Unrouted+m.Detached+m.Diagonal+m.ThroughNode+m.ThroughBox+m.ThroughTitle+m.Squashed > 0 {
		t.Errorf("%+v", m)
	}
	// Again gives the same.
	s2, g2 := networks(4)
	route(t, s2, g2)
	for i := range g.Routes {
		for k, p := range g.Routes[i].Points {
			if q := g2.Routes[i].Points; len(q) != len(g.Routes[i].Points) || math.Abs(p.X-q[k].X)+math.Abs(p.Y-q[k].Y) > 0 {
				t.Fatalf("edge %d: %v, then %v", i, g.Routes[i].Points, q)
			}
		}
	}
}

// A line does not run along the border of a container, neither one that an engine
// drew there nor one of our own, even if there is no other way than close by. The
// case is that of a public address at the edge of its resource group.
func TestNotAlongBorder(t *testing.T) {
	t.Parallel()
	for name, points := range map[string][]scene.Point{
		"our own":     nil,
		"inside":      {{X: 36, Y: 150}, {X: 8, Y: 150}, {X: 8, Y: 1950}, {X: 100, Y: 1950}, {X: 100, Y: 2000}},
		"on it":       {{X: 36, Y: 150}, {X: 0, Y: 150}, {X: 0, Y: 1950}, {X: 100, Y: 1950}, {X: 100, Y: 2000}},
		"just beside": {{X: 36, Y: 150}, {X: -6, Y: 150}, {X: -6, Y: 1950}, {X: 100, Y: 1950}, {X: 100, Y: 2000}},
	} {
		s, g := setup([]placed{
			{-1, true, scene.Rect{X: 0, Y: 0, W: 900, H: 1900}},
			{0, false, scene.Rect{X: 36, Y: 60, W: 230, H: 190}},
			{0, true, scene.Rect{X: 36, Y: 400, W: 820, H: 1400}},
			{-1, false, scene.Rect{X: 0, Y: 2000, W: 230, H: 190}},
		}, scene.Edge{ID: "e1", From: 1, To: 3, Width: 2.5, Both: true})
		for i := range s.Boxes {
			s.Boxes[i].Style = scene.Style{Stroke: "#000000", Width: 2}
		}
		g.Routes[0].Points = points
		if points != nil && measure.Of(s, g).Bordered != 1 {
			t.Fatalf("%s: the test has no line at the border", name)
		}
		if m := route(t, s, g); m.Bordered+m.ThroughBox+m.Squashed+m.Detached > 0 {
			t.Errorf("%s: %+v: %v", name, m, g.Routes[0].Points)
		}
	}
}

// Two lines that cross may not turn at the same place: each would seem to go on as
// the other. The case is an engine's route that does so.
func TestNoSharedBend(t *testing.T) {
	t.Parallel()
	s, g := setup([]placed{
		{-1, false, scene.Rect{X: 0, Y: 250, W: 100, H: 100}},
		{-1, false, scene.Rect{X: 250, Y: 600, W: 100, H: 100}},
		{-1, false, scene.Rect{X: 250, Y: 0, W: 100, H: 100}},
		{-1, false, scene.Rect{X: 600, Y: 250, W: 100, H: 100}},
	}, scene.Edge{ID: "e1", From: 0, To: 1, Width: 2.5}, scene.Edge{ID: "e2", From: 2, To: 3, Width: 2.5})
	g.Routes[0].Points = []scene.Point{{X: 100, Y: 300}, {X: 300, Y: 300}, {X: 300, Y: 600}}
	g.Routes[1].Points = []scene.Point{{X: 300, Y: 100}, {X: 300, Y: 300}, {X: 600, Y: 300}}
	if m := measure.Of(s, g); m.SharedBend != 1 || m.Touching != 2 {
		t.Fatalf("the test has no shared bend: %+v", m)
	}
	if m := route(t, s, g); m.SharedBend+m.Touching+m.Overlaid+m.Unrouted+m.Detached > 0 {
		t.Errorf("%+v: %v", m, g.Routes)
	}
}
