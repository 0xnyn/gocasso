package layered

import (
	"cmp"
	"math"
	"math/rand/v2"
	"slices"

	"github.com/0xnyn/gocasso/internal/layout"
)

// vertex is a kid in its layer, or the place where a long line passes one.
type vertex struct {
	kid int // or -1
	w   float64
	x   float64
	// want is where the vertex would like to be, with a weight.
	want, weight float64
}

// piece is the part of a line between two layers next to each other.
type piece struct {
	u, v     int // the upper and the lower vertex
	du, dv   float64
	straight float64 // how much it matters that it is
	label    float64 // height of the label
}

// pull is a wish to have one point of a vertex at a place: that of another
// vertex of the cell, or a fixed one.
type pull struct {
	v, other int // other is -1 for a fixed place
	d, at    float64
	weight   float64
}

// sheet is a cell while its kids are sorted and moved.
type sheet struct {
	c       *cell
	v       []vertex
	layers  [][]int
	up      [][]int // pieces above each vertex
	down    [][]int
	pieces  []piece
	pulls   []pull
	pulling [][]int // pulls of each vertex
	alone   bool    // kids with lines to others do not feel what is outside
	median  bool
	start   uint64
	late    func() bool
}

const sweeps = 12

// arrange places the kids of a cell, whose sizes are known.
func (t *tree) arrange(c *cell) {
	switch {
	case c.row:
		t.arrangeRow(c)
	default:
		t.arrangeLayers(c)
	}
	// Room around it.
	w, h := 0.0, 0.0
	for _, k := range c.kids {
		w, h = max(w, k.x+k.w), max(h, k.y+k.h)
	}
	c.w = max(w+2*c.side, c.least)
	if c.box >= 0 {
		c.w = max(c.w, t.s.Boxes[c.box].W)
	}
	c.h = h + c.top + c.bottom
	for _, k := range c.kids {
		k.x += float64((c.w - w) / 2)
		k.y += c.top
	}
}

// arrangeRow puts the kids side by side. If they may change places, it tries all
// orders and takes the one with the shortest lines.
func (t *tree) arrangeRow(c *cell) {
	order := make([]int, len(c.kids))
	for i := range order {
		order[i] = i
	}
	set := func(order []int) {
		x := 0.0
		for _, i := range order {
			c.kids[i].x = x
			x += c.kids[i].w + c.gap
		}
	}
	if c.free && len(order) > 1 {
		origin := 0.0
		if t.last != nil {
			origin = t.left(c)
		}
		type half struct {
			kid int
			d   float64
		}
		type wish struct {
			a, b half // b.kid is -1 for a fixed place
		}
		var wishes []wish
		for _, l := range c.links {
			if !l.hint {
				wishes = append(wishes, wish{half{l.from, t.offset(l.a, c.kids[l.from])}, half{l.to, t.offset(l.b, c.kids[l.to])}})
			}
		}
		if t.last != nil {
			for _, e := range c.leaves {
				wishes = append(wishes, wish{half{e.kid, t.offset(e.box, c.kids[e.kid])}, half{-1, t.last[e.other] - origin}})
			}
		}
		best, bestCost := slices.Clone(order), math.Inf(1)
		permute(order, func(p []int) {
			set(p)
			cost := 0.0
			for _, w := range wishes {
				at := w.b.d
				if w.b.kid >= 0 {
					at += c.kids[w.b.kid].x
				}
				cost += math.Abs(c.kids[w.a.kid].x + w.a.d - at)
			}
			if cost < bestCost-0.5 {
				best, bestCost = slices.Clone(p), cost
			}
		})
		order = best
	}
	set(order)
	for _, k := range c.kids {
		k.y = 0
	}
}

// permute visits all orders of a short list, the given one first.
func permute(list []int, visit func([]int)) {
	var from func(i int)
	from = func(i int) {
		if i == len(list) {
			visit(list)
			return
		}
		for j := i; j < len(list); j++ {
			x := list[j]
			copy(list[i+1:j+1], list[i:j])
			list[i] = x
			from(i + 1)
			copy(list[i:j], list[i+1:j+1])
			list[j] = x
		}
	}
	from(0)
}

