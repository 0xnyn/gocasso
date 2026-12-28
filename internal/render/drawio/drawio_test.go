package drawio_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/xml"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/engine/enginetest"
	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/render/drawio"
	"github.com/0xnyn/gocasso/internal/scene"
)

var update = flag.Bool("update", false, //nolint:gochecknoglobals // a flag of the test binary
	"rewrite the files in testdata/render/drawio and the table in rendering.md; review the change like one of behaviour")

type drawing = engine.Result

func draw(t *testing.T, c enginetest.Case, iconSize int) drawing {
	t.Helper()
	st, err := c.State()
	if err != nil {
		t.Fatal(err)
	}
	r, err := engine.Render(t.Context(), st, engine.RenderOptions{
		Formats: []string{"drawio"}, IconSize: iconSize, DrawIO: &engine.DrawIOOptions{Plain: true},
		Footer: engine.Footer{Generator: "gocasso test", Timestamp: "2023-11-14 22:13:20 UTC", Source: "test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func cases(t *testing.T) []enginetest.Case {
	t.Helper()
	list, err := enginetest.Cases(false)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

type point struct {
	X  float64 `xml:"x,attr"`
	Y  float64 `xml:"y,attr"`
	As string  `xml:"as,attr"`
}

type cell struct {
	ID       string `xml:"id,attr"`
	Value    string `xml:"value,attr"`
	Style    string `xml:"style,attr"`
	Parent   string `xml:"parent,attr"`
	Vertex   string `xml:"vertex,attr"`
	Edge     string `xml:"edge,attr"`
	Source   string `xml:"source,attr"`
	Target   string `xml:"target,attr"`
	Geometry *struct {
		X        float64 `xml:"x,attr"`
		Y        float64 `xml:"y,attr"`
		W        float64 `xml:"width,attr"`
		H        float64 `xml:"height,attr"`
		Relative string  `xml:"relative,attr"`
		As       string  `xml:"as,attr"`
		Points   []point `xml:"Array>mxPoint"`
		Offset   *point  `xml:"mxPoint"`
	} `xml:"mxGeometry"`
}

func (c cell) is(entry string) bool { return strings.Contains(";"+c.Style, ";"+entry+";") }

type file struct {
	XMLName  xml.Name `xml:"mxfile"`
	Diagrams []struct {
		Model struct {
			W     float64 `xml:"pageWidth,attr"`
			H     float64 `xml:"pageHeight,attr"`
			Cells cells   `xml:"root"`
		} `xml:"mxGraphModel"`
	} `xml:"diagram"`
}

// cells are those of a page in their order. One with a tooltip is in an object,
// which has its ID and label.
type cells []cell

func (l *cells) UnmarshalXML(d *xml.Decoder, _ xml.StartElement) error {
	for {
		token, err := d.Token()
		if err != nil {
			return err
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			if _, end := token.(xml.EndElement); end {
				return nil
			}
			continue
		}
		var c cell
		if start.Name.Local == "mxCell" {
			err = d.DecodeElement(&c, &start)
		} else {
			var o struct {
				ID    string `xml:"id,attr"`
				Label string `xml:"label,attr"`
				Cell  cell   `xml:"mxCell"`
			}
			err = d.DecodeElement(&o, &start)
			c = o.Cell
			c.ID, c.Value = o.ID, o.Label
		}
		if err != nil {
			return err
		}
		*l = append(*l, c)
	}
}

type parsed struct {
	cells []cell
	at    map[string]int
	w, h  float64
}

func (p *parsed) get(id string) *cell {
	if i, ok := p.at[id]; ok {
		return &p.cells[i]
	}
	return nil
}

// box is the area of a vertex on the page, as mxGraph computes it.
func (p *parsed) box(c *cell) scene.Rect {
	g := c.Geometry
	if g == nil {
		return scene.Rect{}
	}
	parent := p.get(c.Parent)
	o := p.box(parent)
	r := scene.Rect{X: o.X + g.X, Y: o.Y + g.Y, W: g.W, H: g.H}
	if g.Relative == "1" {
		r.X, r.Y = o.X+g.X*o.W, o.Y+g.Y*o.H
		if g.Offset != nil {
			r.X, r.Y = r.X+g.Offset.X, r.Y+g.Offset.Y
		}
	}
	return r
}

// parse reads a file and checks what draw.io relies on.
func parse(t *testing.T, data []byte) *parsed {
	t.Helper()
	var f file
	if err := xml.Unmarshal(data, &f); err != nil {
		t.Fatalf("not well-formed: %v", err)
	}
	if len(f.Diagrams) != 1 {
		t.Fatalf("%d diagrams", len(f.Diagrams))
	}
	m := f.Diagrams[0].Model
	p := &parsed{cells: m.Cells, at: map[string]int{}, w: m.W, h: m.H}
	if len(p.cells) < 3 || p.cells[0].ID != "0" || p.cells[0].Parent != "" || p.cells[1].ID != "1" || p.cells[1].Parent != "0" {
		t.Fatal("the root cells are missing")
	}
	for i, c := range p.cells {
		if _, twice := p.at[c.ID]; twice || c.ID == "" {
			t.Errorf("ID %q is used twice or empty", c.ID)
		}
		if i > 0 && p.get(c.Parent) == nil {
			t.Errorf("%s: its parent %s does not come before it", c.ID, c.Parent)
		}
		p.at[c.ID] = i
	}
	for _, c := range p.cells[2:] {
		if c.Geometry == nil || c.Geometry.As != "geometry" || (c.Vertex == "1") == (c.Edge == "1") {
			t.Errorf("%s is neither a vertex nor an edge with a geometry", c.ID)
			continue
		}
		if c.Edge == "1" {
			for _, end := range []string{c.Source, c.Target} {
				if e := p.get(end); e == nil || e.Vertex != "1" {
					t.Errorf("%s: its end %s does not exist", c.ID, end)
				}
			}
			if c.Geometry.Relative != "1" {
				t.Errorf("%s: the geometry of a line must be relative", c.ID)
			}
		} else if c.Geometry.W <= 0 || c.Geometry.H <= 0 {
			t.Errorf("%s has no size", c.ID)
		}
		for _, entry := range strings.Split(strings.TrimSuffix(c.Style, ";"), ";") {
			if entry == "" || strings.HasPrefix(entry, "=") {
				t.Errorf("%s: a broken style: %.200s", c.ID, c.Style)
			}
		}
	}
	return p
}

func boxID(b scene.Box) string {
	if b.Name == "" {
		return "cloud"
	}
	return "resource:" + b.Name
}

var (
	localPath = regexp.MustCompile(`(?i)file:|/Users/|/home/|/tmp/|/private/|[a-z]:\\|resource_images`)
	embedded  = regexp.MustCompile(`image=data:(image/[a-z+]+),([^;]*);`)
)

// TestEveryDiagram checks the structure of all golden cases and graph files.
func TestEveryDiagram(t *testing.T) {
	t.Parallel()
	for _, c := range cases(t) {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			d := draw(t, c, 0)
			data := d.Files["drawio"]
			p := parse(t, data)
			checkBoxes(t, d, p)
			checkEdges(t, d, p)
			checkImages(t, d, p)
			if m := localPath.Find(embedded.ReplaceAll(data, nil)); m != nil {
				t.Errorf("the file has a local path: %s", m)
			}
			if again := draw(t, c, 0).Files["drawio"]; !bytes.Equal(data, again) {
				t.Error("a second run gives another file")
			}
		})
	}
}

// scaleOf is the size of the drawing against that of the geometry.
func scaleOf(provider string) float64 {
	return map[string]float64{"aws": 78.0 / 128, "azure": 68.0 / 104, "gcp": 50.0 / 92}[provider]
}

func scaled(r scene.Rect, k float64) scene.Rect {
	return scene.Rect{X: r.X * k, Y: r.Y * k, W: r.W * k, H: r.H * k}
}

const slack = 0.05 // from rounding

func checkBoxes(t *testing.T, d drawing, p *parsed) {
	t.Helper()
	s, k := d.Scene, scaleOf(d.Scene.Provider)
	page := scene.Rect{W: p.w, H: p.h}
	ours := map[string]bool{}
	for i, b := range s.Boxes {
		id := boxID(b)
		c := p.get(id)
		if c == nil {
			t.Errorf("%s is missing", id)
			continue
		}
		ours[id] = true
		// KW-51: the tree of cells is that of the scene.
		want := "1"
		if b.Parent >= 0 {
			want = boxID(s.Boxes[b.Parent])
		}
		if c.Parent != want {
			t.Errorf("%s is in %s, not in %s", id, c.Parent, want)
		}
		if got := c.is("container=1"); got != (b.Kind == scene.Container) {
			t.Errorf("%s: container is %t", id, got)
		}
		space := scaled(d.Geometry.Boxes[i], k)
		if r := p.box(c); !space.Contains(r, slack) || !page.Contains(r, slack) {
			t.Errorf("%s is at %v, outside its space %v", id, r, space)
		} else if b.Kind == scene.Container && !r.Contains(space, slack) {
			t.Errorf("%s is at %v, smaller than %v", id, r, space)
		}
		if b.Kind == scene.Node && c.Value == "" && strings.TrimSpace(strings.Join(b.Lines, "")) != "" {
			t.Errorf("%s has no label", id)
		}
		if b.Kind == scene.Container && s.Provider == "aws" {
			checkAWSContainer(t, s, b, c)
		}
		steps := 0
		for j := range p.cells {
			child := &p.cells[j]
			if child.Parent != id || child.Vertex != "1" || ours[child.ID] {
				continue
			}
			if strings.Contains(child.ID, "/step-") {
				steps++
			}
			if r := p.box(child); !space.Contains(r, 0.6) { // sizes of pictures are whole pixels
				t.Errorf("%s at %v leaves the space of its resource, %v", child.ID, r, space)
			}
		}
		if steps != len(b.Steps) {
			t.Errorf("%s has %d flow steps, want %d", id, steps, len(b.Steps))
		}
	}
	for _, c := range p.cells[2:] {
		parent := p.get(c.Parent)
		if c.Vertex == "1" && parent.is("container=1") && !p.box(parent).Contains(p.box(&c), 0.6) {
			t.Errorf("%s at %v is not inside %s at %v", c.ID, p.box(&c), parent.ID, p.box(parent))
		}
		if strings.Contains(c.Value, "POINT-SIZE") || strings.Contains(c.Value, "<TABLE") {
			t.Errorf("%s shows markup: %s", c.ID, c.Value)
		}
	}
	for _, f := range []struct {
		id    string
		block scene.Block
	}{{"title", s.Title}, {"footer", s.Footer}, {"legend", s.Legend}} {
		c := p.get(f.id)
		if (c != nil) == f.block.Empty() || c != nil && c.Parent != "1" {
			t.Errorf("the %s is wrong: %+v", f.id, c)
		}
	}
}

// checkAWSContainer checks that a class has the look draw.io gives it: the
// keys of accounts and sites match (Appendix C, 5.3), subnets are public or
// private (KW-54).
func checkAWSContainer(t *testing.T, s *scene.Scene, b scene.Box, c *cell) {
	t.Helper()
	want := map[string]string{
		"AWSGroup": "grIcon=mxgraph.aws4.group_aws_cloud", "VPCgroup": "grIcon=mxgraph.aws4.group_vpc2",
		"RegionGroup": "grIcon=mxgraph.aws4.group_region", "SubnetGroup": "grIcon=mxgraph.aws4.group_security_group",
		"AWSAccount": "grIcon=mxgraph.aws4.group_account", "OnPrem": "grIcon=mxgraph.aws4.group_on_premise",
		"GenericAutoScalingGroup": "grIcon=mxgraph.aws4.group_auto_scaling_group",
		"AvailabilityZone":        "strokeColor=#147EBA", "SecurityGroup": "strokeColor=#DD3522", "GenericGroup": "strokeColor=#5A6C86",
	}[b.Class]
	if want == "" || !c.is(want) {
		t.Errorf("%s of class %s lacks %q: %s", c.ID, b.Class, want, c.Style)
	}
	if b.Class == "SubnetGroup" {
		stroke, font := "strokeColor=#00A4A6", "fontColor=#147EBA"
		if strings.Contains(b.Label, "Public") {
			stroke, font = "strokeColor=#7AA116", "fontColor=#248814"
		}
		if !c.is(stroke) || !c.is(font) {
			t.Errorf("subnet %q in %s has the wrong colours: %s", b.Label, s.Provider, c.Style)
		}
	}
}

func checkEdges(t *testing.T, d drawing, p *parsed) {
	t.Helper()
	s, k := d.Scene, scaleOf(d.Scene.Provider)
	var lines []*cell
	lastBox := 0
	for i := range p.cells {
		if p.cells[i].Edge == "1" {
			lines = append(lines, &p.cells[i])
		} else if strings.HasPrefix(p.cells[i].ID, "resource:") {
			lastBox = i
		}
	}
	if len(lines) != len(s.Edges) {
		t.Fatalf("%d lines, want %d", len(lines), len(s.Edges))
	}
	for i, e := range s.Edges {
		c := lines[i]
		if c.Source != boxID(s.Boxes[e.From]) || c.Target != boxID(s.Boxes[e.To]) {
			t.Errorf("%s joins %s and %s", c.ID, c.Source, c.Target)
		}
		if p.at[c.ID] < lastBox {
			t.Errorf("%s is below a resource", c.ID)
		}
		// The parent is the smallest container around both ends, which is what
		// draw.io would change it to.
		want := "1"
		for _, b := range s.Path(e.From) {
			if b != e.From && s.Within(e.To, b) {
				want = boxID(s.Boxes[b])
			}
		}
		if c.Parent != want {
			t.Errorf("%s is in %s, not in %s", c.ID, c.Parent, want)
		}
		if !c.is("strokeColor="+e.Color) || c.is("startArrow=classic") != e.Both || c.is("dashed=1") != e.Dashed || !c.is("endArrow=classic") {
			t.Errorf("%s does not look like %+v: %s", c.ID, e, c.Style)
		}
		if s.Provider == "gcp" && e.Kind == scene.Flow && !c.is("strokeColor=#000000") {
			t.Errorf("%s is not black (KW-54)", c.ID)
		}
		if e.Kind == scene.GroupLink && !c.is("strokeColor=#7B2CBF") {
			t.Errorf("%s has not the colour of a peering (KW-54)", c.ID)
		}
		if (c.Value != "") != (strings.TrimSpace(e.Text) != "") {
			t.Errorf("%s has label %q, want %q", c.ID, c.Value, e.Text)
		}
		o := p.box(p.get(c.Parent))
		route := d.Geometry.Routes[i].Points
		if len(c.Geometry.Points) != len(route)-2 {
			t.Errorf("%s has %d way points for a route of %d", c.ID, len(c.Geometry.Points), len(route))
			continue
		}
		for j, q := range c.Geometry.Points {
			if w := route[j+1]; math.Abs(o.X+q.X-w.X*k) > slack || math.Abs(o.Y+q.Y-w.Y*k) > slack {
				t.Errorf("%s: way point %d is at %v", c.ID, j, q)
			}
		}
		steps := 0
		for j := range p.cells {
			if p.cells[j].Parent == c.ID && strings.Contains(p.cells[j].ID, "/step-") {
				steps++
				if g := p.cells[j].Geometry; g.Relative != "1" || math.Abs(g.X) > 1 {
					t.Errorf("%s is not on its line", p.cells[j].ID)
				}
			}
		}
		if steps != len(e.Steps) {
			t.Errorf("%s has %d flow steps, want %d", c.ID, steps, len(e.Steps))
		}
	}
}

// checkImages checks that embedded pictures are ours, in draw.io's form, and
// that each file is embedded in one form only.
func checkImages(t *testing.T, d drawing, p *parsed) {
	t.Helper()
	known, used := map[string]bool{}, map[string]bool{}
	for _, img := range d.Scene.Images {
		known[base64.StdEncoding.EncodeToString(img.Data)] = true
	}
	for _, c := range p.cells {
		if strings.Contains(c.Style, ";base64") {
			t.Errorf("%s: a semicolon in a style ends the picture", c.ID)
		}
		m := embedded.FindStringSubmatch(c.Style)
		if strings.Contains(c.Style, "data:") != (m != nil) || strings.Count(c.Style, "data:") > 1 {
			t.Errorf("%s has an odd picture", c.ID)
		}
		if m == nil {
			continue
		}
		if !known[m[2]] {
			t.Errorf("%s has a picture that is not in the scene", c.ID)
		}
		used[m[1]+m[2]] = true
	}
	if len(used) > len(d.Scene.Images) {
		t.Errorf("%d different pictures from %d files", len(used), len(d.Scene.Images))
	}
}

// IDs come from addresses, so another layout or a new resource leaves them.
func TestStableIDs(t *testing.T) {
	t.Parallel()
	for _, c := range cases(t) {
		if !strings.HasPrefix(c.Name, "gallery/a") {
			continue
		}
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			ids := func(iconSize int) []string {
				var out []string
				for _, c := range parse(t, draw(t, c, iconSize).Files["drawio"]).cells {
					out = append(out, c.ID)
				}
				slices.Sort(out)
				return out
			}
			if a, b := ids(0), ids(arranged); !slices.Equal(a, b) {
				t.Error("the IDs depend on the layout")
			}
		})
	}
}

