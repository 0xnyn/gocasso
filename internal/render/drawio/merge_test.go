package drawio_test

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/engine/enginetest"
	"github.com/0xnyn/gocasso/internal/render/drawio"
)

type graphFile map[string][]string

// project is what the scenarios change: two subnets, three resources in them
// and two outside.
func project() graphFile {
	return graphFile{
		"aws_vpc.main":            {"aws_subnet.a", "aws_subnet.b"},
		"aws_subnet.a":            {"aws_instance.web", "aws_instance.api"},
		"aws_subnet.b":            {"aws_db_instance.orders"},
		"aws_instance.web":        {"aws_instance.api", "aws_s3_bucket.assets"},
		"aws_instance.api":        {"aws_db_instance.orders", "aws_sqs_queue.jobs"},
		"aws_db_instance.orders":  {},
		"aws_s3_bucket.assets":    {},
		"aws_sqs_queue.jobs":      {},
		"tv_aws_internet.gateway": {"aws_instance.web"},
	}
}

func (g graphFile) with(change func(graphFile)) graphFile {
	out := graphFile{}
	for k, v := range g {
		out[k] = slices.Clone(v)
	}
	change(out)
	return out
}

func (g graphFile) drop(name string) {
	delete(g, name)
	for k := range g {
		g[k] = slices.DeleteFunc(g[k], func(s string) bool { return s == name })
	}
}

// export is what `gocasso draw --format drawio` makes of a graph.
// arranged is a second arrangement of the same graph: with larger icons, for which
// the layout has to be another.
const arranged = 160

