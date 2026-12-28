package mark_test

import (
	"bytes"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/engine/enginetest"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/layout/adjust"
	"github.com/0xnyn/gocasso/internal/layout/layered"
	"github.com/0xnyn/gocasso/internal/overlay"
	"github.com/0xnyn/gocasso/internal/overlay/overlaytest"
	"github.com/0xnyn/gocasso/internal/render"
	"github.com/0xnyn/gocasso/internal/render/drawio"
	"github.com/0xnyn/gocasso/internal/render/html"
	"github.com/0xnyn/gocasso/internal/render/raster"
	"github.com/0xnyn/gocasso/internal/render/svg"
	"github.com/0xnyn/gocasso/internal/scene"
	"github.com/0xnyn/gocasso/internal/scene/mark"
)

const fixtures = "../../../testdata/overlay/"

func read(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(fixtures + name) //nolint:gosec // a fixture
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// view is an overlay on a finished state, as engine has to prepare it.
type view struct {
	st       *enrich.State
	overlays []overlay.Overlay
	id       string
	signs    html.Signs
}

func plan(t *testing.T, golden, file string) view {
	t.Helper()
	st, err := overlaytest.Finished(t.Context(), golden, fixtures+"plans/"+file)
	if err != nil {
		t.Fatal(err)
	}
	d := overlay.ReadPlan(st, overlay.NewRedactor(st, false))
	p := d.Place(overlay.NewPlanIndex(st, nil))
	v := view{st: st, overlays: []overlay.Overlay{d.Overlay}, id: d.Overlay.ID, signs: html.Signs{Marks: p.Marks()}}
	for _, c := range p.NotDrawn {
		v.signs.NotDrawn = append(v.signs.NotDrawn, html.NotDrawn{Address: c.Address, Note: c.Action.String()})
	}
	return v
}

func drift(t *testing.T) view {
	t.Helper()
	v := plan(t, "aws/s3-notification-lambda", "mixed.json")
	r := overlay.NewRedactor(v.st, false)
	state, err := overlay.ReadState("state", read(t, "plans/mixed-state.json"), r)
	if err != nil {
		t.Fatal(err)
	}
	d, err := overlay.ReadDrift(v.st, state, r)
	if err != nil {
		t.Fatal(err)
	}
	placed := overlay.NewPlanIndex(v.st, nil).Place(d.Overlay)
	return view{st: v.st, overlays: []overlay.Overlay{d.Overlay}, id: d.Overlay.ID, signs: html.Signs{Marks: d.Marks(placed)}}
}

func costs(t *testing.T) view {
	t.Helper()
	v := plan(t, "aws/eks-basic", "count.json")
	c, err := overlay.ReadCosts("costs.json", read(t, "infracost-eks-basic.json"), overlay.NewRedactor(v.st, false))
	if err != nil {
		t.Fatal(err)
	}
	p := c.Place(overlay.NewPlanIndex(v.st, nil), v.st.Graph, overlay.BoxesOf(v.st))
	return view{st: v.st, overlays: []overlay.Overlay{c.Overlay}, id: c.Overlay.ID, signs: html.Signs{Marks: p.Marks()}}
}

// neutral is what a caller does to hand the marks of an overlay to a scene.
func neutral(marks map[string]overlay.Mark) map[string]scene.Mark {
	out := map[string]scene.Mark{}
	for node, m := range marks {
		out[node] = scene.Mark{Text: m.Text, Tone: string(m.Tone), Title: m.Title}
	}
	return out
}

func lay(t *testing.T, st *enrich.State) (*scene.Scene, *layout.Geometry) {
	t.Helper()
	r, err := engine.Render(t.Context(), st, engine.RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return r.Scene, r.Geometry
}

// textArea is where the letters of a text are.
func textArea(t scene.Text, x, y float64) scene.Rect {
	r := scene.Rect{X: t.X + x, Y: t.Y + y - 0.73*t.Size, W: t.W, H: 0.73*t.Size + 0.2*t.Size}
	switch t.Anchor {
	case scene.Center:
		r.X -= t.W / 2
	case scene.Right:
		r.X -= t.W
	case scene.Left:
	}
	return r
}

// check finds every mark that covers something it must not, and returns the
// number of marks.
func check(t *testing.T, s *scene.Scene, g *layout.Geometry) int {
	t.Helper()
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	type placed struct {
		id string
		at scene.Rect
	}
	var marks []placed
	for i := range s.Boxes {
		b, r := &s.Boxes[i], g.Boxes[i]
		at := b.MarkArea(r)
		if at.Empty() {
			continue
		}
		marks = append(marks, placed{b.ID, at})
		if !r.Contains(at, 0.02) {
			t.Errorf("%s: the mark at %v is not in its box %v", b.ID, at, r)
		}
		if at.Overlaps(g.Titles[i], 0.02) || at.Overlaps(g.Badges[i], 0.02) {
			t.Errorf("%s: the mark at %v covers the caption at %v or the badge at %v", b.ID, at, g.Titles[i], g.Badges[i])
		}
		for _, c := range b.Children {
			if at.Overlaps(g.Boxes[c], 0.02) {
				t.Errorf("%s: the mark at %v covers %s at %v", b.ID, at, s.Boxes[c].ID, g.Boxes[c])
			}
		}
		pictures := 0
		for _, it := range b.Items { // the label, flow steps and a badge
			var o scene.Rect
			switch it := it.(type) {
			case scene.Text:
				o = textArea(it, r.X, r.Y)
			case scene.Disc:
				o = scene.Rect{X: r.X + it.Center.X - it.R, Y: r.Y + it.Center.Y - it.R, W: 2 * it.R, H: 2 * it.R}
			case scene.Picture:
				if pictures++; pictures > 1 {
					o = it.R.Moved(r.X, r.Y)
				}
			case scene.Panel:
			}
			if at.Overlaps(o, 0.02) {
				t.Errorf("%s: the mark at %v covers %T %v", b.ID, at, it, o)
			}
		}
	}
	for i := range s.Edges {
		if at := s.Edges[i].MarkArea(g.Routes[i].Label); !at.Empty() {
			marks = append(marks, placed{s.Edges[i].ID, at})
		}
	}
	for i, a := range marks {
		for _, b := range marks[:i] {
			if a.at.Overlaps(b.at, 0.02) {
				t.Errorf("the marks of %s and %s overlap", a.id, b.id)
			}
		}
	}
	return len(marks)
}

func output(t *testing.T, r render.Renderer, s *scene.Scene, g *layout.Geometry) string {
	t.Helper()
	var b bytes.Buffer
	if err := r.Render(t.Context(), &b, s, g); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// meaningOf is what the legend says about the first mark of a scene.
func meaningOf(s *scene.Scene) string {
	for _, b := range s.Boxes {
		if !b.Mark.Block.Empty() {
			_, meaning := mark.Meaning(b.Mark)
			return meaning
		}
	}
	return ""
}

// explained lays out a scene with marks and checks the place of their legend. The
// boxes are where they are without marks.
func explained(t *testing.T, s *scene.Scene, plain *layout.Geometry) *layout.Geometry {
	t.Helper()
	g, err := layered.Engine{}.Layout(t.Context(), s)
	if err == nil {
		g, err = adjust.Finish(t.Context(), s, g)
	}
	if err != nil {
		t.Fatal(err)
	}
	dx, dy := g.Boxes[0].X-plain.Boxes[0].X, g.Boxes[0].Y-plain.Boxes[0].Y
	for i, b := range g.Boxes {
		if !b.Moved(-dx, -dy).Contains(plain.Boxes[i], 0.02) {
			t.Fatalf("the marks have moved box %d from %v to %v", i, plain.Boxes[i], b)
		}
	}
	at := g.MarkLegend
	if at.Empty() || !(scene.Rect{W: g.W, H: g.H}).Contains(at, 0.02) {
		t.Fatalf("the legend is at %v on a page of %g by %g", at, g.W, g.H)
	}
	for _, o := range append([]scene.Rect{g.Title, g.Footer, g.Legend}, g.Boxes...) {
		if at.Overlaps(o, 0) {
			t.Errorf("the legend at %v covers %v", at, o)
		}
	}
	for i, r := range g.Routes {
		for k := 1; k < len(r.Points); k++ {
			if at.Hits(r.Points[k-1], r.Points[k]) {
				t.Errorf("line %d runs through the legend", i)
			}
		}
	}
	for _, it := range s.MarkLegend.Items {
		if x, ok := it.(scene.Text); ok && !(scene.Rect{W: at.W, H: at.H}).Contains(textArea(x, 0, 0), 0.02) {
			t.Errorf("%q is outside the frame of the legend", x.S)
		}
	}
	return g
}

// TestOverlays draws the marks of each overlay fixture in every format.
func TestOverlays(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		view func(*testing.T) view
		want map[string]string // node and text; "" is none
	}{
		"changes": {
			func(t *testing.T) view { return plan(t, "aws/s3-notification-lambda", "mixed.json") },
			map[string]string{"aws_lambda_function.image_processor": "~", "aws_s3_bucket.uploads": "±", "aws_iam_role.lambda_role": ""},
		},
		"a count": {
			func(t *testing.T) view { return plan(t, "aws/eks-basic", "count.json") },
			map[string]string{"aws_subnet.private[1]~2": "-", "aws_nat_gateway.main": "~", "aws_vpc.main": ""},
		},
		"a merged node": {
			func(t *testing.T) view { return plan(t, "aws/waf-alb", "merged.json") },
			map[string]string{"aws_alb.elb~1": "~", "aws_alb.elb~2": "~"},
		},
		"google cloud": {
			func(t *testing.T) view { return plan(t, "gcp/gcp-us10-lb-http", "foreach.json") }, nil,
		},
		"drift": {drift, map[string]string{"aws_lambda_function.image_processor": "≠"}},
		"costs": {costs, map[string]string{"aws_vpc.main": "$107+", "aws_nat_gateway.main": "$42", "aws_eks_node_group.main": "$65+"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			v := tt.view(t)
			plain, g := lay(t, v.st)
			s, _, err := mark.Apply(plain, neutral(v.signs.Marks))
			if err != nil {
				t.Fatal(err)
			}
			n := check(t, s, g)
			if n == 0 {
				t.Fatal("no mark is drawn")
			}
			got := map[string]string{}
			for i, b := range s.Boxes {
				got[b.Name] = b.Mark.Text
				if plain.Boxes[i].Mark.Text != "" {
					t.Fatal("the scene given was changed")
				}
			}
			for node, text := range tt.want {
				if have, ok := got[node]; !ok || have != text {
					t.Errorf("%s has %q, want %q (%v)", node, have, text, got)
				}
			}

			g = explained(t, s, g)
			picture := output(t, svg.Renderer{}, s, g)
			for _, x := range []string{`<g id="mark-legend"`, meaningOf(s)} {
				if !strings.Contains(picture, x) {
					t.Errorf("SVG has no %s", x)
				}
			}
			if k := strings.Count(picture, `-mark" class="mark"><title>`); k != n {
				t.Errorf("SVG has %d marks, want %d", k, n)
			}
			file := output(t, drawio.Renderer{}, s, g)
			if k := len(regexp.MustCompile(`<UserObject label="[^"]+" tooltip="[^"]+" id="[^"]+/mark">`).FindAllString(file, -1)); k != n {
				t.Errorf("draw.io has %d marks, want %d", k, n)
			}
			if !strings.Contains(file, `id="mark-legend"`) || !strings.Contains(file, meaningOf(s)) {
				t.Error("draw.io has no legend for the marks")
			}
			page := output(t, html.Renderer{State: v.st, Overlays: v.overlays, Signs: map[string]html.Signs{v.id: v.signs}}, s, g)
			if strings.Contains(page, `id="mark-legend"`) {
				t.Error("the page has the legend twice")
			}
			if strings.Contains(page, `class="mark"`) || strings.Count(page, `"fill":"#`) <= n {
				t.Error("the page must have the marks in its data, not in the picture")
			}
			for _, x := range v.signs.NotDrawn {
				if !strings.Contains(page, fmt.Sprintf(`{"address":"%s","note":"%s"}`, x.Address, x.Note)) {
					t.Errorf("the page does not list %v", x)
				}
			}
			warn := func(m string) { t.Error(m) }
			if output(t, raster.Renderer{Format: "png", Scale: 0.3, Warn: warn}, s, g) == output(t, raster.Renderer{Format: "png", Scale: 0.3}, plain, g) {
				t.Error("the PNG file has no marks")
			}
			if output(t, raster.PDF{Warn: warn}, s, g) == output(t, raster.PDF{}, plain, g) {
				t.Error("the PDF file has no marks")
			}
		})
	}
}

// TestEveryBox puts a mark on every box of diagrams with flow steps, security
// groups and peerings, of each cloud: short ones and long ones.
func TestEveryBox(t *testing.T) {
	t.Parallel()
	cases, err := enginetest.Cases(false)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"gallery/azure-hub-spoke", "gallery/azure-vm-scale-set-web", "gallery/aws-payments-processing",
		"gallery/gcp-three-tier", "golden/aws/wordpress", "golden/azure/azure-vm-vmss", "golden/gcp/gcp-us8-vpc",
	} {
		i := slices.IndexFunc(cases, func(c enginetest.Case) bool { return c.Name == name })
		if i < 0 {
			t.Fatalf("there is no case %s", name)
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st, err := cases[i].State()
			if err != nil {
				t.Fatal(err)
			}
			plain, g := lay(t, st)
			for _, text := range []string{"+", "$412", "$1,234,567+"} {
				by := map[string]scene.Mark{"not.there": {Text: "+"}}
				want := 0
				for _, b := range plain.Boxes {
					if b.Name != "" {
						by[b.Name] = scene.Mark{Text: text, Tone: "cost", Title: "a <title> & more"}
						want++
					}
				}
				for _, e := range plain.Edges {
					if e.Kind == scene.GroupLink {
						by[e.Name] = scene.Mark{Text: text}
						want++
					}
				}
				s, notDrawn, err := mark.Apply(plain, by)
				if err != nil {
					t.Fatal(err)
				}
				if !slices.Equal(notDrawn, []string{"not.there"}) {
					t.Errorf("not drawn: %q", notDrawn)
				}
				if n := check(t, s, g); n != want {
					t.Errorf("%d marks, want %d", n, want)
				}
				// The boxes do not move for them.
				e, err := layered.Engine{}.Layout(t.Context(), s)
				if err != nil {
					t.Fatal(err)
				}
				if e, err = adjust.Finish(t.Context(), s, e); err != nil {
					t.Fatal(err)
				}
				if !slices.Equal(e.Boxes, g.Boxes) {
					t.Error("the marks have moved boxes")
				}
			}
		})
	}
}

