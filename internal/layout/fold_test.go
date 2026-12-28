package layout_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/layout/measure"
	"github.com/0xnyn/gocasso/internal/scene"
)

type builder struct{ scene.Scene }

func (b *builder) box(parent int, kind scene.Kind, class string) int {
	i := len(b.Boxes)
	x := scene.Box{ID: fmt.Sprint("b", i), Name: fmt.Sprint("x.", i), Kind: kind, Class: class, Parent: parent, Icon: -1}
	if kind == scene.Node {
		x.W, x.H, x.Body = 120, 140, scene.Rect{W: 120, H: 120}
	} else {
		x.Pad = 30
	}
	b.Boxes = append(b.Boxes, x)
	if parent >= 0 {
		b.Boxes[parent].Children = append(b.Boxes[parent].Children, i)
	}
	return i
}

func (b *builder) edge(kind scene.EdgeKind, from, to int) {
	b.Edges = append(b.Edges, scene.Edge{ID: fmt.Sprint("e", len(b.Edges)), Kind: kind, From: from, To: to, Width: 2.5})
}

func lay(t *testing.T, e layout.Engine, s *scene.Scene) *layout.Geometry {
	t.Helper()
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	g, err := e.Layout(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}
	if m := measure.Of(s, g); m.Escapes+m.Overlaps > 0 {
		t.Errorf("%+v", m)
	}
	return g
}

// A hub is between its spokes, whichever comes first in the scene and whatever
// leads to them, and the peered networks are neighbours.
func TestHubIsInTheMiddle(t *testing.T) {
	t.Parallel()
	for _, e := range strict() {
		for hub := range 3 {
			hubInTheMiddle(t, e, hub)
		}
	}
}

func hubInTheMiddle(t *testing.T, e layout.Engine, hub int) {
	t.Helper()
	b := &builder{}
	var vnets, vms []int
	for range 3 { // a network in a resource group each
		group := b.box(-1, scene.Container, "ResourceGroup")
		vnet := b.box(group, scene.Container, "VNetGroup")
		vnets, vms = append(vnets, vnet), append(vms, b.box(vnet, scene.Node, ""))
	}
	for i := range 3 {
		if i != hub {
			b.edge(scene.GroupLink, vnets[hub], vnets[i])
			b.edge(scene.Flow, vms[i], vms[hub]) // would put the hub below
		}
	}
	g := lay(t, e, &b.Scene)
	x := func(i int) float64 { return g.Boxes[vnets[i]].X }
	left, right := (hub+1)%3, (hub+2)%3
	if x(left) > x(right) {
		left, right = right, left
	}
	if x(left) >= x(hub) || x(hub) >= x(right) {
		t.Errorf("hub %d at %g, spokes at %g and %g", hub, x(hub), x(left), x(right))
	}
	for _, i := range []int{left, right} {
		if a, b := g.Boxes[vnets[hub]], g.Boxes[vnets[i]]; min(a.Bottom(), b.Bottom()) <= max(a.Y, b.Y) {
			t.Errorf("hub %d is not beside spoke %d", hub, i)
		}
	}
}

// chain is a cloud with a chain of nodes in it.
func chain(n int, class string) *scene.Scene {
	b := &builder{}
	cloud := b.box(-1, scene.Container, class)
	last := b.box(-1, scene.Node, "") // outside
	for range n {
		i := b.box(cloud, scene.Node, "")
		b.edge(scene.Flow, last, i)
		last = i
	}
	return &b.Scene
}

// A long chain goes on in a second column, with one line from the end of the
// first to the start of the second.
func TestFold(t *testing.T) {
	t.Parallel()
	for _, e := range strict() {
		t.Run(e.Name(), func(t *testing.T) {
			t.Parallel()
			folds(t, e)
		})
	}
}

func folds(t *testing.T, e layout.Engine) {
	t.Helper()
	s := chain(16, "AWSGroup")
	g := lay(t, e, s)
	if layout.Tall(s, g) && g.H > 16*200*0.7 {
		t.Errorf("the page is %g x %g", g.W, g.H)
	}
	unrouted := 0
	for _, r := range g.Routes {
		if len(r.Points) == 0 {
			unrouted++
		}
	}
	if e.Name() == "elk" && unrouted != 1 {
		t.Errorf("%d lines are left for the router, want 1", unrouted)
	}
	columns := map[float64][]int{}
	for i, b := range s.Boxes {
		if b.Parent == 0 {
			columns[g.Boxes[i].X] = append(columns[g.Boxes[i].X], i)
		}
	}
	if len(columns) != 2 {
		t.Fatalf("%d columns", len(columns))
	}
	for _, c := range columns {
		if !slices.IsSortedFunc(c, func(a, b int) int { return int(g.Boxes[a].Y - g.Boxes[b].Y) }) {
			t.Error("a column is not in order")
		}
	}
	// What is short enough stays in one column, and so does a zone.
	for name, s := range map[string]*scene.Scene{"short": chain(3, "AWSGroup"), "zone": chain(16, "AvailabilityZone")} {
		if _, ok := layout.FoldTall(s, lay(t, e, s)); ok {
			t.Errorf("%s is folded", name)
		}
	}
}
