package build

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/annot"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/icons"
	"github.com/0xnyn/gocasso/internal/rules"
	"github.com/0xnyn/gocasso/internal/scene"
	"github.com/0xnyn/gocasso/internal/scene/label"
	"github.com/0xnyn/gocasso/internal/scene/text"
	"github.com/0xnyn/gocasso/internal/style"
)

// DefaultTitle is the title of a diagram without one.
const DefaultTitle = "Cloud Architecture Diagram"

// Options are the user's choices. The zero value draws as the reference does
// without flags, except for the footer.
type Options struct {
	// Title wins over the title in the annotations.
	Title string
	// FontSize and IconSize are in points; 0 takes the annotations' value or
	// the provider's default.
	FontSize, IconSize int
	// Names says which names of resources to show.
	Names label.Mode
	// Reference draws as TerraVision does where gocasso does better by default,
	// for comparisons: long labels are cut at the end, however alike that makes
	// them, some names give no label (KW-123), and arrows from shared services are
	// never drawn (KW-56).
	Reference bool
	// Footer is the text at the bottom; the zero value draws none.
	Footer Footer
	// Icons finds the pictures; nil means the embedded ones.
	Icons *icons.Set
	// Units says more about a diagram of several root modules; nil for others.
	Units *Units
	// Warn receives messages for the user; nil discards them.
	Warn func(message string)
	// Omitted receives the nodes of the graph that are not in the picture although
	// their type is not hidden; nil if nobody asks. There is a warning about them
	// too.
	Omitted func(nodes []string)
}

// Footer says where a diagram comes from.
type Footer struct {
	// Generator names the program and its version.
	Generator string
	// Timestamp is printed as it is.
	Timestamp string
	// Source is a path or URL. It is shortened, so that it does not have the
	// home directory or a password in it: see sourceLabel.
	Source string
}

// Build makes the scene of a finished state. It does not change the state.
func Build(st *enrich.State, opt Options) (*scene.Scene, error) {
	if st == nil || st.Graph == nil {
		return nil, fmt.Errorf("there is no graph to draw")
	}
	name := st.Provider()
	if name == "" {
		p, err := graph.ProviderOfGraph(st.Graph)
		if err != nil {
			return nil, err
		}
		name = string(p)
	}
	provider, err := rules.Lookup(name)
	if err != nil {
		return nil, err
	}
	table, err := icons.For(name)
	if err != nil {
		return nil, err
	}
	common := rules.Common()
	b := &builder{
		provider: name, table: table, icons: opt.Icons, opt: opt, images: map[string]int{}, warned: map[string]bool{},
		shownBadges: map[string]bool{},
		style:       style.For(table, icons.Common()),
	}
	if b.icons == nil {
		b.icons = icons.NewSet(nil)
	}
	// The sections of the annotations name resources as the user knows them;
	// the drawing needs the names in the finished graph.
	drawn := *st
	if st.Annotations.Len() > 0 {
		if drawn.Annotations, err = annot.ResolveAnnotationNames(st.Annotations, st, provider); err != nil {
			return nil, fmt.Errorf("annotations: %w", err)
		}
	}
	b.st = &drawn
	if b.font, err = b.size("fontsize", opt.FontSize); err != nil {
		return nil, err
	}
	if b.icon, err = b.size("iconsize", opt.IconSize); err != nil {
		return nil, err
	}
	b.card = style.CardOf(name, b.font, b.icon)
	if b.labels, err = label.New(b.st, common, provider, label.Options{
		Mode: opt.Names, FontSize: b.font, IconSize: b.icon, Reference: opt.Reference,
	}); err != nil {
		return nil, err
	}
	if b.text, err = text.NewMeasurer(); err != nil {
		return nil, err
	}
	var kept map[string]bool
	if opt.Units != nil {
		kept = opt.Units.Emptied
	}
	b.plan = plan(b.st, provider, common, table, opt.Reference, kept, func(format string, args ...any) { b.warn(fmt.Sprintf(format, args...)) })
	if err := b.flows(); err != nil {
		return nil, err
	}
	b.out = &scene.Scene{Provider: name, Fonts: b.text.Families()}
	if err := b.boxes(); err != nil {
		return nil, err
	}
	b.units()
	b.edges()
	b.unitLinks()
	b.grid()
	b.furniture()
	b.reportMissing()
	if err := b.out.Validate(); err != nil {
		return nil, fmt.Errorf("the scene is not usable: %w", err)
	}
	return b.out, nil
}

