//go:build elk

package elk

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	elk "github.com/d2lang/elk-go"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/scene"
)

// Engine lays scenes out with ELK's layered algorithm, top to bottom. It is
// safe for concurrent use.
type Engine struct{}

// Name is elk.
func (Engine) Name() string { return "elk" }

// passes is how often a scene is laid out at most, to widen containers.
const passes = 4

// mostToTidy is the number of edges up to which another layout is tried only to
// have zones in the order of their names.
const mostToTidy = 2000

// Layout implements [layout.Engine]. Edges between containers that belong side
// by side, and lines from and to containers, have no route in the result.
//
// Whether two subnets are tiers, one below the other, or neighbours cannot be
// told from the graph. So where it matters both are tried, and the layout wins
// that can be shown larger on a page. The same goes for a long chain of
// resources, which may continue in a second column.
func (e Engine) Layout(ctx context.Context, s *scene.Scene) (*layout.Geometry, error) {
	unranked := layout.Unranked(s, true)
	chosen := plan{unranked: unranked}
	best, err := e.settle(ctx, s, chosen)
	if err != nil {
		return nil, err
	}
	// Tiers in one column are the more familiar picture, so another must be
	// clearly better. That also keeps small changes from turning the picture.
	// The picture of a column that is too high is bad enough to take any other.
	better := func(g *layout.Geometry, price float64) bool {
		least := 0.85
		if layout.Tall(s, best) {
			least = 0.95
		}
		return price*pageSize(s, g) < least*pageSize(s, best)
	}
	if flat := layout.Unranked(s, false); !slices.Equal(unranked, flat) {
		other, err := e.settle(ctx, s, plan{unranked: flat})
		if err != nil {
			return nil, err
		}
		if better(other, 1) {
			best, chosen.unranked = other, flat
		}
	}
	if f, ok := layout.FoldTall(s, best); ok {
		folded := plan{unranked: layout.Across(s, f, chosen.unranked), fold: &f}
		other, err := e.settle(ctx, s, folded)
		if err != nil {
			return nil, err
		}
		if better(other, f.Price(s)) {
			best, chosen = other, folded
		}
	}
	if len(s.Edges) > mostToTidy || layout.InOrder(s, best) {
		return best, best.Check(s)
	}
	// People look for zone a before zone b. ELK swaps them to save crossings.
	chosen.ordered = true
	other, err := e.settle(ctx, s, chosen)
	if err != nil {
		return nil, err
	}
	const larger, tangled = 1.1, 1.1 // what order is worth
	if layout.InOrder(s, other) && pageSize(s, other) <= larger*pageSize(s, best) &&
		float64(layout.Crossings(other)) <= tangled*float64(layout.Crossings(best))+2 {
		best = other
	}
	return best, best.Check(s)
}

// plan is what is decided before ELK places the boxes.
type plan struct {
	unranked []bool       // edges that ELK does not get
	fold     *layout.Fold // or nil
	ordered  bool         // zones and regions are in the order of their names
}

// pageSize is the height of the smallest page of common proportions that holds
// the layout.
func pageSize(s *scene.Scene, g *layout.Geometry) float64 {
	const proportions = 1.5
	w, h := layout.Page(s, g)
	return max(w/proportions, h)
}

// settle lays the scene out until every container is wide enough.
func (e Engine) settle(ctx context.Context, s *scene.Scene, p plan) (*layout.Geometry, error) {
	// ELK does not widen a container to fit its caption. So this measures the
	// result, adds padding to the narrow ones and starts again. Padding only
	// grows, so this settles.
	extra := make([]float64, len(s.Boxes))
	for pass := 1; ; pass++ {
		g, err := e.once(ctx, s, p, extra)
		if err != nil {
			return nil, err
		}
		narrow := false
		for i, b := range s.Boxes {
			if need := captionWidth(b) - g.Boxes[i].W; b.Kind == scene.Container && need > 0.5 {
				extra[i] += need
				narrow = true
			}
		}
		if !narrow || pass == passes {
			return g, nil
		}
	}
}

// captionWidth is the least width of a container.
func captionWidth(b scene.Box) float64 {
	w := b.Title.W + 2*b.Title.Inset
	if !b.Badge.Empty() {
		w += b.Badge.W + 30
	}
	return max(b.W, w)
}

