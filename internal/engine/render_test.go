package engine_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"image"
	imagedraw "image/draw"
	"image/png"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/engine/enginetest"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/layout/measure"
	"github.com/0xnyn/gocasso/internal/scene"
)

var update = flag.Bool("update", false, //nolint:gochecknoglobals // a flag of the test binary
	"rewrite the geometry files under testdata/render; review the change like one of behaviour")

func options(layoutName string) engine.RenderOptions {
	return engine.RenderOptions{
		Formats: []string{"svg"}, Layout: layoutName,
		Footer: engine.Footer{Generator: "gocasso test", Timestamp: "2023-11-14 22:13:20 UTC", Source: "test"},
	}
}

func draw(t *testing.T, c enginetest.Case, opt engine.RenderOptions) engine.Result {
	t.Helper()
	st, err := c.State()
	if err != nil {
		t.Fatal(err)
	}
	r, err := engine.Render(t.Context(), st, opt)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// builtIn returns the layout engines in this program, without dot, which may not be
// installed.
func builtIn() []string {
	return slices.DeleteFunc(engine.Layouts(), func(name string) bool { return name == "dot" })
}

func cases(t *testing.T, simplified bool) []enginetest.Case {
	t.Helper()
	list, err := enginetest.Cases(simplified)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// checkStructure reports what must not be in any picture.
func checkStructure(t *testing.T, layoutName string, m measure.Report) {
	t.Helper()
	for _, x := range []struct {
		what  string
		count int
	}{
		{"boxes outside their container", m.Escapes},
		{"overlapping siblings", m.Overlaps},
		{"captions wider than their box", m.TitleOver},
		{"edges without route", m.Unrouted},
		{"edges that end away from their box", m.Detached},
		{"slanted segments", m.Diagonal},
		{"edges through a node", m.ThroughNode},
		{"edges through a container", m.ThroughBox},
		{"overlapping labels", m.LabelOnLabel},
		{"arrowheads without room after a bend", m.Squashed},
		{"edges across a caption", m.ThroughTitle},
		{"edges along the border of a container", m.Bordered},
	} {
		if x.count > 0 {
			t.Errorf("%d %s", x.count, x.what)
		}
	}
	if layoutName != "graphviz" && (m.LabelOnNode > 0 || m.Stacked > 0) {
		t.Errorf("%d labels on a node or caption, %d zones below another", m.LabelOnNode, m.Stacked)
	}
	if layoutName == engine.DefaultLayout && (m.LabelOnLine > 0 || m.LabelOnHead > 0 || m.SignOnLine > 0) {
		t.Errorf("%d labels on the line of another edge, %d on an arrowhead, %d lines through a flow step or badge", m.LabelOnLine, m.LabelOnHead, m.SignOnLine)
	}
	if layoutName == engine.DefaultLayout && (m.Touching > 0 || m.SharedBend > 0 || m.Overlaid > 0) {
		t.Errorf("%d bends on another edge, %d shared by two edges, %d pairs of edges on top of each other", m.Touching, m.SharedBend, m.Overlaid)
	}
}

// TestInvariants checks what must hold for every diagram, whatever its layout:
// all golden cases and graph files; for all but Graphviz each also simplified.
func TestInvariants(t *testing.T) {
	t.Parallel()
	for _, layoutName := range builtIn() {
		t.Run(layoutName, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			var total measure.Report
			n := 0
			t.Cleanup(func() { t.Logf("%s: %d diagrams: %+v", layoutName, n, total) })
			list := cases(t, layoutName != "graphviz")
			if layoutName == engine.DefaultLayout {
				list = append(list, labelOverlap(t))
			}
			for _, c := range list {
				t.Run(c.Name, func(t *testing.T) {
					t.Parallel()
					r := draw(t, c, options(layoutName))
					m := measure.Of(r.Scene, r.Geometry)
					mu.Lock()
					total, n = total.Add(m), n+1
					mu.Unlock()
					checkStructure(t, layoutName, m)
					checkPage(t, r)
					checkSVG(t, r)
				})
			}
		})
	}
}

// labelOverlap is a diagram in which a label once lay on the arrowhead beside it.
func labelOverlap(t *testing.T) enginetest.Case {
	t.Helper()
	root, err := enginetest.Root()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "testdata", "render", "label-overlap", "orders")
	return enginetest.Case{Name: "label-overlap/orders", State: func() (*enrich.State, error) {
		return engine.LoadGraph(file+".tvg.json", engine.GraphOptions{Annotations: file + ".annotations.yml"})
	}}
}