// The sizes a user may choose, in points.
const (
	minSize = 6
	maxSize = 400
)

// size returns a size from the flags or else from the annotations.
func (b *builder) size(key string, flag int) (int, error) {
	n := flag
	if n == 0 {
		v := b.st.Annotations.Get(key)
		if !graph.Truthy(v) {
			return 0, nil
		}
		f, err := strconv.ParseFloat(graph.PyStr(v), 64)
		if err != nil {
			return 0, fmt.Errorf("annotations: %s must be a number, not %s", key, graph.PyRepr(v))
		}
		n = int(f)
	}
	if n < minSize || n > maxSize {
		return 0, fmt.Errorf("%s must be from %d to %d, not %d", key, minSize, maxSize, n)
	}
	return n, nil
}

type builder struct {
	provider string
	st       *enrich.State
	table    *icons.Table
	icons    *icons.Set
	style    *style.Set
	card     style.Card
	labels   *label.Labeler
	text     *text.Measurer
	plan     *drawing
	opt      Options
	font     int
	icon     int
	out      *scene.Scene
	images   map[string]int
	warned   map[string]bool

	index map[string]int // name to index in out.Boxes
	// cards has the labels of nodes, unless they are the reference's.
	cards map[string]label.Card
	// shownBadges has the resources drawn as a badge, without copy number.
	shownBadges map[string]bool
	nodeSteps   map[string][]scene.Step
	edgeSteps   map[[2]string][]scene.Step
	legend      []annot.LegendEntry
	unitNotes   []UnitLink // what the legend lists
}

func (b *builder) warn(message string) {
	if message != "" && b.opt.Warn != nil && !b.warned[message] {
		b.warned[message] = true
		b.opt.Warn(message)
	}
}

// flows numbers the steps of the flows and finds their nodes and arrows. A
// step written against an arrow counts for that arrow too.
func (b *builder) flows() error {
	badges, err := annot.FlowBadges(b.st.Annotations.Get("flows"))
	if err != nil {
		return fmt.Errorf("annotations: %w", err)
	}
	b.legend = badges.Legend
	colors := map[int]string{}
	for _, l := range badges.Legend {
		colors[l.Step] = graph.PyStr(l.Color)
	}
	steps := func(numbers []int) []scene.Step {
		sorted := slices.Compact(slices.Sorted(slices.Values(numbers)))
		out := make([]scene.Step, len(sorted))
		for i, n := range sorted {
			out[i] = style.StepOf(n, colors[n])
		}
		return out
	}
	b.nodeSteps, b.edgeSteps = map[string][]scene.Step{}, map[[2]string][]scene.Step{}
	for node, numbers := range badges.Nodes.All() {
		b.nodeSteps[node] = steps(numbers)
	}
	byPair := map[[2]string][]int{}
	for _, e := range badges.Edges {
		pair := [2]string{min(e.From, e.To), max(e.From, e.To)}
		byPair[pair] = append(byPair[pair], e.Steps...)
	}
	for pair, numbers := range byPair {
		b.edgeSteps[pair] = steps(numbers)
		b.edgeSteps[[2]string{pair[1], pair[0]}] = b.edgeSteps[pair]
	}
	return nil
}

// picture adds an image to the scene, once, and returns its index.
func (b *builder) picture(data []byte, meta icons.Meta) int {
	if i, ok := b.images[meta.Path]; ok {
		return i
	}
	i := len(b.out.Images)
	b.images[meta.Path] = i
	b.out.Images = append(b.out.Images, scene.Image{
		Path: meta.Path, MediaType: meta.MediaType, Width: meta.Width, Height: meta.Height, Data: data,
	})
	return i
}

// fit places an image in the middle of an area, as large as its proportions
// allow.
func (b *builder) fit(image int, r scene.Rect) scene.Picture {
	img := b.out.Images[image]
	if img.Width > 0 && img.Height > 0 {
		k := min(r.W/float64(img.Width), r.H/float64(img.Height))
		w, h := float64(float64(img.Width)*k), float64(float64(img.Height)*k)
		r = scene.Rect{X: r.X + float64((r.W-w)/2), Y: r.Y + float64((r.H-h)/2), W: w, H: h}
	}
	return scene.Picture{R: r, Image: image}
}

