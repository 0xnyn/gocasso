package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/icons"
	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/layout/adjust"
	"github.com/0xnyn/gocasso/internal/render"
	"github.com/0xnyn/gocasso/internal/render/drawio"
	"github.com/0xnyn/gocasso/internal/render/raster"
	"github.com/0xnyn/gocasso/internal/render/svg"
	"github.com/0xnyn/gocasso/internal/scene"
	"github.com/0xnyn/gocasso/internal/scene/build"
	"github.com/0xnyn/gocasso/internal/scene/detail"
	"github.com/0xnyn/gocasso/internal/scene/label"
	"github.com/0xnyn/gocasso/internal/scene/mark"
)

// The limits of a font or icon size, in points.
const (
	MinSize = 6
	MaxSize = 400
)

// Names says which names of resources a diagram shows.
type Names int

// The kinds of name.
const (
	// PrettyNames are written for people: "Lambda Function Orders".
	PrettyNames Names = iota
	// AddressNames are Terraform addresses (--use-tf-names).
	AddressNames
	// ResourceNames are the service and the name in the code
	// (--use-resource-names).
	ResourceNames
)

// Formats returns the names of the output formats.
func Formats() []string {
	return []string{"svg", "png", "jpg", "jpeg", "gif", "bmp", "tif", "tiff", "pdf", "drawio", "html"}
}

// renderer returns what writes a format. This is where a new one is added.
func renderer(format string, opt RenderOptions) (render.Renderer, error) {
	switch format {
	case "svg":
		return svg.Renderer{Generator: opt.Footer.Generator}, nil
	case "png", "jpg", "jpeg", "gif", "bmp", "tif", "tiff":
		return raster.Renderer{Format: format, Scale: opt.Scale, Warn: opt.Warn}, nil
	case "pdf":
		return raster.PDF{Generator: opt.Footer.Generator, Warn: opt.Warn}, nil
	case "drawio":
		return drawio.Renderer{}, nil
	case "html":
		return pageRenderer(opt), nil
	}
	return nil, fmt.Errorf("unknown format %q; there are %s", format, strings.Join(Formats(), ", "))
}

// CheckChoices returns an error for an unknown format or layout engine, before
// any work is done.
func CheckChoices(formats []string, layoutName string) error {
	if len(formats) == 0 {
		return errors.New("no output format was given")
	}
	for _, f := range formats {
		if _, err := renderer(f, RenderOptions{}); err != nil {
			return err
		}
	}
	_, err := layoutEngine(layoutName)
	return err
}

// Timestamp is the time for the footer: that of SOURCE_DATE_EPOCH if it is set
// (https://reproducible-builds.org/specs/source-date-epoch/), else now.
func Timestamp(sourceDateEpoch string, now time.Time) (string, error) {
	const form = "2006-01-02 15:04:05"
	epoch := strings.TrimSpace(sourceDateEpoch)
	if epoch == "" {
		return now.Format(form + " MST"), nil
	}
	seconds, err := strconv.ParseInt(epoch, 10, 64)
	if t := time.Unix(seconds, 0).UTC(); err == nil && t.Year() >= 1 && t.Year() <= 9999 {
		return t.Format(form) + " UTC", nil
	}
	return "", fmt.Errorf("SOURCE_DATE_EPOCH must be a whole number of seconds since 1970-01-01 UTC, not %q", sourceDateEpoch)
}

// Footer says where a diagram comes from. The zero value draws none.
type Footer = build.Footer

