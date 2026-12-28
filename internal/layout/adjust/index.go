package adjust

import (
	"math"
	"slices"

	"github.com/0xnyn/gocasso/internal/scene"
)

// index finds rectangles near a place without looking at all of them: the page
// is divided into tiles, each with a list of what reaches into it.
type index struct {
	area       scene.Rect
	size       float64 // of a tile
	cols, rows int
	tiles      [][]int32
	seen       []int32 // the query in which a rectangle was found last
	query      int32
	found      []int32
}

func newIndex(rects []scene.Rect) *index {
	x := &index{seen: make([]int32, len(rects))}
	for _, r := range rects {
		x.area = x.area.Union(r)
	}
	// About as many tiles as rectangles.
	x.size = max(1, math.Sqrt(x.area.W*x.area.H/float64(max(1, len(rects)))))
	x.cols, x.rows = int(x.area.W/x.size)+1, int(x.area.H/x.size)+1
	x.tiles = make([][]int32, x.cols*x.rows)
	for i, r := range rects {
		if !r.Empty() {
			x.add(i, r)
		}
	}
	return x
}

func (x *index) add(i int, r scene.Rect) {
	x.visit(r, func(t int) { x.tiles[t] = append(x.tiles[t], int32(i)) }) //nolint:gosec // far fewer boxes
}

// remove undoes one call of add.
func (x *index) remove(i int, r scene.Rect) {
	x.visit(r, func(t int) {
		list := x.tiles[t]
		if k := slices.Index(list, int32(i)); k >= 0 { //nolint:gosec // as above
			list[k] = list[len(list)-1]
			x.tiles[t] = list[:len(list)-1]
		}
	})
}

func (x *index) visit(r scene.Rect, tile func(t int)) {
	at := func(v, from float64, n int) int { return min(n-1, max(0, int(math.Floor((v-from)/x.size)))) }
	x0, x1 := at(r.X, x.area.X, x.cols), at(r.Right(), x.area.X, x.cols)
	for row := at(r.Y, x.area.Y, x.rows); row <= at(r.Bottom(), x.area.Y, x.rows); row++ {
		for col := x0; col <= x1; col++ {
			tile(row*x.cols + col)
		}
	}
}

// near returns the rectangles that may touch an area, in ascending order. The
// result is valid until the next call.
func (x *index) near(r scene.Rect) []int32 {
	x.query++
	x.found = x.found[:0]
	x.visit(r, func(t int) {
		for _, i := range x.tiles[t] {
			if x.seen[i] != x.query {
				x.seen[i] = x.query
				x.found = append(x.found, i)
			}
		}
	})
	slices.Sort(x.found)
	return x.found
}

// span is the area around a segment.
func span(a, b scene.Point) scene.Rect {
	return scene.Rect{X: min(a.X, b.X), Y: min(a.Y, b.Y), W: math.Abs(a.X - b.X), H: math.Abs(a.Y - b.Y)}
}