// TestDrawioUpdate brings a file with marks up to date: new signs replace the
// old ones, and what was moved by hand stays with its mark on it.
func TestDrawioUpdate(t *testing.T) {
	t.Parallel()
	v := plan(t, "aws/s3-notification-lambda", "mixed.json")
	plain, g := lay(t, v.st)
	const node = "aws_lambda_function.image_processor"
	export := func(m scene.Mark) []byte {
		s, _, err := mark.Apply(plain, map[string]scene.Mark{node: m, "aws_s3_bucket.uploads": {Text: "+", Tone: "create", Title: "create"}})
		if err != nil {
			t.Fatal(err)
		}
		return []byte(output(t, drawio.Renderer{}, s, g))
	}
	first, err := drawio.Stamp(export(scene.Mark{Text: "~", Tone: "update", Title: "update"}), drawio.Origin{})
	if err != nil {
		t.Fatal(err)
	}
	cell := regexp.MustCompile(`(id="resource:` + regexp.QuoteMeta(node) + `"[^\n]*\n\s*<mxGeometry x=")[^"]+`)
	if !cell.Match(first) {
		t.Fatal("the node is not in the file")
	}
	edited := cell.ReplaceAll(first, []byte("${1}777"))
	merged, report, err := drawio.Merge(edited, export(scene.Mark{Text: "-", Tone: "delete", Title: "delete"}), drawio.MergeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(merged, []byte(`<UserObject label="-" tooltip="delete" id="resource:`+node+`/mark">`)) || bytes.Contains(merged, []byte(`tooltip="update"`)) {
		t.Errorf("the mark is not up to date: %+v", report)
	}
	if !regexp.MustCompile(`id="resource:` + regexp.QuoteMeta(node) + `"[^\n]*\n\s*<mxGeometry x="777"`).Match(merged) {
		t.Error("the node has moved back")
	}
	if !bytes.Contains(merged, []byte(`parent="resource:`+node+`"`)) {
		t.Error("the mark is not a part of the node")
	}
}