// checkPage checks that everything is on the page, and that the furniture is
// clear of the diagram.
func checkPage(t *testing.T, r engine.Result) {
	t.Helper()
	g := r.Geometry
	page := scene.Rect{W: g.W, H: g.H}
	top, bottom := math.Inf(1), math.Inf(-1)
	for i, b := range g.Boxes {
		if !page.Contains(b, 0.02) {
			t.Errorf("box %d is off the page: %v", i, b)
		}
		top, bottom = min(top, b.Y), max(bottom, b.Bottom())
	}
	for i, route := range g.Routes {
		if route.Label.Empty() != r.Scene.Edges[i].Label.Empty() {
			t.Errorf("edge %d: label at %v", i, route.Label)
		}
		length := 0.0
		for k, p := range route.Points {
			if !page.Contains(scene.Rect{X: p.X, Y: p.Y}, 0.02) {
				t.Errorf("edge %d leaves the page at %v", i, p)
			}
			if k > 0 {
				length += math.Hypot(p.X-route.Points[k-1].X, p.Y-route.Points[k-1].Y)
			}
		}
		if length < 1 {
			t.Errorf("edge %d has length %g", i, length)
		}
	}
	if g.Title.Empty() || g.Title.Bottom() > top {
		t.Errorf("the title at %v is not above the diagram, which starts at %g", g.Title, top)
	}
	for _, f := range []scene.Rect{g.Footer, g.Legend, g.MarkLegend} {
		if !f.Empty() && (f.Y < bottom || !page.Contains(f, 0.02)) {
			t.Errorf("the footer or legend at %v is not below the diagram, which ends at %g", f, bottom)
		}
	}
	if g.Footer.Overlaps(g.Legend, 0) || g.MarkLegend.Overlaps(g.Legend, 0) || g.MarkLegend.Overlaps(g.Footer, 0) {
		t.Error("footer and legends overlap")
	}
}

// digest replaces the pictures in a file by their hashes, which makes checking
// a megabyte of base64 many times faster.
func digest(data []byte) []byte {
	const mark = "base64,"
	var out []byte
	for {
		i := bytes.Index(data, []byte(mark))
		if i < 0 {
			return append(out, data...)
		}
		i += len(mark)
		out = append(out, data[:i]...)
		n := bytes.IndexByte(data[i:], '"')
		if n < 0 {
			return out // cut short: not well-formed
		}
		out = fmt.Appendf(out, "%x", sha256.Sum256(data[i:i+n]))
		data = data[i+n:]
	}
}

var reference = regexp.MustCompile(`(?:href|src)="([^"]{0,40})|url\(([^)]{0,40})`)