func export(t *testing.T, g graphFile, iconSize int) []byte {
	t.Helper()
	data, err := json.Marshal(g)
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(t.TempDir(), "graph.tvg.json")
	if err := os.WriteFile(name, data, 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := engine.LoadGraph(name, engine.GraphOptions{})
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
	return r.Files["drawio"]
}

func stamp(t *testing.T, data []byte) []byte {
	t.Helper()
	out, err := drawio.Stamp(data, drawio.Origin{})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func merge(t *testing.T, existing, fresh []byte, opts drawio.MergeOptions) ([]byte, *drawio.MergeReport) {
	t.Helper()
	out, report, err := drawio.Merge(existing, fresh, opts)
	if err != nil {
		t.Fatal(err)
	}
	return out, report
}

// anyCell is an mxCell, or an object around one.
type anyCell struct {
	XMLName xml.Name
	ID      string `xml:"id,attr"`
	Label   string `xml:"label,attr"`
	Owner   string `xml:"owner,attr"`
	cell
	Inner *cell `xml:"mxCell"`
}

// structure reads the first page and checks that draw.io can: every cell has a
// parent, no cell is inside itself, and the ends of lines exist.
func structure(t *testing.T, data []byte) *parsed {
	t.Helper()
	var f struct {
		Diagrams []struct {
			Model struct {
				Cells []anyCell `xml:",any"`
			} `xml:"mxGraphModel>root"`
		} `xml:"diagram"`
	}
	if err := xml.Unmarshal(data, &f); err != nil {
		t.Fatalf("not well-formed: %v", err)
	}
	p := &parsed{at: map[string]int{}}
	for _, a := range f.Diagrams[0].Model.Cells {
		c := a.cell
		if a.Inner != nil {
			c = *a.Inner
			c.Value = a.Label
		}
		c.ID = a.ID
		if _, twice := p.at[c.ID]; twice || c.ID == "" {
			t.Errorf("ID %q is used twice or empty", c.ID)
		}
		p.at[c.ID] = len(p.cells)
		p.cells = append(p.cells, c)
	}
	for _, c := range p.cells {
		if c.ID == "0" {
			continue
		}
		steps := 0
		for up := &c; up.ID != "0"; up = p.get(up.Parent) {
			if p.get(up.Parent) == nil {
				t.Fatalf("%s: its parent %q does not exist", up.ID, up.Parent)
			}
			if steps++; steps > len(p.cells) {
				t.Fatalf("%s is inside itself", c.ID)
			}
		}
		for _, end := range []string{c.Source, c.Target} {
			if end != "" && p.get(end) == nil {
				t.Errorf("%s: its end %s does not exist", c.ID, end)
			}
		}
	}
	return p
}

// change edits the text of one cell, as an editor would.
func change(t *testing.T, data []byte, id string, edit func(string) string) []byte {
	t.Helper()
	block := regexp.MustCompile(`(?s)<mxCell id="` + regexp.QuoteMeta(strings.ReplaceAll(id, ">", "&gt;")) + `".*?</mxCell>`)
	at := block.FindIndex(data)
	if at == nil {
		t.Fatalf("there is no cell %s", id)
	}
	was := string(data[at[0]:at[1]])
	is := edit(was)
	if is == was {
		t.Fatalf("the edit of %s changes nothing", id)
	}
	return slices.Concat(data[:at[0]], []byte(is), data[at[1]:])
}

func attr(name, value string) func(string) string {
	re := regexp.MustCompile(` ` + name + `="[^"]*"`)
	return func(s string) string {
		at := re.FindStringIndex(s)
		if at == nil {
			return s
		}
		return s[:at[0]] + " " + name + `="` + value + `"` + s[at[1]:]
	}
}

func both(edits ...func(string) string) func(string) string {
	return func(s string) string {
		for _, e := range edits {
			s = e(s)
		}
		return s
	}
}

func swap(old, with string) func(string) string {
	return func(s string) string { return strings.Replace(s, old, with, 1) }
}

func place(x, y string) func(string) string { return both(attr("x", x), attr("y", y)) }

// add puts cells drawn by hand at the end of the page.
func add(data []byte, cells string) []byte {
	return bytes.Replace(data, []byte("</root>"), []byte(cells+"</root>"), 1)
}

const (
	web    = "resource:aws_instance.web"
	api    = "resource:aws_instance.api"
	orders = "resource:aws_db_instance.orders"
	assets = "resource:aws_s3_bucket.assets"
	jobs   = "resource:aws_sqs_queue.jobs"
	subA   = "resource:aws_subnet.a"
	subB   = "resource:aws_subnet.b"
	vpc    = "resource:aws_vpc.main"

	note  = `<mxCell id="n0te-1" value="Ask Ana" style="shape=note;whiteSpace=wrap;" vertex="1" parent="` + subA + `"><mxGeometry x="5" y="400" width="90" height="40" as="geometry"/></mxCell>`
	arrow = `<mxCell id="n0te-2" style="endArrow=open;" edge="1" parent="1" source="n0te-1" target="` + jobs + `"><mxGeometry relative="1" as="geometry"/></mxCell>`
)

type scenario struct {
	name string
	edit func(t *testing.T, data []byte) []byte
	next graphFile
	opts drawio.MergeOptions
	// check gets the file as edited, as merged, and as exported anew.
	check func(t *testing.T, before, after, fresh *parsed, r *drawio.MergeReport)
}

func at(p *parsed, id string) string {
	c := p.get(id)
	if c == nil {
		return "nowhere"
	}
	g := c.Geometry
	return fmt.Sprint(c.Parent, " ", g.X, " ", g.Y, " ", g.W, " ", g.H, " ", g.Points)
}

func same(t *testing.T, a, b *parsed, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if at(a, id) != at(b, id) {
			t.Errorf("%s is at %s, want %s", id, at(a, id), at(b, id))
		}
	}
}

func listed(t *testing.T, what string, list []string, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if !slices.Contains(list, id) {
			t.Errorf("the report does not have %s as %s: %v", id, what, list)
		}
	}
}

