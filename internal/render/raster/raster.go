package raster

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"strings"

	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/render"
	"github.com/0xnyn/gocasso/internal/scene"
)

const (
	// DefaultScale gives small labels, 14 pixels high at scale 1, enough pixels
	// to be sharp on every screen.
	DefaultScale = 2.0
	// MaxPixels is the size of the largest picture. It takes 400 MB of memory.
	MaxPixels = 100_000_000
)

// Formats returns the names of the formats that [Renderer] writes.
func Formats() []string { return []string{"png", "jpg", "jpeg", "gif", "bmp", "tif", "tiff"} }

// Renderer writes a picture made of pixels.
type Renderer struct {
	// Format is one of [Formats].
	Format string
	// Scale is the size relative to that at which a viewer first shows the SVG
	// file: 1 has as many pixels. 0 means [DefaultScale].
	Scale float64
	// FontDirs are folders with fonts for characters that the bundled one lacks,
	// such as Chinese ones; nil means [SystemFontDirs], and an empty list none.
	FontDirs []string
	// Warn receives messages for the user; nil discards them.
	Warn func(message string)
}

var _ render.Renderer = Renderer{}

// Render implements [render.Renderer].
func (r Renderer) Render(ctx context.Context, w io.Writer, s *scene.Scene, g *layout.Geometry) error {
	encode, err := encoder(r.Format)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("draw: %w", err)
	}
	if err := g.Check(s); err != nil {
		return err
	}
	width, height, perPoint, err := r.size(g)
	if err != nil {
		return err
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	f, err := newFonts(r.FontDirs)
	if err != nil {
		return err
	}
	c := newCanvas(ctx, newPixels(img, perPoint), f, s)
	render.Draw(c, s, g)
	if c.err != nil {
		return c.err
	}
	c.warn(r.Warn)
	if err := encode(w, img); err != nil {
		return fmt.Errorf("write %s: %w", r.Format, err)
	}
	return nil
}

// size returns the size in pixels, and the pixels per point of the drawing.
func (r Renderer) size(g *layout.Geometry) (width, height int, perPoint float64, err error) {
	scale := r.Scale
	if scale == 0 {
		scale = DefaultScale
	}
	if !(scale > 0) || math.IsInf(scale, 0) { // also true for NaN
		return 0, 0, 0, fmt.Errorf("the scale must be more than 0, not %g", scale)
	}
	if !(g.W > 0 && g.H > 0) || math.IsInf(g.W, 0) || math.IsInf(g.H, 0) {
		return 0, 0, 0, fmt.Errorf("the page has size %g x %g", g.W, g.H)
	}
	perPoint = scale * displayScale
	x, y := math.Ceil(g.W*perPoint), math.Ceil(g.H*perPoint)
	// GIF and JPEG have 16 bits for a side.
	side := float64(math.MaxInt32)
	switch r.Format {
	case "jpg", "jpeg", "gif":
		side = math.MaxUint16
	}
	if x*y > MaxPixels || x > side || y > side {
		fits := min(math.Sqrt(MaxPixels/(g.W*g.H)), side/g.W, side/g.H) / displayScale
		fits = math.Floor(fits*100) / 100
		advice := "use svg or pdf, which have no such limit"
		if fits > 0 {
			advice = fmt.Sprintf("a scale of %g fits, and svg and pdf have no such limit", fits)
		}
		return 0, 0, 0, fmt.Errorf("at scale %g the picture has %.0f x %.0f pixels, too many for %s: %s", scale, x, y, r.Format, advice)
	}
	return int(x), int(y), perPoint, nil
}

func encoder(format string) (func(io.Writer, *image.RGBA) error, error) {
	switch format {
	case "png":
		return func(w io.Writer, m *image.RGBA) error { return png.Encode(w, m) }, nil
	case "jpg", "jpeg":
		// Lower qualities leave visible noise around text.
		return func(w io.Writer, m *image.RGBA) error { return jpeg.Encode(w, m, &jpeg.Options{Quality: 92}) }, nil
	case "gif":
		return func(w io.Writer, m *image.RGBA) error { return gif.Encode(w, reduce(m), nil) }, nil
	case "bmp":
		return func(w io.Writer, m *image.RGBA) error { return bmp.Encode(w, m) }, nil
	case "tif", "tiff":
		return func(w io.Writer, m *image.RGBA) error {
			return tiff.Encode(w, m, &tiff.Options{Compression: tiff.Deflate, Predictor: true})
		}, nil
	case "":
		return nil, errors.New("no picture format was given")
	}
	return nil, fmt.Errorf("unknown picture format %q; there are %s", format, strings.Join(Formats(), ", "))
}
