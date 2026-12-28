package layered

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/layout/adjust"
	"github.com/0xnyn/gocasso/internal/scene"
)

const name = "layered"

// Engine is the layout engine. It is safe for concurrent use.
type Engine struct{}

// Name is layered.
func (Engine) Name() string { return name }

// passes is how often a plan is laid out, to know where lines lead.
const passes = 4

// Up to this size lines are routed to compare plans. In a larger graph that takes
// too long: there, fewer plans are tried, by the distances between the ends of
// lines, and package adjust routes the best.
const (
	mostEdges = 150
	mostBoxes = 300
)

func large(s *scene.Scene) bool { return len(s.Edges) > mostEdges || len(s.Boxes) > mostBoxes }

// mostRoom is how often a picture with a flaw gets more space.
const mostRoom = 4

// picture is a finished attempt.
type picture struct {
	plan
	g      *layout.Geometry
	places []scene.Rect // of the boxes, as in g
	cost   cost
}

// drawer draws plans of one scene, several at a time.
type drawer struct {
	s       *scene.Scene
	routers []adjust.Router // one for each worker
	seen    []picture
}

// mostWorkers is how many plans are drawn at the same time, if there are as many
// processors. Each needs its own memory.
const mostWorkers = 4

// try draws plans. The result does not depend on how many workers there are. When
// the time is over, it draws no more than the first; the others have a cost that is
// never better.
func (d *drawer) try(ctx context.Context, plans ...plan) ([]picture, error) {
	out, errs := make([]picture, len(plans)), make([]error, len(plans))
	var next atomic.Int32
	work := func(r *adjust.Router) {
		for {
			i := int(next.Add(1)) - 1
			switch {
			case i >= len(plans):
				return
			case i > 0 && layout.Late(ctx):
				out[i] = picture{plan: plans[i], cost: cost{broken: math.MaxInt}}
			default:
				out[i], errs[i] = d.draw(ctx, plans[i], r)
			}
		}
	}
	var wg sync.WaitGroup
	crashes := make([]any, len(d.routers))
	for i := 1; i < min(len(plans), len(d.routers)); i++ {
		wg.Go(func() {
			// Whoever called can recover from a panic only in its own goroutine.
			defer func() { crashes[i] = recover() }()
			work(&d.routers[i])
		})
	}
	work(&d.routers[0])
	wg.Wait()
	for _, p := range crashes {
		if p != nil {
			panic(p)
		}
	}
	for _, x := range out {
		if x.g != nil && !slices.ContainsFunc(d.seen, func(o picture) bool { return slices.Equal(o.places, x.places) }) {
			d.seen = append(d.seen, x)
		}
	}
	return out, errors.Join(errs...)
}

// draw draws one plan. Many place the boxes as another did, and routing takes
// longest.
func (d *drawer) draw(ctx context.Context, p plan, r *adjust.Router) (picture, error) {
	g, err := place(ctx, d.s, p)
	if err != nil {
		return picture{}, err
	}
	if i := slices.IndexFunc(d.seen, func(o picture) bool { return slices.Equal(o.places, g.Boxes) }); i >= 0 {
		o := d.seen[i]
		o.plan = p
		return o, nil
	}
	return route(ctx, d.s, p, g, r)
}

// Layout implements [layout.Engine]. In the result of a
// large scene edges have no route.
func (Engine) Layout(ctx context.Context, s *scene.Scene) (*layout.Geometry, error) {
	if len(s.Boxes) == 0 {
		return layout.New(name, s), nil
	}
	d := &drawer{s: s, routers: make([]adjust.Router, min(mostWorkers, runtime.GOMAXPROCS(0)))}
	first := plan{unranked: layout.Unranked(s, true), ordered: true, pull: 0.3}
	flat := first
	flat.unranked = layout.Unranked(s, false)
	plans := []plan{first}
	if !slices.Equal(first.unranked, flat.unranked) {
		plans = append(plans, flat)
	}
	found, err := d.try(ctx, plans...)
	if err != nil {
		return nil, err
	}
	best := found[0]
	for _, o := range found[1:] {
		best.improve(o, flatter)
	}
	if !large(s) {
		err = d.search(ctx, &best)
	} else if f, ok := layout.FoldTall(s, best.g); ok && !layout.Late(ctx) {
		if found, err = d.try(ctx, best.fold(s, f)); err == nil {
			best.improve(found[0], 1.03)
		}
	}
	if err != nil {
		return nil, err
	}
	return best.g, best.g.Check(s)
}

