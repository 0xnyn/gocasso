package raster

import (
	"context"
	"image"
	"image/color"
	"strings"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/render"
	"github.com/0xnyn/gocasso/internal/scene"
)

// Recorder receives what is drawn. Boxes of curves include their controls,
// which for the quarter circles in use makes no difference.
type Recorder interface {
	Fill(box scene.Rect, ink color.NRGBA)
	Stroke(box scene.Rect, ink color.NRGBA, width float64, dashed bool)
	Text(at scene.Point, width, size float64, bold bool, s string, ink color.NRGBA)
	Picture(r scene.Rect)
}

type recording struct{ to Recorder }

func bounds(o outline) scene.Rect {
	a, b := o.start, o.start
	for _, p := range o.parts {
		points := []scene.Point{p.to}
		if p.curve {
			points = append(points, p.c1, p.c2)
		}
		for _, q := range points {
			a = scene.Point{X: min(a.X, q.X), Y: min(a.Y, q.Y)}
			b = scene.Point{X: max(b.X, q.X), Y: max(b.Y, q.Y)}
		}
	}
	return scene.Rect{X: a.X, Y: a.Y, W: b.X - a.X, H: b.Y - a.Y}
}

func (r recording) fill(o outline, ink color.NRGBA) { r.to.Fill(bounds(o), ink) }

func (r recording) stroke(o outline, ink color.NRGBA, width float64, dashed bool) {
	r.to.Stroke(bounds(o), ink, width, dashed)
}

func (r recording) glyphs(at scene.Point, size float64, t glyphRun, ink color.NRGBA) {
	var s strings.Builder
	for _, g := range t.glyphs {
		s.WriteString(g.text)
	}
	r.to.Text(at, t.width*size, size, strings.HasSuffix(t.font.name, "Bold"), s.String(), ink)
}

func (r recording) picture(box scene.Rect, _ image.Image) { r.to.Picture(box) }

// Record draws on a recorder.
func Record(ctx context.Context, to Recorder, s *scene.Scene, g *layout.Geometry) error {
	f, err := newFonts([]string{})
	if err != nil {
		return err
	}
	c := newCanvas(ctx, recording{to}, f, s)
	render.Draw(c, s, g)
	return c.err
}