func scenarios() []scenario {
	base := project()
	return []scenario{
		{
			name: "moved-node",
			edit: func(t *testing.T, d []byte) []byte { return change(t, d, web, place("300", "310")) },
			next: base.with(func(g graphFile) {
				g["aws_subnet.b"] = append(g["aws_subnet.b"], "aws_instance.batch")
				g["aws_instance.batch"] = []string{"aws_db_instance.orders"}
			}),
			check: func(t *testing.T, before, after, _ *parsed, r *drawio.MergeReport) {
				same(t, after, before, web, api)
				listed(t, "kept", r.KeptGeometry, web)
				listed(t, "added", r.Added, "resource:aws_instance.batch", "edge:resource:aws_instance.batch->"+orders)
			},
		},
		{
			name: "resized-container",
			edit: func(t *testing.T, d []byte) []byte {
				return change(t, d, subA, both(attr("width", "900"), attr("height", "700")))
			},
			next: base.with(func(g graphFile) { g["aws_subnet.a"] = append(g["aws_subnet.a"], "aws_instance.batch") }),
			check: func(t *testing.T, before, after, _ *parsed, r *drawio.MergeReport) {
				same(t, after, before, subA)
				listed(t, "kept", r.KeptGeometry, subA)
			},
		},
		{
			name: "note-and-arrow",
			edit: func(_ *testing.T, d []byte) []byte { return add(d, note+arrow) },
			next: base.with(func(g graphFile) { g.drop("aws_sqs_queue.jobs") }),
			check: func(t *testing.T, before, after, _ *parsed, r *drawio.MergeReport) {
				same(t, after, before, "n0te-1")
				a := after.get("n0te-2")
				if a == nil || a.Source != "n0te-1" || a.Target != "" {
					t.Errorf("the arrow is %+v", a)
				}
				listed(t, "detached", r.Detached, "n0te-2")
				listed(t, "removed", r.Removed, jobs)
			},
		},
		{
			name: "restyled-node",
			edit: func(t *testing.T, d []byte) []byte {
				d = change(t, d, web, swap("fillColor=#ED7100", "fillColor=#00FF00"))
				return change(t, d, assets, swap(`style="`, `style="shadow=1;`))
			},
			next: base,
			check: func(t *testing.T, before, after, _ *parsed, r *drawio.MergeReport) {
				if !after.get(web).is("fillColor=#00FF00") || !after.get(assets).is("shadow=1") {
					t.Error("the style is lost")
				}
				listed(t, "restyled", r.KeptStyle, web, assets)
				same(t, after, before, web, assets, subA)
			},
		},
		{
			name: "removed-resource",
			edit: func(t *testing.T, d []byte) []byte { return change(t, d, api, place("20", "300")) },
			next: base.with(func(g graphFile) { g.drop("aws_instance.web") }),
			check: func(t *testing.T, before, after, _ *parsed, r *drawio.MergeReport) {
				same(t, after, before, api)
				listed(t, "removed", r.Removed, web, "edge:"+web+"->"+api)
				if after.get(web) != nil {
					t.Error("it is still there")
				}
			},
		},
		{
			name: "stale-resource",
			opts: drawio.MergeOptions{KeepRemoved: true},
			edit: func(_ *testing.T, d []byte) []byte { return d },
			next: base.with(func(g graphFile) { g.drop("aws_instance.web") }),
			check: func(t *testing.T, before, after, _ *parsed, r *drawio.MergeReport) {
				same(t, after, before, web)
				listed(t, "stale", r.Stale, web)
				if c := after.get(web); c == nil || !c.is("opacity=35") {
					t.Error("it is not faded")
				}
			},
		},
		{
			name: "other-container",
			edit: func(t *testing.T, d []byte) []byte { return change(t, d, orders, place("60", "250")) },
			next: base.with(func(g graphFile) {
				g["aws_subnet.a"] = []string{"aws_instance.web"}
				g["aws_subnet.b"] = append(g["aws_subnet.b"], "aws_instance.api")
			}),
			check: func(t *testing.T, before, after, _ *parsed, r *drawio.MergeReport) {
				same(t, after, before, orders)
				listed(t, "reparented", r.Reparented, api)
				if p := after.get(api).Parent; p != subB {
					t.Errorf("it is in %s", p)
				}
			},
		},
		{
			name: "renamed-label",
			edit: func(t *testing.T, d []byte) []byte { return change(t, d, web, attr("value", "Shop front")) },
			next: base,
			check: func(t *testing.T, _, after, _ *parsed, _ *drawio.MergeReport) {
				if v := after.get(web).Value; v != "Shop front" {
					t.Errorf("the label is %q", v)
				}
			},
		},
		{
			name: "deleted-by-hand",
			edit: func(t *testing.T, d []byte) []byte {
				for _, id := range []string{jobs, "edge:" + api + "->" + jobs} {
					d = change(t, d, id, func(string) string { return "" })
				}
				return d
			},
			next: base.with(func(g graphFile) { g["aws_instance.web"] = append(g["aws_instance.web"], "aws_sqs_queue.jobs") }),
			check: func(t *testing.T, _, after, _ *parsed, r *drawio.MergeReport) {
				if after.get(jobs) != nil {
					t.Error("it came back")
				}
				listed(t, "omitted", r.Omitted, jobs, "edge:"+web+"->"+jobs)
			},
		},
		{
			name: "note-in-removed-container",
			edit: func(_ *testing.T, d []byte) []byte { return add(d, note) },
			next: base.with(func(g graphFile) {
				g.drop("aws_subnet.a")
				g["aws_vpc.main"] = []string{"aws_subnet.b"}
				g["aws_subnet.b"] = append(g["aws_subnet.b"], "aws_instance.web", "aws_instance.api")
			}),
			check: func(t *testing.T, before, after, _ *parsed, r *drawio.MergeReport) {
				c := after.get("n0te-1")
				if c == nil || c.Parent != before.get(subA).Parent {
					t.Fatalf("the note is %+v", c)
				}
				was, in := before.get("n0te-1").Geometry, before.get(subA).Geometry
				if g := c.Geometry; !near(g.X, was.X+in.X) || !near(g.Y, was.Y+in.Y) {
					t.Errorf("the note moved to %g, %g", g.X, g.Y)
				}
				listed(t, "relocated", r.Relocated, "n0te-1")
			},
		},
		{
			name: "own-way-points",
			edit: func(t *testing.T, d []byte) []byte {
				return change(t, d, "edge:"+web+"->"+assets, func(s string) string {
					s = regexp.MustCompile(`(?s)<Array.*</Array>`).ReplaceAllString(s, "")
					return strings.Replace(s, `as="geometry">`, `as="geometry"><Array as="points"><mxPoint x="7" y="9"/></Array>`, 1)
				})
			},
			next: base,
			check: func(t *testing.T, before, after, _ *parsed, r *drawio.MergeReport) {
				id := "edge:" + web + "->" + assets
				same(t, after, before, id)
				listed(t, "kept", r.KeptGeometry, id)
			},
		},
		{
			name: "renamed-title",
			edit: func(t *testing.T, d []byte) []byte { return change(t, d, "title", attr("value", "Shop, by hand")) },
			next: base.with(func(g graphFile) { g.drop("aws_sqs_queue.jobs") }),
			check: func(t *testing.T, _, after, _ *parsed, r *drawio.MergeReport) {
				if v := after.get("title").Value; v != "Shop, by hand" {
					t.Errorf("the title is %q", v)
				}
				listed(t, "relabelled", r.KeptText, "title")
			},
		},
		{
			// No address is as before, and yet it is the same project.
			name: "moved-into-module",
			edit: func(_ *testing.T, d []byte) []byte { return add(d, note) },
			next: base.inModule("module.shop."),
			check: func(t *testing.T, _, after, _ *parsed, r *drawio.MergeReport) {
				if after.get("n0te-1") == nil || after.get("resource:module.shop.aws_instance.web") == nil {
					t.Error("the note or the new resource is missing")
				}
				listed(t, "removed", r.Removed, web, api)
			},
		},
	}
}

