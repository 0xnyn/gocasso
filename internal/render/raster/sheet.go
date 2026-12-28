package raster

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/font/opentype"

	"github.com/0xnyn/gocasso/internal/scene"
)

// sheet is a pen for a page of a PDF file. The page keeps the measures of the
// drawing, but y grows upwards.
type sheet struct {
	w, h, scale float64
	content     bytes.Buffer
	// ink, line and opacity are what the page last was told, to tell it changes
	// only.
	ink, line, dash string
	opacity         uint8
	opacities       map[uint8]bool
	fonts           []*usedFont
	images          []image.Image
	numbers         map[image.Image]int
}

// usedFont is a font with the glyphs that the page shows and their texts.
type usedFont struct {
	*typeface
	texts map[font.GID]string
}

func newSheet(w, h, scale float64) *sheet {
	s := &sheet{w: w, h: h, scale: scale, opacity: 0xFF, opacities: map[uint8]bool{0xFF: true}, numbers: map[image.Image]int{}}
	s.f("%s 0 0 %s 0 0 cm\n", decimal(scale, 6), decimal(scale, 6))
	return s
}

func (s *sheet) f(format string, args ...any) { fmt.Fprintf(&s.content, format, args...) }

func decimal(v float64, digits int) string {
	t := strconv.FormatFloat(v, 'f', digits, 64)
	if strings.Contains(t, ".") {
		t = strings.TrimRight(strings.TrimRight(t, "0"), ".")
	}
	if t == "-0" {
		return "0"
	}
	return t
}

func num(v float64) string { return decimal(v, 3) }

func (s *sheet) at(p scene.Point) string { return num(p.X) + " " + num(s.h-p.Y) }

// set writes an operator unless it repeats the last one of its kind.
func (s *sheet) set(last *string, operator string) {
	if *last != operator {
		*last = operator
		s.f("%s\n", operator)
	}
}

func (s *sheet) opaque(a uint8) {
	if s.opacity != a {
		s.opacity = a
		s.opacities[a] = true
		s.f("/A%d gs\n", a)
	}
}

func rgb(c color.NRGBA, operator string) string {
	part := func(v uint8) string { return decimal(float64(v)/255, 4) }
	return part(c.R) + " " + part(c.G) + " " + part(c.B) + " " + operator
}

func (s *sheet) path(o outline) {
	s.f("%s m", s.at(o.start))
	for _, p := range o.parts {
		if p.curve {
			s.f(" %s %s %s c", s.at(p.c1), s.at(p.c2), s.at(p.to))
		} else {
			s.f(" %s l", s.at(p.to))
		}
	}
	if o.closed {
		s.f(" h")
	}
}

func (s *sheet) fill(o outline, ink color.NRGBA) {
	s.opaque(ink.A)
	s.set(&s.ink, rgb(ink, "rg"))
	s.path(o)
	s.f(" f\n")
}

func (s *sheet) stroke(o outline, ink color.NRGBA, width float64, dashed bool) {
	s.opaque(ink.A)
	join := 0
	if o.round {
		join = 1
	}
	s.set(&s.line, fmt.Sprintf("%s %s w %d j", rgb(ink, "RG"), num(width), join))
	if dashed {
		s.set(&s.dash, fmt.Sprintf("[%s %s] 0 d", num(4*width), num(3*width)))
	} else if s.dash != "" {
		s.set(&s.dash, "[] 0 d")
	}
	s.path(o)
	s.f(" S\n")
}

func (s *sheet) glyphs(at scene.Point, size float64, t glyphRun, ink color.NRGBA) {
	if t.font.system {
		s.shapes(at, size, t, ink)
		return
	}
	n := slices.IndexFunc(s.fonts, func(f *usedFont) bool { return f.typeface == t.font })
	if n < 0 {
		n = len(s.fonts)
		s.fonts = append(s.fonts, &usedFont{typeface: t.font, texts: map[font.GID]string{}})
	}
	used := s.fonts[n]
	s.opaque(ink.A)
	s.set(&s.ink, rgb(ink, "rg"))
	s.f("BT /F%d %s Tf %s Td [", n, num(size), s.at(at))
	// The page advances by the widths of the font, rounded to 1/1000 of its
	// size. x is where that leads, want where the glyph belongs.
	x, want, rise := 0, 0.0, 0.0
	for _, g := range t.glyphs {
		if used.texts[g.id] == "" {
			used.texts[g.id] = g.text
		}
		if g.dy != rise {
			rise = g.dy
			s.f("]TJ %s Ts [", num(rise*size))
		}
		if d := x - int(math.Round((want+g.dx)*1000)); d != 0 {
			s.f("%d", d)
			x -= d
		}
		s.f("<%04X>", g.id)
		x += used.advance(g.id)
		want += g.advance
	}
	s.f("]TJ")
	if rise != 0 {
		s.f(" 0 Ts")
	}
	s.f(" ET\n")
}

