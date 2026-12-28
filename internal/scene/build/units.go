package build

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/scene"
	"github.com/0xnyn/gocasso/internal/style"
)

// Units is what to show about the root modules of a diagram that has several.
// The links between resources of two units are in the graph like all others;
// what is known less exactly is here, because the graph has no place for it.
type Units struct {
	// Boxes has the node that is the box of a unit, by the unit's ID, if the
	// diagram is grouped by units. Without it networks decide, and what is known
	// about units is listed in the legend.
	Boxes map[string]string
	// Emptied are boxes, such as subnets, that only held resources of other units
	// before the diagram was grouped. They keep their frames.
	Emptied map[string]bool
	// Of has the IDs of the units that a node is from, as a text.
	Of map[string]string
	// Links are the dependencies between units, one for each pair.
	Links []UnitLink
	// Missing are units without anything to draw.
	Missing []MissingUnit
}

// UnitLink says that one unit depends on another.
type UnitLink struct {
	// From depends on To; both are IDs.
	From, To string
	// Exact is set if links between resources in the graph stand for it.
	Exact bool
	// Resources are the resources of From that use To without it being known which
	// resource there.
	Resources []string
}

// MissingUnit is a unit that is not in the graph.
type MissingUnit struct{ Unit, Reason string }

// How units look that are not drawn, and lines between units.
const (
	missingInk = "#B42318"
	emptyInk   = "#6B7280"
	unitInk    = "#475467"
	unitWidth  = 3.5
	// noteLength limits the reason in a tooltip; the warning has all of it.
	noteLength = 240
	// unitRows is how many dependencies the legend lists.
	unitRows = 12
)

// units adds the boxes of units that have no nodes.
func (b *builder) units() {
	u := b.opt.Units
	if u == nil {
		return
	}
	if u.Boxes == nil {
		for i := range b.out.Boxes {
			if of := u.Of[b.out.Boxes[i].Name]; of != "" {
				b.out.Boxes[i].Note = "Unit: " + of
			}
		}
	}
	missing := map[string]bool{}
	for _, m := range u.Missing {
		missing[m.Unit] = true
		name := u.Boxes[m.Unit]
		if _, ok := b.index[name]; name == "" || ok {
			name = "unit." + m.Unit
		}
		b.placeholder(name, m.Unit+" (not drawn)", "The unit "+m.Unit+" is not drawn: "+oneLine(m.Reason), missingInk)
	}
	for _, unit := range slices.Sorted(maps.Keys(u.Boxes)) {
		if _, ok := b.index[u.Boxes[unit]]; !ok && !missing[unit] {
			b.placeholder(u.Boxes[unit], unit+" (nothing drawn)",
				"The unit "+unit+" has only resources that are not drawn, or only around those of other units", emptyInk)
		}
	}
}

// oneLine makes a text fit for a tooltip.
func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > noteLength {
		return string(r[:noteLength-1]) + "…"
	}
	return s
}

// placeholder adds an empty box beside the others in the cloud.
func (b *builder) placeholder(name, caption, note, ink string) {
	i := len(b.out.Boxes)
	parent := slices.IndexFunc(b.out.Boxes, func(x scene.Box) bool { return x.ID == "cloud" })
	size := float64(cmp.Or(b.font, 28)) * 0.8
	x := scene.Box{
		ID: "c" + strconv.Itoa(i+1), Name: name, Label: caption, Kind: scene.Container, Parent: parent, Icon: -1, Pad: 24,
		Style: scene.Style{Stroke: ink, Fill: "#FFFFFF", Width: 2.5, Dashed: true, Radius: 8},
		Note:  note, Missing: true,
	}
	x.Title = scene.Title{Block: b.words(caption, size, false, ink), Align: scene.Center, Inset: 12}
	x.W, x.H = emptySize(x)
	b.index[name] = i
	b.out.Boxes = append(b.out.Boxes, x)
	if parent >= 0 {
		b.out.Boxes[parent].Children = append(b.out.Boxes[parent].Children, i)
	}
}

