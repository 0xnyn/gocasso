package raster

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"slices"

	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/font/opentype"
	"github.com/golang/freetype/raster"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/math/f64"
	"golang.org/x/image/math/fixed"

	"github.com/0xnyn/gocasso/internal/scene"
)

// pixels is a pen for a picture. Edges are smoothed by the share of a pixel
// that a shape covers, and colours are blended as they are, not by light, as
// browsers do.
type pixels struct {
	img     *image.RGBA
	scale   float64 // pixels per point
	area    *raster.Rasterizer
	painter *raster.RGBAPainter
	// scaled are the pictures in the type that is fastest to draw.
	scaled map[image.Image]*image.RGBA
}

func newPixels(img *image.RGBA, scale float64) *pixels {
	size := img.Bounds().Size()
	p := &pixels{img: img, scale: scale, area: raster.NewRasterizer(size.X, size.Y), painter: raster.NewRGBAPainter(img), scaled: map[image.Image]*image.RGBA{}}
	p.area.UseNonZeroWinding = true
	return p
}

func (p *pixels) paint(ink color.NRGBA) {
	p.painter.SetColor(ink)
	p.area.Rasterize(p.painter)
	p.area.Clear()
}

// at turns a point into the numbers of the rasterizer, 1/64 pixel. They have 32
// bits, so what is far outside the picture is moved closer.
func (p *pixels) at(q scene.Point) fixed.Point26_6 {
	const far = 1 << 20
	f := func(v float64) fixed.Int26_6 {
		return fixed.Int26_6(math.Round(64 * max(-far, min(far, v*p.scale))))
	}
	return fixed.Point26_6{X: f(q.X), Y: f(q.Y)}
}

func (p *pixels) polygon(points ...scene.Point) {
	first := p.at(points[0])
	p.area.Start(first)
	for _, q := range points[1:] {
		p.area.Add1(p.at(q))
	}
	p.area.Add1(first)
}

func (p *pixels) fill(o outline, ink color.NRGBA) {
	p.polygon(p.flat(o)...)
	p.paint(ink)
}

// flat replaces curves by lines that are at most a small part of a pixel away.
func (p *pixels) flat(o outline) []scene.Point {
	points := []scene.Point{o.start}
	from := o.start
	for _, s := range o.parts {
		if s.curve {
			size := (math.Abs(s.to.X-from.X) + math.Abs(s.to.Y-from.Y)) * p.scale
			n := int(max(4, min(200, 2*math.Sqrt(size))))
			for i := 1; i < n; i++ {
				t := float64(i) / float64(n)
				u := 1 - t
				a, b, c, d := u*u*u, 3*u*u*t, 3*u*t*t, t*t*t
				points = append(points, scene.Point{X: float64(a*from.X) + float64(b*s.c1.X) + float64(c*s.c2.X) + float64(d*s.to.X), Y: float64(a*from.Y) + float64(b*s.c1.Y) + float64(c*s.c2.Y) + float64(d*s.to.Y)})
			}
		}
		points = append(points, s.to)
		from = s.to
	}
	return points
}

// stroke fills the area between the two sides of a line. The sides are one
// outline: the rasterizer adds up the shares of a pixel that overlapping shapes
// cover, which would leave dark spots at corners.
func (p *pixels) stroke(o outline, ink color.NRGBA, width float64, dashed bool) {
	points := p.flat(o)
	h := width / 2
	switch {
	case dashed:
		if o.closed {
			points = append(points, points[0])
		}
		for _, piece := range dashes(points, 4*width, 3*width) {
			p.band(piece, h, o.round)
		}
	case o.closed:
		points = distinct(append(points, points[0]))
		if len(points) < 3 {
			return
		}
		points = points[:len(points)-1]
		p.polygon(side(points, true, h, o.round, p.scale)...)
		slices.Reverse(points)
		p.polygon(side(points, true, h, o.round, p.scale)...)
	default:
		p.band(points, h, o.round)
	}
	p.paint(ink)
}