// advance is the width of a glyph in 1/1000 of the size of the font.
func (f *usedFont) advance(id font.GID) int {
	return int(math.Round(float64(f.face.HorizontalAdvance(id)) * 1000 / float64(f.face.Upem())))
}

func (s *sheet) picture(r scene.Rect, img image.Image) {
	n, ok := s.numbers[img]
	if !ok {
		n = len(s.images)
		s.numbers[img] = n
		s.images = append(s.images, img)
	}
	s.opaque(0xFF)
	s.f("q %s 0 0 %s %s cm /I%d Do Q\n", num(r.W), num(r.H), s.at(scene.Point{X: r.X, Y: r.Bottom()}), n)
}

func deflate(data []byte) ([]byte, error) {
	var b bytes.Buffer
	z := zlib.NewWriter(&b)
	if _, err := z.Write(data); err != nil {
		return nil, err
	}
	err := z.Close()
	return b.Bytes(), err
}

// file returns the finished PDF file.
func (s *sheet) file(title, creator string) ([]byte, error) {
	f := &pdfFile{}
	f.b.WriteString("%PDF-1.7\n%\xE2\xE3\xCF\xD3\n") // the second line says that the file is not text
	catalog, info, pages, page, content := f.reserve(), f.reserve(), f.reserve(), f.reserve(), f.reserve()
	f.object(catalog, "<</Type/Catalog/Pages %d 0 R>>", pages)
	var properties strings.Builder
	for _, p := range [][2]string{{"Title", title}, {"Creator", creator}} {
		if p[1] != "" {
			fmt.Fprintf(&properties, "/%s<FEFF%s>", p[0], utf16Hex(p[1]))
		}
	}
	f.object(info, "<<%s>>", &properties)
	f.object(pages, "<</Type/Pages/Count 1/Kids[%d 0 R]>>", page)

	var resources strings.Builder
	resources.WriteString("/ExtGState<<")
	for _, a := range slices.Sorted(maps.Keys(s.opacities)) {
		v := decimal(float64(a)/255, 4)
		fmt.Fprintf(&resources, "/A%d<</CA %s/ca %s>>", a, v, v)
	}
	resources.WriteString(">>/Font<<")
	for i, font := range s.fonts {
		n, err := font.write(f)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&resources, "/F%d %d 0 R", i, n)
	}
	resources.WriteString(">>/XObject<<")
	for i, img := range s.images {
		n, err := writeImage(f, img)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&resources, "/I%d %d 0 R", i, n)
	}
	resources.WriteString(">>")
	f.object(page, "<</Type/Page/Parent %d 0 R/MediaBox[0 0 %s %s]/Contents %d 0 R/Group<</S/Transparency/CS/DeviceRGB>>/Resources<<%s>>>>",
		pages, num(s.w*s.scale), num(s.h*s.scale), content, &resources)
	if err := f.stream(content, "", s.content.Bytes()); err != nil {
		return nil, err
	}
	return f.finish(catalog, info), nil
}

// writeImage writes a picture, and its opacity as a second one.
func writeImage(f *pdfFile, img image.Image) (int, error) {
	size := img.Bounds().Size()
	m := image.NewNRGBA(image.Rectangle{Max: size})
	draw.Draw(m, m.Bounds(), img, img.Bounds().Min, draw.Src)
	colors, mask := make([]byte, 0, 3*size.X*size.Y), make([]byte, 0, size.X*size.Y)
	for i := 0; i < len(m.Pix); i += 4 {
		colors = append(colors, m.Pix[i:i+3]...)
		mask = append(mask, m.Pix[i+3])
	}
	head := func(space string) string {
		return fmt.Sprintf("/Type/XObject/Subtype/Image/Width %d/Height %d/ColorSpace/%s/BitsPerComponent 8", size.X, size.Y, space)
	}
	n := f.reserve()
	dict := head("DeviceRGB")
	if !m.Opaque() {
		k := f.reserve()
		if err := f.stream(k, head("DeviceGray"), mask); err != nil {
			return 0, err
		}
		dict += fmt.Sprintf("/SMask %d 0 R", k)
	}
	return n, f.stream(n, dict, colors)
}