func (b *builder) boxes() error {
	b.index = map[string]int{}
	d := b.plan
	inside := map[int][]member{}
	seen := map[string]bool{}
	for i, box := range d.boxes {
		for _, m := range box.order {
			if m.box {
				inside[i] = append(inside[i], m)
			} else if n := d.nodes[d.nodeOf[m.name]]; n.parent == i && !seen[m.name] {
				seen[m.name] = true
				inside[i] = append(inside[i], m)
			}
		}
	}
	// What no box lists is directly in the cloud or outside it, in the order
	// drawn, nodes first: they are where traffic enters.
	loose := map[int][]member{}
	for _, n := range d.nodes {
		if !seen[n.name] {
			loose[n.parent] = append(loose[n.parent], member{false, n.name})
		}
	}
	for i := range d.boxes {
		if i != cloud && d.boxes[i].parent == canvas {
			loose[canvas] = append(loose[canvas], member{true, d.boxes[i].name})
		}
	}
	for i, list := range loose {
		inside[i] = append(list, inside[i]...)
	}
	// A box can be empty although it lists something: all of it may be in
	// other boxes. It is a resource all the same and keeps its frame, with a
	// warning. Only a drawing like the reference's leaves it out, unless it listed
	// the box around it, as a node pool does.
	var prune func(box int) bool
	prune = func(box int) bool {
		inside[box] = slices.DeleteFunc(inside[box], func(m member) bool { return m.box && !prune(d.boxOf[m.name]) })
		name := d.boxes[max(box, 0)].name
		return len(inside[box]) > 0 || d.inCycle[name] || d.keepsFrame(name)
	}
	prune(canvas)
	prune(cloud)
	frame, err := b.style.Cloud()
	if err != nil {
		return err
	}
	b.cards = map[string]label.Card{}
	container := map[string]int{} // of each node
	for box, members := range inside {
		var nodes []string
		for _, m := range members {
			if !m.box {
				nodes = append(nodes, m.name)
				container[m.name] = box
			}
		}
		if !b.opt.Reference {
			maps.Copy(b.cards, b.labels.Cards(nodes, b.card.Shape == style.WideCard))
		}
	}
	b.labels.Distinguish(b.cards, container, b.card.Shape == style.WideCard) // there are no cards for the reference
	for _, m := range inside[canvas] {
		b.add(m, canvas, inside)
	}
	for i := range b.out.Boxes {
		b.out.Boxes[i].Outer = true
	}
	if len(inside[cloud]) > 0 {
		c := b.container("", frame, "")
		c.Class = b.style.CloudClass()
		c.Parent = -1
		c.ID = "cloud"
		b.out.Boxes = append(b.out.Boxes, c)
		at := len(b.out.Boxes) - 1
		for _, m := range inside[cloud] {
			b.add(m, at, inside)
		}
	}
	if len(b.out.Boxes) == 0 {
		return fmt.Errorf("the graph has nothing to draw: every resource is of a hidden type or an empty box")
	}
	return nil
}

func (b *builder) add(m member, parent int, inside map[int][]member) {
	i := len(b.out.Boxes)
	var x scene.Box
	if m.box {
		typ := typeOf(m.name)
		caption := b.labels.Box(m.name)
		if cidr := b.labels.CIDR(m.name); cidr != "" {
			caption += " (" + cidr + ")"
		}
		frame, _ := b.style.Container(typ, caption, parent >= 0 && b.out.Boxes[parent].Name == "")
		x = b.container(m.name, frame, caption)
		x.Type = typ
		x.Style.Stroke = style.BorderOn(cmp.Or(x.Style.Fill, b.ground(parent)), x.Style.Stroke)
		x.Class = b.table.Container(typ).Class
		x.Badge = b.badge(m.name)
		if x.Inferred = b.inferred(m.name); x.Inferred {
			x.Style.Dashed = true
		}
		if len(inside[b.plan.boxOf[m.name]]) == 0 {
			x.W, x.H = emptySize(x)
		}
	} else {
		x = b.node(m.name)
	}
	x.Parent = parent
	x.ID = "n" + strconv.Itoa(i+1)
	if m.box {
		x.ID = "c" + strconv.Itoa(i+1)
	}
	b.index[m.name] = i
	b.out.Boxes = append(b.out.Boxes, x)
	if parent >= 0 {
		b.out.Boxes[parent].Children = append(b.out.Boxes[parent].Children, i)
	}
	if m.box {
		for _, child := range inside[b.plan.boxOf[m.name]] {
			b.add(child, i, inside)
		}
	}
}

