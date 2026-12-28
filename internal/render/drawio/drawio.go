package drawio

import (
	"context"
	"fmt"
	"html"
	"io"
	"math"
	"path"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/scene"
)

// Renderer writes draw.io files.
type Renderer struct{}

// Render implements render.Renderer.
func (Renderer) Render(ctx context.Context, w io.Writer, s *scene.Scene, g *layout.Geometry) error {
	if err := g.Check(s); err != nil {
		return err
	}
	lib, err := newLibrary(s.Provider, s.Images)
	if err != nil {
		return err
	}
	b := &builder{
		s: s, g: g, lib: lib, scale: scaleOf(s.Provider), taken: map[string]bool{"0": true, layer: true},
		ids: make([]string, len(s.Boxes)), drawn: make([]scene.Rect, len(s.Boxes)),
	}
	b.boxes()
	for i := range s.Edges {
		b.edge(i)
	}
	b.furniture("title", s.Title, g.Title)
	b.furniture("footer", s.Footer, g.Footer)
	b.furniture("legend", s.Legend, g.Legend)
	b.furniture("mark-legend", s.MarkLegend, g.MarkLegend)
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := w.Write(document(b.cells, math.Ceil(g.W*b.scale), math.Ceil(g.H*b.scale))); err != nil {
		return fmt.Errorf("write draw.io file: %w", err)
	}
	return nil
}

// scaleOf brings the icons to the size they have in draw.io's palette. All
// else shrinks with them, so that nothing overlaps that did not before.
func scaleOf(provider string) float64 {
	icon := 128.0 // style.CardOf, without --iconsize
	switch provider {
	case "azure":
		icon = 104
	case "gcp":
		icon = 92
	}
	return paletteSize(provider) / icon
}

type builder struct {
	s     *scene.Scene
	g     *layout.Geometry
	lib   *library
	scale float64
	cells []cell
	taken map[string]bool
	// ids and drawn are the cell of each box and its place on the page.
	ids   []string
	drawn []scene.Rect
}

// id makes a cell ID that is not in use. IDs are made from resource addresses,
// not from positions in a list, so that a cell can be found again in a later
// export of the same project.
func (b *builder) id(base string) string {
	id := base
	for n := 2; b.taken[id]; n++ {
		id = base + "#" + strconv.Itoa(n)
	}
	b.taken[id] = true
	return id
}

// px converts an area of the page to pixels. Edges of areas are rounded, not
// sizes, so that what touches still does.
func (b *builder) px(r scene.Rect) scene.Rect {
	x, y := round(r.X*b.scale), round(r.Y*b.scale)
	return scene.Rect{X: x, Y: y, W: round(round(r.Right()*b.scale) - x), H: round(round(r.Bottom()*b.scale) - y)}
}

func (b *builder) point(p scene.Point) scene.Point {
	return scene.Point{X: round(p.X * b.scale), Y: round(p.Y * b.scale)}
}

func (b *builder) add(c cell) { b.cells = append(b.cells, c) }

// place says how to position something in its parent.
type place func(c *cell, r scene.Rect)

// inside is a fixed position in a parent at an area of the page.
func inside(parent scene.Rect) place {
	return func(c *cell, r scene.Rect) {
		c.at = scene.Rect{X: round(r.X - parent.X), Y: round(r.Y - parent.Y), W: r.W, H: r.H}
	}
}

// pinned is a position that keeps its distance from a corner of the parent, or
// from the middle of a side, when the parent is resized. x and y are 0, 0.5 or 1.
func pinned(parent scene.Rect, x, y float64) place {
	return func(c *cell, r scene.Rect) {
		c.relative = true
		c.at = scene.Rect{X: x, Y: y, W: r.W, H: r.H}
		c.offset = scene.Point{X: round(r.X - parent.X - float64(x*parent.W)), Y: round(r.Y - parent.Y - float64(y*parent.H))}
	}
}

