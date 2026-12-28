package adjust

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/0xnyn/gocasso/internal/scene"
)

// The index leaves nothing out that is near, and what it finds is sorted.
func TestIndex(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // a repeatable test
	some := func(size float64) scene.Rect {
		return scene.Rect{X: r.Float64()*1000 - 500, Y: r.Float64() * 400, W: r.Float64() * size, H: r.Float64() * size}
	}
	rects := make([]scene.Rect, 200)
	for i := range rects {
		rects[i] = some(100)
	}
	rects[7] = scene.Rect{}
	x := newIndex(rects)
	extra := scene.Rect{X: 10, Y: 10, W: 300, H: 1}
	x.add(3, extra)
	x.remove(3, extra)
	for range 500 {
		q := some(200)
		found := x.near(q)
		if !slices.IsSorted(found) || len(slices.Compact(slices.Clone(found))) != len(found) {
			t.Fatalf("found %v", found)
		}
		for i, o := range rects {
			if o.Overlaps(q, 0) && !slices.Contains(found, int32(i)) {
				t.Fatalf("%v at %v is not found near %v", i, o, q)
			}
		}
	}
	if len(newIndex(nil).near(some(10))) != 0 {
		t.Error("an empty index finds something")
	}
}

// Entries come out by their guess, up to the size of a slot.
func TestQueue(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(3, 4)) //nolint:gosec // a repeatable test
	var q queue
	for range 2 {
		q.reset(0)
		for i := range 1000 {
			q.push(0, r.Float64()*5000, int32(i))
		}
		last := 0.0
		for n := range 1000 {
			e := q.pop()
			if e.guess < last-slot || q.least() > e.guess {
				t.Fatalf("entry %d has %g after %g; the least is %g", n, e.guess, last, q.least())
			}
			last = max(last, e.guess)
		}
		if q.size != 0 {
			t.Errorf("%d are left", q.size)
		}
	}
}