// inModule is the project with all its resources in a module.
func (g graphFile) inModule(prefix string) graphFile {
	name := func(s string) string {
		if strings.HasPrefix(s, "tv_") {
			return s
		}
		return prefix + s
	}
	out := graphFile{}
	for k, list := range g {
		out[name(k)] = []string{}
		for _, v := range list {
			out[name(k)] = append(out[name(k)], name(v))
		}
	}
	return out
}

func near(a, b float64) bool { return a-b < 0.02 && b-a < 0.02 }

var snapshotData = regexp.MustCompile(`gocassoSnapshot="[^"]*"`)

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	root, err := enginetest.Root()
	if err != nil {
		t.Fatal(err)
	}
	// The data is compressed; TestMergeAgain is about it.
	got = snapshotData.ReplaceAll(compact(got), []byte(`gocassoSnapshot="..."`))
	file := filepath.Join(root, "testdata", "render", "drawio", "merge", name+".drawio")
	if *update {
		if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, got, 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(file) //nolint:gosec // a fixed path
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		a, b := strings.Split(string(got), "\n"), strings.Split(string(want), "\n")
		for i := range min(len(a), len(b)) {
			if a[i] != b[i] {
				t.Fatalf("line %d differs:\n got %s\nwant %s", i+1, a[i], b[i])
			}
		}
		t.Fatalf("%d lines, want %d", len(a), len(b))
	}
}

// TestMerge plays what people do to a file, followed by a change to the
// project.
func TestMerge(t *testing.T) {
	t.Parallel()
	base := stamp(t, export(t, project(), 0))
	for _, s := range scenarios() {
		t.Run(s.name, func(t *testing.T) {
			t.Parallel()
			edited := s.edit(t, base)
			fresh := export(t, s.next, 0)
			out, r := merge(t, edited, fresh, s.opts)
			if !r.HadSnapshot {
				t.Error("the last export was not found in the file")
			}
			s.check(t, structure(t, edited), structure(t, out), structure(t, fresh), r)
			golden(t, s.name, out)
			if len(r.Overlaps) > 0 {
				t.Logf("overlaps: %v", r.Overlaps)
			}
		})
	}
}

