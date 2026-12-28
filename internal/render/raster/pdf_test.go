package raster_test

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"io"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/0xnyn/gocasso/internal/render/raster"
	"github.com/0xnyn/gocasso/internal/scene"
)

// document is what the tests want to know of a PDF file.
type document struct {
	w, h float64
	// texts are the pieces of text in the order of drawing.
	texts []string
	// images are the picture objects without their masks; uses is how often
	// they are drawn.
	images, uses int
	info         string
}

var (
	object    = regexp.MustCompile(`^(\d+) 0 obj\n`)
	reference = regexp.MustCompile(`/([A-Za-z]+\d*) (\d+) 0 R`)
	mapped    = regexp.MustCompile(`(?m)^<([0-9A-F]{4})> <([0-9A-F]+)>$`)
	// operator finds the choice of a font, a text, and the use of a picture.
	operator = regexp.MustCompile(`/(F\d+) \S+ Tf|(ET)|<([0-9A-F]{4})>|/(I\d+) Do`)
)

// readPDF reads a file of ours, following the table of objects at its end as a
// viewer would.
func readPDF(t testing.TB, data []byte) document {
	t.Helper()
	fail := func(format string, args ...any) {
		t.Helper()
		t.Fatalf("PDF: "+format, args...)
	}
	_, tail, ok := bytes.Cut(data[bytes.LastIndex(data, []byte("startxref")):], []byte("\n"))
	start, err := strconv.Atoi(strings.TrimSuffix(string(tail), "\n%%EOF\n"))
	if !ok || err != nil || !bytes.HasPrefix(data, []byte("%PDF-1.7\n")) || !bytes.HasPrefix(data[start:], []byte("xref\n")) {
		fail("no table of objects: %v", err)
	}
	table := strings.Split(string(data[start:]), "\n")[3:] // after the title, the range and object 0
	objects, streams := map[int]string{}, map[int][]byte{}
	for i, line := range table {
		if !strings.HasSuffix(line, " 00000 n ") {
			break
		}
		at, err := strconv.Atoi(line[:10])
		if err != nil {
			fail("%v", err)
		}
		m := object.FindSubmatch(data[at:])
		if m == nil || string(m[1]) != strconv.Itoa(i+1) {
			fail("object %d is not at %d", i+1, at)
		}
		body := data[at+len(m[0]):]
		dict, _, _ := bytes.Cut(body, []byte("\nendobj\n"))
		if head, _, ok := bytes.Cut(dict, []byte("stream\n")); ok {
			dict = head
			z, err := zlib.NewReader(bytes.NewReader(body[len(head)+len("stream\n"):]))
			if err != nil {
				fail("object %d: %v", i+1, err)
			}
			if streams[i+1], err = io.ReadAll(z); err != nil {
				fail("object %d: %v", i+1, err)
			}
		}
		objects[i+1] = string(dict)
	}
	refs := func(dict string) map[string]int {
		out := map[string]int{}
		for _, m := range reference.FindAllStringSubmatch(dict, -1) {
			out[m[1]], _ = strconv.Atoi(m[2])
		}
		return out
	}
	doc := document{info: objects[2]}
	fonts, pictures := map[string]map[string]string{}, map[int]bool{}
	var content []byte
	var names map[string]int
	for _, i := range slices.Sorted(maps.Keys(objects)) {
		dict := objects[i]
		switch {
		case strings.HasPrefix(dict, "<</Type/XObject/Subtype/Image") && !strings.Contains(dict, "DeviceGray"):
			doc.images++
		case strings.HasPrefix(dict, "<</Type/Page/"):
			_, box, _ := strings.Cut(dict, "/MediaBox[0 0 ")
			box, _, _ = strings.Cut(box, "]")
			w, h, _ := strings.Cut(box, " ")
			doc.w, _ = strconv.ParseFloat(w, 64)
			doc.h, _ = strconv.ParseFloat(h, 64)
			names = refs(dict)
			content = streams[names["Contents"]]
		}
	}
	if content == nil || doc.w <= 0 || doc.h <= 0 {
		fail("no page")
	}
	for name, i := range names {
		if !strings.HasPrefix(name, "F") {
			continue
		}
		_, descendant, _ := strings.Cut(objects[i], "/DescendantFonts[")
		descendant, _, _ = strings.Cut(descendant, " ")
		k, _ := strconv.Atoi(descendant)
		file := streams[refs(objects[refs(objects[k])["FontDescriptor"]])["FontFile2"]]
		if !strings.Contains(objects[i], "+LiberationSans") || len(file) < 100 {
			fail("font %s is not embedded: %s", name, objects[i])
		}
		sum := uint32(0)
		for k := 0; k < len(file); k += 4 {
			sum += binary.BigEndian.Uint32(file[k:])
		}
		if sum != 0xB1B0AFBA {
			fail("font %s has a wrong checksum", name)
		}
		fonts[name] = map[string]string{}
		for _, m := range mapped.FindAllStringSubmatch(string(streams[refs(objects[i])["ToUnicode"]]), -1) {
			var units []uint16
			for k := 0; k < len(m[2]); k += 4 {
				v, _ := strconv.ParseUint(m[2][k:k+4], 16, 16)
				units = append(units, uint16(v))
			}
			fonts[name][m[1]] = string(utf16.Decode(units))
		}
	}
	current, text := "", ""
	for _, m := range operator.FindAllSubmatch(content, -1) {
		switch {
		case len(m[1]) > 0:
			current = string(m[1])
		case len(m[3]) > 0:
			text += fonts[current][string(m[3])]
		case len(m[4]) > 0:
			doc.uses++
			pictures[names[string(m[4])]] = true
		default: // ET
			doc.texts, text = append(doc.texts, text), ""
		}
	}
	if len(pictures) != doc.images || pictures[0] {
		fail("%d of %d pictures are drawn", len(pictures), doc.images)
	}
	return doc
}