// ground is the colour that is seen in a container.
func (b *builder) ground(i int) string {
	for ; i >= 0; i = b.out.Boxes[i].Parent {
		if f := b.out.Boxes[i].Style.Fill; f != "" {
			return f
		}
	}
	return "#FFFFFF"
}

// emptySize is the size of a container without content, which no layout engine
// can find out: room for the caption and as much again as a small margin.
func emptySize(x scene.Box) (w, h float64) {
	w, h = x.Title.W+2*x.Title.Inset, x.Title.Band()+x.Pad
	if !x.Badge.Empty() {
		w += x.Badge.W + 30
		h = max(h, x.Badge.H+x.Pad)
	}
	return max(w, 120), max(h, 60)
}

// line returns a text with its top at y, and the height it takes.
func (b *builder) line(x, y float64, s string, size float64, bold bool, color string, anchor scene.Align) (scene.Text, float64) {
	return scene.Text{
		X: x, Y: y + float64(size*(text.LineHeight-text.Ascent-text.Descent)/2) + float64(size*text.Ascent), Anchor: anchor,
		S: s, Size: size, Bold: bold, Color: color, W: b.text.Width(s, size, bold),
	}, size * text.LineHeight
}

// row lays out pieces side by side, centred on one line.
func row(gap float64, parts ...scene.Block) scene.Block {
	var out scene.Block
	for _, p := range parts {
		if !p.Empty() {
			out.H = max(out.H, p.H)
		}
	}
	for _, p := range parts {
		if p.Empty() {
			continue
		}
		if out.W > 0 {
			out.W += gap
		}
		out.Items = append(out.Items, move(p.Items, out.W, (out.H-p.H)/2)...)
		out.W += p.W
	}
	return out
}

// move returns the items shifted.
func move(items []scene.Item, dx, dy float64) []scene.Item {
	out := make([]scene.Item, len(items))
	for i, it := range items {
		switch it := it.(type) {
		case scene.Text:
			it.X, it.Y = it.X+dx, it.Y+dy
			out[i] = it
		case scene.Picture:
			it.R = it.R.Moved(dx, dy)
			out[i] = it
		case scene.Disc:
			it.Center.X, it.Center.Y = it.Center.X+dx, it.Center.Y+dy
			out[i] = it
		case scene.Panel:
			it.R = it.R.Moved(dx, dy)
			out[i] = it
		}
	}
	return out
}

func (b *builder) words(s string, size float64, bold bool, color string) scene.Block {
	if strings.TrimSpace(s) == "" {
		return scene.Block{}
	}
	t, h := b.line(0, 0, s, size, bold, color, scene.Left)
	return scene.Block{W: t.W, H: h, Items: []scene.Item{t}}
}

func (b *builder) steps(steps []scene.Step) scene.Block {
	parts := make([]scene.Block, len(steps))
	for i, s := range steps {
		parts[i] = b.step(s, 1)
	}
	return row(4, parts...)
}

func (b *builder) step(s scene.Step, scale float64) scene.Block {
	size := float64(style.StepDiameter(s.Number) * scale)
	font := style.StepTextSize * scale
	t, h := b.line(size/2, 0, strconv.Itoa(s.Number), font, true, s.Ink, scene.Center)
	t.Y += float64((size - h) / 2)
	return scene.Block{W: size, H: size, Items: []scene.Item{
		scene.Disc{Center: scene.Point{X: size / 2, Y: size / 2}, R: size / 2, Fill: s.Color}, t,
	}}
}

