package drawio

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/scene"
)

// ErrNotOurs is returned for a file without a page made by gocasso.
var ErrNotOurs = errors.New("draw.io file was not made by gocasso")

// MergeOptions are the choices of [Merge]. The zero value is the default.
type MergeOptions struct {
	// KeepRemoved keeps cells whose resource is gone, faded, instead of
	// removing them.
	KeepRemoved bool
	// RestoreDeleted brings back cells that were deleted by hand.
	RestoreDeleted bool
	// Force merges a file that seems to be from another project; without it that is
	// a [ForeignError].
	Force bool
	// Origin says how the new export was made.
	Origin Origin
}

// MergeReport says what [Merge] did, with the IDs of cells in the order of the
// file.
type MergeReport struct {
	// HadSnapshot is false if the file does not say what was exported last
	// time. All geometry and style in it then counts as made by hand.
	HadSnapshot bool
	// Changed is false if the result is the existing file, byte for byte.
	Changed bool

	Added      []string // new in the project
	Removed    []string // gone from the project, and from the file
	Stale      []string // gone from the project, kept because of KeepRemoved
	Omitted    []string // in the project, but deleted by hand
	Reparented []string // moved to another container by the project
	Updated    []string // with another label or style than in the last export

	KeptGeometry []string // placed, sized or routed by hand
	KeptText     []string // with a label written by hand
	KeptStyle    []string // with a style changed by hand

	Grown     []string // containers made larger
	Rerouted  []string // lines without way points, which draw.io routes, because theirs no longer fit
	Relocated []string // added by hand, in a container that is gone; now in the one around it
	Detached  []string // lines added by hand that lost an end
	Overlaps  [][2]string
}

// kin is a cell of the merged page.
type kin struct {
	id     string
	was    *node   // in the existing file
	now    *node   // in the new export
	rec    *record // in the last export
	out    *node
	parent string

	edge, part, container, furniture bool

	placed       bool // where the new export has it, because it was not here before
	moved, sized bool // by hand
	taken        bool // by hand, to another parent
	stale        bool

	g, start shapeOf // the result; before containers grew
	origin   string  // of the course of a line: now, was or free
}

func (k *kin) ours() bool { return k.now != nil || k.stale }

// solid reports whether the cell takes up a place in its parent.
func (k *kin) solid() bool { return !k.edge && !k.part && !k.g.relative }

type merger struct {
	old, export *page
	snap        *snapshot
	exported    map[string]record // the cells of the export, before they are changed
	opts        MergeOptions
	report      *MergeReport

	cells   []*kin // in the order of the file
	at      map[string]*kin
	gone    map[string]bool // removed because the project no longer has them
	omitted map[string]bool // deleted by hand
	layer   string          // the parent of what is in no container
	kids    map[string][]*kin
	frozen  map[string]bool // containers whose content was arranged by hand
}

// Merge brings an existing draw.io file up to date with a new export of the
// same project and keeps what was done by hand: places, sizes, styles, labels,
// ways of lines, and everything that was added. The result can be merged again.
//
// Each property of a cell has three versions: in the last export, which the
// file contains (see [Stamp]), in the file, and in the new export. If the first
// two differ it was changed by hand and stays; otherwise the new one is taken.
// Places need one more rule, as the layout arranges a container as a whole: if
// one thing in it was moved, all others stay as well.
func Merge(existing, fresh []byte, opts MergeOptions) ([]byte, *MergeReport, error) {
	old, err := readPage(existing)
	if err != nil {
		return nil, nil, fmt.Errorf("existing file: %w", err)
	}
	export, err := readPage(fresh)
	if err != nil {
		return nil, nil, fmt.Errorf("new export: %w", err)
	}
	snap, err := old.readSnapshot()
	if err != nil {
		return nil, nil, fmt.Errorf("existing file: %w", err)
	}
	m := &merger{
		old: old, export: export, snap: snap, opts: opts, report: &MergeReport{HadSnapshot: snap != nil},
		at: map[string]*kin{}, gone: map[string]bool{}, omitted: map[string]bool{},
		kids: map[string][]*kin{}, frozen: map[string]bool{}, exported: map[string]record{},
	}
	for _, f := range export.cells {
		m.exported[f.id] = recordOf(f, f.geometry())
	}
	if !opts.Force {
		if err := m.foreign(); err != nil {
			return nil, nil, err
		}
	}
	m.layer = m.findLayer()
	m.match()
	m.parents()
	m.touched()
	m.arrange()
	m.lines()
	m.apply()
	if err := m.save(); err != nil {
		return nil, nil, err
	}
	out, err := old.bytes()
	if err != nil {
		return nil, nil, err
	}
	m.report.Changed = !bytes.Equal(out, existing)
	return out, m.report, nil
}