// boxes adds the containers and nodes. A cell is painted after its parent and
// earlier siblings, and scenes list parents first, so the order is right.
func (b *builder) boxes() {
	for i, x := range b.s.Boxes {
		name := x.Name
		if name == "" {
			name = x.ID
		}
		if x.Name == "" && x.ID == "cloud" {
			b.ids[i] = b.id("cloud")
		} else {
			b.ids[i] = b.id("resource:" + name)
		}
		parent, at := layer, scene.Rect{}
		if x.Parent >= 0 {
			parent, at = b.ids[x.Parent], b.drawn[x.Parent]
		}
		if x.Kind == scene.Container {
			b.container(i, parent, at)
		} else {
			b.node(i, parent, at)
		}
	}
	// Captions with pictures come last in their container, above what is in it.
	for i, x := range b.s.Boxes {
		if x.Kind == scene.Container {
			b.captionItems(i)
		}
	}
	for i := range b.s.Boxes {
		b.mark(i)
	}
}

// mark adds the mark of a box as a part of it, with the words as its tooltip.
// That of a container keeps to its corner when the container is resized.
func (b *builder) mark(i int) {
	x := &b.s.Boxes[i]
	area := x.MarkArea(b.g.Boxes[i])
	if area.Empty() {
		return
	}
	at := inside(b.drawn[i])
	if x.Kind == scene.Container {
		if x.Title.Side == scene.Bottom && !x.Title.Empty() {
			at = pinned(b.drawn[i], 0, 0)
		} else {
			at = pinned(b.drawn[i], 1, 1)
		}
	}
	b.sign(b.ids[i], x.Mark, area, at)
}

// sign adds a mark as a part of a cell.
func (b *builder) sign(parent string, m scene.Mark, area scene.Rect, at place) {
	c := cell{id: b.id(parent + "/mark"), parent: parent, value: html.EscapeString(m.Text), tooltip: html.EscapeString(m.Title)}
	st := styles{"html=1", "connectable=0", "resizable=0", "spacing=0", "align=center", "verticalAlign=middle"}
	for _, it := range m.Block.Items {
		switch it := it.(type) {
		case scene.Panel:
			st = append(st, b.panel(it.Style)...)
		case scene.Text:
			st = append(append(st, b.font([]scene.Text{it})...), flag("fontStyle", it.Bold))
		case scene.Picture, scene.Disc:
		}
	}
	c.style = st.String()
	at(&c, b.px(area))
	b.add(c)
}

// container adds the frame of a container with its caption as the label. The
// reference puts all containers directly on the page (KW-51); here each is a
// child of the one around it and moves with it.
func (b *builder) container(i int, parent string, at scene.Rect) {
	x := &b.s.Boxes[i]
	r := b.px(b.g.Boxes[i])
	b.drawn[i] = r
	c := cell{id: b.ids[i], parent: parent}
	inside(at)(&c, r)
	st, text, _ := b.frame(x)
	if text != "" {
		c.value = html.EscapeString(text)
	}
	if !b.nativeCaption(x) {
		st = append(st, b.captionPlace(i)...)
	}
	// Children keep their size if the container is resized.
	c.style = append(st, "container=1", "collapsible=0", "recursiveResize=0").String()
	c.tooltip = tooltip(x)
	b.add(c)
}

// tooltip is what a cell says about its box; draw.io reads it as HTML.
func tooltip(x *scene.Box) string {
	note := html.EscapeString(x.Note)
	switch {
	case x.Inferred && note != "":
		return scene.InferredNote + ". " + note
	case x.Inferred:
		return scene.InferredNote
	}
	return note
}