// Tiers in one column are the more familiar picture, so another must be clearly
// better: by this factor. That also keeps small changes from turning the picture.
const flatter = 1.15

// improve replaces a picture by another if that is better, even if its cost is
// multiplied by a factor, and reports whether it did.
func (best *picture) improve(other picture, factor float64) bool {
	if factor*other.cost.against(best.cost) >= 1 {
		return false
	}
	*best = other
	return true
}

// starts is from how many other orders the search for one with few crossings
// begins, if there are more than fewCrossings.
const (
	starts       = 8
	fewCrossings = 2
)

// search varies the plan of a picture and keeps the best.
func (d *drawer) search(ctx context.Context, best *picture) error {
	s := d.s
	for range mostFolds {
		if readable(s, best.g) {
			break
		}
		folds, err := shorter(ctx, s, best.plan, best.g)
		if err != nil {
			return err
		}
		found, err := d.try(ctx, folds...)
		if err != nil {
			return err
		}
		better := false
		for _, o := range found {
			better = best.improve(o, 1.03) || better
		}
		if !better {
			break
		}
	}
	if err := d.alignZones(ctx, best); err != nil {
		return err
	}
	changes := []func(*plan){
		func(p *plan) { p.wrap = !p.wrap },
		func(p *plan) { p.pull = 1 },
		func(p *plan) { p.pull = 0.05 },
		func(p *plan) { p.median = true },
	}
	for i := range uint64(starts) {
		changes = append(changes, func(p *plan) { p.start = i + 1 })
	}
	enough := func(i int) bool { return i >= len(changes)-starts && best.cost.crossings <= fewCrossings }
	for i := 0; i < len(changes) && !enough(i) && !layout.Late(ctx); {
		// Each change is to the best plan so far. As a rule that stays the same, so
		// the next ones are drawn at the same time, and again if it did not.
		var next []plan
		for _, change := range changes[i:min(len(changes), i+len(d.routers))] {
			p := best.plan
			change(&p)
			next = append(next, p)
		}
		found, err := d.try(ctx, next...)
		if err != nil {
			return err
		}
		for _, o := range found {
			if enough(i) {
				break
			}
			if i++; best.improve(o, 1.01) {
				break
			}
		}
	}
	// People look for zone a before zone b. That is worth a slightly larger
	// page and a few crossings.
	const larger, tangled = 1.1, 1.1
	if len(layout.Rows(s)) > 0 && !layout.Late(ctx) {
		p := best.plan
		p.ordered = false
		found, err := d.try(ctx, p)
		if err != nil {
			return err
		}
		other := found[0]
		if a, b := best.cost, other.cost; b.against(a) < 1 &&
			(a.page > larger*b.page || float64(a.crossings) > float64(tangled*float64(b.crossings))+2) {
			*best = other
		}
	}
	// What must not be is as a rule a matter of space.
	for range mostRoom {
		if best.cost.broken == 0 || layout.Late(ctx) {
			break
		}
		p := best.plan
		p.room += layout.NodeGap / 2
		found, err := d.try(ctx, p)
		if err != nil {
			return err
		}
		other := found[0]
		if other.cost.broken < best.cost.broken {
			*best = other
		} else {
			best.room = p.room
		}
	}
	return nil
}

// How much worse a picture may be in which zones with the same content are
// arranged alike: in the size of the page, and in crossings, of which a few more
// are always allowed.
const (
	twinLarger  = 1.1
	twinTangled = 1.15
	twinMore    = 2
)

