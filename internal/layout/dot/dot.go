// Package dot lays scenes out with an installed Graphviz, by running its dot
// program. It also holds the two halves of that which package graphviz shares:
// writing a scene in the DOT language, and reading positions back.
//
// Allowed imports from this module: scene, layout.
package dot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/scene"
)

// ErrNotFound means that there is no dot program on PATH.
var ErrNotFound = errors.New("the dot program was not found: install Graphviz, or use another layout engine")

// Engine runs the dot program found on PATH. It is safe for concurrent use.
// Its result depends on the version that is installed.
type Engine struct{}

// Name is dot.
func (Engine) Name() string { return "dot" }

// Layout implements [layout.Engine]. The program is stopped when ctx ends.
func (Engine) Layout(ctx context.Context, s *scene.Scene) (*layout.Geometry, error) {
	program, err := exec.LookPath("dot")
	if err != nil {
		return nil, ErrNotFound
	}
	cmd := exec.CommandContext(ctx, program, "-Kdot", "-Tjson0") //nolint:gosec // the user asked for the dot on PATH; arguments are fixed
	cmd.Stdin = strings.NewReader(Write(s))
	cmd.WaitDelay = time.Second
	var out, problems bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &problems
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("dot: %w", ctx.Err())
		}
		return nil, fmt.Errorf("dot: %w: %s", err, strings.TrimSpace(problems.String()))
	}
	return Read(s, out.Bytes(), "dot")
}

func inches(points float64) string { return strconv.FormatFloat(points/72, 'f', 4, 64) }

// Write returns the scene as a DOT graph: plain boxes of fixed size in nested
// clusters. Nothing of what is drawn is in it but the space that a container's
// caption takes. Around each cluster is a second one, which keeps siblings
// apart: Graphviz puts them side by side without a gap.
func Write(s *scene.Scene) string {
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	line("digraph g {")
	line("graph [splines=ortho nodesep=%s ranksep=%s pad=0 newrank=false];", inches(layout.NodeGap), inches(1.4*layout.LayerGap))
	line(`node [shape=box fixedsize=true label="" penwidth=0];`)
	line("edge [arrowhead=none];")
	var add func(i int)
	add = func(i int) {
		x := &s.Boxes[i]
		if x.Kind == scene.Node {
			line("n%d [width=%s height=%s];", i, inches(x.W), inches(x.H))
			return
		}
		top, bottom := layout.Inside(*x)
		side, width, height := "t", x.Title.W+2*x.Title.Inset, top-x.Pad
		if x.Title.Side == scene.Bottom {
			side, height = "b", bottom-x.Pad
		}
		if !x.Badge.Empty() {
			width += x.Badge.W + 30
		}
		line("subgraph cluster_gap%d { graph [margin=%g label=\"\"];", i, layout.NodeGap/3)
		line("subgraph cluster_%d {", i)
		if width > 1 && height > 1 {
			// The x matters: with an empty cell, go-graphviz returns no error
			// and all positions zero.
			line(`graph [margin=%g labelloc=%s label=<<TABLE BORDER="0" CELLBORDER="0" CELLSPACING="0" CELLPADDING="0" FIXEDSIZE="TRUE" WIDTH="%d" HEIGHT="%d"><TR><TD>x</TD></TR></TABLE>>];`,
				x.Pad, side, int(math.Ceil(width)), int(math.Ceil(height)))
		} else {
			line(`graph [margin=%g label=""];`, x.Pad)
		}
		if len(x.Children) == 0 { // Graphviz drops an empty cluster
			line("fill%d [width=%s height=%s];", i, inches(max(1, x.W)), inches(max(1, x.H)))
		}
		for _, c := range x.Children {
			add(c)
		}
		line("}}")
	}
	for i, x := range s.Boxes {
		if x.Parent < 0 {
			add(i)
		}
	}
	for i, e := range s.Edges {
		if e.Kind == scene.Flow && s.Boxes[e.From].Kind == scene.Node && s.Boxes[e.To].Kind == scene.Node {
			line("n%d -> n%d [id=e%d];", e.From, e.To, i)
		}
	}
	first := func(i int) string {
		for len(s.Boxes[i].Children) > 0 {
			i = s.Boxes[i].Children[0]
		}
		if s.Boxes[i].Kind == scene.Container {
			return "fill" + strconv.Itoa(i)
		}
		return "n" + strconv.Itoa(i)
	}
	for _, h := range s.Hints {
		line("%s -> %s [style=invis];", first(h.Before), first(h.After))
	}
	line("}")
	return b.String()
}

// Read returns the positions in the json0 output for a graph from [Write].
func Read(s *scene.Scene, data []byte, engine string) (*layout.Geometry, error) {
	var in struct {
		BB      string `json:"bb"`
		Objects []struct {
			Name string `json:"name"`
			BB   string `json:"bb"`
			Pos  string `json:"pos"`
		} `json:"objects"`
		Edges []struct {
			ID  string `json:"id"`
			Pos string `json:"pos"`
		} `json:"edges"`
	}
	if err := json.Unmarshal(data, &in); err != nil {
		return nil, fmt.Errorf("%s: read positions: %w", engine, err)
	}
	page := numbers(in.BB)
	if len(page) != 4 || page[2] <= page[0] || page[3] <= page[1] {
		return nil, fmt.Errorf("%s: the layout failed without a message (page %q)", engine, in.BB)
	}
	g := layout.New(engine, s)
	g.W, g.H = page[2]-page[0], page[3]-page[1]
	index := func(name, prefix string, n int) (int, bool) {
		rest, ok := strings.CutPrefix(name, prefix)
		i, err := strconv.Atoi(rest)
		return i, ok && err == nil && i >= 0 && i < n
	}
	for _, o := range in.Objects {
		if i, ok := index(o.Name, "cluster_", len(s.Boxes)); ok {
			if b := numbers(o.BB); len(b) == 4 {
				g.Boxes[i] = scene.Rect{X: b[0], Y: g.H - b[3], W: b[2] - b[0], H: b[3] - b[1]}
			}
		} else if i, ok := index(o.Name, "n", len(s.Boxes)); ok {
			if p := numbers(o.Pos); len(p) == 2 {
				w, h := s.Boxes[i].W, s.Boxes[i].H
				g.Boxes[i] = scene.Rect{X: p[0] - float64(w/2), Y: g.H - p[1] - float64(h/2), W: w, H: h}
			}
		}
	}
	for _, e := range in.Edges {
		if i, ok := index(e.ID, "e", len(s.Edges)); ok {
			g.Routes[i].Points = spline(e.Pos, g.H)
		}
	}
	return g, g.Check(s)
}

func numbers(s string) []float64 {
	var out []float64
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '!' }) {
		if v, err := strconv.ParseFloat(f, 64); err == nil {
			out = append(out, v)
		}
	}
	return out
}

// spline turns a "pos" of an orthogonal edge into its corners. The control
// points of its curves are on straight lines, so every third point is enough.
func spline(pos string, height float64) []scene.Point {
	var start, end, points []scene.Point
	pos, _, _ = strings.Cut(pos, ";")
	for _, f := range strings.Fields(pos) {
		n := numbers(strings.TrimLeft(f, "se,"))
		if len(n) != 2 {
			continue
		}
		p := scene.Point{X: n[0], Y: height - n[1]}
		switch f[0] {
		case 's':
			start = []scene.Point{p}
		case 'e':
			end = []scene.Point{p}
		default:
			points = append(points, p)
		}
	}
	out := start
	for i := 0; i < len(points); i += 3 {
		out = append(out, points[i])
	}
	return layout.Straighten(append(out, end...))
}
