package scene

import (
	"fmt"
	"math"
)

// Scene is a diagram without positions.
type Scene struct {
	// Provider is aws, azure or gcp.
	Provider string
	// Boxes are the nodes and containers. A container precedes what is in it,
	// and siblings are in drawing order, which layout engines follow.
	Boxes []Box
	// Edges are the lines, in drawing order.
	Edges []Edge
	// Hints are pairs of boxes of which the first should be placed before
	// (above) the second. Nothing is drawn for them.
	Hints []Hint
	// Images are the pictures the items refer to, each once.
	Images []Image
	// Fonts are the families for text, best first.
	Fonts []string

	// Title, Footer and Legend are page furniture, placed after layout. A
	// block without items is not drawn.
	Title, Footer, Legend Block
	// MarkLegend explains the marks, as package scene/mark sets it. It is apart from
	// Legend, because it must not have a say in the arrangement of the boxes.
	MarkLegend Block
}

// Hint is an ordering wish between two boxes.
type Hint struct{ Before, After int }

// Kind tells nodes from containers.
type Kind int

// The kinds of box.
const (
	Node Kind = iota
	Container
)

// Box is a node or a container.
type Box struct {
	// ID is unique in the scene and the same for the same input: n1, c1...
	ID string
	// Name is the node of the graph, or "" for the cloud boundary.
	Name string
	// Type is the resource type; Class the reference's class of a container.
	Type, Class string
	// Label is the text on the box, on one line; Lines are those on a card.
	Label string
	Lines []string

	Kind Kind
	// Parent is the index of the container it is in, or -1.
	Parent int
	// Children are the indexes of the boxes directly inside, in order.
	Children []int
	// Inferred is set for a resource that is not in the plan or code: it was
	// added because it usually comes with one that is. Its frame is dashed.
	Inferred bool
	// Note is something to say about the box in a tooltip, or "".
	Note string
	// Missing is set for the box of a unit that has nothing in it; Note says why.
	Missing bool
	// Outer is set for what is drawn outside the cloud boundary by nature:
	// users, the internet, other sites.
	Outer bool

	// W and H are the exact size of a node, and the least of a container.
	W, H float64
	// Style is the frame: of a container, or of the card in Body.
	Style Style
	// Icon is the index of the resource's picture in Images, or -1.
	Icon int
	// Steps are the flow steps shown on a node.
	Steps []Step

	// Body is the part of a node that lines should touch: the card or icon,
	// without badges and the space beside it.
	Body Rect
	// Items is the content of a node, in painting order, without its card.
	Items []Item

	// Pad is the space between a container's border and its content.
	Pad float64
	// Title is the caption of a container.
	Title Title
	// Badge is drawn in the top right corner of a container.
	Badge Block
	// Mark says something about the box that is not part of the architecture,
	// such as a planned change. Package scene/mark sets it.
	Mark Mark
}

// Mark is a small sign: a short text on a colour, and the same in words.
type Mark struct {
	// Text is what it shows, such as "+", "~" or "$412".
	Text string
	// Tone is the name of the colour; package style has the colours.
	Tone string
	// Title is for a tooltip and for screen readers.
	Title string
	// Block is the sign as it is drawn, empty for none.
	Block Block
}

// The distance of a mark from the border of its container, and how far it may
// stick out at the right of an icon.
const (
	MarkInset    = 2.0
	MarkOverhang = 6.0
)

// InferredNote says what [Box.Inferred] means, for a tooltip or a legend.
const InferredNote = "Inferred: not in the plan, but usual with what is"

// Picture returns the area of a node's icon, relative to the node.
func (b *Box) Picture() (Rect, bool) {
	if b.Kind != Node {
		return Rect{}, false
	}
	return pictureOf(b.Items) // badges come after it
}