func num(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func padding(top, side, bottom float64) string {
	return fmt.Sprintf("[top=%s,left=%s,bottom=%s,right=%s]", num(top), num(side), num(bottom), num(side))
}

// spacing returns options that every container needs: ELK does not inherit them.
func spacing(gap float64) elk.LayoutOptions {
	return elk.LayoutOptions{
		"elk.direction":                             "DOWN",
		"elk.spacing.nodeNode":                      num(gap),
		"elk.layered.spacing.nodeNodeBetweenLayers": num(layout.LayerGap - layout.NodeGap + gap),
		"elk.spacing.edgeNode":                      num(1.5 * layout.LineGap),
		"elk.layered.spacing.edgeNodeBetweenLayers": num(1.5 * layout.LineGap),
		"elk.spacing.edgeEdge":                      num(layout.LineGap),
		"elk.layered.spacing.edgeEdgeBetweenLayers": num(layout.LineGap),
		"elk.spacing.edgeLabel":                     "6",
		"elk.layered.nodePlacement.strategy":        "NETWORK_SIMPLEX",
		"elk.layered.considerModelOrder.strategy":   "NODES_AND_EDGES",
	}
}

func build(s *scene.Scene, p plan, extra []float64) *elk.Graph {
	gap := layout.Gap(s, p.unranked)
	root := &elk.Graph{ID: elk.StringID("root"), LayoutOptions: spacing(gap(-1))}
	for k, v := range map[string]string{
		"elk.algorithm":            "layered",
		"elk.hierarchyHandling":    "INCLUDE_CHILDREN",
		"elk.edgeRouting":          "ORTHOGONAL",
		"elk.randomSeed":           "1", // 0 would mean the clock
		"elk.json.shapeCoords":     "ROOT",
		"elk.json.edgeCoords":      "ROOT",
		"elk.padding":              padding(0, 0, 0),
		"elk.layered.thoroughness": "20",
	} {
		root.LayoutOptions[k] = v
	}
	// A row is a container of its own, without a border. In it nothing is
	// before or after anything else, so ELK gives it a single layer.
	frame := func(id string, parent int) *elk.Node {
		n := &elk.Node{ID: elk.StringID(id), LayoutOptions: spacing(gap(parent))}
		n.LayoutOptions["elk.padding"] = padding(0, 0, 0)
		return n
	}
	nodes := make([]*elk.Node, len(s.Boxes))
	for i, b := range s.Boxes {
		n := &elk.Node{ID: elk.StringID("n" + strconv.Itoa(i)), Width: elk.Float64(b.W), Height: elk.Float64(b.H)}
		if b.Kind == scene.Container {
			n.LayoutOptions = spacing(gap(i))
			top, bottom := layout.Inside(b)
			n.LayoutOptions["elk.padding"] = padding(top, b.Pad+extra[i]/2, bottom)
		} else {
			// Lines should meet the icon, not the blank beside it.
			side := max(0, (b.W-b.Body.W)/2)
			n.LayoutOptions = elk.LayoutOptions{
				"elk.spacing.portsSurrounding": fmt.Sprintf("[top=0,left=%s,bottom=0,right=%s]", num(side), num(side)),
			}
		}
		// Neighbours line up at their icons and captions, however long their
		// labels are.
		n.LayoutOptions["elk.alignment"] = "TOP"
		nodes[i] = n
	}
	// The second column of a fold is a row's second member.
	var columns [2]*elk.Node
	if p.fold != nil {
		row := frame("f", p.fold.Box)
		columns = [2]*elk.Node{frame("f1", p.fold.Box), frame("f2", p.fold.Box)}
		row.Children = columns[:]
		nodes[p.fold.Box].Children = []*elk.Node{row}
	}
	put := func(i int, n *elk.Node) {
		switch parent := s.Boxes[i].Parent; {
		case parent < 0:
			root.Children = append(root.Children, n)
		case p.fold != nil && p.fold.Box == parent:
			c := columns[p.fold.Column(i)]
			c.Children = append(c.Children, n)
		default:
			nodes[parent].Children = append(nodes[parent].Children, n)
		}
	}
	rows := map[int]*elk.Node{}
	for i, list := range layout.Rows(s) {
		n := frame("r"+strconv.Itoa(i), s.Boxes[list[0]].Parent)
		if p.ordered && layout.Named(s, list) {
			list = layout.ByName(s, list)
			n.LayoutOptions["elk.layered.crossingMinimization.forceNodeModelOrder"] = "true"
		}
		for _, box := range list {
			rows[box] = n
			n.Children = append(n.Children, nodes[box])
		}
	}
	done := map[*elk.Node]bool{}
	for i, n := range nodes {
		if row := rows[i]; row != nil {
			if done[row] {
				continue // in its place already
			}
			done[row] = true
			n = row
		}
		put(i, n)
	}
	add := func(id string, from, to int, label scene.Block) {
		e := &elk.Edge{ID: elk.StringID(id), Sources: []elk.ID{nodes[from].ID}, Targets: []elk.ID{nodes[to].ID}}
		if !label.Empty() {
			e.Labels = []*elk.Label{{
				Text: elk.String("x"), Width: elk.Float64(label.W), Height: elk.Float64(label.H),
				LayoutOptions: elk.LayoutOptions{"elk.edgeLabels.inline": "true", "elk.edgeLabels.placement": "CENTER"},
			}}
		}
		root.Edges = append(root.Edges, e)
	}
	for i, e := range s.Edges {
		if e.Kind == scene.Flow && !p.unranked[i] {
			add("e"+strconv.Itoa(i), e.From, e.To, e.Label)
		}
	}
	for i, h := range s.Hints {
		if p.fold != nil && p.fold.Splits(s, h.Before, h.After) {
			continue
		}
		add("h"+strconv.Itoa(i), h.Before, h.After, scene.Block{})
	}
	return root
}

func (e Engine) once(ctx context.Context, s *scene.Scene, p plan, extra []float64) (*layout.Geometry, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("elk: %w", err)
	}
	root := build(s, p, extra)
	// The library takes no context. When cancelled this returns at once; the
	// goroutine ends when the layout does.
	done := make(chan error, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- fmt.Errorf("elk failed: %v", r)
			}
		}()
		done <- elk.Layout(root)
	}()
	select {
	case <-ctx.Done():
		return nil, fmt.Errorf("elk: %w", ctx.Err())
	case err := <-done:
		if err != nil {
			return nil, fmt.Errorf("elk: %w", err)
		}
	}
	return read(s, root)
}