func (t *tree) arrangeLayers(c *cell) {
	lead, follows := t.lead[c]
	if follows {
		c.rank = lead.ranks()
	} else {
		t.sink(c)
	}
	sh := t.sheet(c)
	sh.sort()
	if follows {
		sh.imitate(lead)
	}
	c.order = make([][]int, len(sh.layers))
	for l, layer := range sh.layers {
		for _, i := range layer {
			if v := sh.v[i].kid; v >= 0 {
				c.order[l] = append(c.order[l], v)
			}
		}
	}
	sh.straighten()
	least := math.Inf(1)
	for _, v := range sh.v {
		if v.kid >= 0 {
			least = min(least, v.x)
		}
	}
	y := 0.0
	for l, layer := range sh.layers {
		h := 0.0
		for _, i := range layer {
			if v := &sh.v[i]; v.kid >= 0 {
				k := c.kids[v.kid]
				k.x, k.y = v.x-least, y
				h = max(h, k.h)
			}
		}
		y += h + sh.channel(l)
	}
}

// channel is the space below a layer: more if many lines turn in it.
func (sh *sheet) channel(layer int) float64 {
	turns, label := 0, 0.0
	for _, i := range sh.layers[layer] {
		for _, p := range sh.down[i] {
			x := &sh.pieces[p]
			label = max(label, x.label)
			if math.Abs(sh.v[x.u].x+x.du-sh.v[x.v].x-x.dv) > 1 {
				turns++
			}
		}
	}
	return max(layout.LayerGap+sh.c.gap-layout.NodeGap, label+36) + float64(layout.LineGap/2*float64(min(max(0, turns-4), 10)))
}

func (t *tree) sheet(c *cell) *sheet {
	sh := &sheet{c: c, median: t.p.median, start: t.p.start, late: t.late}
	add := func(kid, layer int, w float64) int {
		i := len(sh.v)
		sh.v = append(sh.v, vertex{kid: kid, w: w})
		sh.layers[layer] = append(sh.layers[layer], i)
		return i
	}
	sh.layers = make([][]int, slices.Max(c.rank)+1)
	for i, k := range c.kids {
		add(i, c.rank[i], k.w) // vertex i is kid i
	}
	for _, l := range c.links {
		a, b, da, db := l.from, l.to, t.offset(l.a, c.kids[l.from]), t.offset(l.b, c.kids[l.to])
		if l.hint {
			// The kids of a grid line up at their left, whatever is in them.
			if c.rank[a] != c.rank[b] {
				sh.pulls = append(sh.pulls, pull{v: a, other: b, weight: 0.2}, pull{v: b, other: a, weight: 0.2})
			}
			continue
		}
		if c.rank[a] > c.rank[b] {
			a, b, da, db = b, a, db, da
		}
		if c.rank[a] == c.rank[b] {
			sh.pulls = append(sh.pulls, pull{v: a, other: b, d: da - db, weight: 0.3}, pull{v: b, other: a, d: db - da, weight: 0.3})
			continue
		}
		last, d := a, da
		for r := c.rank[a] + 1; r < c.rank[b]; r++ {
			i := add(-1, r, layout.LineGap)
			sh.pieces = append(sh.pieces, piece{last, i, d, layout.LineGap / 2, 2, l.label})
			last, d = i, layout.LineGap/2
		}
		weight := 1.0
		if last != a {
			weight = 2
		}
		sh.pieces = append(sh.pieces, piece{last, b, d, db, weight, l.label})
	}
	if t.last != nil && t.p.pull > 0 {
		t.outside(sh)
	}
	sh.up, sh.down, sh.pulling = make([][]int, len(sh.v)), make([][]int, len(sh.v)), make([][]int, len(sh.v))
	for i, p := range sh.pieces {
		sh.down[p.u] = append(sh.down[p.u], i)
		sh.up[p.v] = append(sh.up[p.v], i)
	}
	for i, p := range sh.pulls {
		sh.pulling[p.v] = append(sh.pulling[p.v], i)
	}
	return sh
}

