package drawio

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/scene"
)

// maxModel bounds what a compressed page may unpack to.
const maxModel = 256 << 20

// page is the page of a file that gocasso draws on.
type page struct {
	file    *element // the whole document
	diagram *element
	doc     *element // what the page contains; file, unless it is compressed
	model   *element
	root    *element
	packed  []byte // what the page contained, if it is compressed

	cells []*node // in the order of the file, which is that of painting
	at    map[string]*node
}

// node is a cell in a file. With custom data (Edit > Edit Data) draw.io wraps
// the mxCell in an object that has the ID and the label.
type node struct {
	id    string
	outer *element
	cell  *element
}

func (n *node) label() string {
	if n.outer != n.cell {
		return n.outer.attr("label")
	}
	return n.cell.attr("value")
}

func (n *node) setLabel(s string) {
	if n.outer != n.cell {
		n.outer.set("label", s)
	} else {
		n.cell.set("value", s)
	}
}

func (n *node) parent() string { return n.cell.attr("parent") }
func (n *node) isEdge() bool   { return n.cell.attr("edge") == "1" }
func (n *node) isVertex() bool { return n.cell.attr("vertex") == "1" }

func (n *node) isContainer() bool { return parseStyle(n.cell.attr("style")).get("container") == "1" }

// readPage parses a file and returns the page made by gocasso.
func readPage(data []byte) (*page, error) {
	if err := otherFormat(data); err != nil {
		return nil, err
	}
	file, err := parseXML(data)
	if err != nil {
		return nil, err
	}
	top := file.find("mxfile")
	if top == nil {
		return nil, fmt.Errorf("%w: it is not an uncompressed .drawio file with an <mxfile> element", ErrNotOurs)
	}
	// A copy of our page, made in draw.io, has our data but another ID.
	var named, stamped []*page
	for _, d := range top.children {
		if d.name != "diagram" {
			continue
		}
		p, err := openPage(file, d)
		if err != nil {
			if d.attr("id") == pageID {
				return nil, err
			}
			continue // not ours: whatever it is, it stays as it is
		}
		if d.attr("id") == pageID {
			named = append(named, p)
		} else if r := p.at["0"]; r != nil && r.outer.attr(snapshotKey) != "" {
			stamped = append(stamped, p)
		}
	}
	found := named
	if len(found) == 0 {
		found = stamped
	}
	switch len(found) {
	case 0:
		return nil, fmt.Errorf("%w: none of its pages has the ID %q", ErrNotOurs, pageID)
	case 1:
		return found[0], found[0].check()
	}
	return nil, errors.New("draw.io file: more than one page was made by gocasso; keep one, or give the one to update the ID " + pageID)
}

func openPage(file, diagram *element) (*page, error) {
	p := &page{file: file, diagram: diagram, doc: diagram, at: map[string]*node{}}
	if p.model = diagram.find("mxGraphModel"); p.model == nil {
		var text strings.Builder
		for _, c := range diagram.children {
			if c.name == "" {
				text.Write(bytes.TrimSpace(c.raw))
			}
		}
		data, err := unpack(text.String())
		if err != nil {
			return nil, fmt.Errorf("draw.io file: page %q: %w", diagram.attr("name"), err)
		}
		if p.doc, err = parseXML(data); err != nil {
			return nil, fmt.Errorf("draw.io file: page %q: %w", diagram.attr("name"), err)
		}
		p.packed = data
		p.model = p.doc.find("mxGraphModel")
	}
	if p.model != nil {
		p.root = p.model.find("root")
	}
	if p.root == nil {
		return nil, fmt.Errorf("draw.io file: page %q has no cells", diagram.attr("name"))
	}
	for _, e := range p.root.children {
		n := &node{outer: e, cell: e}
		if e.name != "mxCell" {
			if n.cell = e.find("mxCell"); n.cell == nil {
				continue // unknown, or white space
			}
		}
		if n.id = e.attr("id"); n.id == "" {
			continue
		}
		if p.at[n.id] != nil {
			return nil, fmt.Errorf("draw.io file: two cells have the ID %q", n.id)
		}
		p.add(n)
	}
	return p, nil
}

func (p *page) add(n *node) {
	p.cells = append(p.cells, n)
	p.at[n.id] = n
}

