package raster_test

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	_ "golang.org/x/image/bmp"  // to read the pictures again
	_ "golang.org/x/image/tiff" // as above

	"github.com/0xnyn/gocasso/internal/engine/enginetest"
	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/render"
	"github.com/0xnyn/gocasso/internal/render/raster"
	"github.com/0xnyn/gocasso/internal/scene"
)

var update = flag.Bool("update", false, //nolint:gochecknoglobals // a flag of the test binary
	"rewrite the pictures under testdata/render/raster; look at them before you commit them")

// drawn returns the file that a renderer writes.
func drawn(t testing.TB, r render.Renderer, s *scene.Scene, g *layout.Geometry) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := r.Render(t.Context(), &b, s, g); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func decode(t testing.TB, data []byte) image.Image {
	t.Helper()
	m, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// different counts the pixels in which a channel differs by more than limit.
func different(a, b image.Image, limit int) int {
	n := 0
	size := a.Bounds()
	for y := range size.Dy() {
		for x := range size.Dx() {
			r0, g0, b0, a0 := a.At(x, y).RGBA()
			r1, g1, b1, a1 := b.At(x, y).RGBA()
			for _, d := range [4]int{int(r0) - int(r1), int(g0) - int(g1), int(b0) - int(b1), int(a0) - int(a1)} {
				if max(d, -d)>>8 > limit {
					n++
					break
				}
			}
		}
	}
	return n
}

// TestPictures compares small pictures with those recorded. A few pixels may
// differ a little, because processors round differently.
func TestPictures(t *testing.T) {
	t.Parallel()
	root, err := enginetest.Root()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range few() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := result(t, named(t, name))
			scale := 2 * 700 / max(r.Geometry.W, r.Geometry.H)
			data := drawn(t, raster.Renderer{Format: "png", Scale: scale}, r.Scene, r.Geometry)
			file := filepath.Join(root, "testdata", "render", "raster", strings.ReplaceAll(name, "/", "-")+".png")
			if *update {
				if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o750), os.WriteFile(file, data, 0o600)); err != nil {
					t.Fatal(err)
				}
				return
			}
			recorded, err := os.ReadFile(file) //nolint:gosec // a fixed path
			if err != nil {
				t.Fatal(err)
			}
			got, want := decode(t, data), decode(t, recorded)
			if got.Bounds() != want.Bounds() {
				t.Fatalf("the picture has size %v, not %v", got.Bounds(), want.Bounds())
			}
			if n := different(got, want, 24); n > 5 {
				t.Errorf("%d pixels differ; if that is right, run with -update and look at the picture", n)
			}
		})
	}
}

// TestSizes draws diagrams small and checks their size.
func TestSizes(t *testing.T) {
	t.Parallel()
	for _, c := range cases(t) {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			r := result(t, c)
			warn := func(m string) { t.Error(m) }
			m := decode(t, drawn(t, raster.Renderer{Format: "png", Scale: 0.25, Warn: warn}, r.Scene, r.Geometry))
			if want := image.Pt(int(math.Ceil(r.Geometry.W/8)), int(math.Ceil(r.Geometry.H/8))); m.Bounds().Size() != want {
				t.Errorf("the picture has size %v, want %v", m.Bounds().Size(), want)
			}
		})
	}
}

// TestDeterministic draws at the same time and again, and compares the bytes.
func TestDeterministic(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"gallery/aws-event-driven", "gallery/azure-hub-spoke", "gallery/gcp-three-tier"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := result(t, named(t, name))
			for _, f := range []render.Renderer{raster.Renderer{Format: "png", Scale: 0.25}, raster.Renderer{Format: "gif", Scale: 0.25}, raster.PDF{}} {
				want := drawn(t, f, r.Scene, r.Geometry)
				var wg sync.WaitGroup
				for range 3 {
					wg.Go(func() {
						var b bytes.Buffer
						if err := f.Render(t.Context(), &b, r.Scene, r.Geometry); err != nil {
							t.Error(err)
						}
						if !bytes.Equal(b.Bytes(), want) {
							t.Errorf("%T: two runs differ", f)
						}
					})
				}
				wg.Wait()
			}
		})
	}
}

