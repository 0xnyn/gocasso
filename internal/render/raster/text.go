package raster

import (
	"bytes"
	"fmt"
	"strings"
	"unicode"

	"github.com/go-text/typesetting/di"
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/math/fixed"
	"golang.org/x/text/unicode/bidi"
	"golang.org/x/text/width"

	"github.com/0xnyn/gocasso/internal/icons"
)

// fonts shapes text with the bundled fonts, as package scene/text does to
// measure it. It is not safe for concurrent use.
type fonts struct {
	regular, bold typeface
	system        systemFonts
	shaper        shaping.HarfbuzzShaper
}

type typeface struct {
	face *font.Face
	data []byte
	name string
	// system is set for a font of this machine. It is drawn as shapes, not
	// embedded: its licence may not allow that, and it can have another format.
	system bool
}

// newFonts reads the bundled fonts. dirs are the folders with others for what
// those lack; nil means those of the system.
func newFonts(dirs []string) (*fonts, error) {
	if dirs == nil {
		dirs = SystemFontDirs()
	}
	f := &fonts{system: systemFonts{dirs: dirs}}
	for _, x := range []struct {
		file icons.Font
		name string
		to   *typeface
	}{{icons.FontRegular(), "LiberationSans", &f.regular}, {icons.FontBold(), "LiberationSans-Bold", &f.bold}} {
		face, err := font.ParseTTF(bytes.NewReader(x.file.Data))
		if err != nil {
			return nil, fmt.Errorf("read font %s: %w", x.name, err)
		}
		*x.to = typeface{face: face, data: x.file.Data, name: x.name}
	}
	return f, nil
}

// glyphRun is a piece of a line: glyphs from left to right, or one character
// that no font has. Lengths are parts of the size of the font.
type glyphRun struct {
	font    *typeface // nil for a missing character
	glyphs  []glyph
	missing rune
	width   float64
	// narrow is the horizontal scale of the glyphs of a system font whose
	// letters are wider than the space that was measured for them; else 1.
	narrow float64
}

func (r *glyphRun) scale() float64 {
	if r.narrow > 0 {
		return r.narrow
	}
	return 1
}

type glyph struct {
	id font.GID
	// advance leads to the next glyph; dx and dy move this one only, dy up.
	advance, dx, dy float64
	// text is what the glyph stands for; the first of several has it all.
	text string
}

// shape turns one line of text into runs. A character without glyph is as wide
// as package scene/text assumes, so the rest of the line is where it should be.
func (f *fonts) shape(s string, bold bool) []glyphRun {
	face := &f.regular
	if bold {
		face = &f.bold
	}
	var runs []glyphRun
	var known, others []rune // at most one is not empty
	flush := func() {
		if len(known) > 0 {
			runs = append(runs, f.directions(string(known), face)...)
			known = nil
		}
		if len(others) > 0 {
			runs = append(runs, f.substitute(others)...)
			others = nil
		}
	}
	for _, r := range s {
		if _, ok := face.face.NominalGlyph(r); ok {
			if len(others) > 0 {
				flush()
			}
			if unicode.IsSpace(r) {
				r = ' ' // a line break would end the text for the bidi algorithm
			}
			known = append(known, r)
			continue
		}
		if len(known) > 0 {
			flush()
		}
		others = append(others, r)
	}
	flush()
	return runs
}

// assumed is the width that package scene/text gives a character that the
// bundled font lacks.
func assumed(r rune) float64 {
	if unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf) {
		return 0
	}
	switch width.LookupRune(r).Kind() {
	case width.EastAsianWide, width.EastAsianFullwidth:
		return 1
	case width.Neutral, width.EastAsianAmbiguous, width.EastAsianNarrow, width.EastAsianHalfwidth:
	}
	return 0.6
}

// substitute shapes characters that the bundled font lacks with fonts of the
// system. What none has becomes a run for each character.
func (f *fonts) substitute(text []rune) []glyphRun {
	var runs []glyphRun
	for len(text) > 0 {
		face := f.system.face(text[0])
		if face == nil {
			if w := assumed(text[0]); w > 0 {
				runs = append(runs, glyphRun{missing: text[0], width: w})
			}
			text = text[1:]
			continue
		}
		n, room := 0, 0.0
		for n < len(text) {
			w := assumed(text[n])
			// Accents and joiners belong to the letter before them.
			if n > 0 && w > 0 && f.system.face(text[n]) != face {
				break
			}
			room += w
			n++
		}
		p, _ := bidi.LookupRune(text[0])
		leftwards := p.Class() == bidi.R || p.Class() == bidi.AL
		run := f.glyphs(string(text[:n]), face, leftwards)
		run.narrow = 1
		if run.width > room && run.width > 0 {
			run.narrow = room / run.width
		} else if len(run.glyphs) > 0 { // in the middle of its space
			run.glyphs[0].dx += float64((room - run.width) / 2)
			run.glyphs[0].advance += float64((room - run.width) / 2)
		}
		run.width = room
		runs = append(runs, run)
		text = text[n:]
	}
	return runs
}

// directions splits a text where it changes between left to right and right to
// left, and returns the pieces in the order of the page.
func (f *fonts) directions(s string, face *typeface) []glyphRun {
	leftwards := strings.ContainsFunc(s, func(r rune) bool {
		p, _ := bidi.LookupRune(r)
		return p.Class() == bidi.R || p.Class() == bidi.AL || p.Class() == bidi.Control
	})
	var p bidi.Paragraph
	if leftwards {
		if n, err := p.SetString(s, bidi.DefaultDirection(bidi.LeftToRight)); err == nil && n == len(s) {
			if order, err := p.Order(); err == nil {
				var runs []glyphRun
				for i := range order.NumRuns() {
					run := order.Run(i)
					runs = append(runs, f.glyphs(run.String(), face, run.Direction() == bidi.RightToLeft))
				}
				return runs
			}
		}
	}
	return []glyphRun{f.glyphs(s, face, false)}
}

func (f *fonts) glyphs(s string, face *typeface, leftwards bool) glyphRun {
	const em = 1000 // as in scene/text; results are scaled from it
	text := []rune(s)
	in := shaping.Input{Text: text, RunEnd: len(text), Direction: di.DirectionLTR, Face: face.face, Size: fixed.I(em), Script: language.Latin, Language: "en"}
	if leftwards {
		in.Direction = di.DirectionRTL
	}
	if leftwards || face.system {
		for _, r := range text {
			if script := language.LookupScript(r); script != language.Common && script != language.Inherited {
				in.Script = script
				break
			}
		}
	}
	out := f.shaper.Shape(in)
	size := func(v fixed.Int26_6) float64 { return float64(v) / 64 / em }
	run := glyphRun{font: face, width: size(out.Advance)}
	last := -1
	for _, g := range out.Glyphs {
		x := glyph{id: g.GlyphID, advance: size(g.Advance), dx: size(g.XOffset), dy: size(g.YOffset)}
		if at := g.TextIndex(); at != last {
			x.text = string(text[at:min(at+g.RunesCount(), len(text))])
			last = at
		}
		run.glyphs = append(run.glyphs, x)
	}
	return run
}