// check reports a tree that is none.
func (p *page) check() error {
	if p.at["0"] == nil {
		return errors.New("draw.io file: the page has no root cell")
	}
	for _, n := range p.cells {
		steps := 0
		for up := n; up != nil; up = p.at[up.parent()] {
			if steps++; steps > len(p.cells) {
				return fmt.Errorf("draw.io file: cell %q is inside itself", n.id)
			}
		}
	}
	return nil
}

// bytes returns the file. A page that was compressed is so again.
func (p *page) bytes() ([]byte, error) {
	if data := p.doc.bytes(); p.packed != nil && !bytes.Equal(data, p.packed) {
		text, err := pack(data)
		if err != nil {
			return nil, err
		}
		p.diagram.children = []*element{{raw: []byte(text)}}
	}
	return p.file.bytes(), nil
}

// unpack reads draw.io's compressed form: XML, escaped like a URL, deflated
// without a header, in base64.
func unpack(text string) ([]byte, error) {
	packed, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		return nil, fmt.Errorf("compressed page: %w", err)
	}
	escaped, err := io.ReadAll(io.LimitReader(flate.NewReader(bytes.NewReader(packed)), maxModel+1))
	if err != nil {
		return nil, fmt.Errorf("compressed page: %w", err)
	}
	if len(escaped) > maxModel {
		return nil, errors.New("compressed page: too large")
	}
	plain, err := url.PathUnescape(string(escaped))
	if err != nil {
		return nil, fmt.Errorf("compressed page: %w", err)
	}
	return []byte(plain), nil
}

func pack(data []byte) (string, error) {
	// JavaScript's encodeURIComponent.
	const hex, plain = "0123456789ABCDEF", "-_.!~*'()"
	escaped := make([]byte, 0, 2*len(data))
	for _, c := range data {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte(plain, c) >= 0 {
			escaped = append(escaped, c)
		} else {
			escaped = append(escaped, '%', hex[c>>4], hex[c&15])
		}
	}
	return deflate(escaped)
}

func deflate(data []byte) (string, error) {
	b := &bytes.Buffer{}
	w, err := flate.NewWriter(b, flate.BestCompression)
	if err != nil {
		return "", fmt.Errorf("compress: %w", err)
	}
	if _, err := w.Write(data); err != nil {
		return "", fmt.Errorf("compress: %w", err)
	}
	if err := w.Close(); err != nil {
		return "", fmt.Errorf("compress: %w", err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes()), nil
}

// shapeOf is the geometry of a cell.
type shapeOf struct {
	at       scene.Rect
	relative bool
	offset   scene.Point
	points   []scene.Point
}

func numeric(s string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func pointOf(e *element) scene.Point {
	if e == nil {
		return scene.Point{}
	}
	return scene.Point{X: numeric(e.attr("x")), Y: numeric(e.attr("y"))}
}

func (n *node) geometry() shapeOf {
	g := n.cell.find("mxGeometry")
	if g == nil {
		return shapeOf{}
	}
	s := shapeOf{
		at:       scene.Rect{X: numeric(g.attr("x")), Y: numeric(g.attr("y")), W: numeric(g.attr("width")), H: numeric(g.attr("height"))},
		relative: g.attr("relative") == "1",
		offset:   pointOf(g.findAs("mxPoint", "offset")),
	}
	if list := g.findAs("Array", "points"); list != nil {
		for _, c := range list.children {
			if c.name == "mxPoint" {
				s.points = append(s.points, pointOf(c))
			}
		}
	}
	return s
}

// setGeometry writes what differs and leaves the rest of the element alone.
func (n *node) setGeometry(s shapeOf) {
	old := n.geometry()
	g := n.cell.find("mxGeometry")
	if g == nil {
		if s.same(old) {
			return
		}
		g = &element{name: "mxGeometry", changed: true, attrs: []attribute{{"as", "geometry"}}}
		n.cell.children = append(n.cell.children, g)
	}
	length := func(name string, was, is float64) {
		if !near(was, is) {
			g.set(name, number(round(is)))
		}
	}
	if s.relative { // fractions
		if math.Abs(old.at.X-s.at.X) > 1e-6 {
			g.set("x", number(s.at.X))
		}
		if math.Abs(old.at.Y-s.at.Y) > 1e-6 {
			g.set("y", number(s.at.Y))
		}
		old.at.X, old.at.Y = s.at.X, s.at.Y
	}
	length("x", old.at.X, s.at.X)
	length("y", old.at.Y, s.at.Y)
	length("width", old.at.W, s.at.W)
	length("height", old.at.H, s.at.H)
	if old.relative && !s.relative {
		g.unset("relative")
	} else if s.relative && !old.relative {
		g.set("relative", "1")
	}
	if !nearPoint(old.offset, s.offset) {
		g.setPoint("offset", s.offset)
	}
	if !nearPoints(old.points, s.points) {
		if list := g.findAs("Array", "points"); list != nil {
			g.remove(list)
		}
		if len(s.points) > 0 {
			list := &element{name: "Array", changed: true, attrs: []attribute{{"as", "points"}}}
			for _, p := range s.points {
				list.children = append(list.children, newPoint(p))
			}
			g.insert(list, nil)
		}
	}
}

func newPoint(p scene.Point) *element {
	return &element{name: "mxPoint", changed: true, attrs: []attribute{{"x", number(round(p.X))}, {"y", number(round(p.Y))}}}
}

func (e *element) setPoint(as string, p scene.Point) {
	at := e.findAs("mxPoint", as)
	if at == nil {
		at = newPoint(p)
		at.attrs = append(at.attrs, attribute{"as", as})
		e.children = append(e.children, at)
		return
	}
	at.set("x", number(round(p.X)))
	at.set("y", number(round(p.Y)))
}

// near compares lengths that were rounded to 1/100 of a pixel.
func near(a, b float64) bool { return math.Abs(a-b) < 0.006 }

func nearPoint(a, b scene.Point) bool { return near(a.X, b.X) && near(a.Y, b.Y) }

func nearPoints(a, b []scene.Point) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !nearPoint(a[i], b[i]) {
			return false
		}
	}
	return true
}

