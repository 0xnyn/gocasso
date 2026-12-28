package scene

import "math"

// Point is a position.
type Point struct{ X, Y float64 }

// Length is how far it is by dx and dy.
//
// It is here because a drawing must have the same bytes on every processor.
// math.Hypot, Pow, Exp, Log and Sincos do not promise the last digits; Sqrt does.
// And a compiler may join x*y + z into one step that rounds once, as it does on
// arm64, unless the product is converted: hence float64(x*y) + z wherever
// something is laid out or drawn. TestNoJoinedArithmetic, of cmd/gocasso, finds
// what lacks it.
func Length(dx, dy float64) float64 { return math.Sqrt(float64(dx*dx) + float64(dy*dy)) }

// Rect is an area.
type Rect struct{ X, Y, W, H float64 }

// Right is the x of the right edge.
func (r Rect) Right() float64 { return r.X + r.W }

// Bottom is the y of the lower edge.
func (r Rect) Bottom() float64 { return r.Y + r.H }

// Center is the middle.
func (r Rect) Center() Point { return Point{r.X + float64(r.W/2), r.Y + float64(r.H/2)} }

// Empty reports whether r has no area.
func (r Rect) Empty() bool { return r.W <= 0 || r.H <= 0 }

// Moved returns r shifted.
func (r Rect) Moved(dx, dy float64) Rect { return Rect{r.X + dx, r.Y + dy, r.W, r.H} }

// Grown returns r with d more on each side, or less if d is negative.
func (r Rect) Grown(d float64) Rect {
	x, y, w, h := float64(r.X), float64(r.Y), float64(r.W), float64(r.H) // each can be a product: see Length
	d = float64(d)
	return Rect{x - d, y - d, w + float64(2*d), h + float64(2*d)}
}

// Contains reports whether o is inside r, give or take slack.
func (r Rect) Contains(o Rect, slack float64) bool {
	return o.X >= r.X-slack && o.Y >= r.Y-slack && o.Right() <= r.Right()+slack && o.Bottom() <= r.Bottom()+slack
}

// Overlaps reports whether r and o share more than slack in both directions.
func (r Rect) Overlaps(o Rect, slack float64) bool {
	return min(r.Right(), o.Right())-max(r.X, o.X) > slack && min(r.Bottom(), o.Bottom())-max(r.Y, o.Y) > slack
}

// Union is the smallest rectangle around both; an empty one is ignored.
func (r Rect) Union(o Rect) Rect {
	switch {
	case r.Empty():
		return o
	case o.Empty():
		return r
	}
	x, y := min(r.X, o.X), min(r.Y, o.Y)
	return Rect{x, y, max(r.Right(), o.Right()) - x, max(r.Bottom(), o.Bottom()) - y}
}

// Hits reports whether the segment from a to b passes through r.
func (r Rect) Hits(a, b Point) bool {
	if r.Empty() {
		return false
	}
	t0, t1 := 0.0, 1.0 // Liang-Barsky
	dx, dy := b.X-a.X, b.Y-a.Y
	for _, c := range [4][2]float64{{-dx, a.X - r.X}, {dx, r.Right() - a.X}, {-dy, a.Y - r.Y}, {dy, r.Bottom() - a.Y}} {
		switch {
		case c[0] == 0:
			if c[1] <= 0 {
				return false
			}
		case c[0] < 0:
			t0 = max(t0, c[1]/c[0])
		default:
			t1 = min(t1, c[1]/c[0])
		}
	}
	return t0 < t1
}