// compact replaces pictures by a hash, to keep the golden files readable.
func compact(data []byte) []byte {
	return embedded.ReplaceAllFunc(data, func(m []byte) []byte {
		return fmt.Appendf(nil, "image=data:sha256,%x;", sha256.Sum256(m))
	})
}

func TestGoldenFiles(t *testing.T) {
	t.Parallel()
	root, err := enginetest.Root()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"golden/aws/bastion", "golden/azure/azure-aks", "golden/gcp/gcp-us8-vpc",
		"gallery/aws-payments-processing", "gallery/aws-vm-lift-and-shift", "gallery/azure-hub-spoke", "gallery/gcp-three-tier",
	}
	for _, c := range cases(t) {
		i := slices.Index(want, c.Name)
		if i < 0 {
			continue
		}
		want = slices.Delete(want, i, i+1)
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			got := compact(draw(t, c, 0).Files["drawio"])
			name := filepath.Join(root, "testdata", "render", "drawio", strings.ReplaceAll(c.Name, "/", "-")+".drawio")
			if *update {
				if err := os.WriteFile(name, got, 0o600); err != nil {
					t.Fatal(err)
				}
				return
			}
			golden, err := os.ReadFile(name) //nolint:gosec // a fixed path
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, golden) {
				a, b := strings.Split(string(got), "\n"), strings.Split(string(golden), "\n")
				for i := range min(len(a), len(b)) {
					if a[i] != b[i] {
						t.Fatalf("line %d differs:\n got %s\nwant %s", i+1, a[i], b[i])
					}
				}
				t.Fatalf("%d lines, want %d", len(a), len(b))
			}
		})
	}
	if len(want) > 0 {
		t.Errorf("there are no cases %v", want)
	}
}