// outside adds the pulls of what is not in the cell. It pulls a layer as a whole,
// but no further than to the border, and the kids in it no further apart than they
// have to be: else the cell would grow each time.
func (t *tree) outside(sh *sheet) {
	origin := t.left(sh.c) + float64(sh.c.w/2) // that of a sheet is in the middle
	reach := 0.0
	for _, layer := range sh.layers {
		reach = max(reach, sh.width(layer)/2)
	}
	byLayer := make([][]pull, len(sh.layers))
	for _, e := range sh.c.leaves {
		l := sh.c.rank[e.kid]
		at := min(reach, max(-reach, t.last[e.other]-origin))
		byLayer[l] = append(byLayer[l], pull{v: e.kid, other: -1, d: t.offset(e.box, sh.c.kids[e.kid]), at: at, weight: t.p.pull})
	}
	for l, list := range byLayer {
		middle := 0.0
		for _, p := range list {
			middle += p.at / float64(len(list))
		}
		half := float64(sh.width(sh.layers[l]) / 2)
		for _, p := range list {
			p.at = min(middle+half, max(middle-half, p.at))
			sh.pulls = append(sh.pulls, p)
		}
	}
}

// width is that of a layer without gaps that are not needed.
func (sh *sheet) width(layer []int) float64 {
	w := 0.0
	for i, v := range layer {
		if i > 0 {
			w += sh.space(layer[i-1], v)
		}
		w += sh.v[v].w
	}
	return w
}

// space is the distance to keep between neighbours.
func (sh *sheet) space(a, b int) float64 {
	switch x, y := sh.v[a].kid >= 0, sh.v[b].kid >= 0; {
	case x && y:
		return sh.c.gap
	case x || y:
		return 1.5 * layout.LineGap
	}
	return layout.LineGap / 4
}

// pack puts the vertices of a layer close together, around the middle.
func (sh *sheet) pack(layer []int) {
	x := 0.0
	for i, v := range layer {
		if i > 0 {
			x += sh.space(layer[i-1], v)
		}
		sh.v[v].x = x
		x += sh.v[v].w
	}
	for _, v := range layer {
		sh.v[v].x -= float64(x / 2)
	}
}

// wish sums where the lines of a vertex would have it: those above, below, and
// the rest.
func (sh *sheet) wish(i int, above, below bool, rest float64) (at, weight float64) {
	add := func(x, w float64) { at, weight = at+float64(x*w), weight+float64(w) }
	if above {
		for _, p := range sh.up[i] {
			x := &sh.pieces[p]
			add(sh.v[x.u].x+x.du-x.dv, x.straight)
		}
	}
	if below {
		for _, p := range sh.down[i] {
			x := &sh.pieces[p]
			add(sh.v[x.v].x+x.dv-x.du, x.straight)
		}
	}
	for _, p := range sh.pulling[i] {
		x := &sh.pulls[p]
		if sh.alone && x.other < 0 && len(sh.up[i])+len(sh.down[i]) > 0 {
			continue
		}
		to := x.at - x.d
		if x.other >= 0 {
			to = sh.v[x.other].x - x.d
		}
		add(to, x.weight*rest)
	}
	if weight > 0 {
		at /= weight
	}
	return at, weight
}

// sort finds an order for each layer in which few lines cross.
func (sh *sheet) sort() {
	for _, l := range sh.layers {
		if sh.start > 0 {
			r := rand.New(rand.NewPCG(sh.start, 1)) //nolint:gosec // the same each time, on purpose
			r.Shuffle(len(l), func(i, j int) { l[i], l[j] = l[j], l[i] })
		}
		sh.pack(l)
	}
	best, bestCost := sh.snapshot(), sh.crossings()
	try := func() {
		sh.swap()
		if cost := sh.crossings(); cost < bestCost-1e-9 {
			best, bestCost = sh.snapshot(), cost
		}
	}
	try()
	for i := range sweeps {
		if bestCost == 0 || sh.late() {
			break
		}
		if i == sweeps/2 { // once more from where the author had it
			for l := range sh.layers {
				slices.Sort(sh.layers[l])
				sh.pack(sh.layers[l])
			}
		}
		down := (i%2 == 0) == (i < sweeps/2)
		for l := range sh.layers {
			if !down {
				l = len(sh.layers) - 1 - l
			}
			sh.sortLayer(sh.layers[l], down)
		}
		try()
	}
	for l := range sh.layers {
		copy(sh.layers[l], best[l])
		sh.pack(sh.layers[l])
	}
}