// checkSVG checks that the file is well-formed XML that stands alone, and that
// each icon is in it once.
func checkSVG(t *testing.T, r engine.Result) {
	t.Helper()
	data := digest(r.Files["svg"])
	ids, groups, images := map[string]bool{}, map[string]int{}, map[string]bool{}
	d := xml.NewDecoder(bytes.NewReader(data))
	for {
		token, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("not well-formed: %v", err)
		}
		el, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		for _, a := range el.Attr {
			switch {
			case a.Name.Local == "id":
				if ids[a.Value] {
					t.Errorf("the id %s is not unique", a.Value)
				}
				ids[a.Value] = true
			case a.Name.Local == "class":
				groups[a.Value]++
			case el.Name.Local == "image" && a.Name.Local == "href":
				if images[a.Value] {
					t.Error("an icon is embedded twice")
				}
				images[a.Value] = true
			}
		}
	}
	for _, m := range reference.FindAllSubmatch(data, -1) {
		if target := string(m[1]) + string(m[2]); !strings.HasPrefix(target, "#") && !strings.HasPrefix(target, "data:image/") {
			t.Errorf("the file refers to %q", target)
		}
	}
	nodes := 0
	for _, b := range r.Scene.Boxes {
		if !ids[b.ID] {
			t.Errorf("box %s is not in the file", b.ID)
		}
		if b.Kind == scene.Node {
			nodes++
		}
	}
	if groups["node"] != nodes || groups["edge"] < len(r.Scene.Edges) || groups["cluster"] < len(r.Scene.Boxes)-nodes {
		t.Errorf("groups %v do not match %d boxes and %d edges", groups, len(r.Scene.Boxes), len(r.Scene.Edges))
	}
	if root, err := enginetest.Root(); err != nil || bytes.Contains(data, []byte(root)) || bytes.Contains(data, []byte("resource_images")) {
		t.Errorf("the file has a path of this machine (%v)", err)
	}
}

// TestDeterministic draws everything twice at the same time: runs must not
// influence each other, and must give the same bytes.
func TestDeterministic(t *testing.T) {
	t.Parallel()
	for _, layoutName := range builtIn() {
		for i, c := range cases(t, false) {
			if layoutName == "graphviz" && i%5 != 0 {
				continue
			}
			t.Run(layoutName+"/"+c.Name, func(t *testing.T) {
				t.Parallel()
				st, err := c.State()
				if err != nil {
					t.Fatal(err)
				}
				before := graph.PyRepr(st.Dict())
				var files [2][]byte
				var wg sync.WaitGroup
				for i := range files {
					wg.Go(func() {
						r, err := engine.Render(t.Context(), st, options(layoutName))
						if err != nil {
							t.Error(err)
							return
						}
						files[i] = r.Files["svg"]
					})
				}
				wg.Wait()
				if !bytes.Equal(files[0], files[1]) {
					t.Error("two runs differ")
				}
				if graph.PyRepr(st.Dict()) != before {
					t.Error("drawing changed the state")
				}
			})
		}
	}
}

// TestShuffledInput changes the order of everything in a finished state whose
// order means nothing. The graph is sorted when enrichment finishes, so its
// order before that does not matter either. (In a graph file the order does
// mean something: it is the author's, and layout follows it, as upstream.)
func TestShuffledInput(t *testing.T) {
	t.Parallel()
	for _, c := range cases(t, false) {
		if !strings.HasPrefix(c.Name, "golden/") {
			continue
		}
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			want := draw(t, c, options(""))
			for seed := range uint64(3) {
				st, err := c.State()
				if err != nil {
					t.Fatal(err)
				}
				shuffle(st, rand.New(rand.NewPCG(seed, 1))) //nolint:gosec // a repeatable test
				enrich.Finish(st)
				got, err := engine.Render(t.Context(), st, options(""))
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(got.Files["svg"], want.Files["svg"]) {
					t.Fatalf("another picture with seed %d", seed)
				}
			}
		})
	}
}

func shuffle(st *enrich.State, r *rand.Rand) {
	mix := func(s []string) []string {
		r.Shuffle(len(s), func(i, j int) { s[i], s[j] = s[j], s[i] })
		return s
	}
	g := graph.NewGraph()
	for _, k := range mix(st.Graph.Keys()) {
		g.SetLinks(k, mix(st.Graph.Get(k).Slice())...)
	}
	st.Graph = g
	meta := &graph.Dict{}
	for _, k := range mix(st.Meta.Keys()) {
		meta.Set(k, st.Meta.Get(k))
	}
	st.Meta = meta
	pairs := st.BidirectionalEdges.Items()
	r.Shuffle(len(pairs), func(i, j int) { pairs[i], pairs[j] = pairs[j], pairs[i] })
	st.BidirectionalEdges = graph.NewSet(pairs...)
}