// findLayer returns the default layer, or another one if that was deleted.
func (m *merger) findLayer() string {
	if m.old.at[layer] != nil {
		return layer
	}
	for _, n := range m.old.cells {
		if n.parent() == "0" && !n.isVertex() && !n.isEdge() {
			return n.id
		}
	}
	n := m.export.at[layer]
	if n == nil {
		n = &node{id: layer, outer: &element{name: "mxCell", changed: true, attrs: []attribute{{"id", layer}, {"parent", "0"}}}}
		n.cell = n.outer
	}
	m.old.root.insert(n.outer, m.old.at["0"].outer)
	m.old.add(n)
	return layer
}

// isOurs reports whether gocasso made a cell that is not in the new export.
func (m *merger) isOurs(id string) bool {
	if m.snap != nil {
		return m.snap.byID[id] != nil
	}
	for _, prefix := range []string{"resource:", "edge:resource:", "edge:cloud"} {
		if strings.HasPrefix(id, prefix) {
			return true
		}
	}
	name, _, _ := strings.Cut(id, "/")
	name, _, _ = strings.Cut(name, "#")
	return name == "cloud" || name == "title" || name == "footer" || name == "legend" || name == "mark-legend"
}

func (m *merger) record(id string) *record {
	if m.snap == nil {
		return nil
	}
	return m.snap.byID[id]
}

// match pairs the cells of the file with those of the export, adds what is new
// and takes out what is gone.
func (m *merger) match() {
	exported := func(id string) bool { return id != "0" && id != layer && m.export.at[id] != nil }
	for _, n := range slices.Clone(m.old.cells) {
		if n.id == "0" || n.parent() == "0" && !exported(n.id) {
			continue
		}
		k := &kin{id: n.id, was: n, out: n, rec: m.record(n.id), parent: n.parent(), edge: n.isEdge(), g: n.geometry()}
		if exported(n.id) {
			k.now = m.export.at[n.id]
		} else if m.isOurs(n.id) {
			if !m.opts.KeepRemoved {
				m.gone[n.id] = true
				m.report.Removed = append(m.report.Removed, n.id)
				m.old.root.remove(n.outer)
				continue
			}
			k.stale = true
			m.report.Stale = append(m.report.Stale, n.id)
		}
		m.cells = append(m.cells, k)
		m.at[k.id] = k
	}
	var before *kin // the cell of the export that is painted before
	for _, f := range m.export.cells {
		if !exported(f.id) {
			continue
		}
		k := m.at[f.id]
		if k == nil {
			if m.leaveOut(f) {
				m.omitted[f.id] = true
				m.report.Omitted = append(m.report.Omitted, f.id)
				continue
			}
			// The export is not used again: its element moves to the file.
			copied := *f
			k = &kin{id: f.id, now: f, out: &copied, edge: f.isEdge(), placed: true}
			m.insert(k, before)
			m.report.Added = append(m.report.Added, f.id)
		}
		k.part = strings.HasPrefix(f.id, f.parent()+"/")
		k.container = f.isContainer()
		k.furniture = f.parent() == layer && f.id != "cloud" && !strings.HasPrefix(f.id, "resource:")
		before = k
	}
}

func (m *merger) insert(k, before *kin) {
	after, i := m.old.at[m.layer].outer, 0
	if before != nil {
		after, i = before.out.outer, slices.Index(m.cells, before)+1
	}
	m.old.root.insert(k.out.outer, after)
	m.cells = slices.Insert(m.cells, i, k)
	m.at[k.id] = k
}

// leaveOut reports whether a cell that the file does not have was deleted by
// hand, or belongs to one that was.
func (m *merger) leaveOut(f *node) bool {
	if r := m.record(f.id); r != nil && !r.Stale && !m.opts.RestoreDeleted {
		return true
	}
	if strings.HasPrefix(f.id, f.parent()+"/") && m.omitted[f.parent()] {
		return true
	}
	return f.isEdge() && (m.omitted[f.cell.attr("source")] || m.omitted[f.cell.attr("target")])
}