// page is a drawing of the given items on a page of w x h points.
func page(w, h float64, items ...scene.Item) (*scene.Scene, *layout.Geometry) {
	s := &scene.Scene{Provider: "aws", Title: scene.Block{W: w, H: h, Items: items}}
	g := layout.New("test", s)
	g.W, g.H, g.Title = w, h, scene.Rect{W: w, H: h}
	return s, g
}

func sample() (*scene.Scene, *layout.Geometry) {
	return page(200, 100,
		scene.Panel{R: scene.Rect{X: 10, Y: 10, W: 80, H: 60}, Style: scene.Style{Fill: "#ED7100", Stroke: "#0000FF", Width: 4, Radius: 10}},
		scene.Disc{Center: scene.Point{X: 150, Y: 40}, R: 20, Fill: "#3F0"},
		scene.Text{X: 100, Y: 90, Anchor: scene.Center, S: "Sample", Size: 20, Color: "#000000"},
	)
}

func TestFormats(t *testing.T) {
	t.Parallel()
	s, g := sample()
	want := decode(t, drawn(t, raster.Renderer{Format: "png"}, s, g))
	if got := want.Bounds().Size(); got != image.Pt(200, 100) {
		t.Fatalf("the picture has size %v", got)
	}
	for _, format := range raster.Formats() {
		m, name, err := image.Decode(bytes.NewReader(drawn(t, raster.Renderer{Format: format}, s, g)))
		if err != nil {
			t.Errorf("%s: %v", format, err)
			continue
		}
		if !strings.HasPrefix(format, name) && (format != "jpg" || name != "jpeg") && (format != "tif" || name != "tiff") {
			t.Errorf("%s is %s", format, name)
		}
		// GIF rounds colours; JPEG also blurs the edges between them.
		limit, few := map[string]int{"gif": 40, "jpg": 100, "jpeg": 100}[format], 0
		if limit == 100 {
			few = 100
		}
		if m.Bounds() != want.Bounds() || different(m, want, limit) > few {
			t.Errorf("%s differs from PNG in %d pixels", format, different(m, want, limit))
		}
		if format == "gif" && different(m.(*image.Paletted).SubImage(image.Rect(0, 0, 60, 5)), want, 0) > 0 {
			t.Error("the page is not white in GIF")
		}
	}
	for format, part := range map[string]string{"": "no picture format", "psd": "psd"} {
		if err := (raster.Renderer{Format: format}).Render(t.Context(), io.Discard, s, g); err == nil || !strings.Contains(err.Error(), part) {
			t.Errorf("%q: %v", format, err)
		}
	}
}

// TestShapes looks at single pixels of a drawing at one pixel a point.
func TestShapes(t *testing.T) {
	t.Parallel()
	s, g := sample()
	m := decode(t, drawn(t, raster.Renderer{Format: "png"}, s, g))
	for at, want := range map[image.Point]color.RGBA{
		{X: 1, Y: 1}:    {0xFF, 0xFF, 0xFF, 0xFF}, // page
		{X: 199, Y: 99}: {0xFF, 0xFF, 0xFF, 0xFF},
		{X: 50, Y: 40}:  {0xED, 0x71, 0x00, 0xFF}, // fill
		{X: 50, Y: 10}:  {0x00, 0x00, 0xFF, 0xFF}, // border, half outside
		{X: 50, Y: 8}:   {0x00, 0x00, 0xFF, 0xFF},
		{X: 50, Y: 6}:   {0xFF, 0xFF, 0xFF, 0xFF},
		{X: 9, Y: 9}:    {0xFF, 0xFF, 0xFF, 0xFF}, // outside a round corner
		{X: 150, Y: 22}: {0x33, 0xFF, 0x00, 0xFF}, // disc
	} {
		if got := color.RGBAModel.Convert(m.At(at.X, at.Y)); got != want {
			t.Errorf("the colour at %v is %v, not %v", at, got, want)
		}
	}
}