// container makes a box with its caption; name is "" for the cloud.
func (b *builder) container(name string, f style.Frame, caption string) scene.Box {
	x := scene.Box{Name: name, Label: caption, Kind: scene.Container, Style: f.Style, Pad: f.Pad, Icon: -1}
	if name == "" {
		x.Label = cmp.Or(f.Text, map[string]string{"azure": "Microsoft Azure", "gcp": "Google Cloud"}[b.provider])
	}
	var icon scene.Block
	if f.Icon != "" {
		if data, meta, ok := b.icons.OpenPath(f.Icon); ok {
			x.Icon = b.picture(data, meta)
			p := b.fit(x.Icon, scene.Rect{W: f.IconW, H: f.IconH})
			icon = scene.Block{W: f.IconW, H: f.IconH, Items: []scene.Item{p}}
			if f.IconW != f.IconH { // a logo: no empty space around it
				p.R.X, p.R.Y = 0, 0
				icon = scene.Block{W: p.R.W, H: p.R.H, Items: []scene.Item{p}}
			}
		}
	}
	size := f.Size
	if b.font > 0 {
		size *= float64(b.font) / 28
	}
	words := b.words(f.Text, size, false, f.Ink)
	parts := []scene.Block{icon, words}
	if f.IconLast {
		slices.Reverse(parts)
	}
	x.Title = scene.Title{Block: row(10, parts...), Side: f.Side, Align: f.Align, Inset: f.Inset()}
	if f.Corner {
		x.Title.W += 10 // so that the text does not reach the other corner
	}
	return x
}

// iconType is the type whose icon a type gets. The reference's table has the
// picture of a group of EC2 instances for an EKS cluster, the same as for its node
// groups, and that of EKS only for a service that it adds itself.
func iconType(typ string) string {
	switch typ {
	case "aws_eks_cluster", "aws_eks_cluster_auto":
		return "aws_eks_service"
	}
	return typ
}

// node makes the card of a resource.
func (b *builder) node(name string) scene.Box {
	typ := typeOf(name)
	x := scene.Box{Name: name, Type: typ, Steps: b.nodeSteps[name]}
	text, ok := b.cards[name]
	if !ok {
		text.Lines = b.labels.Node(name)
		text.Full = strings.Join(strings.Fields(strings.Join(text.Lines, " ")), " ")
	}
	x.Lines, x.Label = text.Lines, text.Full
	data, meta, _ := b.icons.Open(b.provider, iconType(typ))
	b.warn(meta.Warning)
	x.Icon = b.picture(data, meta)

	c := b.card
	x.Inferred = b.inferred(name)
	var card []scene.Item
	switch c.Shape {
	case style.WideCard:
		card = b.wideCard(&x, name, text.Short)
	case style.BareIcon, style.TallCard:
		card = b.tallCard(&x)
	}
	x.Style = c.Frame
	if x.Inferred {
		x.Style = inferredFrame(c)
	}

	// Badges go beside or above the card, inside the node's own space, so
	// that nothing else is laid out over them.
	steps, badge := b.steps(x.Steps), b.badge(name)
	above := badge.H
	if above > 0 {
		above += 4
	}
	left := 0.0
	if !steps.Empty() {
		if c.Shape == style.BareIcon {
			// The side of the icon has room for a few; the rest go above it.
			if free := x.Body.X - 4; steps.W > free {
				left = steps.W - free
			}
		} else {
			above = max(above, steps.H*0.6)
		}
	}
	if badge.W > x.W+left {
		left += (badge.W - x.W - left)
	}
	// Equal space on the right keeps the card in the middle, where the lines
	// meet it.
	x.W += 2 * left
	x.H += above
	x.Body = x.Body.Moved(left, above)
	x.Items = move(card, left, above)
	if !steps.Empty() {
		at := scene.Point{X: x.Body.X + 10, Y: x.Body.Y - float64(steps.H*0.6)}
		if c.Shape == style.BareIcon {
			at = scene.Point{X: x.Body.X - 4 - steps.W, Y: x.Body.Y}
		}
		x.Items = append(x.Items, move(steps.Items, at.X, at.Y)...)
	}
	if !badge.Empty() {
		x.Items = append(x.Items, move(badge.Items, x.W-left-badge.W, 0)...)
	}
	return x
}

// inferred reports whether enrichment made a node up; a copy has the attributes
// of the node it was made from.
func (b *builder) inferred(name string) bool {
	return graph.Truthy(b.st.NodeMeta(name).Get(enrich.InferredKey)) ||
		graph.Truthy(b.st.NodeMeta(beforeCopy(name)).Get(enrich.InferredKey))
}

// inferredInk is the colour of the dashed frame around what was made up.
const inferredInk = "#6B7280"

