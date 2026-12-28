package mark

import (
	"cmp"
	"slices"

	"github.com/0xnyn/gocasso/internal/scene"
	"github.com/0xnyn/gocasso/internal/scene/text"
	"github.com/0xnyn/gocasso/internal/style"
)

// The marks of an overlay are one of these layers, by their tones.
const (
	changes = "Planned changes"
	drift   = "Compared with the state"
	costs   = "Costs"
)

// Meaning says what a mark means in general, while its title is about one
// resource; sign is what stands for all marks that mean the same.
func Meaning(m scene.Mark) (sign, meaning string) {
	_, meaning = explain(m)
	if m.Tone == "cost" && m.Text != "?" {
		return "$", meaning
	}
	return m.Text, meaning
}

func explain(m scene.Mark) (layer, meaning string) {
	switch m.Tone {
	case "create":
		return changes, "create"
	case "update":
		return changes, "update, or several resources with different changes"
	case "replace":
		return changes, "replace"
	case "delete":
		return changes, "delete"
	case "drift":
		switch m.Text {
		case "+":
			return drift, "in the code, but not deployed"
		case "-":
			return drift, "deployed, but not in the code"
		}
		return drift, "deployed with other values"
	case "cost":
		if m.Text == "?" {
			return costs, "cost not known"
		}
		return costs, "cost a month; + means that more is not known"
	}
	return changes, m.Title
}

// Rank is the order of signs in a legend: as terraform plan sums up, then the rest.
func Rank(sign string) int {
	if i := slices.Index([]string{"+", "~", "\u00b1", "-", "."}, sign); i >= 0 {
		return i
	}
	return 9
}

// legend is a frame with each kind of mark that is drawn, and what it means, under
// the name of its layer.
func legend(m *text.Measurer, s *scene.Scene) scene.Block {
	type entry struct{ layer, sign, tone, meaning string }
	var list []entry
	add := func(x scene.Mark) {
		if x.Block.Empty() {
			return
		}
		sign, meaning := Meaning(x)
		layer, _ := explain(x)
		if e := (entry{layer, sign, x.Tone, meaning}); meaning != "" && !slices.Contains(list, e) {
			list = append(list, e)
		}
	}
	for i := range s.Boxes {
		add(s.Boxes[i].Mark)
	}
	for i := range s.Edges {
		add(s.Edges[i].Mark)
	}
	if len(list) == 0 {
		return scene.Block{}
	}
	slices.SortFunc(list, func(a, b entry) int {
		return cmp.Or(cmp.Compare(a.layer, b.layer), cmp.Compare(Rank(a.sign), Rank(b.sign)), cmp.Compare(a.sign, b.sign),
			cmp.Compare(a.meaning, b.meaning), cmp.Compare(a.tone, b.tone))
	})
	const (
		pad, gap, high = 14.0, 12.0, 28.0
		border         = 1.5
	)
	out := scene.Block{H: pad}
	line := func(x float64, s string, size float64, bold bool, rowH float64) {
		w := m.Width(s, size, bold)
		out.Items = append(out.Items, scene.Text{
			X: x, Y: out.H + rowH/2 + size*(text.Ascent-text.Descent)/2, S: s, Size: size, Bold: bold, Color: style.Ink, W: w,
		})
		out.W = max(out.W, x+w)
	}
	signs, signW := make([]scene.Block, len(list)), 0.0
	for i, e := range list {
		signs[i] = draw(m, scene.Mark{Text: e.sign, Tone: e.tone}, 4*high, high).Block
		signW = max(signW, signs[i].W)
	}
	for i, e := range list {
		if i == 0 || e.layer != list[i-1].layer {
			if i > 0 {
				out.H += 8
			}
			const size = style.SmallSize + 2
			line(pad, e.layer, size, true, size*text.LineHeight)
			out.H += size*text.LineHeight + 6
		}
		for _, it := range signs[i].Items {
			dx := pad + float64((signW-signs[i].W)/2)
			switch it := it.(type) {
			case scene.Panel:
				it.R = it.R.Moved(dx, out.H)
				out.Items = append(out.Items, it)
			case scene.Text:
				it.X, it.Y = it.X+dx, it.Y+out.H
				out.Items = append(out.Items, it)
			}
		}
		line(pad+signW+gap, e.meaning, style.SmallSize, false, high)
		out.H += high + 6
	}
	out.W += pad
	out.H += pad - 6
	frame := scene.Panel{R: scene.Rect{W: out.W, H: out.H}, Style: scene.Style{Stroke: style.Ink, Fill: "#FFFFFF", Width: border}}
	out.Items = append([]scene.Item{frame}, out.Items...)
	return out
}