// alignZones arranges zones with the same content alike, if there are any and the
// picture does not get much worse. It tries each zone as the model for the others.
func (d *drawer) alignZones(ctx context.Context, best *picture) error {
	most := 0
	for _, group := range alike(newTree(d.s, best.plan)) {
		most = max(most, len(group))
	}
	if most == 0 {
		return nil
	}
	var plans []plan
	for leader := range most {
		for _, mirror := range []bool{false, true} {
			p := best.plan
			p.twins = twins{true, leader, mirror}
			plans = append(plans, p)
		}
	}
	list, err := d.try(ctx, plans...)
	if err != nil {
		return err
	}
	found := &list[0]
	for i := range list {
		if list[i].cost.against(found.cost) < 1 {
			found = &list[i]
		}
	}
	if acceptable(found.cost, best.cost) {
		*best = *found
	}
	return nil
}

// acceptable reports whether a picture with zones alike may replace another.
func acceptable(a, b cost) bool {
	return a.broken <= b.broken && (a.against(b) < 1 ||
		a.page <= twinLarger*b.page && float64(a.crossings) <= float64(twinTangled*float64(b.crossings))+twinMore)
}

// Of the ways to make a page shorter, so many are drawn without lines, so many of
// these with lines, and so many are used together.
const (
	mostDrafts = 24
	mostRouted = 4
	mostFolds  = 3
)

// readable reports whether a page can be read as it is: it is small, or not much
// higher than wide.
func readable(s *scene.Scene, g *layout.Geometry) bool {
	const high = 2400 // points; on a screen it is half as many pixels
	_, h := layout.Page(s, g)
	return h <= high || !layout.Tall(s, g)
}

// fold adds a fold to a plan.
func (p plan) fold(s *scene.Scene, f layout.Fold) plan {
	p.folds = append(slices.Clone(p.folds), f)
	p.unranked = layout.Across(s, f, p.unranked)
	return p
}

// shorter returns the plans that promise to make a page shorter, the best first.
func shorter(ctx context.Context, s *scene.Scene, p plan, g *layout.Geometry) ([]plan, error) {
	type draft struct {
		plan
		cost cost
	}
	var list []draft
	for _, f := range layout.Columns(s, g) {
		if slices.ContainsFunc(p.folds, func(o layout.Fold) bool { return o.Box == f.Box }) {
			continue // a container has two columns at most
		}
		if len(list) == mostDrafts || layout.Late(ctx) {
			break
		}
		x := p.fold(s, f)
		g, err := place(ctx, s, x)
		if err != nil {
			return nil, err
		}
		list = append(list, draft{x, guess(s, g)})
	}
	slices.SortStableFunc(list, func(a, b draft) int { return cmp.Compare(a.cost.weight(), b.cost.weight()) })
	var out []plan
	for _, x := range list[:min(mostRouted, len(list))] {
		out = append(out, x.plan)
	}
	return out, nil
}

// weight is a number to sort costs by: how a picture compares with one of common size.
func (c cost) weight() float64 { return c.against(cost{page: 1000, length: 10000}) }

// place lays a scene out, without lines.
func place(ctx context.Context, s *scene.Scene, p plan) (*layout.Geometry, error) {
	t := newTree(s, p)
	t.late = func() bool { return layout.Late(ctx) }
	for pass := range passes {
		if pass > 0 {
			t.remember()
		}
		if pass > 0 && layout.Late(ctx) {
			break
		}
		for _, c := range t.order {
			if err := layout.Stopped(ctx); err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			t.arrange(c)
		}
	}
	return t.geometry(), nil
}

// route draws the lines of a scene whose boxes are placed.
func route(ctx context.Context, s *scene.Scene, p plan, g *layout.Geometry, r *adjust.Router) (picture, error) {
	if large(s) {
		return picture{p, g, g.Boxes, guess(s, g)}, nil
	}
	adjust.PlaceTitles(s, g)
	if err := r.Reroute(ctx, s, g); err != nil {
		return picture{}, fmt.Errorf("%s: %w", name, err)
	}
	adjust.PlaceLabels(ctx, s, g)
	return picture{p, g, g.Boxes, rate(s, g)}, nil
}

// cost is what is compared of two pictures.
type cost struct {
	page      float64 // height of the smallest page of common proportions
	length    float64 // of all lines
	tangle    float64 // crossings and bends
	crossings int
	tall      bool
	broken    int // lines without a way, or across a caption, and labels that cover something
}