// TestCorners measures the ink of borders and bent lines: it must be the area
// that the stroke covers, wherever the pixels lie.
func TestCorners(t *testing.T) {
	t.Parallel()
	const w, h, width, q = 50.0, 30.0, 3.0, 8.0
	for name, x := range map[string]struct {
		radius, area float64
	}{
		"sharp": {0, 2 * (w + h) * width},
		"round": {q, 2*(w+h)*width - 8*q*width + 2*math.Pi*q*width},
	} {
		s, g := page(60, 40, scene.Panel{R: scene.Rect{X: 5.3, Y: 5.7, W: w, H: h}, Style: scene.Style{Stroke: "#000000", Width: width, Radius: x.radius}})
		m := decode(t, drawn(t, raster.Renderer{Format: "png"}, s, g))
		ink := 0.0
		for i := range 60 * 40 {
			r, _, _, _ := m.At(i%60, i/60).RGBA()
			ink += 1 - float64(r)/0xFFFF
		}
		if math.Abs(ink-x.area) > 0.01*x.area {
			t.Errorf("%s: %.1f pixels of ink, want %.1f", name, ink, x.area)
		}
	}
}

func TestTranslucent(t *testing.T) {
	t.Parallel()
	square := func(x float64, fill string) scene.Item {
		return scene.Panel{R: scene.Rect{X: x, W: 10, H: 10}, Style: scene.Style{Fill: fill}}
	}
	s, g := page(40, 10, square(0, "#FF000080"), square(10, "#F008"), square(20, "#00FF0000"), square(30, "#FF0000FF"))
	m := decode(t, drawn(t, raster.Renderer{Format: "png"}, s, g))
	for x, want := range map[int]color.RGBA{5: {255, 127, 127, 255}, 15: {255, 119, 119, 255}, 25: {255, 255, 255, 255}, 35: {255, 0, 0, 255}} {
		r, gr, b, _ := m.At(x, 5).RGBA()
		if near := func(a uint32, b uint8) bool { return max(a>>8, uint32(b))-min(a>>8, uint32(b)) <= 1 }; !near(r, want.R) || !near(gr, want.G) || !near(b, want.B) {
			t.Errorf("at %d is %v, want %v", x, m.At(x, 5), want)
		}
	}
}

// TestDashes counts the dashes of a line: 4 widths on, 3 off, as in SVG.
func TestDashes(t *testing.T) {
	t.Parallel()
	s := &scene.Scene{Provider: "aws", Boxes: []scene.Box{
		{ID: "a", Parent: -1, W: 1, H: 1, Icon: -1}, {ID: "b", Parent: -1, W: 1, H: 1, Icon: -1},
	}, Edges: []scene.Edge{{ID: "e", From: 0, To: 1, Color: "#000000", Width: 2, Dashed: true}}}
	g := layout.New("test", s)
	g.W, g.H = 200, 20
	g.Boxes = []scene.Rect{{W: 1, H: 1}, {W: 1, H: 1}}
	g.Routes[0].Points = []scene.Point{{X: 10, Y: 10}, {X: 180, Y: 10}}
	m := decode(t, drawn(t, raster.Renderer{Format: "png"}, s, g))
	starts, last := []int{}, false
	for x := range 150 {
		r, _, _, _ := m.At(x, 9).RGBA()
		if dark := r < 0x8000; dark != last {
			if last = dark; dark {
				starts = append(starts, x)
			}
		}
	}
	if want := []int{10, 24, 38, 52, 66, 80, 94, 108, 122, 136}; !slices.Equal(starts, want) {
		t.Errorf("dashes start at %v, want %v", starts, want)
	}
}