// home is the parent that the export has for a cell. If that was deleted by
// hand, it is the next one around it, which is by so much further out.
func (m *merger) home(k *kin) (parent string, by scene.Point) {
	parent = k.now.parent()
	for parent != layer && m.at[parent] == nil {
		p := m.export.at[parent]
		if p == nil {
			break
		}
		g := p.geometry()
		by.X, by.Y = by.X+g.at.X, by.Y+g.at.Y
		parent = p.parent()
	}
	if m.at[parent] == nil {
		parent = m.layer
	}
	return parent, by
}

func (m *merger) exists(id string) bool { return id == m.layer || m.at[id] != nil || m.isLayer(id) }

func (m *merger) isLayer(id string) bool {
	n := m.old.at[id]
	return n != nil && n.parent() == "0" && !m.gone[id]
}

// parents decides in which container each cell is.
func (m *merger) parents() {
	for _, k := range m.cells {
		switch {
		case k.now == nil:
			if !m.exists(k.parent) {
				k.parent = m.survivor(k.parent)
				if !k.stale {
					m.report.Relocated = append(m.report.Relocated, k.id)
				}
			}
		case k.was == nil:
			k.parent, _ = m.home(k)
		default:
			home, _ := m.home(k)
			if k.edge || k.part {
				k.parent = home // draw.io moves lines to another parent by itself
				continue
			}
			if k.rec != nil {
				k.taken = k.rec.Taken || k.was.parent() != k.rec.in()
				if k.now.parent() != k.rec.Parent && home != k.was.parent() {
					k.taken = false // the project moved it, and that has more meaning
				}
			} else {
				// No telling who moved it. Groups are made by hand.
				p := m.at[k.was.parent()]
				k.taken = k.was.parent() != home && (p != nil && !p.ours() || p == nil && m.isLayer(k.was.parent()) && k.was.parent() != m.layer)
			}
			if !k.taken || !m.exists(k.was.parent()) {
				k.taken = false
				k.parent = home
			}
		}
	}
	// A box put by hand in one that the project now has inside it.
	for _, k := range m.cells {
		if k.taken && m.circular(k) {
			k.taken = false
			k.parent, _ = m.home(k)
		}
	}
	// What is left are groups made by hand around their own container.
	for _, k := range m.cells {
		if k.now == nil && m.circular(k) {
			k.parent = m.layer
			m.report.Relocated = append(m.report.Relocated, k.id)
		}
	}
	for _, k := range m.cells {
		if k.was != nil && k.now != nil && !k.edge && !k.part && k.parent != k.was.parent() {
			k.placed = true
			m.report.Reparented = append(m.report.Reparented, k.id)
		}
		m.kids[k.parent] = append(m.kids[k.parent], k)
	}
}

func (m *merger) circular(k *kin) bool {
	steps := 0
	for up := m.at[k.parent]; up != nil; up = m.at[up.parent] {
		if steps++; up == k || steps > len(m.cells) {
			return up == k
		}
	}
	return false
}

// survivor is the next container around one that is gone.
func (m *merger) survivor(id string) string {
	for n := m.old.at[id]; n != nil; n = m.old.at[n.parent()] {
		if m.exists(n.parent()) {
			return n.parent()
		}
	}
	return m.layer
}

// touched finds what was arranged by hand.
func (m *merger) touched() {
	for _, k := range m.cells {
		if k.was == nil {
			continue
		}
		if k.now == nil {
			if k.solid() {
				m.frozen[k.parent] = true
			}
			continue
		}
		was := k.was.geometry()
		reference := k.now.geometry()
		_, ends := splitEnds(parseStyle(k.was.cell.attr("style")))
		_, endsWere := splitEnds(parseStyle(k.now.cell.attr("style")))
		if k.rec != nil {
			reference, endsWere = k.rec.geometry(), parseStyle(k.rec.Ends)
			k.moved, k.sized = k.rec.Moved, k.rec.Sized
		} else {
			m.frozen[k.parent] = true
		}
		k.moved = k.moved || k.taken || !was.samePlace(reference)
		if k.edge {
			k.moved = k.moved || !nearPoints(was.points, reference.points) || !sameStyle(ends, endsWere) || m.reconnected(k)
		} else {
			k.sized = k.sized || !was.sameSize(reference)
		}
		if k.placed {
			k.moved = false
		}
		if k.moved || k.sized {
			m.report.KeptGeometry = append(m.report.KeptGeometry, k.id)
			if !k.placed && !k.edge && !k.part && !k.furniture {
				m.frozen[k.parent] = true
			}
		}
	}
}