// write writes a font with the glyphs in use. Codes in the page are the numbers
// of the glyphs in the font.
func (f *usedFont) write(file *pdfFile) (int, error) {
	ids := slices.Sorted(maps.Keys(f.texts))
	data, err := subset(f.data, ids)
	if err != nil {
		return 0, fmt.Errorf("font %s: %w", f.name, err)
	}
	var widths strings.Builder
	var texts []string
	name := subsetTag(ids) + "+" + f.name
	for _, id := range ids {
		fmt.Fprintf(&widths, "%d[%d]", id, f.advance(id))
		if t := f.texts[id]; t != "" {
			texts = append(texts, fmt.Sprintf("<%04X> <%s>\n", id, utf16Hex(t)))
		}
	}
	var cmap strings.Builder
	cmap.WriteString("/CIDInit /ProcSet findresource begin\n12 dict begin\nbegincmap\n" +
		"/CIDSystemInfo <</Registry(Adobe)/Ordering(UCS)/Supplement 0>> def\n/CMapName /Adobe-Identity-UCS def\n/CMapType 2 def\n" +
		"1 begincodespacerange\n<0000> <FFFF>\nendcodespacerange\n")
	for part := range slices.Chunk(texts, 100) { // more are not allowed in one list
		fmt.Fprintf(&cmap, "%d beginbfchar\n%sendbfchar\n", len(part), strings.Join(part, ""))
	}
	cmap.WriteString("endcmap\nCMapName currentdict /CMap defineresource pop\nend\nend\n")

	font, descendant, descriptor, program, unicode := file.reserve(), file.reserve(), file.reserve(), file.reserve(), file.reserve()
	file.object(font, "<</Type/Font/Subtype/Type0/BaseFont/%s/Encoding/Identity-H/DescendantFonts[%d 0 R]/ToUnicode %d 0 R>>", name, descendant, unicode)
	file.object(descendant, "<</Type/Font/Subtype/CIDFontType2/BaseFont/%s/CIDSystemInfo<</Registry(Adobe)/Ordering(Identity)/Supplement 0>>/CIDToGIDMap/Identity/FontDescriptor %d 0 R/W[%s]>>",
		name, descriptor, &widths)
	// The measures are those of Liberation Sans; viewers use them only if they
	// cannot use the font itself.
	file.object(descriptor, "<</Type/FontDescriptor/FontName/%s/Flags 4/FontBBox[-544 -303 1302 980]/ItalicAngle 0/Ascent 905/Descent -212/CapHeight 729/StemV 80/FontFile2 %d 0 R>>",
		name, program)
	if err := file.stream(program, fmt.Sprintf("/Length1 %d", len(data)), data); err != nil {
		return 0, err
	}
	return font, file.stream(unicode, "", []byte(cmap.String()))
}

// shapes draws glyphs as filled shapes, without the font. They cannot be
// selected as text.
func (s *sheet) shapes(at scene.Point, size float64, t glyphRun, ink color.NRGBA) {
	s.opaque(ink.A)
	s.set(&s.ink, rgb(ink, "rg"))
	unit := size / float64(t.font.face.Upem())
	x, narrow, drawn := at.X, t.scale(), false
	for _, g := range t.glyphs {
		q := func(p opentype.SegmentPoint) scene.Point {
			return scene.Point{X: x + float64((float64(g.dx*size)+float64(float64(p.X)*unit))*narrow), Y: at.Y - float64(g.dy*size) - float64(float64(p.Y)*unit)}
		}
		if o, ok := t.font.face.GlyphData(g.id).(font.GlyphOutline); ok {
			var last scene.Point
			for _, p := range o.Segments {
				switch p.Op {
				case opentype.SegmentOpMoveTo:
					last = q(p.Args[0])
					s.f("%s m ", s.at(last))
				case opentype.SegmentOpLineTo:
					last = q(p.Args[0])
					s.f("%s l ", s.at(last))
				case opentype.SegmentOpQuadTo: // PDF has cubic curves only
					c, to := q(p.Args[0]), q(p.Args[1])
					third := func(a, b scene.Point) scene.Point {
						return scene.Point{X: a.X + (b.X-a.X)*2/3, Y: a.Y + (b.Y-a.Y)*2/3}
					}
					s.f("%s %s %s c ", s.at(third(last, c)), s.at(third(to, c)), s.at(to))
					last = to
				case opentype.SegmentOpCubeTo:
					last = q(p.Args[2])
					s.f("%s %s %s c ", s.at(q(p.Args[0])), s.at(q(p.Args[1])), s.at(last))
				}
				drawn = true
			}
		}
		x += float64(g.advance * size * narrow)
	}
	if drawn {
		s.f("f\n") // closes the shapes
	}
}
