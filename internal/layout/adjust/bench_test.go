package adjust_test

import (
	"fmt"
	"testing"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/layout/adjust"
	"github.com/0xnyn/gocasso/internal/layout/measure"
	"github.com/0xnyn/gocasso/internal/scene"
)

// networks is a page of networks in rows of six, each with two zones of eight
// nodes. The lines go from zone to zone, some to the next network, and one to
// each network from the users in the corner; no engine has routed them.
func networks(n int) (*scene.Scene, *layout.Geometry) {
	var boxes []placed
	var edges []scene.Edge
	add := func(parent int, container bool, x, y, w, h float64) int {
		boxes = append(boxes, placed{parent, container, scene.Rect{X: x, Y: y, W: w, H: h}})
		return len(boxes) - 1
	}
	users := add(-1, false, -400, -400, 160, 150)
	last := -1
	for k := range n {
		x, y := float64(k%6)*1300, float64(k/6)*1200
		vpc := add(-1, true, x, y, 1200, 1100)
		var nodes [2][]int
		for z := range 2 {
			left := x + 40 + float64(z)*570
			zone := add(vpc, true, left, y+80, 540, 980)
			for i := range 8 {
				nodes[z] = append(nodes[z], add(zone, false, left+50+float64(i%2)*240, y+150+float64(i/2)*230, 160, 150))
			}
		}
		for i := range 8 {
			edges = append(edges, scene.Edge{From: nodes[0][i], To: nodes[1][(3*i+1)%8], Width: 2.5})
		}
		if last >= 0 {
			edges = append(edges, scene.Edge{From: last, To: nodes[0][2], Width: 2.5})
		}
		edges = append(edges, scene.Edge{From: users, To: nodes[0][0], Width: 2.5})
		last = nodes[1][5]
	}
	for i := range edges {
		edges[i].ID = fmt.Sprint("e", i)
	}
	return setup(boxes, edges...)
}

func BenchmarkReroute(b *testing.B) {
	for _, n := range []int{6, 24} {
		s, g := networks(n)
		b.Run(fmt.Sprint(len(s.Boxes)), func(b *testing.B) {
			b.ReportAllocs()
			var out *layout.Geometry
			for range b.N {
				var err error
				if out, err = adjust.Finish(b.Context(), s, g); err != nil {
					b.Fatal(err)
				}
			}
			m := measure.Of(s, out)
			b.ReportMetric(float64(m.Crossings), "crossings")
			b.ReportMetric(float64(m.Bends), "bends")
			b.ReportMetric(m.Length, "length")
		})
	}
}
