// Gallery draws every golden case and graph file, scores the layouts, and makes
// contact sheets. It is a development tool, not part of the product.
//
//	go run ./tools/gallery -o .tools/scratch/render/out          # SVG files and scores
//	go run ./tools/gallery -o DIR -layout graphviz -only hub     # one engine, some graphs
//	go run ./tools/gallery -o DIR -png                           # PNG files too, with rsvg-convert
//	go run ./tools/gallery -o DIR -png -reference DIR2 -sheets   # side by side with the reference
//
// The reference's pictures come from ./tools/gallery/reference draw -o DIR2.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/engine/enginetest"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/layout/measure"
)

type options struct {
	out, layout, only, reference string
	simplified, plain            bool
	png, sheets                  bool
	size                         int
}

func main() {
	var o options
	flag.StringVar(&o.out, "o", "", "folder to write to (required)")
	flag.StringVar(&o.layout, "layout", engine.DefaultLayout, "layout engine")
	flag.StringVar(&o.only, "only", "", "pattern for the names of the cases")
	flag.BoolVar(&o.simplified, "simplified", false, "draw every case with --simplified as well")
	flag.BoolVar(&o.plain, "plain", false, "leave out the gallery's annotations, as spike S1 did")
	flag.BoolVar(&o.png, "png", false, "convert to PNG with rsvg-convert")
	flag.StringVar(&o.reference, "reference", "", "folder with the reference's PNG files")
	flag.BoolVar(&o.sheets, "sheets", false, "make sheets with ImageMagick: contact.png, and with -reference one per case")
	flag.IntVar(&o.size, "size", 1400, "pixels of the longer side of a PNG file")
	flag.Parse()
	if err := run(context.Background(), o, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "gallery:", err)
		os.Exit(1)
	}
}

const head = "%-46s %3s %3s %3s %3s %3s %3s %4s %4s %4s %4s %4s %5s %5s %4s %5s %4s %7s %6s %4s %6s %6s %6s %6s %4s %4s %4s %4s %4s %4s %5s %5s\n"

func row(w io.Writer, name string, m measure.Report, ms float64) {
	fmt.Fprintf(w, "%-46s %3d %3d %3d %3d %3d %3d %4d %4d %4d %4d %4d %5d %5d %4d %5d %4d %7.0f %6.0f %4d %6.0f %6.0f %6.3f %6.0f %4d %4d %4d %4d %4d %4d %2d/%-2d %5d\n", name,
		m.Escapes, m.Overlaps, m.TitleOver, m.Unrouted, m.Detached, m.Diagonal, m.ThroughNode, m.ThroughBox, m.LabelOnNode, m.LabelOnLabel,
		m.Stacked, m.ThroughTitle, m.Crossings, m.Shared, m.Bends, m.Squashed, m.Length, m.LinkLength, m.Tall, m.W, m.H, m.Density, ms,
		m.LabelOnLine, m.LabelOnHead, m.SignOnLine, m.Touching, m.SharedBend, m.Overlaid, m.ZoneMixed, m.ZonePairs, m.Upstream)
}