// Without changes by hand the result is the new export.
func TestMergeUntouched(t *testing.T) {
	t.Parallel()
	base := stamp(t, export(t, project(), 0))
	if out, r := merge(t, base, export(t, project(), 0), drawio.MergeOptions{}); !bytes.Equal(out, base) || r.Changed {
		t.Error("nothing changed, but the file did")
	}
	next := project().with(func(g graphFile) {
		g.drop("aws_sqs_queue.jobs")
		g["aws_subnet.b"] = append(g["aws_subnet.b"], "aws_instance.batch")
		g["aws_instance.batch"] = []string{"aws_db_instance.orders"}
	})
	for _, iconSize := range []int{0, arranged} {
		fresh := export(t, next, iconSize)
		out, r := merge(t, base, fresh, drawio.MergeOptions{})
		a, b := structure(t, out), structure(t, fresh)
		for _, c := range b.cells {
			d := a.get(c.ID)
			if c.Geometry == nil {
				continue
			}
			if d == nil || at(a, c.ID) != at(b, c.ID) || d.Style != c.Style || d.Value != c.Value {
				t.Errorf("%d: %s is not as exported: %+v, want %+v", iconSize, c.ID, d, c)
			}
		}
		if len(a.cells) != len(b.cells) || len(r.KeptGeometry)+len(r.KeptText)+len(r.KeptStyle)+len(r.Rerouted) > 0 {
			t.Errorf("%d: %d cells, want %d: %+v", iconSize, len(a.cells), len(b.cells), r)
		}
	}
}

// A file from before the data was added keeps all its geometry and style.
func TestMergeWithoutSnapshot(t *testing.T) {
	t.Parallel()
	edited := change(t, export(t, project(), 0), web, both(place("300", "310"), attr("value", "Old"), swap("fillColor=#ED7100", "fillColor=#00FF00")))
	next := project().with(func(g graphFile) {
		g["aws_subnet.b"] = append(g["aws_subnet.b"], "aws_instance.batch")
		g["aws_instance.batch"] = []string{}
	})
	out, r := merge(t, edited, export(t, next, 0), drawio.MergeOptions{})
	before, after := structure(t, edited), structure(t, out)
	same(t, after, before, web, api, subA, assets, jobs)
	if c := after.get(web); r.HadSnapshot || !c.is("fillColor=#00FF00") || c.Value == "Old" {
		t.Errorf("label or style: %+v", c)
	}
	if after.get("resource:aws_instance.batch") == nil {
		t.Error("the new resource is missing")
	}
	again, r := merge(t, out, export(t, next, 0), drawio.MergeOptions{})
	if !r.HadSnapshot || !bytes.Equal(again, out) {
		t.Error("the second merge is not stable")
	}
}

// pack compresses the pages of a file as draw.io does.
func pack(t *testing.T, data []byte) []byte {
	t.Helper()
	return regexp.MustCompile(`(?s)\s*<mxGraphModel.*?</mxGraphModel>\s*`).ReplaceAllFunc(data, func(m []byte) []byte {
		var b bytes.Buffer
		w, err := flate.NewWriter(&b, flate.DefaultCompression)
		if err != nil {
			t.Fatal(err)
		}
		_, err = w.Write([]byte(strings.ReplaceAll(url.QueryEscape(string(bytes.TrimSpace(m))), "+", "%20")))
		if err := errors.Join(err, w.Close()); err != nil {
			t.Fatal(err)
		}
		return []byte(base64.StdEncoding.EncodeToString(b.Bytes()))
	})
}

func unpack(t *testing.T, data []byte) []byte {
	t.Helper()
	return regexp.MustCompile(`>[A-Za-z0-9+/=]{100,}<`).ReplaceAllFunc(data, func(m []byte) []byte {
		packed, err := base64.StdEncoding.DecodeString(string(m[1 : len(m)-1]))
		if err != nil {
			t.Fatal(err)
		}
		text, err := io.ReadAll(flate.NewReader(bytes.NewReader(packed)))
		if err != nil {
			t.Fatal(err)
		}
		plain, err := url.PathUnescape(string(text))
		if err != nil {
			t.Fatal(err)
		}
		return []byte(">" + plain + "<")
	})
}