// unitLinks draws a line from box to box for each dependency between units that
// no line between their resources shows: because it is not known which resources
// take part, or because one was in a network of the other, which this view does
// not show. What has no two boxes is left for the legend.
func (b *builder) unitLinks() {
	u := b.opt.Units
	if u == nil {
		return
	}
	unitAt := map[int]string{}
	for unit, box := range u.Boxes {
		if i, ok := b.index[box]; ok {
			unitAt[i] = unit
		}
	}
	unitOf := func(i int) string {
		for ; i >= 0; i = b.out.Boxes[i].Parent {
			if unit := unitAt[i]; unit != "" {
				return unit
			}
		}
		return ""
	}
	shown := map[[2]string]bool{}
	for _, e := range b.out.Edges {
		from, to := unitOf(e.From), unitOf(e.To)
		shown[[2]string{from, to}], shown[[2]string{to, from}] = true, true
	}
	for _, l := range u.Links {
		if u.Boxes != nil && shown[[2]string{l.From, l.To}] {
			continue
		}
		from, ok1 := b.index[u.Boxes[l.From]]
		to, ok2 := b.index[u.Boxes[l.To]]
		if u.Boxes == nil || !ok1 || !ok2 || b.out.Within(from, to) || b.out.Within(to, from) {
			if !l.Exact || len(l.Resources) > 0 {
				b.unitNotes = append(b.unitNotes, l)
			}
			continue
		}
		b.out.Edges = append(b.out.Edges, scene.Edge{
			ID: "e" + strconv.Itoa(len(b.out.Edges)+1), Kind: scene.UnitLink, From: from, To: to,
			Dashed: true, Color: unitInk, Width: unitWidth, Halo: style.EdgeHalo(b.provider),
		})
	}
}

// legendRow is an entry of the legend that is not a flow step.
type legendRow struct {
	swatch []scene.Item // 34 by 24 points, or nil
	text   string
	bold   bool
}

const swatchW, swatchH = 34.0, 24.0

// notes are the entries of the legend about frames and units.
func (b *builder) notes() []legendRow {
	frame := func(ink string) []scene.Item {
		return []scene.Item{scene.Panel{
			R: scene.Rect{W: swatchW, H: swatchH}, Style: scene.Style{Stroke: ink, Width: 2, Dashed: true, Radius: 5},
		}}
	}
	var rows []legendRow
	if slices.ContainsFunc(b.out.Boxes, func(x scene.Box) bool { return x.Inferred }) {
		rows = append(rows, legendRow{frame(inferredInk), scene.InferredNote, false})
	}
	if slices.ContainsFunc(b.out.Boxes, func(x scene.Box) bool { return x.Missing && x.Style.Stroke == missingInk }) {
		rows = append(rows, legendRow{frame(missingInk), "Placeholder: this unit could not be planned or drawn", false})
	}
	if slices.ContainsFunc(b.out.Edges, func(e scene.Edge) bool { return e.Kind == scene.UnitLink }) {
		var dashes []scene.Item
		for i := range 3 {
			dashes = append(dashes, scene.Panel{
				R: scene.Rect{X: float64(i) * 13, Y: (swatchH - unitWidth) / 2, W: 8, H: unitWidth}, Style: scene.Style{Fill: unitInk},
			})
		}
		rows = append(rows, legendRow{dashes, "Declared dependency: the unit uses the one that the arrow points to", false})
	}
	if len(b.unitNotes) == 0 {
		return rows
	}
	rows = append(rows, legendRow{nil, "Unit dependencies without a line", true})
	for i, l := range b.unitNotes {
		if i == unitRows {
			rows = append(rows, legendRow{nil, "and " + strconv.Itoa(len(b.unitNotes)-i) + " more", false})
			break
		}
		text := l.From + " → " + l.To
		if n := len(l.Resources); n > 0 {
			text += ": " + strings.Join(l.Resources[:min(n, 3)], ", ")
			if n > 3 {
				text += " and " + strconv.Itoa(n-3) + " more"
			}
		}
		rows = append(rows, legendRow{nil, text, false})
	}
	return rows
}