func run(ctx context.Context, o options, w io.Writer) error {
	if o.out == "" {
		return fmt.Errorf("-o is required")
	}
	if err := os.MkdirAll(o.out, 0o750); err != nil {
		return err
	}
	only, err := regexp.Compile(o.only)
	if err != nil {
		return err
	}
	cases, err := enginetest.Cases(o.simplified)
	if err != nil {
		return err
	}
	root, err := enginetest.Root()
	if err != nil {
		return err
	}
	fmt.Fprintf(w, head, "case", "esc", "ovl", "tov", "unr", "det", "dia", "node", "box", "lbn", "lbl", "stk", "title", "cross", "shr", "bends", "sqsh", "length", "links", "tall", "w", "h", "dens", "ms", "lonl", "lonh", "sign", "tch", "sbnd", "olay", "zones", "upstr")
	var total measure.Report
	var files []string
	n, spent := 0, 0.0
	for _, c := range cases {
		if !only.MatchString(c.Name) {
			continue
		}
		state := c.State
		if file := filepath.Join(root, "testdata", "graphs", c.Name+".tvg.json"); o.plain && strings.HasPrefix(c.Name, "gallery/") {
			state = func() (*enrich.State, error) { return engine.LoadGraph(file, engine.GraphOptions{}) }
		}
		st, err := state()
		if err != nil {
			return fmt.Errorf("%s: %w", c.Name, err)
		}
		start := time.Now()
		r, err := engine.Render(ctx, st, engine.RenderOptions{
			Formats: []string{"svg"}, Layout: o.layout,
			Footer: engine.Footer{Generator: "Machine generated using gocasso", Timestamp: "2023-11-14 22:13:20 UTC", Source: filepath.Base(c.Name)},
		})
		if err != nil {
			fmt.Fprintf(w, "%-46s FAILED: %v\n", c.Name, err)
			continue
		}
		ms := float64(time.Since(start).Microseconds()) / 1000
		m := measure.Of(r.Scene, r.Geometry)
		row(w, c.Name, m, ms)
		total, n, spent = total.Add(m), n+1, spent+ms
		file := filepath.Join(o.out, strings.ReplaceAll(c.Name, "/", "-"))
		if err := os.WriteFile(file+".svg", r.Files["svg"], 0o600); err != nil {
			return err
		}
		if o.png {
			k := []string{"-w", fmt.Sprint(o.size)}
			if r.Geometry.H > r.Geometry.W {
				k[0] = "-h"
			}
			if err := command(ctx, "rsvg-convert", append(k, "-o", file+".png", file+".svg")...); err != nil {
				return err
			}
			files = append(files, file+".png")
		}
	}
	if n == 0 {
		return fmt.Errorf("no case matches %q", o.only)
	}
	total.Density /= float64(n)
	row(w, fmt.Sprintf("total of %d (density: mean)", n), total, spent)
	if o.sheets {
		return sheets(ctx, o, files)
	}
	return nil
}

func command(ctx context.Context, name string, args ...string) error {
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput() //nolint:gosec // a development tool that runs image converters
	if err != nil {
		return fmt.Errorf("%s: %w: %s", name, err, out)
	}
	return nil
}

// sheets puts the pictures on one page, and each beside the reference's.
func sheets(ctx context.Context, o options, files []string) error {
	if len(files) == 0 {
		return fmt.Errorf("-sheets needs -png")
	}
	if o.reference != "" {
		for _, f := range files {
			other := filepath.Join(o.reference, filepath.Base(f))
			if _, err := os.Stat(other); err != nil {
				continue
			}
			cell := fmt.Sprintf("%dx%d", o.size, o.size)
			if err := command(ctx, "magick", other, f, "-background", "white", "-alpha", "remove", "-resize", cell,
				"-gravity", "center", "-extent", cell, "-bordercolor", "#888888", "-border", "2", "+append", strings.TrimSuffix(f, ".png")+".sheet.png"); err != nil {
				return err
			}
		}
	}
	root, err := enginetest.Root()
	if err != nil {
		return err
	}
	// montage wants a font even without labels.
	font := filepath.Join(root, "assets", "fonts", "LiberationSans-Regular.ttf")
	args := append([]string{}, files...)
	args = append(args, "-background", "white", "-alpha", "remove", "-resize", "400x400", "-gravity", "center", "-extent", "410x410", "miff:-")
	resize := exec.CommandContext(ctx, "magick", args...)                                                                                                                                //nolint:gosec // as above
	montage := exec.CommandContext(ctx, "magick", "montage", "-font", font, "-tile", "8x", "-geometry", "+2+2", "-background", "#888888", "miff:-", filepath.Join(o.out, "contact.png")) //nolint:gosec // as above
	pipe, err := resize.StdoutPipe()
	if err != nil {
		return err
	}
	montage.Stdin = pipe
	if err := resize.Start(); err != nil {
		return err
	}
	if err := montage.Run(); err != nil {
		return fmt.Errorf("magick montage: %w", err)
	}
	return resize.Wait()
}
