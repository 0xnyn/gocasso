package build

import (
	"slices"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/scene"
	"github.com/0xnyn/gocasso/internal/style"
)

func (b *builder) edges() {
	for _, a := range b.plan.arrows {
		from, ok1 := b.index[a.from]
		to, ok2 := b.index[a.to]
		if !ok1 || !ok2 || b.out.Within(from, to) || b.out.Within(to, from) {
			continue
		}
		if a.invisible {
			// The reference has these lines in its layout, without colour.
			b.out.Hints = append(b.out.Hints, scene.Hint{Before: from, After: to})
			continue
		}
		e := scene.Edge{
			ID: "e" + strconv.Itoa(len(b.out.Edges)+1), From: from, To: to, Both: a.both, Dashed: a.dashed,
			Text: a.text, Color: style.EdgeColor(b.provider), Width: style.EdgeWidth,
			Halo: style.EdgeHalo(b.provider),
		}
		switch a.kind {
		case nodeArrow:
			e.Steps = b.edgeSteps[[2]string{a.from, a.to}]
			e.Label = b.edgeLabel(a.text, e.Steps)
		case groupLink:
			e.Kind, e.Name, e.Width = scene.GroupLink, a.name, style.PeeringWidth
			e.Color = style.PeeringColor
			e.Label = b.peeringLabel(a.link.Icon, a.text, e.Color)
		case boxLinkArrow:
			e.Kind, e.Count, e.Width = scene.BoxLink, a.count, style.BoxLinkWidth
		}
		b.out.Edges = append(b.out.Edges, e)
	}
}

// edgeLabel has the steps and the text, on a ground on which it can be read
// wherever the line goes.
func (b *builder) edgeLabel(s string, steps []scene.Step) scene.Block {
	color := style.EdgeText
	for _, st := range steps {
		// The text takes the colour of its flow, if that has one.
		if st.Color != style.StepColor {
			color = st.Color
			break
		}
	}
	const pad = 4
	var lines []scene.Block
	for _, l := range b.wrap(s, style.EdgeTextSize, false, 260) {
		lines = append(lines, b.words(l, style.EdgeTextSize, false, color))
	}
	words := column(0, lines...)
	if !words.Empty() {
		words.W += 2 * pad
		ground := scene.Panel{R: scene.Rect{W: words.W, H: words.H}, Style: scene.Style{Fill: style.Ground(color), Radius: 3}}
		words.Items = append([]scene.Item{ground}, move(words.Items, pad, 0)...)
	}
	return row(4, b.steps(steps), words)
}

// peeringLabel is an icon with the caption below it, or the caption alone.
func (b *builder) peeringLabel(icon, caption, color string) scene.Block {
	var picture scene.Block
	if icon != "" {
		if data, meta, ok := b.icons.OpenPath(icon); ok {
			r := scene.Rect{W: style.PeeringIcon, H: style.PeeringIcon}
			picture = scene.Block{W: r.W, H: r.H, Items: []scene.Item{b.fit(b.picture(data, meta), r)}}
		}
	}
	const pad = 4
	block := column(2, picture, b.words(caption, style.PeeringTextSize, false, color))
	if block.Empty() {
		return block
	}
	block.W += 2 * pad
	ground := scene.Panel{R: scene.Rect{W: block.W, H: block.H}, Style: scene.Style{Fill: "#FFFFFF", Radius: 4}}
	block.Items = append([]scene.Item{ground}, move(block.Items, pad, 0)...)
	return block
}

// column stacks blocks, centred.
func column(gap float64, parts ...scene.Block) scene.Block {
	var out scene.Block
	for _, p := range parts {
		out.W = max(out.W, p.W)
	}
	for _, p := range parts {
		if p.Empty() {
			continue
		}
		if out.H > 0 {
			out.H += gap
		}
		out.Items = append(out.Items, move(p.Items, (out.W-p.W)/2, out.H)...)
		out.H += p.H
	}
	return out
}