// inferredFrame is the frame of a card, dashed; a bare icon gets one.
func inferredFrame(c style.Card) scene.Style {
	f := c.Frame
	f.Stroke, f.Dashed, f.Width, f.Radius = inferredInk, true, max(2.5, f.Width), max(8, f.Radius)
	return f
}

// tallCard has the icon above the label, with or without a frame.
func (b *builder) tallCard(x *scene.Box) []scene.Item {
	c := b.card
	width := 0.0
	for _, l := range x.Lines {
		width = max(width, b.text.Width(l, c.Size, false))
	}
	x.W = max(c.MinW, c.Icon+2*c.PadX, width+2*c.PadX)
	y := c.PadY
	x.Body = scene.Rect{X: (x.W - c.Icon) / 2, Y: y, W: c.Icon, H: c.Icon}
	icon := x.Body
	if x.Inferred && c.Shape == style.BareIcon {
		icon = icon.Grown(float64(-0.1 * c.Icon)) // room for the frame
	}
	items := []scene.Item{b.fit(x.Icon, icon)}
	y += c.Icon + c.Gap
	for _, l := range x.Lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		t, h := b.line(x.W/2, y, l, c.Size, false, c.Ink, scene.Center)
		items = append(items, t)
		y += h
	}
	x.H = y + c.PadY
	if c.Shape == style.TallCard {
		x.Body = scene.Rect{W: x.W, H: x.H}
	}
	return items
}

// wideCard has the icon left of the label: the service in bold, and below it
// the name. A shortened label is split already.
func (b *builder) wideCard(x *scene.Box, name string, short bool) []scene.Item {
	c := b.card
	service, own := splitService(x.Label, name)
	if short {
		service, own = x.Lines[0], strings.Join(x.Lines[1:], " ")
	}
	type part struct {
		s    string
		bold bool
	}
	lines := []part{{service, true}}
	if own != "" {
		lines = append(lines, part{own, false})
	}
	x.Lines = x.Lines[:0]
	width, height := 0.0, 0.0
	for _, l := range lines {
		x.Lines = append(x.Lines, l.s)
		width = max(width, b.text.Width(l.s, c.Size, l.bold))
		height += float64(c.Size * text.LineHeight)
	}
	x.W = max(c.MinW, 2*c.PadX+c.Icon+c.Gap+width)
	x.H = 2*c.PadY + max(c.Icon, height)
	x.Body = scene.Rect{W: x.W, H: x.H}
	items := []scene.Item{b.fit(x.Icon, scene.Rect{X: c.PadX, Y: (x.H - c.Icon) / 2, W: c.Icon, H: c.Icon})}
	y := (x.H - height) / 2
	for _, l := range lines {
		t, h := b.line(c.PadX+c.Icon+c.Gap, y, l.s, c.Size, l.bold, c.Ink, scene.Left)
		items = append(items, t)
		y += h
	}
	return items
}

// splitService is what _GCP.__init__ does with a label: the part before the
// resource's own name is the service. Without one, all of it is.
func splitService(label, node string) (service, own string) {
	name := node[strings.LastIndex(node, ".")+1:]
	name, _, _ = strings.Cut(strings.TrimSpace(name), "[")
	name = strings.NewReplacer("_", " ", "-", " ").Replace(beforeCopy(name))
	lower := strings.ToLower(label)
	if i := strings.Index(lower, strings.ToLower(name)); i > 0 && name != "" && len(lower) == len(label) {
		if s, o := strings.TrimSpace(label[:i]), strings.TrimSpace(label[i:]); s != "" && o != "" {
			return s, o
		}
	}
	return label, ""
}

// badge is _badge_html: the icon and name of what is attached to a resource,
// such as a network security group.
func (b *builder) badge(node string) scene.Block {
	name := b.plan.badges[beforeCopy(node)]
	if name == "" {
		return scene.Block{}
	}
	data, meta, ok := b.icons.Open(b.provider, typeOf(name))
	if !ok {
		return scene.Block{}
	}
	b.shownBadges[beforeCopy(name)] = true
	icon := scene.Block{W: style.BadgeIcon, H: style.BadgeIcon, Items: []scene.Item{
		b.fit(b.picture(data, meta), scene.Rect{W: style.BadgeIcon, H: style.BadgeIcon}),
	}}
	return row(6, icon, b.words(strings.Join(b.labels.Node(name), " "), style.BadgeTextSize, false, style.Ink))
}
