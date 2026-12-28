//go:build visual

package raster_test

import (
	"image"
	"image/color"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/render/raster"
	"github.com/0xnyn/gocasso/internal/render/svg"
)

func command(t *testing.T, name string, args ...string) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), name, args...).CombinedOutput() //nolint:gosec // fixed programs
	if err != nil {
		t.Fatalf("%s: %v\n%s", name, err, out)
	}
	return string(out)
}

// TestVisual compares PNG with what librsvg makes of the SVG file and Poppler of
// the PDF file, and lets Poppler judge the PDF. It needs rsvg-convert, pdftoppm,
// pdffonts and pdftotext:
//
//	go test -tags visual -run Visual ./internal/render/raster
func TestVisual(t *testing.T) {
	for _, name := range []string{"golden/aws/bastion", "gallery/aws-payments-processing", "gallery/azure-hub-spoke", "gallery/gcp-three-tier"} {
		t.Run(name, func(t *testing.T) {
			r := result(t, named(t, name))
			dir := t.TempDir()
			file := func(name string, data []byte) string {
				path := filepath.Join(dir, name)
				if data != nil {
					if err := os.WriteFile(path, data, 0o600); err != nil {
						t.Fatal(err)
					}
				}
				return path
			}
			ours := decode(t, drawn(t, raster.Renderer{Format: "png", Scale: 1}, r.Scene, r.Geometry))
			drawing := file("a.svg", drawn(t, svg.Renderer{}, r.Scene, r.Geometry))
			document := file("a.pdf", drawn(t, raster.PDF{}, r.Scene, r.Geometry))
			command(t, "rsvg-convert", "-o", file("svg.png", nil), drawing)
			command(t, "pdftoppm", "-r", "72", "-png", "-singlefile", document, strings.TrimSuffix(file("pdf.png", nil), ".png"))
			for _, other := range []string{"svg.png", "pdf.png"} {
				data, err := os.ReadFile(file(other, nil))
				if err != nil {
					t.Fatal(err)
				}
				m := decode(t, data)
				if d := m.Bounds().Size().Sub(ours.Bounds().Size()); max(d.X, -d.X, d.Y, -d.Y) > 1 {
					t.Errorf("%s has size %v, ours %v", other, m.Bounds(), ours.Bounds())
				}
				blocks, mean := compare(ours, m)
				t.Logf("%s: mean difference %.2f of 255, worst block %.0f", other, mean, blocks)
				if mean > 1.5 || blocks > 60 {
					t.Errorf("%s is another picture", other)
				}
			}
			if fonts := command(t, "pdffonts", document); strings.Count(fonts, "+LiberationSans") < 1 || strings.Contains(fonts, " no ") {
				t.Errorf("fonts:\n%s", fonts)
			}
			text := strings.Join(strings.Fields(command(t, "pdftotext", document, "-")), " ")
			texts, _, _ := contents(r.Scene)
			for _, s := range texts {
				if !strings.Contains(text, strings.Join(strings.Fields(s), " ")) {
					t.Errorf("pdftotext does not find %q", s)
				}
			}
		})
	}
}

// compare averages the brightness of blocks of 8 x 8 pixels, in which different
// ways to smooth edges cancel out, and returns the largest difference and the
// mean of all.
func compare(a, b image.Image) (worst, mean float64) {
	const side = 8
	size := a.Bounds().Intersect(b.Bounds()).Size()
	n := 0
	for y := 0; y+side <= size.Y; y += side {
		for x := 0; x+side <= size.X; x += side {
			sum := 0.0
			for i := range side * side {
				at := image.Pt(x+i%side, y+i/side)
				p := color.GrayModel.Convert(a.At(at.X, at.Y)).(color.Gray)
				q := color.GrayModel.Convert(b.At(at.X, at.Y)).(color.Gray)
				sum += float64(p.Y) - float64(q.Y)
			}
			d := math.Abs(sum) / (side * side)
			worst, mean, n = max(worst, d), mean+d, n+1
		}
	}
	return worst, mean / float64(n)
}