// Signs returns the areas of the flow steps and the badge of a node that is at r.
// Lines to the node should not lead through them.
func (b *Box) Signs(r Rect) []Rect {
	if b.Kind != Node {
		return nil
	}
	var signs []Rect
	pictures := 0
	var badge Rect // its icon is the second picture, and its text comes last
	for _, it := range b.Items {
		switch it := it.(type) {
		case Disc:
			signs = append(signs, Rect{X: r.X + it.Center.X - it.R, Y: r.Y + it.Center.Y - it.R, W: 2 * it.R, H: 2 * it.R})
		case Picture:
			if pictures++; pictures > 1 {
				badge = badge.Union(it.R.Moved(r.X, r.Y))
			}
		case Text:
			if pictures > 1 {
				t := Rect{X: r.X + it.X, Y: r.Y + it.Y - it.Size, W: it.W, H: it.Size}
				switch it.Anchor {
				case Center:
					t.X -= float64(it.W / 2)
				case Right:
					t.X -= it.W
				case Left:
				}
				badge = badge.Union(t)
			}
		}
	}
	if !badge.Empty() {
		signs = append(signs, badge)
	}
	return signs
}

// MarkArea is the place of the mark of a box that is at r. There are four kinds
// of sign, each with its own corner:
//
//   - the mark of a node is at the bottom right of its icon and covers a part of
//     the picture, never the label;
//   - flow steps are at the top left of a node, a security group above it at the
//     right;
//   - the mark of a container is in its margin, in the corner that neither the
//     caption nor the badge uses: bottom right, or top left if the caption is at
//     the bottom.
//
// So a mark needs no room of its own, and a layout serves all marks.
func (b *Box) MarkArea(r Rect) Rect {
	m := b.Mark.Block
	if m.Empty() {
		return Rect{}
	}
	at := Rect{W: m.W, H: m.H}
	if b.Kind == Container {
		if b.Title.Side == Bottom && !b.Title.Empty() {
			at.X, at.Y = r.X+MarkInset, r.Y+MarkInset
		} else {
			at.X, at.Y = r.Right()-MarkInset-m.W, r.Bottom()-MarkInset-m.H
		}
		return at
	}
	icon, ok := b.Picture()
	if !ok {
		icon = b.Body
	}
	at = onIcon(m, icon.Moved(r.X, r.Y))
	at.X = min(at.X, r.Right()-m.W)
	return at
}

// Side is the edge of a container its caption is at.
type Side int

// The sides.
const (
	Top Side = iota
	Bottom
)

// Align is a horizontal position.
type Align int

// The alignments.
const (
	Left Align = iota
	Center
	Right
)

// Title is a caption and where it goes.
type Title struct {
	Block
	Side  Side
	Align Align
	// Inset is the distance from the container's border.
	Inset float64
}

// Band is the height that a caption needs inside its container.
func (t Title) Band() float64 {
	if t.Empty() {
		return 0
	}
	return t.H + 2*t.Inset
}

// EdgeKind says what a line joins.
type EdgeKind int

// The kinds of edge.
const (
	// Flow is an arrow between two nodes.
	Flow EdgeKind = iota
	// GroupLink joins two networks: a peering.
	GroupLink
	// BoxLink stands for many arrows from or to a container.
	BoxLink
	// UnitLink says that one unit depends on another, from box to box.
	UnitLink
)

// HaloWidth is how far an [Edge.Halo] sticks out on each side of its line.
const HaloWidth = 2.5

// Edge is a line between two boxes.
type Edge struct {
	// ID is unique in the scene: e1, e2...
	ID   string
	Kind EdgeKind
	// From and To are indexes of Boxes.
	From, To int
	// Name is the resource drawn as this line, for a GroupLink.
	Name string
	// Both puts an arrowhead at each end.
	Both bool
	// Dashed marks a permission rather than traffic, or a UnitLink.
	Dashed bool
	Color  string
	Width  float64
	// Halo is the colour of a light edge around the line, or "" for none.
	Halo string
	// Text and Steps are what Label shows, for formats with their own labels.
	Text  string
	Steps []Step
	// Count is the number of arrows a BoxLink stands for.
	Count int
	// Label is drawn on the line; it may be empty.
	Label Block
	// Mark is on the picture in the label of a peering, which is a resource
	// like those that boxes show.
	Mark Mark
}

// Picture returns the area of the icon in the label, relative to the label.
func (e *Edge) Picture() (Rect, bool) { return pictureOf(e.Label.Items) }