func TestMergeCompressed(t *testing.T) {
	t.Parallel()
	edited := change(t, stamp(t, export(t, project(), 0)), web, both(place("300", "310"), attr("value", "100% + ü &amp; &lt;b&gt;")))
	fresh := export(t, project().with(func(g graphFile) { g.drop("aws_sqs_queue.jobs") }), 0)
	plain, _ := merge(t, edited, fresh, drawio.MergeOptions{})
	packed := pack(t, edited)
	if bytes.Contains(packed, []byte("mxGraphModel")) {
		t.Fatal("the test did not compress the file")
	}
	out, _ := merge(t, packed, fresh, drawio.MergeOptions{})
	if bytes.Contains(out, []byte("mxGraphModel")) {
		t.Error("the page is no longer compressed")
	}
	a, b := structure(t, unpack(t, out)), structure(t, plain)
	if fmt.Sprintf("%+v", a.at) != fmt.Sprintf("%+v", b.at) || a.get(web).Value != b.get(web).Value {
		t.Error("the compressed file merges differently")
	}
	if again, r := merge(t, out, fresh, drawio.MergeOptions{}); !bytes.Equal(again, out) || r.Changed {
		t.Error("the second merge is not stable")
	}
}

// Other pages, attributes and elements we do not know, and comments stay as
// they are, byte for byte.
func TestMergeKeepsTheRest(t *testing.T) {
	t.Parallel()
	first := "<diagram name='Mine'  id=\"p1\" x:y='1'>\n <mxGraphModel><root><mxCell id=\"0\" /><mxCell id='1' parent=\"0\"/><mxCell id=\"resource:aws_instance.web\" vertex=\"1\" parent=\"1\"/></root></mxGraphModel></diagram>"
	last := `<diagram id="p3" name="Packed">` + string(pack(t, []byte(`<mxGraphModel><root><mxCell id="0"/></root></mxGraphModel>`))) + `</diagram>`
	edited := stamp(t, export(t, project(), 0))
	inner := `foo='b"r' vertex="1"`
	edited = change(t, edited, web, swap(`vertex="1"`, inner))
	// With Edit Data the cell is in an object, which has the ID.
	edited = change(t, edited, assets, func(s string) string {
		s = strings.Replace(s, ` id="`+assets+`"`, "", 1)
		s = regexp.MustCompile(` value="[^"]*"`).ReplaceAllString(s, "")
		return `<object label="Files" owner="ana" id="` + assets + `">` + s + `</object>`
	})
	edited = bytes.Replace(edited, []byte("<diagram "), []byte(first+"<!-- a > b --><diagram "), 1)
	edited = bytes.Replace(edited, []byte("</mxfile>"), []byte(last+"<extra a='&#x41;'/></mxfile>"), 1)
	edited = bytes.Replace(edited, []byte("<mxfile "), []byte(`<mxfile xmlns:x="urn:x" vars='{"a":1}' `), 1)
	fresh := export(t, project().with(func(g graphFile) { g.drop("aws_sqs_queue.jobs") }), 0)
	out, r := merge(t, edited, fresh, drawio.MergeOptions{})
	for _, s := range []string{first, last, "<!-- a > b -->", "<extra a='&#x41;'/>", `vars='{"a":1}'`, inner, `<object label="Files" owner="ana" id="` + assets + `">`} {
		if !bytes.Contains(out, []byte(s)) {
			t.Errorf("this is gone: %s", s)
		}
	}
	listed(t, "relabelled", r.KeptText, assets)
	listed(t, "removed", r.Removed, jobs)
	golden(t, "many-pages", out)
}

func TestMergeRejects(t *testing.T) {
	t.Parallel()
	fresh := export(t, project(), 0)
	foreign := `<mxfile host="app.diagrams.net"><diagram id="x" name="Page-1"><mxGraphModel><root><mxCell id="0"/><mxCell id="1" parent="0"/></root></mxGraphModel></diagram></mxfile>`
	for name, data := range map[string]string{"foreign": foreign, "picture": "<svg/>"} {
		if _, _, err := drawio.Merge([]byte(data), fresh, drawio.MergeOptions{}); !errors.Is(err, drawio.ErrNotOurs) {
			t.Errorf("%s: %v", name, err)
		}
	}
	double := bytes.Replace(fresh, []byte("</root>"), []byte(`<mxCell id="cloud"/></root>`), 1)
	circle := add(fresh, `<mxCell id="p" parent="q" vertex="1"/><mxCell id="q" parent="p" vertex="1"/>`)
	for name, data := range map[string][]byte{
		"empty": nil, "cut off": fresh[:len(fresh)/2], "double": double, "circle": circle,
		"bad page": []byte(`<mxfile><diagram id="gocasso">?</diagram></mxfile>`),
		"deep":     []byte(strings.Repeat("<a>", 5000) + strings.Repeat("</a>", 5000)),
	} {
		if _, _, err := drawio.Merge(data, fresh, drawio.MergeOptions{}); err == nil {
			t.Errorf("%s: no error", name)
		} else {
			t.Logf("%s: %v", name, err)
		}
	}
}