// custom draws a scene made by hand, with the boxes where their sizes put them.
func custom(t *testing.T, s *scene.Scene, at []scene.Rect, routes ...layout.Route) *parsed {
	t.Helper()
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	g := layout.New("test", s)
	g.W, g.H = 2000, 2000
	copy(g.Boxes, at)
	copy(g.Routes, routes)
	var b bytes.Buffer
	if err := (drawio.Renderer{}).Render(t.Context(), &b, s, g); err != nil {
		t.Fatal(err)
	}
	return parse(t, b.Bytes())
}

// Text of a user cannot become markup or a style, and equal names are told
// apart.
func TestHostileText(t *testing.T) {
	t.Parallel()
	texts := []string{`<script>alert("1")</script>`, "a\x00b\x1f", "x;shape=image;y", "漢字 & Co", "\xff\xfe", `%3Cb%3E`, "/step-1", "#2"}
	s := &scene.Scene{Provider: "aws"}
	var at []scene.Rect
	for i, text := range append(texts, texts...) {
		s.Boxes = append(s.Boxes, scene.Box{
			ID: "n" + strconv.Itoa(i), Name: text, Type: text, Label: text, Parent: -1, W: 100, H: 100, Icon: -1, Body: scene.Rect{W: 100, H: 80},
			Items: []scene.Item{scene.Text{X: 50, Y: 95, Anchor: scene.Center, S: text, Size: 20, Color: "#000000", W: 90}},
		})
		at = append(at, scene.Rect{X: float64(i) * 110, W: 100, H: 100})
	}
	p := custom(t, s, at)
	if len(p.cells) != 2+2*len(texts) {
		t.Errorf("%d cells", len(p.cells))
	}
	for _, c := range p.cells[2:] {
		if strings.ContainsAny(c.Value, `<>"`) || strings.Contains(c.Style, "image") || !c.is("fillColor=#dae8fc") {
			t.Errorf("text became something else: %q, %s", c.Value, c.Style)
		}
	}
	if p.get("resource:#2#2") == nil || p.get("resource:漢字 & Co#2") == nil {
		t.Error("the second of two equal names has no ID of its own")
	}
}

