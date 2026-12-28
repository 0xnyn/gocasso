package raster

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	_ "image/png" // the icons are PNG files
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/0xnyn/gocasso/internal/render"
	"github.com/0xnyn/gocasso/internal/scene"
)

// displayScale is the size of a point of the drawing on the page, and in pixels
// at scale 1. It is that of the SVG renderer: labels are 28 points high in the
// drawing, and 14 on the page.
const displayScale = 0.5

// maxIcon is the most pixels that a picture may have.
const maxIcon = 16 << 20

// pen draws on a picture or a page, in points of the drawing.
type pen interface {
	fill(o outline, ink color.NRGBA)
	stroke(o outline, ink color.NRGBA, width float64, dashed bool)
	// glyphs draws text from a point on its baseline.
	glyphs(at scene.Point, size float64, t glyphRun, ink color.NRGBA)
	picture(r scene.Rect, img image.Image)
}

// outline is a line of straight and curved parts.
type outline struct {
	start scene.Point
	parts []part
	// closed joins the end to the start.
	closed bool
	// round rounds the corners of a stroke; else they are sharp, which is only
	// supported for right angles.
	round bool
}

// part leads to a point: straight, or as a cubic curve.
type part struct {
	curve  bool
	c1, c2 scene.Point
	to     scene.Point
}

func (o *outline) line(x, y float64) { o.parts = append(o.parts, part{to: scene.Point{X: x, Y: y}}) }

// arc adds a quarter of a circle to a point; corner is where the tangents meet.
func (o *outline) arc(corner, to scene.Point) {
	const k = 0.5522847498 // makes a cubic curve nearly a circle
	from := o.start
	if n := len(o.parts); n > 0 {
		from = o.parts[n-1].to
	}
	near := func(p scene.Point) scene.Point {
		return scene.Point{X: p.X + float64(k*(corner.X-p.X)), Y: p.Y + float64(k*(corner.Y-p.Y))}
	}
	o.parts = append(o.parts, part{curve: true, c1: near(from), c2: near(to), to: to})
}

// rectangle starts at the top left and goes clockwise, as in SVG, so that
// dashes fall in the same places.
func rectangle(r scene.Rect, radius float64) outline {
	x0, y0, x1, y1 := r.X, r.Y, r.Right(), r.Bottom()
	q := max(0, min(radius, r.W/2, r.H/2))
	o := outline{start: scene.Point{X: x0 + q, Y: y0}, closed: true}
	if q == 0 {
		o.line(x1, y0)
		o.line(x1, y1)
		o.line(x0, y1)
		return o
	}
	o.round = true
	o.line(x1-q, y0)
	o.arc(scene.Point{X: x1, Y: y0}, scene.Point{X: x1, Y: y0 + q})
	o.line(x1, y1-q)
	o.arc(scene.Point{X: x1, Y: y1}, scene.Point{X: x1 - q, Y: y1})
	o.line(x0+q, y1)
	o.arc(scene.Point{X: x0, Y: y1}, scene.Point{X: x0, Y: y1 - q})
	o.line(x0, y0+q)
	o.arc(scene.Point{X: x0, Y: y0}, scene.Point{X: x0 + q, Y: y0})
	return o
}

func polyline(points []scene.Point, closed bool) outline {
	o := outline{start: points[0], closed: closed, round: true}
	for _, p := range points[1:] {
		o.line(p.X, p.Y)
	}
	return o
}

// canvas implements [render.Canvas]. The first problem is kept in err; nothing
// is drawn after it.
type canvas struct {
	stop    context.Context //nolint:containedctx // lives as long as one call of Render
	pen     pen
	scene   *scene.Scene
	fonts   *fonts
	images  map[string]image.Image // by content
	missing []rune                 // characters that the font does not have
	err     error
}

var _ render.Canvas = (*canvas)(nil)

func newCanvas(ctx context.Context, p pen, f *fonts, s *scene.Scene) *canvas {
	return &canvas{stop: ctx, pen: p, scene: s, fonts: f, images: map[string]image.Image{}}
}

func (c *canvas) fail(err error) {
	if c.err == nil {
		c.err = err
	}
}

// Begin implements [render.Canvas]. Groups leave no trace in the output.
func (c *canvas) Begin(render.Group) {
	if err := c.stop.Err(); err != nil {
		c.fail(err)
	}
}

// End implements [render.Canvas].
func (c *canvas) End() {}

// color reads #RGB, #RGBA, #RRGGBB and #RRGGBBAA; "" is no colour.
func (c *canvas) color(s string) color.NRGBA {
	if s == "" {
		return color.NRGBA{}
	}
	hex, ok := strings.CutPrefix(s, "#")
	if len(hex) == 3 || len(hex) == 4 {
		var long strings.Builder
		for _, b := range []byte(hex) {
			long.Write([]byte{b, b})
		}
		hex = long.String()
	}
	if len(hex) == 6 {
		hex += "ff"
	}
	v, err := strconv.ParseUint(hex, 16, 32)
	if !ok || len(hex) != 8 || err != nil {
		c.fail(fmt.Errorf("%q is not a colour", s))
		return color.NRGBA{}
	}
	return color.NRGBA{R: uint8(v >> 24), G: uint8(v >> 16), B: uint8(v >> 8), A: uint8(v)} //nolint:gosec // each takes one byte
}