// geometryCases are the diagrams whose geometry is recorded: small and large
// ones of each cloud, and those that were hardest to lay out.
func geometryCases() []string {
	return []string{
		"golden/aws/bastion", "golden/aws/wordpress", "golden/aws/nested-modules", "golden/aws/eks-karpenter",
		"golden/azure/azure-aks", "golden/azure/azure-vm-vmss", "golden/gcp/gcp-three-tier-webapp", "golden/gcp/gcp-us8-vpc",
		"gallery/aws-payments-processing", "gallery/aws-multi-account-network", "gallery/aws-event-driven",
		"gallery/azure-hub-spoke", "gallery/azure-vm-scale-set-web", "gallery/azure-saas-multi-tenant",
		"gallery/gcp-payments-processing", "gallery/gcp-three-tier", "gallery/gcp-shared-vpc-landing-zone",
		"patterns/aws-waf-alb",
	}
}

type recorded struct {
	Boxes    []string         `json:"boxes"`
	Edges    []string         `json:"edges"`
	Geometry *layout.Geometry `json:"geometry"`
}

func TestGeometry(t *testing.T) {
	t.Parallel()
	root, err := enginetest.Root()
	if err != nil {
		t.Fatal(err)
	}
	all := cases(t, false)
	for _, layoutName := range builtIn() {
		folder := map[string]string{engine.DefaultLayout: "geometry", "elk": "geometry-elk"}[layoutName]
		if folder == "" {
			continue // nothing recorded
		}
		t.Run(layoutName, func(t *testing.T) {
			t.Parallel()
			geometry(t, all, layoutName, filepath.Join(root, "testdata", "render", folder))
		})
	}
}

func geometry(t *testing.T, all []enginetest.Case, layoutName, folder string) {
	t.Helper()
	for _, name := range geometryCases() {
		i := slices.IndexFunc(all, func(c enginetest.Case) bool { return c.Name == name })
		if i < 0 {
			t.Errorf("there is no case %s", name)
			continue
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := draw(t, all[i], options(layoutName))
			got := recorded{Geometry: r.Geometry}
			for _, b := range r.Scene.Boxes {
				got.Boxes = append(got.Boxes, b.ID+" "+b.Name)
			}
			for _, e := range r.Scene.Edges {
				got.Edges = append(got.Edges, fmt.Sprintf("%s %s -> %s", e.ID, r.Scene.Boxes[e.From].ID, r.Scene.Boxes[e.To].ID))
			}
			file := filepath.Join(folder, strings.ReplaceAll(name, "/", "-")+".json")
			if *update {
				data, err := json.Marshal(got)
				if err != nil {
					t.Fatal(err)
				}
				// One box or edge a line, so that a change can be read.
				data = regexp.MustCompile(`(\},|",|\[)([{"])`).ReplaceAll(data, []byte("$1\n$2"))
				if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o750), os.WriteFile(file, append(data, '\n'), 0o600)); err != nil {
					t.Fatal(err)
				}
				return
			}
			data, err := os.ReadFile(file) //nolint:gosec // a fixed path
			if err != nil {
				t.Fatal(err)
			}
			var want recorded
			if err := json.Unmarshal(data, &want); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got.Boxes, want.Boxes) || !slices.Equal(got.Edges, want.Edges) {
				t.Fatal("the boxes or edges are not those recorded; if that is right, run with -update and review the change")
			}
			if d := differs(got.Geometry, want.Geometry); d != "" {
				t.Errorf("%s; if that is right, run with -update and look at the picture", d)
			}
		})
	}
}