// RenderOptions are the choices for a drawing.
type RenderOptions struct {
	// Formats are the files to make; none makes only the scene and geometry.
	Formats []string
	// Layout is one of [Layouts], or "" for the default.
	Layout string
	// Title wins over the title in the annotations.
	Title string
	// FontSize and IconSize are in points, or 0.
	FontSize, IconSize int
	// Scale is the size of pictures made of pixels, relative to that at which
	// SVG is first shown; 0 means [raster.DefaultScale].
	Scale  float64
	Names  Names
	Footer Footer
	// FixedTime says that the time in the footer was chosen, and is not the present
	// one. An update that changes nothing in a draw.io file leaves the time in that
	// file; the other formats then show it too, unless this is set.
	FixedTime bool
	// Reference draws by TerraVision's rules, mistakes included, and with its
	// labels; see [ReferenceDrawing].
	Reference bool
	// Icons finds pictures; nil means the embedded ones.
	Icons *icons.Set
	// Warn receives messages for the user; nil discards them.
	Warn func(message string)
	// Page has more for the html format; nil is the diagram with the attributes
	// of its resources, without secrets.
	Page *Page
	// Marks says which facts of Page the formats other than html show, as signs
	// on the resources: one of [MarkChoices], or "" for the first there is. The
	// html format has a switch for them.
	Marks string
	// Units is Report.Units of a stack: the boxes and lines of units that the
	// graph has no place for, and entries of the legend. nil draws none.
	Units *Units
	// DrawIO says how to write the drawio format; nil makes a new file.
	DrawIO *DrawIOOptions
	// Timeout limits the drawing; 0 is no limit but that of the context. When four
	// fifths of the time are over, the layout ends with the best it has, and Warn
	// gets a message. See [Options].Timeout.
	Timeout time.Duration

	state *enrich.State // set by Render, for the html format
}

// Result is a drawing.
type Result struct {
	// Files holds the content of each format asked for.
	Files map[string][]byte
	// Scene and Geometry are what the files were made from.
	Scene    *scene.Scene
	Geometry *layout.Geometry
	// DrawIO says what an update of a draw.io file did; nil without one.
	DrawIO *DrawIOReport
}

// once passes each message on the first time only: several formats have the same
// to say, such as that a font lacks a letter.
func once(warn func(string)) func(string) {
	if warn == nil {
		return nil
	}
	seen := map[string]bool{}
	return func(message string) {
		if !seen[message] {
			seen[message] = true
			warn(message)
		}
	}
}

// DefaultDetail is the level of detail that shows everything.
const DefaultDetail = string(detail.Full)

// DetailLevels returns the names of the levels of detail, the most detailed
// first. "standard" is --simplified.
func DetailLevels() []string {
	var names []string
	for _, l := range detail.Levels() {
		names = append(names, string(l))
	}
	return names
}

// CheckDetail returns an error for an unknown level of detail, before any work
// is done; "" is [DefaultDetail].
func CheckDetail(level string) error {
	_, err := detail.Parse(level)
	return err
}

// View returns a finished state with as much as a level of detail shows, for
// [NewPage] and [Render]. The state given is not changed.
func View(st *enrich.State, level string) (*enrich.State, error) {
	l, err := detail.Parse(level)
	if err != nil {
		return nil, err
	}
	env, err := environment(st)
	if err != nil {
		return nil, err
	}
	return detail.View(st, env, l)
}