// reconnected reports whether a line was given another end by hand, or none.
func (m *merger) reconnected(k *kin) bool {
	for _, end := range []string{"source", "target"} {
		is := k.was.cell.attr(end)
		if is != k.now.cell.attr(end) && (m.at[is] != nil || is == "" && k.rec != nil) {
			return true
		}
	}
	return false
}

// arrange gives everything but lines its place and size.
func (m *merger) arrange() {
	var containers []string
	depth := map[string]int{m.layer: 0}
	for _, k := range m.cells {
		if k.now == nil {
			m.keep(k)
			continue
		}
		if k.edge {
			continue
		}
		now := k.now.geometry()
		k.g = now
		if k.was != nil {
			was := k.was.geometry()
			free := !m.frozen[k.parent] || k.part
			if !k.placed && (k.moved || !free) {
				k.g = was
				k.g.at.W, k.g.at.H = now.at.W, now.at.H
			}
			if k.sized || k.container && m.frozen[k.id] {
				k.g.at.W, k.g.at.H = was.at.W, was.at.H
			}
			k.start = now
			if !free && !k.placed {
				k.start = was // siblings are arranged around that
			}
		} else {
			k.start = now
		}
		if k.placed && !k.part {
			_, by := m.home(k)
			k.g.at.X, k.g.at.Y = k.g.at.X+by.X, k.g.at.Y+by.Y
		}
	}
	for _, k := range m.cells {
		for up := k; up != nil; up = m.at[up.parent] {
			depth[k.id]++
		}
		if k.container {
			containers = append(containers, k.id)
		}
	}
	containers = append(containers, m.layer)
	slices.SortStableFunc(containers, func(a, b string) int { return depth[b] - depth[a] })
	for _, id := range containers {
		m.makeRoom(id)
		if m.frozen[id] {
			m.findPlaces(id)
		}
		if k := m.at[id]; k != nil && k.now != nil {
			m.grow(k)
		}
		m.overlaps(id)
	}
}

// keep leaves a cell that was added by hand, or whose resource is gone, where
// it is on the page if its container is gone.
func (m *merger) keep(k *kin) {
	k.g = k.was.geometry()
	k.start = k.g
	if k.parent == k.was.parent() {
		return
	}
	from, to := m.old.area(k.was.parent()), m.old.area(k.parent)
	by := scene.Point{X: from.X - to.X, Y: from.Y - to.Y}
	if k.edge {
		k.g.points = moved(k.g.points, by)
		if g := k.was.cell.find("mxGeometry"); g != nil {
			for _, end := range []string{"sourcePoint", "targetPoint"} {
				if p := g.findAs("mxPoint", end); p != nil {
					q := pointOf(p)
					g.setPoint(end, scene.Point{X: q.X + by.X, Y: q.Y + by.Y})
				}
			}
		}
		return
	}
	r := m.old.area(k.id)
	k.g.at = scene.Rect{X: round(r.X - to.X), Y: round(r.Y - to.Y), W: k.g.at.W, H: k.g.at.H}
	k.g.relative, k.g.offset = false, scene.Point{}
}

func moved(points []scene.Point, by scene.Point) []scene.Point {
	out := make([]scene.Point, len(points))
	for i, p := range points {
		out[i] = scene.Point{X: round(p.X + by.X), Y: round(p.Y + by.Y)}
	}
	return out
}

// makeRoom moves what is right of or below a container that became larger, but
// nothing that was placed by hand.
func (m *merger) makeRoom(id string) {
	kids := slices.DeleteFunc(slices.Clone(m.kids[id]), func(k *kin) bool {
		return k.now == nil || !k.solid() || k.placed && m.frozen[id]
	})
	type axis struct{ at, size func(*scene.Rect) *float64 }
	for _, a := range []axis{
		{func(r *scene.Rect) *float64 { return &r.X }, func(r *scene.Rect) *float64 { return &r.W }},
		{func(r *scene.Rect) *float64 { return &r.Y }, func(r *scene.Rect) *float64 { return &r.H }},
	} {
		slices.SortStableFunc(kids, func(p, q *kin) int {
			return cmp.Compare(*a.at(&p.g.at), *a.at(&q.g.at))
		})
		by, from := make([]float64, len(kids)), make([]float64, len(kids))
		for i, k := range kids {
			from[i] = *a.at(&k.g.at)
			if k.moved {
				continue
			}
			for j, c := range kids[:i] {
				more := *a.size(&c.g.at) - *a.size(&c.start.at)
				if c.container && more > 0.01 && from[i] >= from[j]+*a.size(&c.start.at)-0.01 {
					by[i] = max(by[i], by[j]+more)
				}
			}
		}
		for i, k := range kids {
			*a.at(&k.g.at) = round(from[i] + by[i])
		}
	}
}

