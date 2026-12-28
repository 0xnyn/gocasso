// Package text measures text with the font that diagrams are drawn with.
//
// It shapes the text as a renderer does, ligatures and kerning included, which
// the sum of the characters' widths would miss.
//
// Allowed imports from this module: icons.
package text

import (
	"bytes"
	"fmt"
	"unicode"

	"github.com/go-text/typesetting/di"
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/math/fixed"
	"golang.org/x/text/width"

	"github.com/0xnyn/gocasso/internal/icons"
)

// The vertical metrics of the font, as parts of its size.
const (
	// Ascent is how far letters rise above the baseline.
	Ascent = 0.905
	// Descent is how far they fall below it.
	Descent = 0.212
	// LineHeight is the distance between baselines.
	LineHeight = 1.2
)

// Measurer measures text. It is not safe for concurrent use.
type Measurer struct {
	regular, bold *font.Face
	families      []string
	shaper        shaping.HarfbuzzShaper
	known         map[key]float64
}

type key struct {
	s    string
	bold bool
}

// NewMeasurer reads the bundled fonts.
func NewMeasurer() (*Measurer, error) {
	m := &Measurer{known: map[key]float64{}}
	for _, f := range []struct {
		font icons.Font
		face **font.Face
	}{{icons.FontRegular(), &m.regular}, {icons.FontBold(), &m.bold}} {
		face, err := font.ParseTTF(bytes.NewReader(f.font.Data))
		if err != nil {
			return nil, fmt.Errorf("read font %s: %w", f.font.Family, err)
		}
		*f.face = face
		m.families = append([]string{f.font.Family}, f.font.Fallbacks...)
	}
	return m, nil
}

// Families returns the names of the font and of those with the same widths.
func (m *Measurer) Families() []string { return m.families }

// em is the size at which text is shaped; results are scaled from it.
const em = 1000

// Width returns the width of one line of text. A character that the font does
// not have, such as a Chinese one, counts as the viewer's font will likely draw
// it: a square for a wide character, 0.6 of that for others.
func (m *Measurer) Width(s string, size float64, bold bool) float64 {
	k := key{s, bold}
	w, ok := m.known[k]
	if !ok {
		w = m.measure(s, bold)
		m.known[k] = w
	}
	return w * size
}

func (m *Measurer) measure(s string, bold bool) float64 {
	face := m.regular
	if bold {
		face = m.bold
	}
	advance := 0.0
	var run []rune
	flush := func() {
		if len(run) == 0 {
			return
		}
		out := m.shaper.Shape(shaping.Input{
			Text: run, RunEnd: len(run), Direction: di.DirectionLTR, Face: face,
			Size: fixed.I(em), Script: language.Latin, Language: "en",
		})
		advance += float64(out.Advance) / 64 / em
		run = run[:0]
	}
	for _, r := range s {
		if _, ok := face.NominalGlyph(r); ok {
			run = append(run, r)
			continue
		}
		flush()
		advance += assumed(r)
	}
	flush()
	return advance
}

// assumed is the width of a character that the font does not have. Package
// render/raster fits the glyphs of another font into the same.
func assumed(r rune) float64 {
	if unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf) {
		return 0 // on the letter before it
	}
	switch width.LookupRune(r).Kind() {
	case width.EastAsianWide, width.EastAsianFullwidth:
		return 1
	case width.Neutral, width.EastAsianAmbiguous, width.EastAsianNarrow, width.EastAsianHalfwidth:
	}
	return 0.6
}