// Render draws a finished state. The scene is laid out once, whatever the
// number of formats. The state is not changed.
func Render(ctx context.Context, st *enrich.State, opt RenderOptions) (Result, error) {
	engine, err := layoutEngine(opt.Layout)
	if err != nil {
		return Result{}, err
	}
	opt.state = st
	marks, err := opt.Page.sceneMarks(opt.Marks)
	if err != nil {
		return Result{}, err
	}
	opt.Warn = once(opt.Warn)
	var renderers []render.Renderer
	formats := slices.Clone(opt.Formats)
	slices.Sort(formats)
	formats = slices.Compact(formats)
	for _, f := range formats {
		r, err := renderer(f, opt)
		if err != nil {
			return Result{}, err
		}
		renderers = append(renderers, r)
	}
	sceneWith := func(footer Footer) (*scene.Scene, error) { return newScene(st, opt, footer, marks) }
	s, err := sceneWith(opt.Footer)
	if err != nil {
		return Result{}, err
	}
	whole := ctx
	ctx, cancel := withTimeout(ctx, opt.Timeout)
	defer cancel()
	brief, end := layout.Budget(ctx)
	defer end()
	g, err := arrange(brief, engine, s)
	if err != nil {
		return Result{}, err
	}
	if g.Hurried && opt.Warn != nil {
		opt.Warn("Layout simplified to meet the time limit: some lines may run through boxes. A longer --timeout or --simplified gives a better picture")
	}
	out := Result{Files: map[string][]byte{}, Scene: s, Geometry: g}
	draw := func(i int) ([]byte, error) {
		var b bytes.Buffer
		if err := renderers[i].Render(ctx, &b, out.Scene, out.Geometry); err != nil {
			if errors.Is(err, context.DeadlineExceeded) && whole.Err() == nil {
				return nil, fmt.Errorf("stopped: the %s file was not finished after %v: %w", formats[i], opt.Timeout, err)
			}
			return nil, fmt.Errorf("%s: %w", formats[i], err)
		}
		return b.Bytes(), nil
	}
	if i := slices.Index(formats, "drawio"); i >= 0 {
		update := func() error {
			export, err := draw(i)
			if err != nil {
				return err
			}
			if out.Files["drawio"], out.DrawIO, err = opt.DrawIO.finish(export, opt.DrawIO.origin(opt)); err != nil {
				return fmt.Errorf("drawio: %w", err)
			}
			return nil
		}
		// Another time in the footer alone is no reason to change a file. So it is
		// first drawn with the time that it has.
		last, err := opt.DrawIO.lastTime()
		if err != nil {
			return Result{}, fmt.Errorf("drawio: %w", err)
		}
		same := false
		if last != "" && opt.Footer.Timestamp != "" && last != opt.Footer.Timestamp {
			footer := opt.Footer
			footer.Timestamp = last
			if out.Scene, err = sceneWith(footer); err != nil {
				return Result{}, err
			}
			if out.Scene.Footer.W != s.Footer.W || out.Scene.Footer.H != s.Footer.H {
				if out.Geometry, err = arrange(brief, engine, out.Scene); err != nil {
					return Result{}, err
				}
			}
			if err := update(); err != nil {
				return Result{}, err
			}
			if same = !out.DrawIO.Changed; !same || opt.FixedTime {
				out.Scene, out.Geometry = s, g
			}
		}
		if !same {
			if err := update(); err != nil {
				return Result{}, err
			}
		}
	}
	for i, format := range formats {
		if format == "drawio" {
			continue
		}
		if out.Files[format], err = draw(i); err != nil {
			return Result{}, err
		}
	}
	return out, nil
}

// newScene makes the scene of a finished state, with marks.
func newScene(st *enrich.State, opt RenderOptions, footer Footer, marks map[string]scene.Mark) (*scene.Scene, error) {
	modes := map[Names]label.Mode{PrettyNames: label.PrettyNames, AddressNames: label.AddressNames, ResourceNames: label.ResourceNames}
	s, err := build.Build(st, build.Options{
		Title: opt.Title, FontSize: opt.FontSize, IconSize: opt.IconSize, Names: modes[opt.Names],
		Footer: footer, Icons: opt.Icons, Warn: opt.Warn, Reference: opt.Reference, Units: opt.Units,
	})
	if err != nil {
		return nil, fmt.Errorf("draw: %w", err)
	}
	if len(marks) > 0 {
		// Those of nodes that are not drawn have been reported by NewPage.
		if s, _, err = mark.Apply(s, marks); err != nil {
			return nil, fmt.Errorf("draw marks: %w", err)
		}
	}
	return s, nil
}

func arrange(ctx context.Context, engine layout.Engine, s *scene.Scene) (*layout.Geometry, error) {
	g, err := engine.Layout(ctx, s)
	if err != nil {
		return nil, fmt.Errorf("lay out: %w", err)
	}
	if g, err = adjust.Finish(ctx, s, g); err != nil {
		return nil, fmt.Errorf("lay out: %w", err)
	}
	return g, nil
}