// Each kind of line, and icons at draw.io's own size.
func TestLinesAndSizes(t *testing.T) {
	t.Parallel()
	node := func(name, typ string) scene.Box {
		return scene.Box{ID: name, Name: name, Type: typ, Parent: -1, W: 128, H: 160, Icon: -1, Body: scene.Rect{W: 128, H: 128}}
	}
	s := &scene.Scene{Provider: "aws", Boxes: []scene.Box{node("a", "aws_lambda_function"), node("b", "aws_s3_bucket")}, Edges: []scene.Edge{
		{ID: "e1", From: 0, To: 1, Both: true, Color: "#7B8894", Width: 2.5},
		{ID: "e2", From: 0, To: 1, Dashed: true, Color: "#123456", Width: 4},
	}}
	route := layout.Route{Points: []scene.Point{{X: 64, Y: 160}, {X: 64, Y: 300}, {X: 564, Y: 300}, {X: 564, Y: 400}}}
	p := custom(t, s, []scene.Rect{{W: 128, H: 160}, {X: 500, Y: 400, W: 128, H: 160}}, route, route)
	one, two := p.get("edge:resource:a->resource:b"), p.get("edge:resource:a->resource:b#2")
	if one == nil || two == nil {
		t.Fatal("lines are missing")
	}
	// Below the picture a line starts under the label: 32 points of it.
	for _, entry := range []string{"startArrow=classic", "exitX=0.5", "exitY=1", "exitDy=19.5", "entryX=0.5", "entryY=0", "entryDy=0", "strokeWidth=1.52"} {
		if !one.is(entry) {
			t.Errorf("a line lacks %s: %s", entry, one.Style)
		}
	}
	if two.is("startArrow=classic") || !two.is("dashed=1") || !two.is("strokeColor=#123456") || !two.is("strokeWidth=2.44") {
		t.Errorf("a permission looks like this: %s", two.Style)
	}
	if g := p.get("resource:b").Geometry; g.W != 78 || g.H != 78 {
		t.Errorf("an icon is %gx%g, want 78x78", g.W, g.H)
	}
}