func (c *canvas) fill(o outline, paint string) {
	if ink := c.color(paint); ink.A > 0 && c.err == nil {
		c.pen.fill(o, ink)
	}
}

func (c *canvas) stroke(o outline, paint string, width float64, dashed bool) {
	if ink := c.color(paint); ink.A > 0 && width > 0 && c.err == nil {
		c.pen.stroke(o, ink, width, dashed)
	}
}

// Rect implements [render.Canvas].
func (c *canvas) Rect(r scene.Rect, st scene.Style) {
	if !r.Empty() {
		o := rectangle(r, st.Radius)
		c.fill(o, st.Fill)
		c.stroke(o, st.Stroke, st.Width, st.Dashed)
	}
}

// Disc implements [render.Canvas].
func (c *canvas) Disc(center scene.Point, r float64, fill string) {
	if r > 0 {
		c.fill(rectangle(scene.Rect{X: center.X - r, Y: center.Y - r, W: 2 * r, H: 2 * r}, r), fill)
	}
}

// Line implements [render.Canvas].
func (c *canvas) Line(points []scene.Point, color string, width float64, dashed bool) {
	if len(points) > 1 {
		c.stroke(polyline(points, false), color, width, dashed)
	}
}

// Polygon implements [render.Canvas].
func (c *canvas) Polygon(points []scene.Point, fill string) {
	if len(points) > 2 {
		c.fill(polyline(points, true), fill)
	}
}

// Text implements [render.Canvas]. A box stands for a character that no font
// has.
func (c *canvas) Text(t scene.Text) {
	ink := c.color(t.Color)
	if t.Size <= 0 || ink.A == 0 || c.err != nil {
		return
	}
	runs := c.fonts.shape(t.S, t.Bold)
	width := 0.0
	for _, r := range runs {
		width += float64(r.width * t.Size)
	}
	x := t.X
	switch t.Anchor {
	case scene.Center:
		x -= float64(width / 2)
	case scene.Right:
		x -= width
	case scene.Left:
	}
	for _, r := range runs {
		w := float64(r.width * t.Size)
		if r.font != nil {
			c.pen.glyphs(scene.Point{X: x, Y: t.Y}, t.Size, r, ink)
		} else {
			line := t.Size / 20
			c.Rect(scene.Rect{X: x + line, Y: t.Y - float64(0.7*t.Size), W: w - float64(2*line), H: 0.7 * t.Size}, scene.Style{Stroke: t.Color, Width: line})
			if !slices.Contains(c.missing, r.missing) {
				c.missing = append(c.missing, r.missing)
			}
		}
		x += w
	}
}

// warn reports the characters that were drawn as boxes: one message, which is
// the same for all formats.
func (c *canvas) warn(warn func(string)) {
	if len(c.missing) == 0 || warn == nil {
		return
	}
	const most = 10
	var list, scripts []string
	for _, r := range c.missing {
		if len(list) < most {
			list = append(list, strconv.QuoteRune(r))
		}
		if s := scriptOf(r); s != "" && !slices.Contains(scripts, s) {
			scripts = append(scripts, s)
		}
	}
	if len(scripts) == 0 {
		scripts = []string{"symbols"}
	}
	if len(c.missing) > most {
		list = append(list, "...")
	}
	slices.Sort(scripts)
	warn(fmt.Sprintf("pictures and PDF have boxes for characters that no font was found for (%s: %s): install %s, or use SVG or HTML, which take the fonts of their viewer",
		strings.Join(scripts, ", "), strings.Join(list, ", "), missingFonts))
}

// scriptOf is the name of the script of a character, such as Han, or "" for one
// that several share.
func scriptOf(r rune) string {
	for _, name := range slices.Sorted(maps.Keys(unicode.Scripts)) {
		if name != "Common" && name != "Inherited" && unicode.Is(unicode.Scripts[name], r) {
			return name
		}
	}
	return ""
}

// Image implements [render.Canvas].
func (c *canvas) Image(r scene.Rect, i int) {
	if r.Empty() || c.err != nil {
		return
	}
	img, err := c.decoded(c.scene.Images[i])
	if err != nil {
		c.fail(fmt.Errorf("icon %s: %w", c.scene.Images[i].Path, err))
		return
	}
	c.pen.picture(r, img)
}

// decoded returns a picture. Icon packs have the same one under several paths;
// it is decoded, and embedded in PDF, once.
func (c *canvas) decoded(file scene.Image) (image.Image, error) {
	if img, ok := c.images[string(file.Data)]; ok {
		return img, nil
	}
	head, _, err := image.DecodeConfig(bytes.NewReader(file.Data))
	if err != nil {
		return nil, err
	}
	if head.Width <= 0 || head.Height <= 0 || head.Width > maxIcon/head.Height {
		return nil, fmt.Errorf("%d x %d pixels are too many", head.Width, head.Height)
	}
	img, _, err := image.Decode(bytes.NewReader(file.Data))
	if err != nil {
		return nil, err
	}
	c.images[string(file.Data)] = img
	return img, nil
}