// findPlaces puts new cells in a container arranged by hand: where the export
// has them if that is free, or else at the first free place below.
func (m *merger) findPlaces(id string) {
	const gap, step = 20.0, 10.0
	var taken []scene.Rect
	for _, k := range m.kids[id] {
		if k.solid() && (!k.placed || k.now == nil) {
			taken = append(taken, k.footprint())
		}
	}
	for _, k := range m.kids[id] {
		if !k.solid() || !k.placed || k.now == nil {
			continue
		}
		free := func(x, y float64) bool {
			at := k.footprint().Moved(x-k.g.at.X, y-k.g.at.Y)
			at = scene.Rect{X: at.X - gap, Y: at.Y - gap, W: at.W + 2*gap, H: at.H + 2*gap}
			return !slices.ContainsFunc(taken, func(r scene.Rect) bool { return cross(at, r) })
		}
		left, right, bottom := k.g.at.X, k.g.at.X, k.g.at.Y
		for _, r := range taken {
			left, right, bottom = min(left, r.X), max(right, r.Right()-k.g.at.W), max(bottom, r.Bottom()+gap+step)
		}
		if box := m.at[id]; box != nil {
			left, right = max(left, gap), max(left, min(right, box.g.at.W-k.g.at.W-gap))
		}
		x, y := k.g.at.X, k.g.at.Y
	search:
		for !free(x, y) {
			for y = k.g.at.Y; y <= bottom; y += step {
				for x = left; x <= right; x += step {
					if free(x, y) {
						break search
					}
				}
			}
			x, y = left, bottom
			break
		}
		k.g.at.X, k.g.at.Y = round(x), round(y)
		taken = append(taken, k.footprint())
	}
}

func cross(a, b scene.Rect) bool {
	return a.X < b.Right()-0.01 && b.X < a.Right()-0.01 && a.Y < b.Bottom()-0.01 && b.Y < a.Bottom()-0.01
}

// footprint is the area of a cell with the label below it, by estimate.
func (k *kin) footprint() scene.Rect {
	r := k.g.at
	n := k.now
	if n == nil {
		n = k.was
	}
	style := parseStyle(n.cell.attr("style"))
	if style.get("verticalLabelPosition") != "bottom" {
		return r
	}
	size := numeric(style.get("fontSize"))
	if size == 0 {
		size = 12
	}
	lines, longest := strings.Split(n.label(), "<br>"), 0
	for _, line := range lines {
		longest = max(longest, len([]rune(line)))
	}
	w := max(r.W, 0.55*size*float64(longest))
	return scene.Rect{X: r.X - float64((w-r.W)/2), Y: r.Y, W: w, H: r.H + numeric(style.get("spacingTop")) + 5 + float64(1.2*size*float64(len(lines)))}
}

// grow makes a container larger if something that this merge put or moved in it
// does not fit, with the margin that the export has.
func (m *merger) grow(box *kin) {
	var needW, needH, extentW, extentH float64
	for _, f := range m.export.cells {
		if g := f.geometry(); f.parent() == box.id && f.isVertex() && !g.relative {
			extentW, extentH = max(extentW, g.at.Right()), max(extentH, g.at.Bottom())
		}
	}
	size, padW, padH := box.now.geometry().at, 20.0, 20.0
	if extentW > 0 {
		padW, padH = max(0, size.W-extentW), max(0, size.H-extentH)
	}
	for _, k := range m.kids[box.id] {
		if k.now == nil || !k.solid() {
			continue
		}
		if k.was != nil && !k.placed && k.g.same(k.was.geometry()) && m.frozen[box.id] {
			continue // as it was, even if that is outside
		}
		needW, needH = max(needW, k.g.at.Right()+padW), max(needH, k.g.at.Bottom()+padH)
	}
	w, h := max(box.g.at.W, round(needW)), max(box.g.at.H, round(needH))
	if w > box.g.at.W+0.01 || h > box.g.at.H+0.01 {
		box.g.at.W, box.g.at.H = w, h
		m.report.Grown = append(m.report.Grown, box.id)
	}
}