// MarkArea is the place of the mark of an edge whose label is at r.
func (e *Edge) MarkArea(r Rect) Rect {
	icon, ok := e.Picture()
	if !ok || e.Mark.Block.Empty() {
		return Rect{}
	}
	return onIcon(e.Mark.Block, icon.Moved(r.X+float64((r.W-e.Label.W)/2), r.Y+float64((r.H-e.Label.H)/2)))
}

func pictureOf(items []Item) (Rect, bool) {
	for _, it := range items {
		if p, ok := it.(Picture); ok {
			return p.R, true
		}
	}
	return Rect{}, false
}

// onIcon is the place of a mark on an icon: at the bottom right.
func onIcon(m Block, icon Rect) Rect {
	return Rect{X: icon.Right() + MarkOverhang - m.W, Y: icon.Bottom() - m.H, W: m.W, H: m.H}
}

// Arrowhead returns the size of the edge's arrowheads: the length along the
// line, and half the width across it.
func (e Edge) Arrowhead() (length, half float64) {
	scale := max(1, e.Width/2.5)
	return 16 * scale, 6.5 * scale
}

// Heads returns the areas of the arrowheads of the edge on a route.
func (e Edge) Heads(points []Point) []Rect {
	n := len(points)
	if n < 2 {
		return nil
	}
	length, half := e.Arrowhead()
	half = float64(half) // see Length
	head := func(tip, from Point) Rect {
		dx, dy := from.X-tip.X, from.Y-tip.Y
		if way := Length(dx, dy); way > 0 {
			dx, dy = dx/way*length, dy/way*length
		}
		r := Rect{X: min(tip.X, tip.X+dx), Y: min(tip.Y, tip.Y+dy), W: math.Abs(dx), H: math.Abs(dy)}
		if r.W < r.H {
			return Rect{X: r.X - half, Y: r.Y, W: r.W + float64(2*half), H: r.H}
		}
		return Rect{X: r.X, Y: r.Y - half, W: r.W, H: r.H + float64(2*half)}
	}
	heads := []Rect{head(points[n-1], points[n-2])}
	if e.Both {
		heads = append(heads, head(points[0], points[1]))
	}
	return heads
}

// HeadRoom is the length that the last segment before an arrowhead needs, so
// that the line is seen to lead into it.
func (e Edge) HeadRoom() float64 {
	length, _ := e.Arrowhead()
	return float64(1.5 * length)
}

// Step is the number of a flow step, in the colour of its flow.
type Step struct {
	Number int
	Color  string
	// Ink is a colour for text on Color.
	Ink string
}

// Style is how a rectangle looks. Colours are #RRGGBB, or "" for none.
type Style struct {
	Stroke, Fill string
	// Width is that of the border.
	Width  float64
	Dashed bool
	Radius float64
}

// Visible reports whether there is anything to draw.
func (s Style) Visible() bool { return s.Fill != "" || s.Stroke != "" }

// Image is a picture file.
type Image struct {
	// Path identifies it, such as aws/compute/ec2.png. It is not a file on
	// this machine.
	Path          string
	MediaType     string
	Width, Height int
	Data          []byte
}

// Block is a piece of content with a size.
type Block struct {
	W, H  float64
	Items []Item
}

// Empty reports whether the block has nothing to draw.
func (b Block) Empty() bool { return len(b.Items) == 0 }

// Item is something to draw: a [Text], [Picture], [Disc] or [Panel].
type Item interface{ item() }

// Text is one line of text.
type Text struct {
	// X is where the text starts, is centred, or ends, depending on Anchor; Y
	// is its baseline.
	X, Y   float64
	Anchor Align
	S      string
	Size   float64
	Bold   bool
	Color  string
	// W is the measured width.
	W float64
}

// Picture is an image scaled into R, which has its proportions.
type Picture struct {
	R     Rect
	Image int // index of Scene.Images
}

// Disc is a filled circle.
type Disc struct {
	Center Point
	R      float64
	Fill   string
}

// Panel is a rectangle.
type Panel struct {
	R     Rect
	Style Style
}

func (Text) item()    {}
func (Picture) item() {}
func (Disc) item()    {}
func (Panel) item()   {}

// Within reports whether box i is box of, or inside it at any depth.
func (s *Scene) Within(i, of int) bool {
	for ; i >= 0; i = s.Boxes[i].Parent {
		if i == of {
			return true
		}
	}
	return false
}

