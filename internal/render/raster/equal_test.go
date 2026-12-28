package raster_test

import (
	"bytes"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"image/color"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/engine/enginetest"
	"github.com/0xnyn/gocasso/internal/render/raster"
	"github.com/0xnyn/gocasso/internal/render/svg"
	"github.com/0xnyn/gocasso/internal/scene"
)

func result(t testing.TB, c enginetest.Case) engine.Result {
	t.Helper()
	st, err := c.State()
	if err != nil {
		t.Fatal(err)
	}
	r, err := engine.Render(t.Context(), st, engine.RenderOptions{
		Footer: engine.Footer{Generator: "gocasso test", Timestamp: "2023-11-14 22:13:20 UTC", Source: "test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

var all = flag.Bool("all", false, //nolint:gochecknoglobals // a flag of the test binary
	"test every diagram there is, not a few of each kind")

// few are diagrams of each cloud.
func few() []string {
	return []string{
		"golden/aws/bastion", "gallery/azure-hub-spoke", "gallery/gcp-three-tier", "patterns/aws-waf-alb",
	}
}

func everything(t testing.TB) []enginetest.Case {
	t.Helper()
	list, err := enginetest.Cases(false)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// cases are a few diagrams, or all with the flag -all.
func cases(t testing.TB) []enginetest.Case {
	t.Helper()
	list := everything(t)
	if !*all {
		list = slices.DeleteFunc(list, func(c enginetest.Case) bool { return !slices.Contains(few(), c.Name) })
	}
	return list
}

func named(t testing.TB, name string) enginetest.Case {
	t.Helper()
	list := everything(t)
	i := slices.IndexFunc(list, func(c enginetest.Case) bool { return c.Name == name })
	if i < 0 {
		t.Fatalf("there is no case %s", name)
	}
	return list[i]
}

// shape is one thing drawn, as told by the SVG file or by a recorder.
type shape struct {
	what, color, text string
	box               scene.Rect
	width             float64 // of a line
	dashed            bool
}

func (a shape) differs(b shape) bool {
	// SVG rounds to 1/100 point, and the width of a text on its own.
	const slack = 0.025
	far := func(x, y float64) bool { return math.Abs(x-y) > slack }
	return a.what != b.what || a.color != b.color || a.text != b.text || a.dashed != b.dashed || far(a.width, b.width) ||
		far(a.box.X, b.box.X) || far(a.box.Y, b.box.Y) || far(a.box.W, b.box.W) || far(a.box.H, b.box.H)
}

// recorder keeps a list of what is drawn.
type recorder struct{ shapes []shape }

func hex(c color.NRGBA) string { return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B) }

func (r *recorder) Fill(box scene.Rect, ink color.NRGBA) {
	r.shapes = append(r.shapes, shape{what: "fill", color: hex(ink), box: box})
}

func (r *recorder) Stroke(box scene.Rect, ink color.NRGBA, width float64, dashed bool) {
	r.shapes = append(r.shapes, shape{what: "stroke", color: hex(ink), box: box, width: width, dashed: dashed})
}

func (r *recorder) Text(at scene.Point, width, size float64, bold bool, s string, ink color.NRGBA) {
	if bold {
		s = "bold " + s
	}
	// The height stands for the size of the font.
	r.shapes = append(r.shapes, shape{what: "text", color: hex(ink), text: s, box: scene.Rect{X: at.X, Y: at.Y, W: width, H: size}})
}

func (r *recorder) Picture(box scene.Rect) {
	r.shapes = append(r.shapes, shape{what: "image", box: box})
}

// fromSVG lists what an SVG file of our renderer draws.
func fromSVG(t *testing.T, data []byte) []shape {
	t.Helper()
	var out []shape
	defs := false
	d := xml.NewDecoder(bytes.NewReader(data))
	for {
		token, err := d.Token()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		if end, ok := token.(xml.EndElement); ok && end.Name.Local == "defs" {
			defs = false
		}
		el, ok := token.(xml.StartElement)
		if !ok || defs {
			continue
		}
		attr := map[string]string{}
		for _, a := range el.Attr {
			attr[a.Name.Local] = a.Value
		}
		n := func(name string) float64 {
			if attr[name] == "" {
				return 0
			}
			v, err := strconv.ParseFloat(attr[name], 64)
			if err != nil {
				t.Fatal(err)
			}
			return v
		}
		box := scene.Rect{X: n("x"), Y: n("y")}
		switch el.Name.Local {
		case "svg", "g", "title", "desc":
			continue
		case "defs":
			defs = true
			continue
		case "rect":
			if box.W, box.H = n("width"), n("height"); box.Empty() {
				continue
			}
		case "use":
			box.W, box.H = n("width"), n("height")
			out = append(out, shape{what: "image", box: box})
			continue
		case "circle":
			r := n("r")
			box = scene.Rect{X: n("cx") - r, Y: n("cy") - r, W: 2 * r, H: 2 * r}
		case "polygon", "polyline":
			var x, y []float64
			for i, s := range strings.FieldsFunc(attr["points"], func(r rune) bool { return r == ' ' || r == ',' }) {
				v, err := strconv.ParseFloat(s, 64)
				if err != nil {
					t.Fatal(err)
				}
				if i%2 == 0 {
					x = append(x, v)
				} else {
					y = append(y, v)
				}
			}
			box = scene.Rect{X: slices.Min(x), Y: slices.Min(y), W: slices.Max(x) - slices.Min(x), H: slices.Max(y) - slices.Min(y)}
		case "text":
			content, err := d.Token()
			if err != nil {
				t.Fatal(err)
			}
			s := shape{what: "text", color: strings.ToUpper(attr["fill"]), text: string(content.(xml.CharData))}
			box.W, box.H = n("textLength"), n("font-size")
			switch attr["text-anchor"] {
			case "middle":
				box.X -= box.W / 2
			case "end":
				box.X -= box.W
			}
			if attr["font-weight"] == "700" {
				s.text = "bold " + s.text
			}
			s.box = box
			out = append(out, s)
			continue
		default:
			t.Fatalf("unknown element %s", el.Name.Local)
		}
		if f := attr["fill"]; f != "none" {
			out = append(out, shape{what: "fill", color: strings.ToUpper(f), box: box})
		}
		if s := attr["stroke"]; s != "" {
			out = append(out, shape{what: "stroke", color: strings.ToUpper(s), box: box, width: n("stroke-width"), dashed: attr["stroke-dasharray"] != ""})
		}
	}
}

// TestSameAsSVG checks that PNG and PDF are told to draw what the SVG file has:
// the same shapes, texts and pictures in the same
// order, places, colours and widths.
func TestSameAsSVG(t *testing.T) {
	t.Parallel()
	for _, c := range cases(t) {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			r := result(t, c)
			var file bytes.Buffer
			if err := (svg.Renderer{}).Render(t.Context(), &file, r.Scene, r.Geometry); err != nil {
				t.Fatal(err)
			}
			want := fromSVG(t, file.Bytes())
			rec := &recorder{}
			if err := raster.Record(t.Context(), rec, r.Scene, r.Geometry); err != nil {
				t.Fatal(err)
			}
			if len(rec.shapes) != len(want) || len(want) < 10 {
				t.Fatalf("%d shapes are drawn, SVG has %d", len(rec.shapes), len(want))
			}
			bad := 0
			for i, w := range want {
				got := rec.shapes[i]
				if w.what == "text" && w.box.W == 0 { // SVG gives no width for one character
					w.box.X, w.box.W = got.box.X, got.box.W
				}
				if got.differs(w) {
					if bad++; bad <= 5 {
						t.Errorf("shape %d is %+v, in SVG %+v", i, got, w)
					}
				}
			}
		})
	}
}

// TestRegistered draws in every format through the engine, as the command line
// does.
func TestRegistered(t *testing.T) {
	t.Parallel()
	st, err := named(t, "golden/aws/bastion").State()
	if err != nil {
		t.Fatal(err)
	}
	formats := slices.DeleteFunc(raster.Formats(), func(f string) bool { return f == "bmp" })
	r, err := engine.Render(t.Context(), st, engine.RenderOptions{Formats: append(formats, "pdf"), Scale: 0.5})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range formats {
		if got, want := decode(t, r.Files[f]).Bounds().Dx(), int(math.Ceil(r.Geometry.W/4)); got != want {
			t.Errorf("%s is %d pixels wide, want %d", f, got, want)
		}
	}
	readPDF(t, r.Files["pdf"])
}