// frame returns the style of a container, its caption, and whether draw.io has
// a group for its class.
func (b *builder) frame(x *scene.Box) (st styles, caption string, isNative bool) {
	size, ink := 14.0, "#232F3E"
	for _, it := range x.Title.Items {
		if t, ok := it.(scene.Text); ok {
			caption, size, ink = t.S, b.fontSize(t.Size), t.Color
		}
	}
	if group, ok := b.lib.groups[x.Class]; ok {
		if caption == "" {
			caption = x.Label // the AWS cloud has only a logo in other formats
		}
		stroke, font := group.Stroke, group.Font
		// The reference makes every subnet a green, public one (KW-54). Which
		// it is has been decided already, by the picture in the caption.
		if x.Class == "SubnetGroup" && !b.public(x) {
			stroke, font = "#00A4A6", "#147EBA"
		}
		if x.Class == "VPCgroup" {
			font = ink // draw.io's #AAB7B8 is hard to read on white
		}
		return styles{
			"sketch=0", "outlineConnect=0", "gradientColor=none", "html=1", set("fontSize", size), "fontStyle=0",
			"shape=mxgraph.aws4.group", "grIcon=mxgraph.aws4." + group.Icon, "strokeColor=" + stroke, "fillColor=" + orNone(group.Fill),
			"verticalAlign=top", "align=left", "spacingLeft=30", "fontColor=" + font, flag("dashed", x.Style.Dashed), "pointerEvents=0",
		}, caption, true
	}
	if centered, ok := b.lib.centered[x.Class]; ok {
		centered = strings.TrimSuffix(strings.Replace(centered, "whiteSpace=wrap;", "", 1), ";")
		for _, drop := range []string{"container=1;", "collapsible=0;", "recursiveResize=0;"} {
			centered = strings.Replace(centered, drop, "", 1) // set for all containers
		}
		// Less space between icon and caption: the layout has room for one line.
		centered = strings.Replace(centered, "spacingTop=25", "spacingTop=20", 1)
		return styles{strings.Replace(centered, "fontSize=12", set("fontSize", size), 1)}, caption, true
	}
	st = styles{"html=1", set("fontSize", size)}
	if simple, ok := b.lib.simple[x.Class]; ok {
		return append(st, "strokeColor="+simple.Stroke, "fillColor="+orNone(simple.Fill), "fontColor="+simple.Font,
			flag("dashed", simple.Dashed), "pointerEvents=0"), caption, false
	}
	st = append(st, b.panel(x.Style)...)
	if x.Style.Fill == "" {
		st = append(st, "pointerEvents=0") // a click inside is for what is there
	}
	return append(st, "fontColor="+ink), caption, false
}

func (b *builder) public(x *scene.Box) bool {
	return x.Icon >= 0 && path.Base(b.s.Images[x.Icon].Path) == "public-subnet.png"
}

func (b *builder) nativeCaption(x *scene.Box) bool {
	_, _, isNative := b.frame(x)
	return isNative
}

// panel is the style of a rectangle.
func (b *builder) panel(s scene.Style) styles {
	st := styles{"fillColor=" + orNone(s.Fill), "strokeColor=" + orNone(s.Stroke), flag("dashed", s.Dashed)}
	if s.Stroke != "" {
		st = append(st, set("strokeWidth", round(s.Width*b.scale)))
	}
	if s.Radius > 0 {
		st = append(st, "rounded=1", "absoluteArcSize=1", set("arcSize", math.Round(2*s.Radius*b.scale)))
	}
	return st
}

// draw.io moves a label at the top down by so many pixels, and one at the
// bottom up, before it adds the spacing in the style.
const (
	labelTop    = 5
	labelBottom = 1
)

func (b *builder) fontSize(points float64) float64 { return max(1, math.Round(points*b.scale)) }