// contents collects the texts and the pictures of a scene.
func contents(s *scene.Scene) (texts []string, pictures map[string]bool, uses int) {
	pictures = map[string]bool{}
	add := func(items []scene.Item) {
		for _, it := range items {
			switch it := it.(type) {
			case scene.Text:
				texts = append(texts, it.S)
			case scene.Picture:
				pictures[string(s.Images[it.Image].Data)] = true
				uses++
			}
		}
	}
	for _, b := range s.Boxes {
		add(b.Items)
		add(b.Title.Items)
		add(b.Badge.Items)
	}
	for _, e := range s.Edges {
		add(e.Label.Items)
	}
	add(s.Title.Items)
	add(s.Footer.Items)
	add(s.Legend.Items)
	return texts, pictures, uses
}

// TestPDF reads PDF files of diagrams: fonts are embedded, all texts can
// be read, and each icon is there once.
func TestPDF(t *testing.T) {
	t.Parallel()
	for _, c := range cases(t) {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			r := result(t, c)
			data := drawn(t, raster.PDF{Generator: "gocasso test"}, r.Scene, r.Geometry)
			doc := readPDF(t, data)
			unit := min(0.5, 14400/max(r.Geometry.W, r.Geometry.H))
			if math.Abs(doc.w-r.Geometry.W*unit) > 0.01 || math.Abs(doc.h-r.Geometry.H*unit) > 0.01 {
				t.Errorf("the page is %g x %g for a drawing of %g x %g", doc.w, doc.h, r.Geometry.W, r.Geometry.H)
			}
			texts, pictures, uses := contents(r.Scene)
			slices.Sort(texts)
			got := slices.Sorted(slices.Values(doc.texts))
			if !slices.Equal(got, texts) {
				t.Errorf("the texts are %q, want %q", got, texts)
			}
			if doc.images != len(pictures) || doc.uses != uses {
				t.Errorf("%d pictures are drawn %d times, want %d and %d", doc.images, doc.uses, len(pictures), uses)
			}
			if strings.Contains(string(data), "CreationDate") || !strings.Contains(doc.info, "/Creator<FEFF0067006F006300610073") {
				t.Errorf("the properties are %s", doc.info)
			}
		})
	}
}

func TestPDFLargePage(t *testing.T) {
	t.Parallel()
	s, g := page(57600, 100, scene.Text{X: 1, Y: 90, S: "far", Size: 28, Color: "#000000"})
	if doc := readPDF(t, drawn(t, raster.PDF{}, s, g)); math.Abs(doc.w-14400) > 0.01 || math.Abs(doc.h-25) > 0.01 {
		t.Errorf("the page is %g x %g", doc.w, doc.h)
	}
	for _, w := range []float64{0, math.NaN(), math.Inf(1)} {
		s, g := page(w, 10)
		if err := (raster.PDF{}).Render(t.Context(), io.Discard, s, g); err == nil {
			t.Errorf("a page of width %g is written", w)
		}
	}
}

// TestPDFOpacity checks that a translucent shape has no effect on what follows.
func TestPDFOpacity(t *testing.T) {
	t.Parallel()
	at := scene.Rect{W: 10, H: 10}
	red, glass := scene.Style{Fill: "#FF0000"}, scene.Style{Fill: "#0000FF80", Stroke: "#FF0000", Width: 1}
	s, g := page(20, 20, scene.Panel{R: at, Style: red}, scene.Panel{R: at, Style: glass}, scene.Picture{R: at}, scene.Panel{R: at, Style: red})
	s.Images = []scene.Image{icon(t, 4)}
	data := drawn(t, raster.PDF{}, s, g)
	m := regexp.MustCompile(`(?s)/Filter/FlateDecode/Length \d+>>stream\n(.*?)\nendstream`).FindAllSubmatch(data, -1)
	var page string
	for _, stream := range m {
		z, err := zlib.NewReader(bytes.NewReader(stream[1]))
		if err != nil {
			continue
		}
		if b, err := io.ReadAll(z); err == nil && bytes.Contains(b, []byte(" Do")) {
			page = string(b)
		}
	}
	// Opaque again before the border, the picture and the last shape.
	if got := strings.Count(page, " gs"); got != 2 {
		t.Errorf("the opacity changes %d times: %s", got, page)
	}
	if before, _, _ := strings.Cut(page, " S"); strings.Count(before, " gs") != 2 {
		t.Errorf("the border is translucent: %s", page)
	}
}