func (p *pixels) band(points []scene.Point, h float64, round bool) {
	points = distinct(points)
	if len(points) < 2 {
		return
	}
	area := side(points, false, h, round, p.scale)
	slices.Reverse(points)
	p.polygon(append(area, side(points, false, h, round, p.scale)...)...)
}

// distinct drops points that repeat the one before.
func distinct(points []scene.Point) []scene.Point {
	return slices.CompactFunc(slices.Clone(points), func(a, b scene.Point) bool {
		return scene.Length(a.X-b.X, a.Y-b.Y) < 1e-6
	})
}

// side returns the line at distance h to the left of a line, seen on the page.
// No two points in a row may be equal.
func side(points []scene.Point, closed bool, h float64, round bool, scale float64) []scene.Point {
	n := len(points)
	type vector struct{ x, y, length float64 }
	// way is the direction from point i to the next.
	way := func(i int) vector {
		a, b := points[(i+n)%n], points[(i+1)%n]
		l := scene.Length(b.X-a.X, b.Y-a.Y)
		return vector{(b.X - a.X) / l, (b.Y - a.Y) / l, l}
	}
	var out []scene.Point
	for i, q := range points {
		if !closed && (i == 0 || i == n-1) {
			v := way(min(i, n-2))
			out = append(out, scene.Point{X: q.X + float64(v.y*h), Y: q.Y - float64(v.x*h)})
			continue
		}
		v, w := way(i-1), way(i)
		cross, dot := float64(v.x*w.y)-float64(v.y*w.x), float64(v.x*w.x)+float64(v.y*w.y)
		// The two sides meet on the line that halves the angle.
		k := h / (1 + dot)
		meet := scene.Point{X: q.X + float64((v.y+w.y)*k), Y: q.Y - float64((v.x+w.x)*k)}
		reach := k * math.Abs(cross) // how far from q, along the line
		outside := cross > 0
		switch {
		case dot > 0.9 && reach < min(v.length, w.length), // nearly straight, as in a curve
			!outside && dot > -0.9 && reach < min(v.length, w.length),
			outside && !round && dot > -0.9:
			out = append(out, meet)
		case outside:
			angle := angleOf(dot)
			steps := int(max(2, min(64, 2*math.Sqrt(h*scale)*angle)))
			for k := range steps + 1 {
				sin, cos := sincos(angle * float64(k) / float64(steps))
				x, y := float64(v.x*cos)-float64(v.y*sin), float64(v.x*sin)+float64(v.y*cos)
				out = append(out, scene.Point{X: q.X + float64(y*h), Y: q.Y - float64(x*h)})
			}
		default: // too tight to meet: go through the corner itself
			out = append(out, scene.Point{X: q.X + float64(v.y*h), Y: q.Y - float64(v.x*h)}, q, scene.Point{X: q.X + float64(w.y*h), Y: q.Y - float64(w.x*h)})
		}
	}
	return out
}

// angleOf is the angle, from 0 to half a turn, that has this cosine. Like sincos
// it is here because the functions of package math differ in the last digits
// between processors, and with them would the pixels.
func angleOf(cos float64) float64 {
	cos = max(-1, min(1, cos))
	sin := 0.0
	for range 6 { // the sine and cosine of half the angle
		sin, cos = math.Sqrt((1-cos)/2), math.Sqrt((1+cos)/2)
	}
	s := sin * sin // the angle is now below 0.05, where few terms of the arcsine do
	return sin * (1 + float64(s*(1.0/6+float64(s*(3.0/40+float64(s*(15.0/336+float64(s*(105.0/3456))))))))) * 64
}