// A resource that comes back looks as before.
func TestMergeStaleComesBack(t *testing.T) {
	t.Parallel()
	base := change(t, stamp(t, export(t, project(), 0)), web, swap(`style="`, `style="opacity=80;`))
	gone := export(t, project().with(func(g graphFile) { g.drop("aws_instance.web") }), 0)
	stale, _ := merge(t, base, gone, drawio.MergeOptions{KeepRemoved: true})
	if again, _ := merge(t, stale, gone, drawio.MergeOptions{KeepRemoved: true}); !bytes.Equal(again, stale) {
		t.Error("the second merge is not stable")
	}
	back, _ := merge(t, stale, export(t, project(), 0), drawio.MergeOptions{KeepRemoved: true})
	if c := structure(t, back).get(web); c == nil || !c.is("opacity=80") || strings.Contains(c.Style, "Stale") {
		t.Errorf("it came back as %+v", c)
	}
	clean, r := merge(t, stale, gone, drawio.MergeOptions{})
	if structure(t, clean).get(web) != nil {
		t.Error("it is still there without the option")
	}
	listed(t, "removed", r.Removed, web)
}

func TestMergeRestoresDeleted(t *testing.T) {
	t.Parallel()
	edited := change(t, stamp(t, export(t, project(), 0)), jobs, func(string) string { return "" })
	edited = change(t, edited, "edge:"+api+"->"+jobs, func(string) string { return "" })
	fresh := export(t, project(), 0)
	still, _ := merge(t, edited, fresh, drawio.MergeOptions{})
	if still, _ = merge(t, still, fresh, drawio.MergeOptions{}); structure(t, still).get(jobs) != nil {
		t.Error("it came back in the second merge")
	}
	out, r := merge(t, still, fresh, drawio.MergeOptions{RestoreDeleted: true})
	same(t, structure(t, out), structure(t, fresh), jobs)
	listed(t, "added", r.Added, jobs, "edge:"+api+"->"+jobs)
}

