package drawio

import (
	"strings"

	"github.com/0xnyn/gocasso/internal/scene"
)

// staleKey marks a cell whose resource is gone. Its value is the opacity that
// the cell and its label had before.
const staleKey = "gocassoStale"

// apply writes the decisions into the cells of the file.
func (m *merger) apply() {
	for _, k := range m.cells {
		if k.was != nil && k.now != nil {
			m.content(k)
		}
		if k.was == nil && k.origin == free {
			rest, _ := splitEnds(parseStyle(k.out.cell.attr("style")))
			k.out.cell.set("style", rest.String())
		}
		if k.stale {
			style := parseStyle(k.out.cell.attr("style"))
			if !style.has(staleKey) {
				was := style.get("opacity") + "/" + style.get("textOpacity")
				k.out.cell.set("style", style.with("opacity", "35").with("textOpacity", "50").with(staleKey, was).String())
			}
		}
		if k.now == nil {
			m.detach(k)
		}
		if k.parent != k.out.parent() {
			k.out.cell.set("parent", k.parent)
		}
		if k.now != nil || k.parent != k.was.parent() || !k.g.same(k.was.geometry()) {
			k.out.setGeometry(k.g)
		}
	}
}

// content merges label, style and ends.
func (m *merger) content(k *kin) {
	updated := false
	was, now := k.was.label(), k.now.label()
	switch {
	case was == now:
	case k.rec == nil || short(was) == k.rec.Value:
		k.out.setLabel(now)
		updated = true
	default:
		m.report.KeptText = append(m.report.KeptText, k.id)
	}

	// Only marks have a tooltip, and nobody writes one of those by hand.
	if now := k.now.outer.attr("tooltip"); k.now.outer != k.now.cell && k.was.outer != k.was.cell && k.was.outer.attr("tooltip") != now {
		k.out.outer.set("tooltip", now)
		updated = true
	}

	text := k.was.cell.attr("style")
	style := unfade(parseStyle(text))
	mine, ends := splitEnds(style)
	theirs := parseStyle(k.now.cell.attr("style"))
	fresh, freshEnds := splitEnds(theirs)
	result := style
	if k.rec != nil {
		base := parseStyle(k.rec.Style)
		byHand := !sameStyle(shortened(mine), base)
		switch {
		case sameStyle(shortened(fresh), base): // nothing new
		case !byHand:
			result, updated = theirs, true
		default:
			merged := mergeStyle(style, base, fresh)
			updated = updated || !sameStyle(merged, style)
			result = merged
		}
		if byHand {
			m.report.KeptStyle = append(m.report.KeptStyle, k.id)
		}
	}
	if k.edge {
		want := ends
		switch k.origin {
		case asExported:
			want = freshEnds
		case free:
			want = nil
		}
		rest, have := splitEnds(result)
		if !sameStyle(have, want) {
			result = append(rest, want...)
		}
		for _, end := range []string{"source", "target"} {
			is, should := k.was.cell.attr(end), k.now.cell.attr(end)
			if is != should && m.at[is] == nil && (is != "" || k.rec == nil) {
				k.out.cell.set(end, should)
			}
		}
	}
	if s := result.String(); !sameStyle(result, parseStyle(text)) {
		k.out.cell.set("style", s)
	}
	if updated {
		m.report.Updated = append(m.report.Updated, k.id)
	}
}

func shortened(s entries) entries {
	out := make(entries, len(s))
	for i, e := range s {
		out[i] = attribute{e.name, short(e.value)}
	}
	return out
}

// sameStyle compares what styles mean: the last entry of a name counts, and
// the order does not.
func sameStyle(a, b entries) bool {
	for _, pair := range [][2]entries{{a, b}, {b, a}} {
		for _, e := range pair[0] {
			if !pair[1].has(e.name) || a.get(e.name) != b.get(e.name) {
				return false
			}
		}
	}
	return true
}

// mergeStyle takes over the entries that the project changed since the last
// export, except those that were also changed by hand.
func mergeStyle(style, base, fresh entries) entries {
	for _, list := range []entries{fresh, base} {
		for _, e := range list {
			name := e.name
			if fresh.has(name) == base.has(name) && short(fresh.get(name)) == base.get(name) {
				continue
			}
			if style.has(name) != base.has(name) || short(style.get(name)) != base.get(name) {
				continue
			}
			if fresh.has(name) {
				style = style.with(name, fresh.get(name))
			} else {
				style = style.without(name)
			}
		}
	}
	return style
}

// unfade undoes the mark of a stale cell whose resource is back.
func unfade(style entries) entries {
	if !style.has(staleKey) {
		return style
	}
	opacity, text, _ := strings.Cut(style.get(staleKey), "/")
	style = style.without(staleKey)
	for _, e := range []attribute{{"opacity", opacity}, {"textOpacity", text}} {
		if e.value == "" {
			style = style.without(e.name)
		} else {
			style = style.with(e.name, e.value)
		}
	}
	return style
}

// detach gives a line that was added by hand a loose end where the cell was
// that is gone.
func (m *merger) detach(k *kin) {
	if !k.edge {
		return
	}
	lost := false
	for _, end := range []string{"source", "target"} {
		id := k.was.cell.attr(end)
		if !m.gone[id] {
			continue
		}
		at, o := m.old.area(id).Center(), m.old.area(k.parent)
		k.out.cell.unset(end)
		g := k.out.cell.find("mxGeometry")
		if g == nil {
			g = &element{name: "mxGeometry", changed: true, attrs: []attribute{{"relative", "1"}, {"as", "geometry"}}}
			k.out.cell.children = append(k.out.cell.children, g)
		}
		g.setPoint(end+"Point", scene.Point{X: at.X - o.X, Y: at.Y - o.Y})
		lost = true
	}
	if lost {
		m.report.Detached = append(m.report.Detached, k.id)
	}
}

// save writes the snapshot for the next merge, and the size of the page.
func (m *merger) save() error {
	s := &snapshot{W: m.export.model.attr("pageWidth"), H: m.export.model.attr("pageHeight")}
	s.Settings, s.Source = m.opts.Origin.Settings, m.opts.Origin.Source
	for _, side := range [][3]string{{"pageWidth", m.wasPage().W, s.W}, {"pageHeight", m.wasPage().H, s.H}} {
		if m.old.model.attr(side[0]) == side[1] {
			m.old.model.set(side[0], side[2])
		}
	}
	for _, f := range m.export.cells {
		if f.id == "0" || f.id == layer {
			continue
		}
		k := m.at[f.id]
		if k == nil { // deleted by hand; remembered, so that it stays so
			s.Cells = append(s.Cells, m.exported[f.id])
			continue
		}
		r := m.exported[f.id]
		r.setGeometry(k.g)
		_, ends := splitEnds(parseStyle(k.out.cell.attr("style")))
		r.Ends = ends.String()
		if k.parent != r.Parent {
			r.In = k.parent
		}
		r.Moved, r.Sized, r.Taken = k.moved, k.sized, k.taken
		s.Cells = append(s.Cells, r)
	}
	for _, k := range m.cells {
		if k.stale {
			r := record{ID: k.id}
			if k.rec != nil {
				r = *k.rec
			}
			r.Stale = true
			s.Cells = append(s.Cells, r)
		}
	}
	return m.old.writeSnapshot(s)
}

func (m *merger) wasPage() snapshot {
	if m.snap == nil {
		return snapshot{W: "none", H: "none"}
	}
	return *m.snap
}
