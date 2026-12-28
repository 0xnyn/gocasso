package layered

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/layout/adjust"
	"github.com/0xnyn/gocasso/internal/layout/measure"
	"github.com/0xnyn/gocasso/internal/scene"
)

type builder struct{ scene.Scene }

func (b *builder) box(parent int, class string) int {
	i := len(b.Boxes)
	x := scene.Box{ID: fmt.Sprint("b", i), Name: fmt.Sprint("x.", i), Class: class, Parent: parent, Icon: -1}
	if class == "" {
		x.W, x.H, x.Body = 120, 140, scene.Rect{W: 120, H: 120}
	} else {
		x.Kind, x.Pad = scene.Container, 30
	}
	b.Boxes = append(b.Boxes, x)
	if parent >= 0 {
		b.Boxes[parent].Children = append(b.Boxes[parent].Children, i)
	}
	return i
}

func (b *builder) edge(from, to int) {
	b.Edges = append(b.Edges, scene.Edge{ID: fmt.Sprint("e", len(b.Edges)), From: from, To: to, Width: 2.5})
}

func lay(t *testing.T, s *scene.Scene) *layout.Geometry {
	t.Helper()
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	g, err := Engine{}.Layout(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}
	if m := measure.Of(s, g); m.Escapes+m.Overlaps+m.Unrouted+m.ThroughNode+m.ThroughBox > 0 {
		t.Errorf("%+v", m)
	}
	return g
}

// A line that goes into nested containers is straight, although its end is not
// in the middle of any of them.
func TestStraightIntoContainers(t *testing.T) {
	t.Parallel()
	b := &builder{}
	users := b.box(-1, "")
	vpc := b.box(-1, "VPCgroup")
	subnet := b.box(vpc, "SubnetGroup")
	web := b.box(subnet, "")
	b.box(subnet, "")
	b.box(subnet, "")
	b.edge(users, web)
	g := lay(t, &b.Scene)
	if p := g.Routes[0].Points; len(p) != 2 || math.Abs(p[0].X-p[1].X) > 0.01 {
		t.Errorf("the line runs %v", p)
	}
}

// What is in a container is sorted by where its lines lead outside of it.
func TestOutsideSortsInside(t *testing.T) {
	t.Parallel()
	b := &builder{}
	var top, inner []int
	for range 3 {
		top = append(top, b.box(-1, ""))
	}
	vpc := b.box(-1, "VPCgroup")
	for range 3 {
		inner = append(inner, b.box(vpc, ""))
	}
	last := -1
	for i, v := range top { // the upper row has an order of its own
		w := b.box(-1, "")
		b.edge(w, v)
		if last >= 0 {
			b.edge(last, v)
		}
		last = w
		b.edge(v, inner[2-i])
	}
	if n := layout.Crossings(lay(t, &b.Scene)); n > 0 {
		t.Errorf("%d lines cross", n)
	}
}

// Lines that go round in circles, and to and fro, end in some order.
func TestCircles(t *testing.T) {
	t.Parallel()
	b := &builder{}
	for range 5 {
		b.box(-1, "")
	}
	for i := range 5 {
		b.edge(i, (i+1)%5)
		b.edge((i+1)%5, i)
	}
	lay(t, &b.Scene)
}

func TestNothing(t *testing.T) {
	t.Parallel()
	if _, err := (Engine{}).Layout(t.Context(), &scene.Scene{}); err != nil {
		t.Error(err)
	}
	b := &builder{}
	b.box(-1, "VPCgroup") // without content
	b.box(-1, "")
	lay(t, &b.Scene)
}

func TestCancelled(t *testing.T) {
	t.Parallel()
	b := &builder{}
	b.edge(b.box(-1, ""), b.box(-1, ""))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := (Engine{}).Layout(ctx, &b.Scene); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v", err)
	}
}

// countdown is cancelled after it has been asked some times, by any goroutine.
type countdown struct {
	context.Context
	left atomic.Int64
}

func (c *countdown) Err() error {
	if c.left.Add(-1) < 0 {
		return context.Canceled
	}
	return nil
}

// A layout stops wherever it is, and says why.
func TestCancelledOnTheWay(t *testing.T) {
	t.Parallel()
	b := &builder{}
	vpc := b.box(-1, "VPCgroup")
	for range 6 {
		b.box(vpc, "")
	}
	for i := range 5 {
		b.edge(1+i, 2+i)
		b.edge(1, 2+i)
	}
	for n := 0; ; n++ {
		ctx := &countdown{Context: t.Context()}
		ctx.left.Store(int64(n))
		_, err := Engine{}.Layout(ctx, &b.Scene)
		if err == nil {
			if n < 10 {
				t.Errorf("asked only %d times", n)
			}
			return
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("after %d: %v", n, err)
		}
	}
}