// TestMergeAgain makes random edits and random changes to the project, and
// checks what must always hold.
func TestMergeAgain(t *testing.T) {
	t.Parallel()
	graphs := []graphFile{
		project(),
		project().with(func(g graphFile) { g.drop("aws_instance.web") }),
		project().with(func(g graphFile) {
			g.drop("aws_subnet.b")
			g["aws_vpc.main"] = []string{"aws_subnet.a"}
			g["aws_subnet.a"] = append(g["aws_subnet.a"], "aws_db_instance.orders")
		}),
		project().with(func(g graphFile) {
			for i := range 4 {
				name := fmt.Sprintf("aws_instance.more%d", i)
				g["aws_subnet.b"] = append(g["aws_subnet.b"], name)
				g[name] = []string{"aws_s3_bucket.assets"}
			}
			g["aws_vpc.main"] = append(g["aws_vpc.main"], "aws_subnet.c")
			g["aws_subnet.c"] = []string{"aws_instance.lone"}
			g["aws_instance.lone"] = []string{"aws_instance.api"}
		}),
	}
	var exports [][]byte
	for i, g := range graphs {
		exports = append(exports, export(t, g, 0))
		if i == 0 || i == 3 {
			exports = append(exports, export(t, g, arranged))
		}
	}
	moves := []string{web, api, orders, assets, jobs, subA, subB, vpc, "cloud", "title", "footer"}
	runs := 400
	if testing.Short() {
		runs = 50
	}
	for seed := range uint64(runs) {
		rnd := rand.New(rand.NewPCG(seed, 1)) //nolint:gosec // to repeat a failure
		data := exports[rnd.IntN(len(exports))]
		if seed%8 != 0 {
			data = stamp(t, data)
		}
		mine := map[string]string{}
		for round := range 3 {
			p := structure(t, data)
			moved, sized := map[string]bool{}, map[string]bool{}
			for range rnd.IntN(4) {
				id := moves[rnd.IntN(len(moves))]
				if p.get(id) == nil {
					continue
				}
				spot := func() string { return fmt.Sprint(rnd.IntN(900)) }
				switch rnd.IntN(5) {
				case 0, 1:
					data = change(t, data, id, place(spot(), spot()+".5"))
					moved[id] = true
				case 2:
					data = change(t, data, id, both(attr("width", "1"+spot()), attr("height", "1"+spot())))
					sized[id] = true
				case 3:
					to := moves[rnd.IntN(len(moves))]
					for up := p.get(to); up != nil; up = p.get(up.Parent) {
						if up.ID == id {
							to = "" // not into itself
						}
					}
					if to != "" && p.get(to) != nil && p.get(to).is("container=1") && p.get(id).Parent != to {
						data = change(t, data, id, attr("parent", to))
					}
				case 4:
					name := fmt.Sprintf("hand-%d-%d", round, rnd.IntN(1e9))
					data = add(data, fmt.Sprintf(`<mxCell id="%s" value="v" vertex="1" parent="%s"><mxGeometry x="%s" y="1" width="30" height="30" as="geometry"/></mxCell>`+
						`<mxCell id="%s-line" edge="1" parent="1" source="%s" target="%s"><mxGeometry relative="1" as="geometry"/></mxCell>`, name, id, spot(), name, name, id))
					mine[name], mine[name+"-line"] = "", ""
				}
				p = structure(t, data)
			}
			fresh := exports[rnd.IntN(len(exports))]
			opts := drawio.MergeOptions{KeepRemoved: rnd.IntN(4) == 0, RestoreDeleted: rnd.IntN(4) == 0}
			out, r := merge(t, data, fresh, opts)
			if other, _ := merge(t, data, fresh, opts); !bytes.Equal(out, other) {
				t.Fatalf("seed %d: two merges of the same files differ", seed)
			}
			before, after, want := structure(t, data), structure(t, out), structure(t, fresh)
			for _, id := range slices.Sorted(maps.Keys(mine)) {
				if after.get(id) == nil {
					t.Errorf("seed %d: %s was drawn by hand and is gone", seed, id)
				}
			}
			for _, c := range want.cells {
				if after.get(c.ID) == nil && !slices.Contains(r.Omitted, c.ID) {
					t.Errorf("seed %d: %s is missing", seed, c.ID)
				}
			}
			for _, id := range r.KeptGeometry {
				a, b := before.get(id), after.get(id)
				if a.Vertex != "1" || a.Parent != b.Parent {
					continue
				}
				if !slices.Contains(r.Grown, id) && (a.Geometry.W != b.Geometry.W || a.Geometry.H != b.Geometry.H) && sized[id] ||
					moved[id] && (a.Geometry.X != b.Geometry.X || a.Geometry.Y != b.Geometry.Y) {
					t.Errorf("seed %d: %s was at %s, now %s", seed, id, at(before, id), at(after, id))
				}
			}
			for id := range moved {
				if after.get(id) != nil && want.get(id) != nil && !slices.Contains(r.KeptGeometry, id) && !slices.Contains(r.Reparented, id) && at(before, id) != at(after, id) {
					t.Errorf("seed %d: the move of %s is lost", seed, id)
				}
			}
			for _, c := range after.cells { // what is new is inside its container
				p := after.get(c.Parent)
				if c.Vertex != "1" || !slices.Contains(append(r.Added, r.Reparented...), c.ID) || p.Vertex != "1" || c.Geometry.Relative == "1" || strings.HasPrefix(c.ID, c.Parent+"/") {
					continue
				}
				if g := c.Geometry; g.X < 0 || g.Y < 0 || g.X+g.W > p.Geometry.W+0.02 || g.Y+g.H > p.Geometry.H+0.02 {
					t.Errorf("seed %d: %s at %s does not fit in %s", seed, c.ID, at(after, c.ID), at(after, p.ID))
				}
			}
			if again, _ := merge(t, out, fresh, opts); !bytes.Equal(again, out) {
				a, b := strings.Split(string(snapshotData.ReplaceAll(out, nil)), "\n"), strings.Split(string(snapshotData.ReplaceAll(again, nil)), "\n")
				for i := range min(len(a), len(b)) {
					if a[i] != b[i] {
						t.Fatalf("seed %d round %d: the second merge changes line %d:\n%s\n%s\n%+v", seed, round, i, a[i], b[i], r)
					}
				}
				t.Fatalf("seed %d round %d: the second merge changes the data", seed, round)
			}
			if t.Failed() {
				return
			}
			data = out
		}
	}
}