func TestGoogleCloudIsReadable(t *testing.T) {
	t.Parallel()
	for _, c := range cases(t) {
		if c.Name != "gallery/gcp-three-tier" {
			continue
		}
		p := parse(t, draw(t, c, 0).Files["drawio"])
		logo := p.get("cloud/icon")
		if logo == nil || logo.Parent != "cloud" || !p.box(p.get("cloud")).Contains(p.box(logo), 0) {
			t.Errorf("the white logo is not on the blue box: %+v", logo)
		}
		if c := p.get("resource:google_compute_network.main"); c == nil || !c.is("fontColor=#FFFFFF") {
			t.Errorf("the caption of the network is not white: %+v", c)
		}
		stencils := 0
		for _, c := range p.cells {
			if strings.Contains(c.Style, "shape=mxgraph.gcp3.") {
				stencils++
				if card := p.get(c.Parent); !c.is("connectable=0") || card.Value == "" || !card.is("fillColor=#FFFFFF") {
					t.Errorf("%s is not in a white card", c.ID)
				}
			}
		}
		if stencils < 10 {
			t.Errorf("only %d native icons", stencils)
		}
	}
}

func TestRejectsForeignGeometry(t *testing.T) {
	t.Parallel()
	s := &scene.Scene{Provider: "aws", Boxes: []scene.Box{{ID: "n1", Parent: -1, W: 1, H: 1}}}
	for _, g := range []*layout.Geometry{layout.New("x", s), layout.New("x", &scene.Scene{})} {
		if err := (drawio.Renderer{}).Render(t.Context(), io.Discard, s, g); err == nil {
			t.Error("a geometry that does not fit is drawn")
		}
	}
}