// sincos returns the sine and cosine of an angle from 0 to half a turn.
func sincos(angle float64) (sin, cos float64) {
	a := angle / 64
	s := a * a
	sin = a * (1 - float64(s/6*(1-float64(s/20*(1-float64(s/42*(1-float64(s/72))))))))
	cos = 1 - float64(s/2*(1-float64(s/12*(1-float64(s/30*(1-float64(s/56)))))))
	for range 6 { // of twice the angle
		sin, cos = 2*sin*cos, 1-float64(2*sin*sin)
	}
	return sin, cos
}

// maxDashes is more than a page can show; beyond it a line ends.
const maxDashes = 100_000

// dashes cuts a line into pieces of length on, with gaps of length off.
func dashes(points []scene.Point, on, off float64) [][]scene.Point {
	var pieces [][]scene.Point
	piece := []scene.Point{points[0]}
	drawing, left := true, on
	for i := 1; i < len(points); i++ {
		a, b := points[i-1], points[i]
		length := scene.Length(b.X-a.X, b.Y-a.Y)
		done := 0.0
		for length-done > left {
			if len(pieces) == maxDashes {
				return pieces
			}
			done += left
			cut := scene.Point{X: a.X + (b.X-a.X)*done/length, Y: a.Y + (b.Y-a.Y)*done/length}
			if drawing {
				pieces = append(pieces, append(piece, cut))
				piece, left = nil, off
			} else {
				piece, left = []scene.Point{cut}, on
			}
			drawing = !drawing
		}
		left -= length - done
		if drawing {
			piece = append(piece, b)
		}
	}
	if drawing && len(piece) > 1 {
		pieces = append(pieces, piece)
	}
	return pieces
}

// glyphs puts the baseline on a border between pixels, which makes the feet of
// the letters sharp.
func (p *pixels) glyphs(at scene.Point, size float64, t glyphRun, ink color.NRGBA) {
	at.Y = math.Round(at.Y*p.scale) / p.scale
	unit := size / float64(t.font.face.Upem())
	x, narrow := at.X, t.scale()
	for _, g := range t.glyphs {
		if o, ok := t.font.face.GlyphData(g.id).(font.GlyphOutline); ok {
			q := func(s opentype.SegmentPoint) fixed.Point26_6 {
				return p.at(scene.Point{X: x + float64((float64(g.dx*size)+float64(float64(s.X)*unit))*narrow), Y: at.Y - float64(g.dy*size) - float64(float64(s.Y)*unit)})
			}
			var start fixed.Point26_6
			open := false
			for _, s := range o.Segments {
				switch s.Op {
				case opentype.SegmentOpMoveTo:
					if open {
						p.area.Add1(start)
					}
					start, open = q(s.Args[0]), true
					p.area.Start(start)
				case opentype.SegmentOpLineTo:
					p.area.Add1(q(s.Args[0]))
				case opentype.SegmentOpQuadTo:
					p.area.Add2(q(s.Args[0]), q(s.Args[1]))
				case opentype.SegmentOpCubeTo:
					p.area.Add3(q(s.Args[0]), q(s.Args[1]), q(s.Args[2]))
				}
			}
			if open {
				p.area.Add1(start)
			}
		}
		x += float64(g.advance * size * narrow)
	}
	p.paint(ink)
}

func (p *pixels) picture(r scene.Rect, img image.Image) {
	if min(r.W, r.H)*p.scale < 0.5 {
		return // nobody would see it, and scaling down that far takes gigabytes
	}
	fast := p.scaled[img]
	if fast == nil {
		fast = image.NewRGBA(image.Rectangle{Max: img.Bounds().Size()})
		draw.Draw(fast, fast.Bounds(), img, img.Bounds().Min, draw.Src)
		p.scaled[img] = fast
	}
	size := fast.Bounds().Size()
	m := f64.Aff3{r.W * p.scale / float64(size.X), 0, r.X * p.scale, 0, r.H * p.scale / float64(size.Y), r.Y * p.scale}
	xdraw.CatmullRom.Transform(p.img, m, fast, fast.Bounds(), xdraw.Over, nil)
}