// captionPlace puts the label of a container where the layout has its text.
func (b *builder) captionPlace(i int) styles {
	x, r, at := &b.s.Boxes[i], b.drawn[i], b.g.Titles[i]
	for _, it := range x.Title.Items {
		t, ok := it.(scene.Text)
		if !ok {
			continue
		}
		text := b.px(textArea(t).Moved(at.X, at.Y))
		st := styles{"spacing=0"}
		if x.Title.Side == scene.Bottom {
			st = append(st, "verticalAlign=bottom", set("spacingBottom", math.Round(r.Bottom()-text.Bottom())-labelBottom))
		} else {
			st = append(st, "verticalAlign=top", set("spacingTop", math.Round(text.Y-r.Y)-labelTop))
		}
		switch x.Title.Align {
		case scene.Left:
			return append(st, "align=left", set("spacingLeft", math.Round(text.X-r.X)))
		case scene.Right:
			return append(st, "align=right", set("spacingRight", math.Round(r.Right()-text.Right())))
		case scene.Center:
			// Beside a picture the text is not in the middle.
			st = append(st, "align=center")
			if shift := math.Round(2 * (text.Center().X - r.Center().X)); shift > 0 {
				st = append(st, set("spacingLeft", shift))
			} else if shift < 0 {
				st = append(st, set("spacingRight", -shift))
			}
			return st
		}
	}
	return nil
}

// captionItems adds the picture of a caption, unless draw.io's group has its
// own, and the badge. They keep to their corner when the container is resized.
func (b *builder) captionItems(i int) {
	x, r := &b.s.Boxes[i], b.drawn[i]
	if !b.nativeCaption(x) {
		side, end := 0.0, 0.0
		if x.Title.Side == scene.Bottom {
			end = 1
		}
		switch x.Title.Align {
		case scene.Left:
		case scene.Center:
			side = 0.5
		case scene.Right:
			side = 1
		}
		for _, it := range x.Title.Items {
			if p, ok := it.(scene.Picture); ok {
				b.picture(b.ids[i], b.lib.caption(p.Image), p.R.Moved(b.g.Titles[i].X, b.g.Titles[i].Y), pinned(r, side, end))
			}
		}
	}
	b.items(b.ids[i]+"/badge", b.ids[i], x.Badge.Items, scene.Point{X: b.g.Badges[i].X, Y: b.g.Badges[i].Y}, pinned(r, 1, 0))
}

// node adds a resource.
func (b *builder) node(i int, parent string, at scene.Rect) {
	x, box := &b.s.Boxes[i], b.g.Boxes[i]
	card, extras := split(x.Items)
	var slot scene.Rect
	var texts []scene.Text
	for _, it := range card {
		switch it := it.(type) {
		case scene.Picture:
			slot = it.R.Moved(box.X, box.Y)
		case scene.Text:
			it.X, it.Y = it.X+box.X, it.Y+box.Y
			texts = append(texts, it)
		case scene.Disc, scene.Panel:
		}
	}
	body := x.Body.Moved(box.X, box.Y)
	if slot.Empty() {
		slot = body
	}
	c := cell{id: b.ids[i], parent: parent, value: markup(texts)}
	look := b.lib.find(x.Type, x.Icon)
	st := b.font(texts)
	switch b.s.Provider {
	case "azure":
		// A card with the picture above the label, both inside.
		b.drawn[i] = b.px(body)
		st = append(b.panel(x.Style), st...)
		st = append(st, "html=1", "align=center")
		if look.image != "" {
			icon := b.fit(look, slot)
			// draw.io adds 5 to the spacing of a picture, but not of a text.
			top := max(0, math.Round(icon.Y-b.drawn[i].Y)-5)
			st = append(st, "shape=label", "image="+look.image, "imageAlign=center", "imageVerticalAlign=top",
				set("imageWidth", icon.W), set("imageHeight", icon.H), set("spacing", top), "verticalAlign=top")
			if len(texts) > 0 {
				st = append(st, set("spacingTop", math.Round(b.px(textArea(texts[0])).Y-b.drawn[i].Y)-top-labelTop))
			}
		}
	case "gcp":
		// A white card with the picture left of the label.
		b.drawn[i] = b.px(body)
		st = append(b.panel(x.Style), st...)
		st = append(st, "html=1", "align=left", "verticalAlign=middle", "spacing=0")
		if len(texts) > 0 {
			st = append(st, set("spacingLeft", math.Round(b.px(textArea(texts[0])).X-b.drawn[i].X)))
		}
	default:
		// A picture with the label below it.
		b.drawn[i] = b.fit(look, slot)
		st = append(append(styles{}, look.style...), st...)
		st = append(st, "verticalLabelPosition=bottom", "verticalAlign=top", "align=center", "spacing=0")
		if len(texts) > 0 {
			st = append(st, set("spacingTop", math.Round(b.px(textArea(texts[0])).Y-b.drawn[i].Bottom())-labelTop))
		}
	}
	c.style = append(st, "container=0", "collapsible=0").String()
	c.tooltip = tooltip(x)
	inside(at)(&c, b.drawn[i])
	b.add(c)
	if b.s.Provider != "azure" && b.s.Provider != "gcp" && x.Style.Visible() {
		// A frame around the picture. Cards have theirs themselves.
		f := cell{id: b.id(c.id + "/frame"), parent: c.id}
		f.style = append(styles{"html=1", "connectable=0", "pointerEvents=0"}, b.panel(x.Style)...).String()
		inside(b.drawn[i])(&f, b.px(body))
		b.add(f)
	}
	if b.s.Provider == "gcp" && look.source != generic {
		b.picture(c.id, look, slot, inside(b.drawn[i]))
	}
	b.items(c.id, c.id, extras, scene.Point{X: box.X, Y: box.Y}, inside(b.drawn[i]))
}