func ratePage(s *scene.Scene, g *layout.Geometry) cost {
	const proportions = 1.5
	w, h := layout.Page(s, g)
	return cost{page: max(w/proportions, h), tall: layout.Tall(s, g)}
}

// guess rates a picture whose lines have no routes yet.
func guess(s *scene.Scene, g *layout.Geometry) cost {
	c := ratePage(s, g)
	for _, e := range s.Edges {
		a, b := g.Boxes[e.From].Center(), g.Boxes[e.To].Center()
		c.length += math.Abs(a.X-b.X) + math.Abs(a.Y-b.Y)
	}
	return c
}

func rate(s *scene.Scene, g *layout.Geometry) cost {
	const bend, crossing = 1, 4
	c := ratePage(s, g)
	c.crossings = layout.Crossings(g)
	c.tangle = crossing * float64(c.crossings)
	for i, r := range g.Routes {
		c.broken += covers(s, g, r)
		if squashed(&s.Edges[i], r.Points) {
			c.broken++
		}
		c.tangle += bend * float64(max(0, len(r.Points)-2))
		for k := 1; k < len(r.Points); k++ {
			dx, dy := math.Abs(r.Points[k].X-r.Points[k-1].X), math.Abs(r.Points[k].Y-r.Points[k-1].Y)
			c.length += dx + dy
			if dx > 0.5 && dy > 0.5 {
				c.broken++
			}
		}
	}
	return c
}

// against is less than 1 if c is better than another picture of the scene.
func (c cost) against(o cost) float64 {
	if c.broken != o.broken {
		if c.broken < o.broken {
			return 0
		}
		return math.Inf(1)
	}
	ratio := func(a, b, some float64) float64 { return (a + some) / (b + some) }
	tangle := fifthRoot(ratio(c.tangle, o.tangle, 10))
	r := math.Sqrt(ratio(c.page, o.page, 1)) * fifthRoot(ratio(c.length, o.length, 1000)) * tangle * tangle
	if c.tall != o.tall {
		if c.tall {
			return r * 1.15
		}
		return r / 1.15
	}
	return r
}

// fifthRoot is the fifth root of a positive number, by Newton's method. Unlike
// math.Pow it has the same last digit on every processor, and so on all of them
// the same picture is the best.
func fifthRoot(x float64) float64 {
	root := max(1, x) // not below the root, so each step goes down until there is no better number
	for {
		next := (float64(4*root) + x/(root*root*root*root)) / 5
		if next >= root {
			return root
		}
		root = next
	}
}

// squashed reports whether an arrowhead follows a bend without the room it needs.
func squashed(e *scene.Edge, p []scene.Point) bool {
	short := func(a, b scene.Point) bool {
		return math.Abs(a.X-b.X)+math.Abs(a.Y-b.Y) < e.HeadRoom()-0.5
	}
	n := len(p)
	return n > 2 && (short(p[n-1], p[n-2]) || e.Both && short(p[0], p[1]))
}

// covers counts the captions that a line crosses, the borders it runs along, and
// the nodes and captions that its label is on.
func covers(s *scene.Scene, g *layout.Geometry, r layout.Route) int {
	n := 0
	for i, title := range g.Titles {
		if b := &s.Boxes[i]; b.Kind == scene.Container && b.Style.Visible() && bordered(g.Boxes[i], r.Points) {
			n++
		}
		if s.Boxes[i].Kind == scene.Node {
			if r.Label.Overlaps(g.Boxes[i], 0.5) {
				n++
			}
			continue
		}
		if title.Empty() {
			continue
		}
		if r.Label.Overlaps(title, 0.5) {
			n++
		}
		for k := 1; k < len(r.Points); k++ {
			if title.Hits(r.Points[k-1], r.Points[k]) {
				n++
				break
			}
		}
	}
	return n
}

// bordered reports whether a line runs so close along the border of a container
// that it seems to be a part of it.
func bordered(r scene.Rect, points []scene.Point) bool {
	const gap, seen = layout.BorderGap - 0.5, 20
	for k := 1; k < len(points); k++ {
		if layout.AlongBorder(r, points[k-1], points[k], gap) > seen {
			return true
		}
	}
	return false
}