// Every arc leads down, and no layer is empty.
func TestRanks(t *testing.T) {
	t.Parallel()
	for seed := range uint64(200) {
		r := rand.New(rand.NewPCG(seed, 1)) //nolint:gosec // a repeatable test
		n := 2 + r.IntN(12)
		c, s := &cell{}, &scene.Scene{}
		for i := range n {
			c.kids = append(c.kids, &cell{box: i})
			s.Boxes = append(s.Boxes, scene.Box{Parent: -1, W: 1, H: 1})
		}
		for range r.IntN(3 * n) {
			a, b := r.IntN(n), r.IntN(n)
			if a < b { // no circles
				c.links = append(c.links, link{from: a, to: b, ranked: true})
			}
		}
		for _, wrap := range []bool{false, true} {
			rank, _ := c.ranks(wrap, s)
			for _, l := range c.links {
				if rank[l.from] >= rank[l.to] {
					t.Errorf("seed %d, wrap %t: %d -> %d in layers %v", seed, wrap, l.from, l.to, rank)
				}
			}
			for l := range slices.Max(rank) {
				if !slices.Contains(rank, l) {
					t.Errorf("seed %d, wrap %t: layer %d is empty: %v", seed, wrap, l, rank)
				}
			}
		}
	}
}

func TestInversions(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(1, 1)) //nolint:gosec // a repeatable test
	for n := range 30 {
		list := make([]float64, n)
		for i := range list {
			list[i] = float64(r.IntN(10))
		}
		want := 0
		for i := range list {
			for j := range i {
				if list[j] > list[i] {
					want++
				}
			}
		}
		if got := inversions(list, make([]float64, n)); got != want || !slices.IsSorted(list) {
			t.Errorf("%d inversions, want %d; sorted: %v", got, want, list)
		}
	}
}

func TestPermute(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	list := []int{0, 1, 2, 3}
	permute(list, func(p []int) { seen[fmt.Sprint(p)] = true })
	if len(seen) != 24 || !slices.IsSorted(list) {
		t.Errorf("%d orders, then %v", len(seen), list)
	}
}

// A large scene is compared without routes, and package adjust makes them.
func TestLarge(t *testing.T) {
	t.Parallel()
	b := &builder{}
	last := -1
	for range 40 {
		vpc := b.box(-1, "VPCgroup")
		for range 2 {
			subnet := b.box(vpc, "SubnetGroup")
			for range 3 {
				i := b.box(subnet, "")
				if last >= 0 {
					b.edge(last, i)
				}
				last = i
			}
		}
	}
	if !large(&b.Scene) {
		t.Fatal("the scene is not large")
	}
	g, err := Engine{}.Layout(t.Context(), &b.Scene)
	if err != nil {
		t.Fatal(err)
	}
	if g, err = adjust.Finish(t.Context(), &b.Scene, g); err != nil {
		t.Fatal(err)
	}
	if m := measure.Of(&b.Scene, g); m.Escapes+m.Overlaps+m.Unrouted+m.ThroughNode+m.ThroughBox > 0 {
		t.Errorf("%+v", m)
	}
}

// complete has two groups of n boxes, with a line from each of the one to each of the other.
func complete(n int) *scene.Scene {
	b := &builder{}
	for range 2 * n {
		b.box(-1, "")
	}
	for i := range n {
		for k := range n {
			b.edge(i, n+k)
		}
	}
	return &b.Scene
}

// In a dense graph lines cannot keep clear of each other, but they do of all else.
func TestDense(t *testing.T) {
	t.Parallel()
	s := complete(20)
	g, err := Engine{}.Layout(t.Context(), s)
	if err == nil {
		g, err = adjust.Finish(t.Context(), s, g)
	}
	if err != nil {
		t.Fatal(err)
	}
	m := measure.Of(s, g)
	t.Logf("%d crossings, %d bends on other lines, %d pairs of lines on each other", m.Crossings, m.Touching, m.Overlaid)
	if m.Unrouted+m.Detached+m.Diagonal+m.ThroughNode+m.ThroughBox+m.ThroughTitle+m.Squashed+m.Bordered > 0 {
		t.Errorf("%+v", m)
	}
}

// When the time is over, there is a picture all the same; not when it was cancelled.
func TestLate(t *testing.T) {
	t.Parallel()
	s := complete(12)
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	g, err := Engine{}.Layout(ctx, s)
	if err == nil {
		g, err = adjust.Finish(ctx, s, g)
	}
	if err != nil {
		t.Fatal(err)
	}
	if m := measure.Of(s, g); !g.Hurried || m.Unrouted+m.Detached+m.Escapes+m.Overlaps > 0 {
		t.Errorf("hurried %t: %+v", g.Hurried, m)
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if _, err := (Engine{}).Layout(ctx, s); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}