// TestSameOnEveryProcessor compares whole pictures with checksums, which must be
// the same on every system and processor. Of a PNG it is that of the pixels:
// compress/flate of Go estimates with arithmetic that differs between processors,
// so the bytes of PNG, TIFF and PDF files are not promised to be the same.
func TestSameOnEveryProcessor(t *testing.T) {
	t.Parallel()
	root, err := enginetest.Root()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "testdata", "render", "checksums.json")
	all := cases(t, false)
	got := map[string]map[string]string{}
	for _, name := range geometryCases() {
		i := slices.IndexFunc(all, func(c enginetest.Case) bool { return c.Name == name })
		if i < 0 {
			t.Fatalf("there is no case %s", name)
		}
		opt := options(engine.DefaultLayout)
		opt.Formats = []string{"svg", "png", "drawio", "html"}
		sums := map[string]string{}
		for format, data := range draw(t, all[i], opt).Files {
			if format == "png" {
				m, err := png.Decode(bytes.NewReader(data))
				if err != nil {
					t.Fatal(err)
				}
				pixels := image.NewNRGBA(m.Bounds())
				imagedraw.Draw(pixels, pixels.Bounds(), m, image.Point{}, imagedraw.Src)
				data = pixels.Pix
			}
			sums[format] = fmt.Sprintf("%x", sha256.Sum256(data))
		}
		got[name] = sums
	}
	if *update {
		data, err := json.MarshalIndent(got, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, append(data, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	data, err := os.ReadFile(file) //nolint:gosec // a fixed path
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]map[string]string
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	for name, sums := range got {
		for format, sum := range sums {
			if want[name][format] != sum {
				t.Errorf("%s: another %s than recorded. If it fails on one system only, see scene.Length; if the change is right, run with -update", name, format)
			}
		}
	}
}

// differs compares with a little slack, so that a rounding does not count as
// another layout. TestSameOnEveryProcessor has none.
func differs(got, want *layout.Geometry) string {
	const slack = 0.1
	far := func(a, b scene.Rect) bool {
		return math.Abs(a.X-b.X) > slack || math.Abs(a.Y-b.Y) > slack || math.Abs(a.W-b.W) > slack || math.Abs(a.H-b.H) > slack
	}
	rects := func(g *layout.Geometry) []scene.Rect {
		list := slices.Concat([]scene.Rect{{W: g.W, H: g.H}, g.Title, g.Footer, g.Legend}, g.Boxes, g.Titles, g.Badges)
		for _, r := range g.Routes {
			list = append(list, r.Label)
		}
		return list
	}
	a, b := rects(got), rects(want)
	if len(a) != len(b) || len(got.Routes) != len(want.Routes) {
		return "another number of rectangles"
	}
	for i := range a {
		if far(a[i], b[i]) {
			return fmt.Sprintf("rectangle %d is at %v, not %v", i, a[i], b[i])
		}
	}
	for i := range got.Routes {
		p, q := got.Routes[i].Points, want.Routes[i].Points
		if !slices.EqualFunc(p, q, func(x, y scene.Point) bool { return math.Abs(x.X-y.X) <= slack && math.Abs(x.Y-y.Y) <= slack }) {
			return fmt.Sprintf("edge %d runs %v, not %v", i, p, q)
		}
	}
	return ""
}

func TestTimestamp(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 23, 1, 2, 3, 0, time.UTC)
	for epoch, want := range map[string]string{
		"": "2026-12-23 01:02:03 UTC", "1700000000": "2023-11-14 22:13:20 UTC", " 0 ": "1970-01-01 00:00:00 UTC",
		"yesterday": "", "1.5": "", "99999999999999999999": "", "9999999999999": "",
	} {
		got, err := engine.Timestamp(epoch, now)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("%q gives %q, %v; want %q", epoch, got, err, want)
		}
	}
}