// middle is the median of where the lines of a vertex to the layer above or below
// would have it, or what is given if there are none.
func (sh *sheet) middle(i int, above bool, at, weight float64) (float64, float64) {
	var list []float64
	if above {
		for _, p := range sh.up[i] {
			x := &sh.pieces[p]
			list = append(list, sh.v[x.u].x+x.du-x.dv)
		}
	} else {
		for _, p := range sh.down[i] {
			x := &sh.pieces[p]
			list = append(list, sh.v[x.v].x+x.dv-x.du)
		}
	}
	if len(list) == 0 {
		return at, weight
	}
	slices.Sort(list)
	n := len(list)
	return (list[(n-1)/2] + list[n/2]) / 2, 1
}

func (sh *sheet) snapshot() [][]int {
	out := make([][]int, len(sh.layers))
	for l := range out {
		out[l] = slices.Clone(sh.layers[l])
	}
	return out
}

func (sh *sheet) sortLayer(layer []int, down bool) {
	for _, i := range layer {
		v := &sh.v[i]
		at, weight := sh.wish(i, down, !down, 0.5)
		if sh.median {
			at, weight = sh.middle(i, down, at, weight)
		}
		if weight == 0 {
			at = v.x
		}
		v.want = at + float64(v.w/2)
	}
	slices.SortStableFunc(layer, func(a, b int) int {
		if d := sh.v[a].want - sh.v[b].want; math.Abs(d) > 0.01 {
			return cmp.Compare(d, 0)
		}
		return 0
	})
	sh.pack(layer)
}

// crossings counts the pairs of pieces that cross, and a little for each pull
// that leads past a neighbour.
func (sh *sheet) crossings() float64 {
	sum := 0.0
	var ends [][2]float64
	for l := range len(sh.layers) - 1 {
		ends = ends[:0]
		for _, i := range sh.layers[l] {
			for _, p := range sh.down[i] {
				x := &sh.pieces[p]
				ends = append(ends, [2]float64{sh.v[x.u].x + x.du, sh.v[x.v].x + x.dv})
			}
		}
		slices.SortFunc(ends, func(a, b [2]float64) int { return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1])) })
		lower := make([]float64, len(ends))
		for i, e := range ends {
			lower[i] = e[1]
		}
		sum += float64(inversions(lower, make([]float64, len(lower))))
	}
	for i := range sh.pulls {
		sum += sh.strain(i)
	}
	return sum
}

// strain is what a pull costs that has a way to go.
func (sh *sheet) strain(i int) float64 {
	p := &sh.pulls[i]
	at := p.at
	if p.other >= 0 {
		at = sh.v[p.other].x
	}
	return p.weight * math.Abs(sh.v[p.v].x+p.d-at) / 1000
}

// inversions counts the pairs in the wrong order, and sorts the list.
func inversions(list, spare []float64) int {
	n := len(list)
	if n < 2 {
		return 0
	}
	a, b := list[:n/2], list[n/2:]
	count := inversions(a, spare) + inversions(b, spare)
	i, j := 0, 0
	for k := range n {
		if j == len(b) || i < len(a) && a[i] <= b[j] {
			spare[k] = a[i]
			i++
		} else {
			spare[k] = b[j]
			j++
			count += len(a) - i
		}
	}
	copy(list, spare[:n])
	return count
}