func TestMissingCharacters(t *testing.T) {
	t.Parallel()
	const s = "Kasse 漢字 \u05e9\u05dc\u05d5\u05dd"
	sc, g := page(300, 40, scene.Text{X: 5, Y: 30, S: s, Size: 20, Color: "#000000"})
	for _, r := range []func(func(string)) render.Renderer{
		func(warn func(string)) render.Renderer {
			return raster.Renderer{Format: "png", FontDirs: []string{}, Warn: warn}
		},
		func(warn func(string)) render.Renderer { return raster.PDF{FontDirs: []string{}, Warn: warn} },
	} {
		var messages []string
		drawn(t, r(func(m string) { messages = append(messages, m) }), sc, g)
		if len(messages) != 1 || !strings.Contains(messages[0], "boxes") || !strings.Contains(messages[0], "(Han: '漢', '字')") {
			t.Errorf("messages %q", messages)
		}
		drawn(t, r(nil), sc, g)
	}
}

func TestLimits(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		format        string
		scale, w, h   float64
		err           string
		width, height int
	}{
		{"png", 0, 101, 50, "", 101, 50},
		{"png", 1, 101, 50, "", 51, 25},
		{"png", 0.5, 101, 50, "", 26, 13},
		{"png", 0, 10000, 10001, "a scale of 1.99 fits", 0, 0},
		{"png", 50, 1000, 1000, "a scale of 20 fits", 0, 0},
		{"jpg", 0, 70000, 10, "a scale of 1.87 fits", 0, 0},
		{"gif", 0, 10, 70000, "a scale of 1.87 fits", 0, 0},
		{"png", 0, 9e7, 9e7, "use svg or pdf", 0, 0},
		{"png", -1, 10, 10, "more than 0", 0, 0},
		{"png", math.NaN(), 10, 10, "more than 0", 0, 0},
		{"png", math.Inf(1), 10, 10, "more than 0", 0, 0},
		{"png", 0, 0, 10, "the page has size", 0, 0},
		{"png", 0, math.NaN(), 10, "the page has size", 0, 0},
		{"png", 0, math.Inf(1), 10, "the page has size", 0, 0},
	} {
		s, g := page(x.w, x.h)
		var b bytes.Buffer
		err := raster.Renderer{Format: x.format, Scale: x.scale}.Render(t.Context(), &b, s, g)
		if x.err != "" {
			if err == nil || !strings.Contains(err.Error(), x.err) {
				t.Errorf("%+v: error %v", x, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%+v: %v", x, err)
			continue
		}
		if size := decode(t, b.Bytes()).Bounds().Size(); size != image.Pt(x.width, x.height) {
			t.Errorf("%+v: size %v", x, size)
		}
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestErrors(t *testing.T) {
	t.Parallel()
	dot := scene.Rect{W: 10, H: 10}
	stopped, cancel := context.WithCancel(t.Context())
	cancel()
	renderers := []render.Renderer{raster.PDF{}}
	for _, f := range raster.Formats() {
		renderers = append(renderers, raster.Renderer{Format: f})
	}
	for _, r := range renderers {
		s, g := sample()
		if err := r.Render(t.Context(), brokenWriter{}, s, g); err == nil || !strings.Contains(err.Error(), "disk full") {
			t.Errorf("%+v: a failed write gives %v", r, err)
		}
		if err := r.Render(stopped, io.Discard, s, g); !errors.Is(err, context.Canceled) {
			t.Errorf("%+v: a cancelled context gives %v", r, err)
		}
		if err := r.Render(t.Context(), io.Discard, &scene.Scene{Boxes: make([]scene.Box, 3)}, g); err == nil {
			t.Errorf("%+v: the geometry of another scene is drawn", r)
		}
		for _, c := range []string{"red", "#12345", "#GGGGGG", "123456", "#+12345"} {
			s, g := page(10, 10, scene.Panel{R: dot, Style: scene.Style{Fill: c}})
			if err := r.Render(t.Context(), io.Discard, s, g); err == nil || !strings.Contains(err.Error(), "not a colour") {
				t.Errorf("%+v: colour %q gives %v", r, c, err)
			}
		}
		s, g = page(10, 10, scene.Picture{R: dot})
		s.Images = []scene.Image{{Path: "aws/x.png", Data: []byte("x")}}
		if err := r.Render(t.Context(), io.Discard, s, g); err == nil || !strings.Contains(err.Error(), "aws/x.png") {
			t.Errorf("%+v: a broken icon gives %v", r, err)
		}
	}
}

func icon(t testing.TB, side int) scene.Image {
	t.Helper()
	m := image.NewNRGBA(image.Rect(0, 0, side, side))
	for i := range side {
		m.SetNRGBA(i, i, color.NRGBA{R: 200, A: uint8(i)})
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return scene.Image{Path: "x" + strconv.Itoa(side) + ".png", MediaType: "image/png", Width: side, Height: side, Data: b.Bytes()}
}

// FuzzDraw draws wild geometry: nothing may panic, and what is drawn must be
// readable.
func FuzzDraw(f *testing.F) {
	for seed := range uint64(40) {
		f.Add(seed)
	}
	images := []scene.Image{icon(f, 1), icon(f, 7)}
	f.Fuzz(func(t *testing.T, seed uint64) {
		r := rand.New(rand.NewPCG(seed, 1)) //nolint:gosec // a repeatable test
		n := func() float64 {
			return []float64{0, -5, 1e-9, 1e7, 300 * r.Float64(), 300 * r.Float64(), 300 * r.Float64(), 300 * r.Float64()}[r.IntN(8)]
		}
		words := []string{
			"", " ", "plain", "a\x00b\x1f\n\r\u2028\u0085z", "漢字 e\u0301", "\u05e9\u05dc\u05d5\u05dd 12 abc", "\u0645\u0631", "\xff\xfe", "\U0001F600 fi ffl",
			strings.Repeat("long (\\) ", 40), "čćЖΩ\u202e\u200b",
		}
		colors := []string{"", "#123", "#1234", "#445566", "#44556677", "#00000000"}
		color := func() string { return colors[r.IntN(len(colors))] }
		rect := func() scene.Rect { return scene.Rect{X: n(), Y: n(), W: n(), H: n()} }
		var items []scene.Item
		for range r.IntN(12) {
			items = append(items,
				scene.Panel{R: rect(), Style: scene.Style{Fill: color(), Stroke: color(), Width: min(n(), 300), Radius: n(), Dashed: r.IntN(4) == 0}},
				scene.Text{X: n(), Y: n(), S: words[r.IntN(len(words))], Size: min(n(), 300), Bold: r.IntN(2) == 0, Color: color(), Anchor: scene.Align(r.IntN(3))},
				scene.Picture{R: rect(), Image: r.IntN(2)},
				scene.Disc{Center: scene.Point{X: n(), Y: n()}, R: n(), Fill: color()})
		}
		s, g := page(1+300*r.Float64(), 1+300*r.Float64(), items...)
		s.Images = images
		if m := decode(t, drawn(t, raster.Renderer{Format: "png", Scale: 0.1 + 2*r.Float64()}, s, g)); !m.(interface{ Opaque() bool }).Opaque() {
			t.Error("the picture has transparent pixels")
		}
		readPDF(t, drawn(t, raster.PDF{Generator: "č (test)"}, s, g))
	})
}

func BenchmarkLargest(b *testing.B) {
	r := result(b, named(b, "golden/aws/nested-modules"))
	b.Logf("%.0f x %.0f points", r.Geometry.W, r.Geometry.H)
	for name, f := range map[string]render.Renderer{"png": raster.Renderer{Format: "png"}, "jpg": raster.Renderer{Format: "jpg"}, "pdf": raster.PDF{}} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if err := f.Render(b.Context(), io.Discard, r.Scene, r.Geometry); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
