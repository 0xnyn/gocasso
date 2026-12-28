package layout

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/0xnyn/gocasso/internal/scene"
)

// Engine places the boxes of a scene and routes its edges.
type Engine interface {
	// Name identifies the engine: layered, elk, graphviz or dot.
	Name() string
	// Layout returns positions for all boxes, and for edges as far as the
	// engine routes them; the others have no route. Titles, badges and page
	// furniture are left empty for package adjust. The scene is not changed.
	//
	// When the deadline of the context passes, an engine returns the best it has so
	// far if it can, and else an error: see [Late].
	Layout(ctx context.Context, s *scene.Scene) (*Geometry, error)
}

// Late reports whether the time for a drawing is over. That is no reason to stop:
// what draws then takes the shortest way to a picture. A context that was
// cancelled is one, see [Stopped].
func Late(ctx context.Context) bool { return errors.Is(ctx.Err(), context.DeadlineExceeded) }

// Stopped returns an error if a context was cancelled, but not for one whose
// deadline has passed.
func Stopped(ctx context.Context) error {
	if err := ctx.Err(); err != nil && !Late(ctx) {
		return err
	}
	return nil
}

// Budget returns a context for the layout alone. Its deadline is before that of the
// given one, if it has one, so that there is time left to write the files.
func Budget(ctx context.Context) (context.Context, context.CancelFunc) {
	end, ok := ctx.Deadline()
	if !ok {
		return context.WithCancel(ctx)
	}
	const share = 0.8
	return context.WithTimeout(ctx, time.Duration(share*float64(time.Until(end))))
}

// Spacing that all engines keep, in points.
const (
	// NodeGap is the space between neighbours.
	NodeGap = 60.0
	// LayerGap is the space between rows, where lines turn.
	LayerGap = 80.0
	// LineGap is the space between parallel lines.
	LineGap = 16.0
	// BorderGap is the space between the border of a container and a line that runs
	// along it.
	BorderGap = 12.0
)

// AlongBorder returns the length for which a horizontal or vertical segment runs
// beside a side of a box, on either side of it, closer than gap.
func AlongBorder(r scene.Rect, a, b scene.Point, gap float64) float64 {
	along, across := 0.0, 0.0
	var sides [2]float64
	var from, to float64
	if math.Abs(a.X-b.X) < math.Abs(a.Y-b.Y) {
		across, sides, from, to = a.X, [2]float64{r.X, r.Right()}, r.Y, r.Bottom()
		along = min(max(a.Y, b.Y), to) - max(min(a.Y, b.Y), from)
	} else {
		across, sides, from, to = a.Y, [2]float64{r.Y, r.Bottom()}, r.X, r.Right()
		along = min(max(a.X, b.X), to) - max(min(a.X, b.X), from)
	}
	for _, side := range sides {
		if math.Abs(across-side) < gap {
			return max(0, along)
		}
	}
	return 0
}

// Geometry is where everything goes. Boxes, Titles and Badges are indexed like
// Scene.Boxes, Routes like Scene.Edges.
type Geometry struct {
	// Engine is the name of the engine.
	Engine string `json:"engine"`
	// Hurried is set if the time was over before the layout was finished: some lines
	// may be straight, through what is in their way, and others longer than needed.
	Hurried bool `json:"hurried,omitempty"`
	// W and H are the size of the page; everything is within it.
	W float64 `json:"w"`
	H float64 `json:"h"`

	Boxes []scene.Rect `json:"boxes"`
	// Titles are the captions of containers, empty for nodes.
	Titles []scene.Rect `json:"titles"`
	// Badges are the badges of containers, empty for all else.
	Badges []scene.Rect `json:"badges"`
	Routes []Route      `json:"routes"`

	// Title, Footer and Legend are empty if the scene has none.
	Title  scene.Rect `json:"title"`
	Footer scene.Rect `json:"footer"`
	Legend scene.Rect `json:"legend"`
	// MarkLegend is empty if the scene has no marks.
	MarkLegend scene.Rect `json:"markLegend,omitzero"`
}

// Route is the way of an edge.
type Route struct {
	// Points go from Edge.From to Edge.To. Two or more, or none if the edge
	// could not be routed.
	Points []scene.Point `json:"points"`
	// Label is where the edge's label goes, empty if it has none.
	Label scene.Rect `json:"label"`
}

// New returns a geometry with room for the scene.
func New(engine string, s *scene.Scene) *Geometry {
	return &Geometry{
		Engine: engine,
		Boxes:  make([]scene.Rect, len(s.Boxes)),
		Titles: make([]scene.Rect, len(s.Boxes)),
		Badges: make([]scene.Rect, len(s.Boxes)),
		Routes: make([]Route, len(s.Edges)),
	}
}

// Check returns an error if the geometry does not fit the scene or has numbers
// that cannot be drawn, such as an engine's silent failure.
func (g *Geometry) Check(s *scene.Scene) error {
	if len(g.Boxes) != len(s.Boxes) || len(g.Routes) != len(s.Edges) || len(g.Titles) != len(s.Boxes) || len(g.Badges) != len(s.Boxes) {
		return fmt.Errorf("%s: the geometry has %d boxes and %d routes, the scene %d and %d",
			g.Engine, len(g.Boxes), len(g.Routes), len(s.Boxes), len(s.Edges))
	}
	bad := func(v ...float64) bool {
		for _, x := range v {
			if math.IsNaN(x) || math.Abs(x) > 1e8 {
				return true
			}
		}
		return false
	}
	for i, r := range g.Boxes {
		if bad(r.X, r.Y, r.W, r.H) || r.Empty() {
			return fmt.Errorf("%s: box %s has no usable position: %v", g.Engine, s.Boxes[i].ID, r)
		}
	}
	for i, r := range g.Routes {
		for _, p := range r.Points {
			if bad(p.X, p.Y) {
				return fmt.Errorf("%s: edge %s has no usable route", g.Engine, s.Edges[i].ID)
			}
		}
	}
	return nil
}

// Straighten drops points that repeat or lie on the line between their
// neighbours.
func Straighten(points []scene.Point) []scene.Point {
	const eps = 0.05
	same := func(a, b float64) bool { return math.Abs(a-b) < eps }
	var out []scene.Point
	for _, p := range points {
		n := len(out)
		if n > 0 && same(out[n-1].X, p.X) && same(out[n-1].Y, p.Y) {
			continue
		}
		if n > 1 && (same(out[n-2].X, out[n-1].X) && same(out[n-1].X, p.X) || same(out[n-2].Y, out[n-1].Y) && same(out[n-1].Y, p.Y)) {
			out[n-1] = p
			continue
		}
		out = append(out, p)
	}
	return out
}

// Inside is the space a container needs above and below its content: its margin
// and room for its caption and badge.
func Inside(b scene.Box) (top, bottom float64) {
	top, bottom = b.Pad, b.Pad
	if band := b.Title.Band(); band > 0 {
		if b.Title.Side == scene.Bottom {
			bottom = band + b.Pad/3
		} else {
			top = band + max(24, b.Pad/2)
		}
	}
	if !b.Badge.Empty() {
		top = max(top, b.Badge.H+float64(b.Pad/2)+8)
	}
	return top, bottom
}
