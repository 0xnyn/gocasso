package drawio

import (
	"bytes"
	"encoding/xml"
	"math"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/scene"
)

// layer is the ID of draw.io's default layer, the parent of what is in no
// container.
const layer = "1"

// cell is an mxCell with its mxGeometry. Lengths are in draw.io's pixels.
type cell struct {
	id, value, style, parent string
	// tooltip is shown when the pointer is over a vertex. draw.io keeps it as
	// custom data, in an element around the cell.
	tooltip string

	// A vertex has its size in at, and its position relative to its parent.
	// If relative is set, at.X and at.Y are fractions of the parent's size, or
	// for a child of an edge at.X runs from -1 to 1 along the line, and offset
	// is added to that.
	at       scene.Rect
	relative bool
	offset   scene.Point

	// An edge has ends, points relative to its parent, and at.X and offset
	// for its label.
	edge           bool
	source, target string
	points         []scene.Point
}

// styles are the entries of a style string.
type styles []string

func (s styles) String() string { return strings.Join(s, ";") + ";" }

// set returns an entry with a number.
func set(key string, v float64) string { return key + "=" + number(v) }

// flag returns an entry that is 0 or 1.
func flag(key string, on bool) string {
	if on {
		return key + "=1"
	}
	return key + "=0"
}

// orNone is a colour, or draw.io's word for none.
func orNone(color string) string {
	if color == "" {
		return "none"
	}
	return color
}

// round is to 1/100 of a pixel.
func round(v float64) float64 { return math.Round(v*100) / 100 }

func number(v float64) string {
	if v == 0 {
		v = 0 // not "-0"
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// document returns the file: one line for each cell and geometry, so that a
// change to one resource is a change to a few lines.
func document(cells []cell, w, h float64) []byte {
	d := &writer{}
	d.b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	// draw.io keeps saving without compression if the file says so. There is no
	// time stamp or version: the same diagram is the same file.
	d.tag(0, "mxfile", false, "host", "gocasso", "agent", "gocasso", "compressed", "false")
	d.tag(1, "diagram", false, "id", "gocasso", "name", "Architecture")
	d.tag(2, "mxGraphModel", false,
		"dx", number(w), "dy", number(h), "grid", "1", "gridSize", "10", "guides", "1", "tooltips", "1",
		"connect", "1", "arrows", "1", "fold", "1", "page", "1", "pageScale", "1",
		"pageWidth", number(w), "pageHeight", number(h), "math", "0", "shadow", "0")
	d.tag(3, "root", false)
	d.tag(4, "mxCell", true, "id", "0")
	d.tag(4, "mxCell", true, "id", layer, "parent", "0")
	for i := range cells {
		d.cell(&cells[i])
	}
	for i, name := range []string{"root", "mxGraphModel", "diagram", "mxfile"} {
		d.close(3-i, name)
	}
	return d.b.Bytes()
}

type writer struct{ b bytes.Buffer }

// tag writes a start tag, or an empty element, on a line of its own. The
// attributes are names and values in turn.
func (d *writer) tag(depth int, name string, empty bool, attrs ...string) {
	d.b.WriteString(strings.Repeat("  ", depth) + "<" + name)
	for i := 0; i+1 < len(attrs); i += 2 {
		d.b.WriteString(" " + attrs[i] + `="`)
		// Writing to a buffer does not fail. What XML cannot hold becomes U+FFFD.
		_ = xml.EscapeText(&d.b, []byte(attrs[i+1]))
		d.b.WriteString(`"`)
	}
	if empty {
		d.b.WriteString("/")
	}
	d.b.WriteString(">\n")
}

func (d *writer) close(depth int, name string) {
	d.b.WriteString(strings.Repeat("  ", depth) + "</" + name + ">\n")
}

func (d *writer) cell(c *cell) {
	const depth = 4
	attrs := []string{"id", c.id, "value", c.value, "style", c.style, "parent", c.parent}
	if c.edge {
		d.tag(depth, "mxCell", false, append(attrs, "edge", "1", "source", c.source, "target", c.target)...)
		d.tag(depth+1, "mxGeometry", false, "x", number(c.at.X), "relative", "1", "as", "geometry")
		if len(c.points) > 0 {
			d.tag(depth+2, "Array", false, "as", "points")
			for _, p := range c.points {
				d.tag(depth+3, "mxPoint", true, "x", number(p.X), "y", number(p.Y))
			}
			d.close(depth+2, "Array")
		}
		d.offset(depth+2, c.offset)
		d.close(depth+1, "mxGeometry")
		d.close(depth, "mxCell")
		return
	}
	if c.tooltip != "" {
		d.tag(depth, "UserObject", false, "label", c.value, "tooltip", c.tooltip, "id", c.id)
		defer d.close(depth, "UserObject")
		attrs = attrs[4:] // the ID and label are there
	}
	d.tag(depth, "mxCell", false, append(attrs, "vertex", "1")...)
	geometry := []string{"x", number(c.at.X), "y", number(c.at.Y), "width", number(c.at.W), "height", number(c.at.H)}
	if c.relative {
		d.tag(depth+1, "mxGeometry", false, append(geometry, "relative", "1", "as", "geometry")...)
		d.offset(depth+2, c.offset)
		d.close(depth+1, "mxGeometry")
	} else {
		d.tag(depth+1, "mxGeometry", true, append(geometry, "as", "geometry")...)
	}
	d.close(depth, "mxCell")
}

func (d *writer) offset(depth int, p scene.Point) {
	if p != (scene.Point{}) {
		d.tag(depth, "mxPoint", true, "x", number(p.X), "y", number(p.Y), "as", "offset")
	}
}