// wrap breaks a text into lines of at most width points; a longer word gets a
// line of its own.
func (b *builder) wrap(s string, size float64, bold bool, width float64) []string {
	var lines []string
	for _, w := range strings.Fields(s) {
		if n := len(lines); n > 0 && b.text.Width(lines[n-1]+" "+w, size, bold) <= width {
			lines[n-1] += " " + w
		} else {
			lines = append(lines, w)
		}
	}
	return lines
}

// How many children without arrows go in a row (MAX_NODES_PER_ROW and
// MAX_GROUPS_PER_ROW), at least.
const (
	nodesPerRow  = 3
	groupsPerRow = 2
)

// grid asks for rows where a container has many children that no arrow places.
// The reference does it for all children, with columns of invisible arrows;
// here those with arrows go where these take them.
func (b *builder) grid() {
	s := b.out
	placed := make([]bool, len(s.Boxes))
	mark := func(i, j int) {
		a, c := s.Diverge(i, j)
		placed[a], placed[c] = true, true
	}
	for _, e := range s.Edges {
		mark(e.From, e.To)
	}
	for _, h := range s.Hints {
		mark(h.Before, h.After)
	}
	zones := setOf(b.plan.common.Tables.RegionTypes, []string{"aws_az", "tv_aws_az", "tv_azurerm_zone", "tv_gcp_zone"})
	for _, x := range s.Boxes {
		var nodes, groups []int
		for _, c := range x.Children {
			switch {
			case placed[c]:
			case s.Boxes[c].Kind == scene.Container:
				groups = append(groups, c)
			default:
				nodes = append(nodes, c)
			}
		}
		b.columns(nodes, max(nodesPerRow, side(len(nodes))))
		perRow := max(groupsPerRow, side(len(groups)))
		if len(groups) <= 4 && !slices.ContainsFunc(groups, func(i int) bool { return !zones[s.Boxes[i].Type] }) {
			perRow = len(groups) // zones are a row, not a grid
		}
		b.columns(groups, perRow)
	}
}

// side is the width of a grid of n that is wider than high.
func side(n int) int {
	w := 1
	for w*w < n {
		w++
	}
	return w
}

func (b *builder) columns(boxes []int, width int) {
	for i := width; i < len(boxes); i++ {
		b.out.Hints = append(b.out.Hints, scene.Hint{Before: boxes[i-width], After: boxes[i]})
	}
}

func (b *builder) furniture() {
	title := b.opt.Title
	if v := b.st.Annotations.Get("title"); title == "" && graph.Truthy(v) {
		title = graph.PyStr(v)
	}
	if strings.TrimSpace(title) == "" {
		title = DefaultTitle
	}
	var lines []scene.Block
	for _, l := range b.wrap(title, style.TitleSize, false, 1600) {
		lines = append(lines, b.words(l, style.TitleSize, false, style.Ink))
	}
	b.out.Title = column(0, lines...)
	b.out.Footer = b.footer(b.opt.Footer)
	b.out.Legend = b.legendBlock()
}

const border = 1.5

// footer is a table: the program, and beside it time and source.
func (b *builder) footer(f Footer) scene.Block {
	if f == (Footer{}) {
		return scene.Block{}
	}
	const pad = 14
	left := b.words(f.Generator, style.SmallSize, false, style.Ink)
	var names, values []scene.Block
	for _, r := range [][2]string{{"Timestamp:", f.Timestamp}, {"Source:", sourceLabel(f.Source)}} {
		if r[1] != "" {
			names = append(names, b.words(r[0], style.SmallSize, false, style.Ink))
			values = append(values, b.words(r[1], style.SmallSize, false, style.Ink))
		}
	}
	line := scene.Style{Stroke: style.Ink, Width: border}
	rowH := style.SmallSize*1.2 + 2*pad
	h := float64(rowH * float64(max(1, len(names))))
	out := scene.Block{H: h, W: left.W + 2*pad}
	out.Items = move(left.Items, pad, (h-left.H)/2)
	if len(names) > 0 {
		nameW, valueW := 0.0, 0.0
		for i := range names {
			nameW, valueW = max(nameW, names[i].W), max(valueW, values[i].W)
		}
		x := out.W
		for i := range names {
			y := float64(rowH * float64(i))
			out.Items = append(out.Items,
				scene.Panel{R: scene.Rect{X: x, Y: y, W: nameW + 2*pad, H: rowH}, Style: line},
				scene.Panel{R: scene.Rect{X: x + nameW + 2*pad, Y: y, W: valueW + 2*pad, H: rowH}, Style: line})
			out.Items = append(out.Items, move(names[i].Items, x+pad, y+pad)...)
			out.Items = append(out.Items, move(values[i].Items, x+nameW+3*pad, y+pad)...)
		}
		out.W += nameW + valueW + 4*pad
	}
	frame := scene.Panel{R: scene.Rect{W: out.W, H: out.H}, Style: scene.Style{Stroke: style.Ink, Fill: "#FFFFFF", Width: border}}
	out.Items = append([]scene.Item{frame}, out.Items...)
	return out
}