// overlaps reports cells side by side that cover each other because of what
// changed.
func (m *merger) overlaps(id string) {
	changed := func(k *kin) bool { return k.was == nil || k.placed || !k.g.same(k.was.geometry()) }
	kids := m.kids[id]
	for i, a := range kids {
		for _, b := range kids[i+1:] {
			if a.solid() && b.solid() && (a.now != nil || b.now != nil) && (changed(a) || changed(b)) && cross(a.g.at, b.g.at) {
				m.report.Overlaps = append(m.report.Overlaps, [2]string{a.id, b.id})
			}
		}
	}
}

// area is where a cell is on the page: the corner of its coordinates for its
// children, and its size.
func area(get func(id string) (shapeOf, string, bool, bool), id string) scene.Rect {
	g, parent, edge, ok := get(id)
	if !ok {
		return scene.Rect{}
	}
	o := area(get, parent)
	switch {
	case edge:
		return scene.Rect{X: o.X, Y: o.Y}
	case g.relative:
		return scene.Rect{X: o.X + float64(g.at.X*o.W) + g.offset.X, Y: o.Y + float64(g.at.Y*o.H) + g.offset.Y, W: g.at.W, H: g.at.H}
	}
	return g.at.Moved(o.X, o.Y)
}

func (p *page) area(id string) scene.Rect {
	if n := p.at[id]; n != nil {
		if e := p.at[n.parent()]; e != nil && e.isEdge() && n.isVertex() {
			// A label on a line.
			g, line := n.geometry(), p.line(e)
			total := 0.0
			for i := 1; i < len(line); i++ {
				total += scene.Length(line[i].X-line[i-1].X, line[i].Y-line[i-1].Y)
			}
			at := pointAt(line, (g.at.X+1)/2*total)
			return scene.Rect{X: at.X + g.offset.X, Y: at.Y + g.offset.Y, W: g.at.W, H: g.at.H}
		}
	}
	return area(func(id string) (shapeOf, string, bool, bool) {
		n := p.at[id]
		if n == nil {
			return shapeOf{}, "", false, false
		}
		return n.geometry(), n.parent(), n.isEdge(), true
	}, id)
}

// line is about where a line runs.
func (p *page) line(e *node) []scene.Point {
	o := p.area(e.id)
	line := []scene.Point{p.area(e.cell.attr("source")).Center()}
	line = append(line, moved(e.geometry().points, scene.Point{X: o.X, Y: o.Y})...)
	return append(line, p.area(e.cell.attr("target")).Center())
}

func (m *merger) area(id string) scene.Rect {
	return area(func(id string) (shapeOf, string, bool, bool) {
		k := m.at[id]
		if k == nil {
			return shapeOf{}, "", false, false
		}
		return k.g, k.parent, k.edge, true
	}, id)
}

// The courses that a line can have.
const (
	asExported = "export"
	asBefore   = "before"
	free       = "free"
)

// lines gives each line its course: the one made by hand; or that of the
// export, or the one it had, if both ends are still at the same distance from
// each other; or one of these, stretched; or none, and draw.io finds one.
func (m *merger) lines() {
	for _, k := range m.cells {
		if k.edge && k.stale {
			m.follow(k)
		}
		if !k.edge || k.now == nil {
			continue
		}
		now := k.now.geometry()
		if k.moved {
			k.g, k.origin = k.was.geometry(), asBefore
			if k.parent != k.was.parent() {
				if m.exists(k.was.parent()) {
					k.parent = k.was.parent() // the way points stay with it
				} else {
					from, to := m.old.area(k.was.parent()), m.area(k.parent)
					k.g.points = moved(k.g.points, scene.Point{X: from.X - to.X, Y: from.Y - to.Y})
				}
			}
			continue
		}
		source, target := k.now.cell.attr("source"), k.now.cell.attr("target")
		o := m.area(k.parent)
		if by, ok := m.shift(m.export, source, target); ok {
			from := m.export.area(k.now.parent())
			k.g, k.origin = now, asExported
			k.g.points = moved(now.points, scene.Point{X: from.X + by.X - o.X, Y: from.Y + by.Y - o.Y})
			continue
		}
		if k.was != nil {
			if by, ok := m.shift(m.old, source, target); ok {
				from := m.old.area(k.was.parent())
				k.g, k.origin = k.was.geometry(), asBefore
				k.g.points = moved(k.g.points, scene.Point{X: from.X + by.X - o.X, Y: from.Y + by.Y - o.Y})
				continue
			}
		}
		if points, ok := m.bend(m.export, k.now, o); ok {
			k.g, k.origin = now, asExported
			k.g.points = points
			continue
		}
		if k.was != nil {
			if points, ok := m.bend(m.old, k.was, o); ok {
				k.g, k.origin = k.was.geometry(), asBefore
				k.g.points = points
				continue
			}
		}
		k.g, k.origin = now, free
		k.g.points = nil
		m.report.Rerouted = append(m.report.Rerouted, k.id)
	}
	// Numbers and badges on a line are at a distance along it.
	for _, k := range m.cells {
		if e := m.at[k.parent]; k.now != nil && k.was != nil && !k.moved && e != nil && e.edge && e.origin == asBefore {
			k.g = k.was.geometry()
		}
	}
}