// split separates the picture and label of a node from the badges after them.
func split(items []scene.Item) (card, extras []scene.Item) {
	pictures := 0
	for i, it := range items {
		switch it.(type) {
		case scene.Picture:
			if pictures++; pictures > 1 {
				return items[:i], items[i:]
			}
		case scene.Disc:
			return items[:i], items[i:]
		case scene.Text, scene.Panel:
		}
	}
	return items, nil
}

// fit returns the area in pixels of a shape in the middle of a slot. A native
// shape has the size draw.io gives it, unless the user has changed that of all
// icons; draw.io's shapes are not all square.
func (b *builder) fit(look shape, slot scene.Rect) scene.Rect {
	r := b.px(slot)
	if look.w <= 0 || look.h <= 0 {
		return r
	}
	k := min(1, r.W/look.w, r.H/look.h)
	if full := min(r.W, r.H) / b.lib.defaultPaletteSize; full > 1 {
		k = min(full, r.W/look.w, r.H/look.h)
	}
	w, h := round(look.w*k), round(look.h*k)
	return scene.Rect{X: round(r.X + float64((r.W-w)/2)), Y: round(r.Y + float64((r.H-h)/2)), W: w, H: h}
}

// picture adds a picture alone, as a part of its parent.
func (b *builder) picture(parent string, look shape, slot scene.Rect, at place) {
	c := cell{id: b.id(parent + "/icon"), parent: parent, style: append(append(styles{}, look.style...), "connectable=0").String()}
	at(&c, b.fit(look, slot))
	b.add(c)
}

// textArea is the area of a line of text; its Y is that of the baseline.
func textArea(t scene.Text) scene.Rect {
	const lineHeight, aboveBaseline = 1.2, 0.9465 // package scene/text; draw.io has the same line height
	r := scene.Rect{X: t.X, Y: t.Y - float64(t.Size*aboveBaseline), W: t.W, H: t.Size * lineHeight}
	switch t.Anchor {
	case scene.Left:
	case scene.Center:
		r.X -= float64(t.W / 2)
	case scene.Right:
		r.X -= t.W
	}
	return r
}

// markup is lines of text as draw.io's HTML.
func markup(texts []scene.Text) string {
	lines := make([]string, len(texts))
	for i, t := range texts {
		lines[i] = html.EscapeString(t.S)
		if t.Bold {
			lines[i] = "<b>" + lines[i] + "</b>"
		}
	}
	return strings.Join(lines, "<br>")
}