// Path returns the boxes around box i, outermost first, and i itself.
func (s *Scene) Path(i int) []int {
	n := 0
	for j := i; j >= 0; j = s.Boxes[j].Parent {
		n++
	}
	path := make([]int, n)
	for ; i >= 0; i = s.Boxes[i].Parent {
		n--
		path[n] = i
	}
	return path
}

// Diverge returns the boxes at which the ways to two boxes part: two different
// siblings, or, if one box contains the other, that box twice.
func (s *Scene) Diverge(a, b int) (int, int) {
	p, q := s.Path(a), s.Path(b)
	for i := range min(len(p), len(q)) {
		if p[i] != q[i] {
			return p[i], q[i]
		}
	}
	if len(p) < len(q) {
		return a, a
	}
	return b, b
}

// Validate checks what layout engines and renderers rely on: that indexes
// exist, that a parent precedes its children and that sizes are usable.
func (s *Scene) Validate() error {
	size := func(what string, v ...float64) error {
		for _, x := range v {
			if !(x >= 0 && x < 1e7) { // also false for NaN
				return fmt.Errorf("%s has size %g", what, x)
			}
		}
		return nil
	}
	children := make([]int, len(s.Boxes))
	for i, b := range s.Boxes {
		if b.Parent >= i || b.Parent < -1 {
			return fmt.Errorf("box %d has parent %d", i, b.Parent)
		}
		if b.Parent >= 0 {
			if s.Boxes[b.Parent].Kind != Container {
				return fmt.Errorf("box %d is inside a node", i)
			}
			children[b.Parent]++
		}
		if b.Kind == Node && (b.W <= 0 || b.H <= 0) {
			return fmt.Errorf("node %d has no size", i)
		}
		if b.Kind == Node && len(b.Children) > 0 {
			return fmt.Errorf("node %d has children", i)
		}
		if err := size(fmt.Sprintf("box %d", i), b.W, b.H, b.Pad, b.Title.W, b.Title.H, b.Title.Inset, b.Badge.W, b.Badge.H, b.Mark.Block.W, b.Mark.Block.H); err != nil {
			return err
		}
		if err := s.checkItems(b.Items, b.Title.Items, b.Badge.Items, b.Mark.Block.Items); err != nil {
			return fmt.Errorf("box %d: %w", i, err)
		}
	}
	for i, b := range s.Boxes {
		if len(b.Children) != children[i] {
			return fmt.Errorf("box %d lists %d children, but %d name it as their parent", i, len(b.Children), children[i])
		}
		for _, c := range b.Children {
			if c <= i || c >= len(s.Boxes) || s.Boxes[c].Parent != i {
				return fmt.Errorf("box %d lists %d as a child", i, c)
			}
		}
	}
	ok := func(i int) bool { return i >= 0 && i < len(s.Boxes) }
	for i, e := range s.Edges {
		if !ok(e.From) || !ok(e.To) || s.Within(e.From, e.To) || s.Within(e.To, e.From) {
			return fmt.Errorf("edge %d joins boxes %d and %d", i, e.From, e.To)
		}
		if err := size(fmt.Sprintf("the label of edge %d", i), e.Label.W, e.Label.H); err != nil {
			return err
		}
		if err := s.checkItems(e.Label.Items, e.Mark.Block.Items); err != nil {
			return fmt.Errorf("edge %d: %w", i, err)
		}
	}
	for i, h := range s.Hints {
		if !ok(h.Before) || !ok(h.After) || s.Within(h.Before, h.After) || s.Within(h.After, h.Before) {
			return fmt.Errorf("hint %d joins boxes %d and %d", i, h.Before, h.After)
		}
	}
	return s.checkItems(s.Title.Items, s.Footer.Items, s.Legend.Items, s.MarkLegend.Items)
}

func (s *Scene) checkItems(lists ...[]Item) error {
	for _, items := range lists {
		for _, it := range items {
			if p, ok := it.(Picture); ok && (p.Image < 0 || p.Image >= len(s.Images)) {
				return fmt.Errorf("there is no image %d", p.Image)
			}
		}
	}
	return nil
}