func (s shapeOf) samePlace(o shapeOf) bool {
	// A position along a line is a fraction, not a length.
	if s.relative != o.relative || s.relative && math.Abs(s.at.X-o.at.X)+math.Abs(s.at.Y-o.at.Y) > 1e-4 {
		return false
	}
	return near(s.at.X, o.at.X) && near(s.at.Y, o.at.Y) && nearPoint(s.offset, o.offset)
}

func (s shapeOf) sameSize(o shapeOf) bool { return near(s.at.W, o.at.W) && near(s.at.H, o.at.H) }

func (s shapeOf) same(o shapeOf) bool {
	return s.samePlace(o) && s.sameSize(o) && nearPoints(s.points, o.points)
}

// entries is a style as a list of names and values. A name can stand alone.
type entries []attribute

func parseStyle(s string) entries {
	var out entries
	for _, part := range strings.Split(s, ";") {
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			v = alone
		}
		out = append(out, attribute{k, v})
	}
	return out
}

// alone is the value of an entry without one; no style has this byte.
const alone = "\x00"

func (s entries) String() string {
	var b strings.Builder
	for _, e := range s {
		b.WriteString(e.name)
		if e.value != alone {
			b.WriteString("=" + e.value)
		}
		b.WriteString(";")
	}
	return b.String()
}

// get returns the last value, which is the one that counts.
func (s entries) get(name string) string {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i].name == name {
			return s[i].value
		}
	}
	return ""
}

func (s entries) has(name string) bool {
	for _, e := range s {
		if e.name == name {
			return true
		}
	}
	return false
}

// with sets an entry where it is, or at the end, and drops others of the name.
func (s entries) with(name, value string) entries {
	out, done := make(entries, 0, len(s)+1), false
	for _, e := range s {
		if e.name != name {
			out = append(out, e)
		} else if !done {
			out, done = append(out, attribute{name, value}), true
		}
	}
	if !done {
		out = append(out, attribute{name, value})
	}
	return out
}

func (s entries) without(names ...string) entries {
	out := make(entries, 0, len(s))
next:
	for _, e := range s {
		for _, name := range names {
			if e.name == name {
				continue next
			}
		}
		out = append(out, e)
	}
	return out
}