// font is the style of a text. Without a width to wrap at, lines are as we
// broke them.
func (b *builder) font(texts []scene.Text) styles {
	if len(texts) == 0 {
		return nil
	}
	return styles{set("fontSize", b.fontSize(texts[0].Size)), "fontColor=" + texts[0].Color}
}

// items adds the content of a block, whose corner is at a point of the page,
// as cells with the given prefix to their IDs.
func (b *builder) items(prefix, parent string, items []scene.Item, corner scene.Point, at place) {
	for i := 0; i < len(items); i++ {
		c := cell{parent: parent}
		var r scene.Rect
		switch it := items[i].(type) {
		case scene.Disc:
			// The number of a flow step is the label of its circle.
			c.id = "/step"
			st := styles{"ellipse", "html=1", "aspect=fixed", "resizable=0", "connectable=0", "fillColor=" + it.Fill, "strokeColor=#FFFFFF", "spacing=0"}
			r = scene.Rect{X: it.Center.X - it.R, Y: it.Center.Y - it.R, W: 2 * it.R, H: 2 * it.R}
			if i+1 < len(items) {
				if t, ok := items[i+1].(scene.Text); ok {
					i++
					c.id += "-" + t.S
					c.value = html.EscapeString(t.S)
					st = append(append(st, b.font([]scene.Text{t})...), flag("fontStyle", t.Bold))
				}
			}
			c.style = st.String()
		case scene.Text:
			c.id = "/text"
			c.value = html.EscapeString(it.S)
			align := "left"
			switch it.Anchor {
			case scene.Left:
			case scene.Center:
				align = "center"
			case scene.Right:
				align = "right"
			}
			c.style = append(styles{"text", "html=1", "align=" + align, "verticalAlign=middle", "spacing=0", "strokeColor=none", "fillColor=none", "connectable=0", flag("fontStyle", it.Bold)},
				b.font([]scene.Text{it})...).String()
			r = textArea(it)
		case scene.Panel:
			c.id = "/panel"
			c.style = append(styles{"html=1", "connectable=0"}, b.panel(it.Style)...).String()
			r = it.R
		case scene.Picture:
			b.picture(prefix, b.lib.find("", it.Image), it.R.Moved(corner.X, corner.Y), at)
			b.cells[len(b.cells)-1].parent = parent
			continue
		}
		c.id = b.id(prefix + c.id)
		at(&c, b.px(r.Moved(corner.X, corner.Y)))
		b.add(c)
	}
}

// furniture adds the title, the footer or the legend: one cell for lines of
// text, or a frame with its content in it.
func (b *builder) furniture(name string, block scene.Block, area scene.Rect) {
	if block.Empty() || area.Empty() {
		return
	}
	r := b.px(scene.Rect{X: area.X, Y: area.Y, W: block.W, H: block.H})
	c := cell{id: b.id(name), parent: layer, at: r}
	var texts []scene.Text
	for _, it := range block.Items {
		if t, ok := it.(scene.Text); ok {
			texts = append(texts, t)
		}
	}
	if len(texts) == len(block.Items) {
		c.value = markup(texts)
		c.style = append(styles{"text", "html=1", "align=center", "verticalAlign=middle", "spacing=0", "strokeColor=none", "fillColor=none", "connectable=0"}, b.font(texts)...).String()
		b.add(c)
		return
	}
	items := block.Items
	st := styles{"html=1", "connectable=0", "container=1", "collapsible=0", "recursiveResize=0"}
	if p, ok := items[0].(scene.Panel); ok {
		items = items[1:]
		st = append(st, b.panel(p.Style)...)
	} else {
		st = append(st, "fillColor=none", "strokeColor=none")
	}
	c.style = st.String()
	b.add(c)
	b.items(name, name, items, scene.Point{X: area.X, Y: area.Y}, inside(r))
}