// swap exchanges neighbours as long as that helps.
func (sh *sheet) swap() {
	for range 4 {
		changed := false
		for _, layer := range sh.layers {
			if sh.late() {
				return
			}
			var ends []far // of the neighbours, which stay where they are meanwhile
			for _, v := range layer {
				ends = append(ends, sh.far(v))
			}
			for i := 1; i < len(layer); i++ {
				if between(&ends[i-1], &ends[i])-between(&ends[i], &ends[i-1]) > 1e-9 {
					layer[i-1], layer[i] = layer[i], layer[i-1]
					ends[i-1], ends[i] = ends[i], ends[i-1]
					changed = true
				}
			}
			sh.pack(layer)
		}
		if !changed {
			return
		}
	}
}

// far is where the lines of a vertex lead: the places of their other ends above and
// below, in ascending order, and that to which it is pulled.
type far struct {
	up, down   []float64
	at, weight float64
}

func (sh *sheet) far(i int) far {
	var f far
	for _, p := range sh.up[i] {
		x := &sh.pieces[p]
		f.up = append(f.up, sh.v[x.u].x+x.du)
	}
	for _, p := range sh.down[i] {
		x := &sh.pieces[p]
		f.down = append(f.down, sh.v[x.v].x+x.dv)
	}
	slices.Sort(f.up)
	slices.Sort(f.down)
	f.at, f.weight = sh.wish(i, false, false, 1)
	return f
}

// between is what lines cost if a is left of b.
func between(a, b *far) float64 {
	cost := float64(crossed(a.up, b.up) + crossed(a.down, b.down))
	// Pulls to the right want to be right.
	if a.weight > 0 && b.weight > 0 && a.at > b.at {
		cost += float64(min(a.weight, b.weight) * min(1, (a.at-b.at)/500) * 0.5)
	}
	return cost
}

// crossed counts the pairs of which the one from p is right of that from q. Both
// lists are sorted.
func crossed(p, q []float64) int {
	n, j := 0, 0
	for _, x := range p {
		for j < len(q) && x > q[j]+0.01 {
			j++
		}
		n += j
	}
	return n
}

// straighten moves the vertices, in their order, so that lines are as straight
// as can be.
func (sh *sheet) straighten() {
	// In the end only lines between kids count: what pulls from outside has moved
	// them all by then, but would leave a chain a little crooked.
	const rounds, inner = 10, 6
	for round := range rounds + inner {
		sh.alone = round >= rounds
		for k := range 2 * len(sh.layers) {
			l, down := k, true
			if k >= len(sh.layers) {
				l, down = 2*len(sh.layers)-1-k, false
			}
			both := round >= rounds/2 && round != rounds
			sh.settle(sh.layers[l], down || both, !down || both)
		}
	}
}

// settle gives each vertex of a layer the place it wants, as far as its
// neighbours let it: of all places in this order, those with the least sum of
// squares of the distances.
func (sh *sheet) settle(layer []int, above, below bool) {
	type group struct {
		at, weight float64
		n          int
	}
	var groups []group
	shift, sum, all := 0.0, 0.0, 0.0
	shifts := make([]float64, len(layer))
	for i, v := range layer {
		if i > 0 {
			shift += sh.v[layer[i-1]].w + sh.space(layer[i-1], v)
		}
		shifts[i] = shift
		x := &sh.v[v]
		x.want, x.weight = sh.wish(v, above, below, 1)
		sum, all = sum+float64(x.weight*(x.want-shift)), all+x.weight
	}
	for i, v := range layer {
		x := &sh.v[v]
		g := group{x.want - shifts[i], x.weight, 1}
		if x.weight == 0 { // stay with the others
			g = group{x.x - shifts[i], 0.01, 1}
			if all > 0 {
				g.at = sum / all
			}
		}
		for len(groups) > 0 && groups[len(groups)-1].at > g.at {
			o := groups[len(groups)-1]
			groups = groups[:len(groups)-1]
			w := o.weight + g.weight
			g = group{(float64(o.at*o.weight) + float64(g.at*g.weight)) / w, w, o.n + g.n}
		}
		groups = append(groups, g)
	}
	i := 0
	for _, g := range groups {
		for range g.n {
			sh.v[layer[i]].x = g.at + shifts[i]
			i++
		}
	}
}