// legendBlock lists the steps of each flow under its name, and explains the
// frames of inferred resources and what is to say about units, if there are any.
func (b *builder) legendBlock() scene.Block {
	notes := b.notes()
	if len(b.legend) == 0 && len(notes) == 0 {
		return scene.Block{}
	}
	const (
		pad, gap  = 14.0, 12.0
		maxDetail = 760.0
		scale     = 0.8
	)
	str := func(v graph.Value) string {
		if v == nil {
			return ""
		}
		return graph.PyStr(v)
	}
	discW, nameW := 0.0, 0.0
	for _, l := range b.legend {
		discW = max(discW, style.StepDiameter(l.Step)*scale)
		nameW = max(nameW, b.text.Width(str(l.XLabel), style.SmallSize, true))
	}
	detailX := pad + discW + gap
	if nameW > 0 {
		detailX += nameW + gap
	}
	out := scene.Block{H: pad}
	flow := ""
	for i, l := range b.legend {
		if i == 0 || l.Flow != flow {
			if flow = l.Flow; i > 0 {
				out.H += 8
			}
			head := b.words("Flow: "+flow, style.SmallSize+2, true, style.Ink)
			out.Items = append(out.Items, move(head.Items, pad, out.H)...)
			out.H += head.H + 6
			out.W = max(out.W, pad+head.W)
		}
		disc := b.step(style.StepOf(l.Step, str(l.Color)), scale)
		name := b.words(str(l.XLabel), style.SmallSize, true, style.Ink)
		lines := b.wrap(str(l.Detail), style.SmallSize, false, maxDetail)
		lineH := style.SmallSize * 1.2
		h := max(disc.H, lineH*float64(len(lines)))
		out.Items = append(out.Items, move(disc.Items, pad+float64((discW-disc.W)/2), out.H)...)
		top := out.H + max(0, (disc.H-lineH)/2)
		out.Items = append(out.Items, move(name.Items, pad+discW+gap, top)...)
		out.W = max(out.W, pad+discW+gap+name.W)
		for j, s := range lines {
			t := b.words(s, style.SmallSize, false, style.Ink)
			out.Items = append(out.Items, move(t.Items, detailX, top+float64(lineH*float64(j)))...)
			out.W = max(out.W, detailX+t.W)
		}
		out.H += h + 6
	}
	if len(b.legend) > 0 && len(notes) > 0 {
		out.H += 8
	}
	for _, n := range notes {
		var lines []scene.Block
		x := pad
		if n.swatch != nil {
			x += swatchW + gap
		}
		for _, l := range b.wrap(n.text, style.SmallSize, n.bold, maxDetail) {
			lines = append(lines, b.words(l, style.SmallSize, n.bold, style.Ink))
		}
		for i, l := range lines {
			if i == 0 && n.swatch != nil {
				out.Items = append(out.Items, move(n.swatch, pad, out.H+float64((l.H-swatchH)/2))...)
			}
			out.Items = append(out.Items, move(l.Items, x, out.H)...)
			out.W = max(out.W, x+l.W)
			out.H += l.H
		}
		out.H += 6
	}
	out.W += pad
	out.H += pad - 6
	frame := scene.Panel{R: scene.Rect{W: out.W, H: out.H}, Style: scene.Style{Stroke: style.Ink, Fill: "#FFFFFF", Width: border}}
	out.Items = append([]scene.Item{frame}, out.Items...)
	return out
}
