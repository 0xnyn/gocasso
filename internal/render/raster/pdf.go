package raster

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"strings"
	"unicode/utf16"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/render"
	"github.com/0xnyn/gocasso/internal/scene"
)

// maxPage is the longest side of a page, in points, that PDF viewers accept.
const maxPage = 14400

// PDF writes one page of the size of the diagram. Shapes stay shapes and text
// stays text; the file holds the characters it needs of the bundled font, and
// each icon once.
type PDF struct {
	// Generator names the program in the document's properties.
	Generator string
	// FontDirs are folders with fonts for characters that the bundled one lacks,
	// such as Chinese ones; nil means [SystemFontDirs], and an empty list none.
	FontDirs []string
	// Warn receives messages for the user; nil discards them.
	Warn func(message string)
}

var _ render.Renderer = PDF{}

// Render implements [render.Renderer]. The same scene gives the same bytes: the
// file has no creation date.
func (r PDF) Render(ctx context.Context, w io.Writer, s *scene.Scene, g *layout.Geometry) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("write PDF: %w", err)
	}
	if err := g.Check(s); err != nil {
		return err
	}
	if !(g.W > 0 && g.H > 0) || math.IsInf(g.W, 0) || math.IsInf(g.H, 0) {
		return fmt.Errorf("the page has size %g x %g", g.W, g.H)
	}
	f, err := newFonts(r.FontDirs)
	if err != nil {
		return err
	}
	page := newSheet(g.W, g.H, min(displayScale, maxPage/max(g.W, g.H)))
	c := newCanvas(ctx, page, f, s)
	render.Draw(c, s, g)
	if c.err != nil {
		return c.err
	}
	data, err := page.file(titleOf(s), r.Generator)
	if err != nil {
		return fmt.Errorf("write PDF: %w", err)
	}
	c.warn(r.Warn)
	if _, err := w.Write(data); err != nil {
		return fmt.Errorf("write PDF: %w", err)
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

// utf16Hex writes a text as hexadecimal digits, which need no escapes.
func utf16Hex(s string) string {
	var b strings.Builder
	for _, u := range utf16.Encode([]rune(s)) {
		fmt.Fprintf(&b, "%04X", u)
	}
	return b.String()
}

// pdfFile collects numbered objects.
type pdfFile struct {
	b       bytes.Buffer
	offsets []int
}

// reserve returns the number of an object that is written later.
func (f *pdfFile) reserve() int {
	f.offsets = append(f.offsets, 0)
	return len(f.offsets)
}

func (f *pdfFile) object(n int, format string, args ...any) {
	f.offsets[n-1] = f.b.Len()
	fmt.Fprintf(&f.b, "%d 0 obj\n", n)
	fmt.Fprintf(&f.b, format, args...)
	f.b.WriteString("\nendobj\n")
}

// stream writes an object with compressed data; dict has further entries.
func (f *pdfFile) stream(n int, dict string, data []byte) error {
	packed, err := deflate(data)
	if err != nil {
		return err
	}
	f.object(n, "<<%s/Filter/FlateDecode/Length %d>>stream\n%s\nendstream", dict, len(packed), packed)
	return nil
}

func (f *pdfFile) finish(root, info int) []byte {
	start := f.b.Len()
	fmt.Fprintf(&f.b, "xref\n0 %d\n0000000000 65535 f \n", len(f.offsets)+1)
	for _, at := range f.offsets {
		fmt.Fprintf(&f.b, "%010d 00000 n \n", at)
	}
	fmt.Fprintf(&f.b, "trailer\n<</Size %d/Root %d 0 R/Info %d 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(f.offsets)+1, root, info, start)
	return f.b.Bytes()
}