// follow keeps a stale line between its ends.
func (m *merger) follow(k *kin) {
	source, target := k.was.cell.attr("source"), k.was.cell.attr("target")
	if by, ok := m.shift(m.old, source, target); ok && by == (scene.Point{}) || m.at[source] == nil || m.at[target] == nil {
		return
	}
	points, ok := m.bend(m.old, k.was, m.area(k.parent))
	k.g.points = points
	if !ok {
		m.report.Rerouted = append(m.report.Rerouted, k.id)
	}
}

// shift returns how far both ends of a line are from where they are on a page,
// and whether that is the same for both.
func (m *merger) shift(p *page, source, target string) (scene.Point, bool) {
	if p.at[source] == nil || p.at[target] == nil {
		return scene.Point{}, false
	}
	a, b, c, d := p.area(source), m.area(source), p.area(target), m.area(target)
	const tolerance = 0.05 // sums of rounded numbers
	same := func(x, y float64) bool { return math.Abs(x-y) < tolerance }
	by := scene.Point{X: b.X - a.X, Y: b.Y - a.Y}
	if math.Abs(by.X) < tolerance {
		by.X = 0
	}
	if math.Abs(by.Y) < tolerance {
		by.Y = 0
	}
	return by, same(d.X-c.X, by.X) && same(d.Y-c.Y, by.Y) && same(a.W, b.W) && same(a.H, b.H) && same(c.W, d.W) && same(c.H, d.H)
}

// bend stretches the course that a line has on a page to where its ends are
// now. All X are changed by one function and all Y by another, so right angles
// stay so. This is not possible if the ends changed sides.
func (m *merger) bend(p *page, e *node, origin scene.Rect) ([]scene.Point, bool) {
	source, target := e.cell.attr("source"), e.cell.attr("target")
	if p.at[source] == nil || p.at[target] == nil {
		return nil, false
	}
	a, b, c, d := p.area(source), m.area(source), p.area(target), m.area(target)
	if !near(a.W, b.W) || !near(a.H, b.H) || !near(c.W, d.W) || !near(c.H, d.H) {
		return nil, false
	}
	x, okX := stretch(a.X, a.Right(), b.X-a.X, c.X, c.Right(), d.X-c.X)
	y, okY := stretch(a.Y, a.Bottom(), b.Y-a.Y, c.Y, c.Bottom(), d.Y-c.Y)
	if !okX || !okY {
		return nil, false
	}
	o := p.area(e.parent())
	var points []scene.Point
	for _, q := range e.geometry().points {
		points = append(points, scene.Point{X: round(x(q.X+o.X) - origin.X), Y: round(y(q.Y+o.Y) - origin.Y)})
	}
	return points, true
}

// stretch returns a function that moves one interval by a distance and another
// by another, and what is between them in proportion.
func stretch(from1, to1, by1, from2, to2, by2 float64) (func(float64) float64, bool) {
	if math.Abs(by1-by2) < 0.05 {
		return func(v float64) float64 { return v + by1 }, true
	}
	if from2 < from1 {
		to1, by1, from2, by2 = to2, by2, from1, by1
	}
	if to1 >= from2 || to1+by1 >= from2+by2 {
		return nil, false
	}
	return func(v float64) float64 {
		switch {
		case v <= to1:
			return v + by1
		case v >= from2:
			return v + by2
		}
		return v + by1 + (by2-by1)*(v-to1)/(from2-to1)
	}, true
}