func read(s *scene.Scene, root *elk.Graph) (*layout.Geometry, error) {
	g := layout.New("elk", s)
	g.W, g.H = elk.Number(root.Width), elk.Number(root.Height)
	index := func(id elk.ID, kind byte, n int) (int, bool, error) {
		text := id.String()
		if text == "" || text[0] != kind {
			return 0, false, nil
		}
		i, err := strconv.Atoi(text[1:])
		if err != nil || i < 0 || i >= n {
			return 0, false, fmt.Errorf("elk: unknown element %q in the result", text)
		}
		return i, true, nil
	}
	var walk func(nodes []*elk.Node) error
	walk = func(nodes []*elk.Node) error {
		for _, n := range nodes {
			i, ok, err := index(n.ID, 'n', len(s.Boxes))
			if err != nil {
				return err
			}
			if ok { // not a row
				g.Boxes[i] = scene.Rect{X: elk.Number(n.X), Y: elk.Number(n.Y), W: elk.Number(n.Width), H: elk.Number(n.Height)}
			}
			if err := walk(n.Children); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(root.Children); err != nil {
		return nil, err
	}
	for _, e := range root.Edges {
		i, ok, err := index(e.ID, 'e', len(s.Edges))
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		var points []scene.Point
		for _, sec := range e.Sections {
			points = append(points, scene.Point{X: sec.StartPoint.X, Y: sec.StartPoint.Y})
			for _, b := range sec.BendPoints {
				points = append(points, scene.Point{X: b.X, Y: b.Y})
			}
			points = append(points, scene.Point{X: sec.EndPoint.X, Y: sec.EndPoint.Y})
		}
		g.Routes[i].Points = layout.Straighten(points)
		if len(e.Labels) > 0 {
			l := e.Labels[0]
			g.Routes[i].Label = scene.Rect{X: elk.Number(l.X), Y: elk.Number(l.Y), W: elk.Number(l.Width), H: elk.Number(l.Height)}
		}
	}
	return g, nil
}
