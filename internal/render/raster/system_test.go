package raster_test

import (
	"bytes"
	"encoding/binary"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/render"
	"github.com/0xnyn/gocasso/internal/render/raster"
	"github.com/0xnyn/gocasso/internal/scene"
)

// mixed is text in several scripts. The bundled font has the first three.
const mixed = "Bus Шина Λάμδα 注文キュー 주문 คิว"

// otherFont makes a font that maps the characters from first to last to the
// glyph of the letter H in the bundled one, and has no others.
func otherFont(t *testing.T, first, last rune) string {
	t.Helper()
	file, err := os.ReadFile("../../../assets/fonts/LiberationSans-Regular.ttf")
	if err != nil {
		t.Fatal(err)
	}
	const glyphH = 43
	be := binary.BigEndian
	table := be.AppendUint16(nil, 0) // cmap, version 0 with one part
	table = be.AppendUint16(table, 1)
	table = be.AppendUint16(be.AppendUint16(table, 3), 10) // Windows, all of Unicode
	table = be.AppendUint32(table, 12)
	table = be.AppendUint16(be.AppendUint16(table, 13), 0)                      // many characters to one glyph
	for _, v := range []uint32{28, 0, 1, uint32(first), uint32(last), glyphH} { //nolint:gosec // small and positive
		table = be.AppendUint32(table, v)
	}
	out := bytes.Clone(file)
	for i := range int(be.Uint16(file[4:])) {
		if entry := out[12+16*i:]; string(entry[:4]) == "cmap" {
			be.PutUint32(entry[8:], uint32(len(out)))    //nolint:gosec // as above
			be.PutUint32(entry[12:], uint32(len(table))) //nolint:gosec // as above
		}
	}
	dir := t.TempDir()
	name := filepath.Join(dir, "deep", "NotoSansCJK-Regular.ttf")
	if err := os.MkdirAll(filepath.Dir(name), 0o750); err != nil {
		t.Fatal(err)
	}
	for file, data := range map[string][]byte{name: append(out, table...), filepath.Join(dir, "NotoSans-Regular.ttf"): []byte("broken")} {
		if err := os.WriteFile(file, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// ink counts the dark pixels in a part of a picture.
func ink(m image.Image, r image.Rectangle) int {
	n := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if c, _, _, _ := m.At(x, y).RGBA(); c < 0x8000 {
				n++
			}
		}
	}
	return n
}

// TestSystemFont draws characters that the bundled font lacks with another one,
// if there is one: in the space that was measured for them, as letters and not
// as boxes, and without a warning.
func TestSystemFont(t *testing.T) {
	t.Parallel()
	dir := otherFont(t, 0x3000, 0x9FFF)
	const size = 40
	sc, g := page(400, 60, scene.Text{X: 10, Y: 45, S: "注文x", Size: size, Color: "#000000"})
	for name, r := range map[string]func(dirs []string, warn func(string)) render.Renderer{
		"png": func(dirs []string, warn func(string)) render.Renderer {
			return raster.Renderer{Format: "png", FontDirs: dirs, Warn: warn}
		},
		"pdf": func(dirs []string, warn func(string)) render.Renderer { return raster.PDF{FontDirs: dirs, Warn: warn} },
	} {
		with := drawn(t, r([]string{dir}, func(m string) { t.Errorf("%s: %s", name, m) }), sc, g)
		without := drawn(t, r([]string{}, nil), sc, g)
		if bytes.Equal(with, without) {
			t.Errorf("%s: the other font is not used", name)
		}
		if !bytes.Equal(with, drawn(t, r([]string{dir}, nil), sc, g)) {
			t.Errorf("%s: a second time it is different", name)
		}
		if name != "png" {
			continue
		}
		a, b := decode(t, with), decode(t, without)
		// An H in the middle of each square, and nothing between them.
		for i := range 2 {
			x := 10 + i*size
			if ink(a, image.Rect(x+8, 15, x+size-8, 45)) < 100 || ink(a, image.Rect(x-2, 10, x+3, 50)) > 0 {
				t.Errorf("character %d is not in its place", i)
			}
		}
		// What follows does not move.
		rest := image.Rect(10+2*size, 0, 400, 60)
		if n := ink(a, rest); n == 0 || n != ink(b, rest) {
			t.Error("the rest of the line has moved")
		}
	}
}

// TestMixedScripts draws several scripts with whatever this machine has. What
// is missing is named once.
func TestMixedScripts(t *testing.T) {
	t.Parallel()
	sc, g := page(700, 60, scene.Text{X: 10, Y: 45, S: mixed, Size: 30, Color: "#000000"})
	var messages []string
	drawn(t, raster.Renderer{Format: "png", Warn: func(m string) { messages = append(messages, m) }}, sc, g)
	t.Logf("fonts of this machine: %q", messages)
	if len(messages) > 1 {
		t.Errorf("%d messages", len(messages))
	}
	messages = nil
	for _, r := range []render.Renderer{
		raster.Renderer{Format: "png", FontDirs: []string{"/not/there"}, Warn: func(m string) { messages = append(messages, m) }},
		raster.PDF{FontDirs: []string{"/not/there"}, Warn: func(m string) { messages = append(messages, m) }},
	} {
		drawn(t, r, sc, g)
	}
	if len(messages) != 2 || messages[0] != messages[1] || !strings.Contains(messages[0], "(Han, Hangul, Katakana, Thai: ") {
		t.Errorf("messages %q", messages)
	}
}

// TestMixedDiagram draws a whole diagram with Chinese, Japanese, Korean and Thai
// labels. The boxes have room for them, whatever font draws them.
func TestMixedDiagram(t *testing.T) {
	t.Parallel()
	const dir = "../../../testdata/render/scripts/"
	st, err := engine.LoadGraph(dir+"mixed.tvg.json", engine.GraphOptions{Annotations: dir + "mixed.annotations.yml"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := engine.Render(t.Context(), st, engine.RenderOptions{Formats: []string{"svg", "html"}})
	if err != nil {
		t.Fatal(err)
	}
	for format, data := range r.Files {
		for _, want := range []string{"注文処理関数", "オンラインストア", "ตารางคำสั่งซื้อ", `font-family="'Liberation Sans', Arial, `, ", sans-serif"} {
			if !bytes.Contains(data, []byte(want)) {
				t.Errorf("%s has no %q", format, want)
			}
		}
	}
	for _, b := range r.Scene.Boxes {
		for _, it := range b.Items {
			x, ok := it.(scene.Text)
			if !ok {
				continue
			}
			// A square is the width of a Chinese character in every font.
			wide := 0
			for _, c := range x.S {
				if c >= 0x3000 && c < 0xA000 {
					wide++
				}
			}
			if x.W < float64(wide)*x.Size || x.W > b.W {
				t.Errorf("%q: width %g in a box of %g", x.S, x.W, b.W)
			}
		}
	}
	drawn(t, raster.Renderer{Format: "png", Scale: 0.5, FontDirs: []string{}}, r.Scene, r.Geometry)
}
