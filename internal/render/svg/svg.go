package svg

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/render"
	"github.com/0xnyn/gocasso/internal/scene"
)

// Renderer writes SVG. The zero value is ready for use.
type Renderer struct {
	// Generator names the program in a comment; "" writes none.
	Generator string
}

var _ render.Renderer = Renderer{}

// displayScale is the size in pixels at which a viewer first shows a point of
// the drawing. Its text is large, so that lines have room; at half size it is
// as large as text on a page.
const displayScale = 0.5

// Render implements [render.Renderer]. The file stands alone: it holds each
// icon once and refers to nothing outside it. Text stays text, in the bundled
// font's family or one with the same widths.
func (r Renderer) Render(ctx context.Context, w io.Writer, s *scene.Scene, g *layout.Geometry) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("write SVG: %w", err)
	}
	if err := g.Check(s); err != nil {
		return err
	}
	c := &canvas{scene: s}
	c.f(`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="%s" height="%s" viewBox="0 0 %s %s" font-family="%s">`+"\n",
		num(math.Ceil(g.W*displayScale)), num(math.Ceil(g.H*displayScale)), num(g.W), num(g.H), attr(families(s.Fonts)))
	if r.Generator != "" {
		c.f("<!-- %s -->\n", strings.ReplaceAll(text(r.Generator), "--", "- -"))
	}
	if label := titleOf(s); label != "" {
		c.f("<title>%s</title>\n", text(label))
	}
	c.images()
	render.Draw(c, s, g)
	c.f("</svg>\n")
	if _, err := w.Write(c.b.Bytes()); err != nil {
		return fmt.Errorf("write SVG: %w", err)
	}
	return nil
}

func titleOf(s *scene.Scene) string {
	var words []string
	for _, it := range s.Title.Items {
		if t, ok := it.(scene.Text); ok {
			words = append(words, t.S)
		}
	}
	return strings.Join(words, " ")
}

func families(names []string) string {
	quoted := make([]string, 0, len(names)+1)
	for _, n := range names {
		if strings.Contains(n, " ") {
			n = "'" + n + "'"
		}
		quoted = append(quoted, n)
	}
	return strings.Join(append(quoted, "sans-serif"), ", ")
}

type canvas struct {
	b     bytes.Buffer
	scene *scene.Scene
	// ids are the names of the images. Icon packs have the same picture under
	// several paths; it is embedded once.
	ids []string
}

// f writes to the buffer, which cannot fail.
func (c *canvas) f(format string, args ...any) { fmt.Fprintf(&c.b, format, args...) }

// images defines every icon that is drawn, one unit wide and high; uses scale it.
func (c *canvas) images() {
	if len(c.scene.Images) == 0 {
		return
	}
	c.f("<defs>\n")
	known := map[string]string{}
	for i, img := range c.scene.Images {
		id, ok := known[string(img.Data)]
		if !ok {
			id = "icon" + strconv.Itoa(i+1)
			known[string(img.Data)] = id
		}
		c.ids = append(c.ids, id)
		if ok {
			continue
		}
		c.f(`<symbol id="%s" viewBox="0 0 %d %d"><image width="%d" height="%d" xlink:href="data:%s;base64,%s"/></symbol>`+"\n",
			id, img.Width, img.Height, img.Width, img.Height, attr(img.MediaType), base64.StdEncoding.EncodeToString(img.Data))
	}
	c.f("</defs>\n")
}

// Begin implements [render.Canvas].
func (c *canvas) Begin(g render.Group) {
	c.f(`<g id="%s" class="%s">`, attr(g.ID), g.Class)
	if g.Name != "" {
		c.f("<title>%s</title>", text(g.Name))
	}
	if g.Label != "" && g.Label != g.Name {
		c.f("<desc>%s</desc>", text(g.Label))
	}
	c.f("\n")
}

// End implements [render.Canvas].
func (c *canvas) End() { c.f("</g>\n") }

func dash(dashed bool, width float64) string {
	if !dashed {
		return ""
	}
	return fmt.Sprintf(` stroke-dasharray="%s %s"`, num(4*width), num(3*width))
}

// Rect implements [render.Canvas].
func (c *canvas) Rect(r scene.Rect, st scene.Style) {
	c.f(`<rect x="%s" y="%s" width="%s" height="%s"`, num(r.X), num(r.Y), num(r.W), num(r.H))
	if st.Radius > 0 {
		c.f(` rx="%s"`, num(st.Radius))
	}
	c.f(` fill="%s"`, paint(st.Fill))
	if st.Stroke != "" {
		c.f(` stroke="%s" stroke-width="%s"%s`, attr(st.Stroke), num(st.Width), dash(st.Dashed, st.Width))
	}
	c.f("/>\n")
}

func paint(color string) string {
	if color == "" {
		return "none"
	}
	return attr(color)
}

// Disc implements [render.Canvas].
func (c *canvas) Disc(p scene.Point, r float64, fill string) {
	c.f(`<circle cx="%s" cy="%s" r="%s" fill="%s"/>`+"\n", num(p.X), num(p.Y), num(r), paint(fill))
}

func path(points []scene.Point) string {
	var b strings.Builder
	for i, p := range points {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(num(p.X) + "," + num(p.Y))
	}
	return b.String()
}

// Line implements [render.Canvas].
func (c *canvas) Line(points []scene.Point, color string, width float64, dashed bool) {
	c.f(`<polyline points="%s" fill="none" stroke="%s" stroke-width="%s" stroke-linejoin="round"%s/>`+"\n",
		path(points), paint(color), num(width), dash(dashed, width))
}

// Polygon implements [render.Canvas].
func (c *canvas) Polygon(points []scene.Point, fill string) {
	c.f(`<polygon points="%s" fill="%s"/>`+"\n", path(points), paint(fill))
}

// Text implements [render.Canvas]. The measured width is written too, so that a
// viewer without the font keeps the text inside its box.
func (c *canvas) Text(t scene.Text) {
	c.f(`<text x="%s" y="%s" font-size="%s" fill="%s"`, num(t.X), num(t.Y), num(t.Size), paint(t.Color))
	switch t.Anchor {
	case scene.Center:
		c.f(` text-anchor="middle"`)
	case scene.Right:
		c.f(` text-anchor="end"`)
	case scene.Left:
	}
	if t.Bold {
		c.f(` font-weight="700"`)
	}
	if t.W > 0 && utf8.RuneCountInString(t.S) > 1 {
		c.f(` textLength="%s"`, num(t.W))
	}
	c.f(">%s</text>\n", text(t.S))
}

// Image implements [render.Canvas].
func (c *canvas) Image(r scene.Rect, image int) {
	c.f(`<use xlink:href="#%s" x="%s" y="%s" width="%s" height="%s"/>`+"\n", c.ids[image], num(r.X), num(r.Y), num(r.W), num(r.H))
}

// num writes a number with at most two decimals.
func num(v float64) string {
	v = math.Round(v*100) / 100
	if v == 0 {
		return "0" // not -0
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// text escapes character data. Characters that XML does not allow become the
// replacement character.
func text(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '&':
			b.WriteString("&amp;")
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		case r == '"':
			b.WriteString("&quot;")
		case r < 0x20 && r != '\t' && r != '\n' && r != '\r' || r == 0xFFFE || r == 0xFFFF:
			b.WriteRune(utf8.RuneError)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// attr escapes an attribute value; line breaks would become spaces.
func attr(s string) string {
	return strings.NewReplacer("\n", "&#10;", "\r", "&#13;", "\t", "&#9;").Replace(text(s))
}
