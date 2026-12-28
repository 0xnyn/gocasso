package style

import (
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/scene"
)

// Shape is how the parts of a node are arranged.
type Shape int

// The shapes.
const (
	// BareIcon is an icon with the label below it (AWS).
	BareIcon Shape = iota
	// TallCard is a card with the icon above the label (Azure).
	TallCard
	// WideCard is a card with the icon left of the label, whose first part is
	// bold (Google Cloud).
	WideCard
)

// Card is the look of a provider's nodes. The reference has these in code
// (resource_classes/<provider>/__init__.py); colours and arrangement are the
// same, sizes are not: see project/internals/rendering.md.
type Card struct {
	Shape Shape
	Frame scene.Style
	// Ink is the colour of the label, Size its height.
	Ink  string
	Size float64
	// Icon is the size of the picture.
	Icon float64
	// MinW is the least width.
	MinW float64
	// PadX and PadY are the space inside the card, Gap that between icon and
	// label.
	PadX, PadY, Gap float64
}

// CardOf returns the card of a provider. fontSize and iconSize are the user's
// choice, or 0; the card grows with them.
func CardOf(provider string, fontSize, iconSize int) Card {
	var c Card
	switch provider {
	case "azure":
		c = Card{
			Shape: TallCard, Frame: scene.Style{Stroke: "#D0D0D0", Fill: "#F2F2F2", Width: 2, Radius: defaultRadius},
			Ink: "#2C2C2C", Icon: 104, MinW: 230, PadX: 18, PadY: 18, Gap: 12,
		}
	case "gcp":
		c = Card{
			Shape: WideCard, Frame: scene.Style{Stroke: "#000000", Fill: "#FFFFFF", Width: 3, Radius: defaultRadius},
			Ink: fallbackInk, Icon: 92, MinW: 300, PadX: 20, PadY: 18, Gap: 20,
		}
	default:
		c = Card{Shape: BareIcon, Ink: fallbackInk, Icon: 128, MinW: 128, Gap: 8}
	}
	c.Size = graphvizFontSize
	if fontSize > 0 {
		scale := float64(fontSize) / graphvizFontSize
		c.Size = float64(fontSize)
		c.MinW *= scale
	}
	if iconSize > 0 {
		c.MinW = max(c.MinW, float64(iconSize)+2*c.PadX)
		c.Icon = float64(iconSize)
	}
	return c
}

// The look of lines, badges and page furniture.
const (
	// PeeringWidth is that of a line between two networks, BoxLinkWidth that of
	// one that stands for many arrows.
	PeeringWidth = 4.0
	BoxLinkWidth = 3.5
	EdgeWidth    = 2.5
	// PeeringColor is the colour of such a line and its caption.
	PeeringColor = "#7B2CBF"
	// StepColor is the colour of a flow that sets none.
	StepColor = "#E74C3C"
	// EdgeText is the colour of labels on arrows. The reference has #5b9bd5,
	// which is hard to read on white.
	EdgeText = "#1F6FB2"
	// EdgeTextSize is the height of labels on arrows.
	EdgeTextSize = 22.0
	// PeeringIcon and PeeringTextSize are the sizes of a peering's caption.
	PeeringIcon     = 64.0
	PeeringTextSize = 22.0
	// BadgeIcon and BadgeTextSize are those of a badge on a resource.
	BadgeIcon     = 44.0
	BadgeTextSize = 20.0
	// StepSize is the diameter of a step's circle with up to two digits,
	// StepDigit what each further digit adds; StepTextSize is its text.
	StepSize     = 38.0
	StepDigit    = 11.0
	StepTextSize = 22.0

	// TitleSize is the height of the diagram's title.
	TitleSize = 48.0
	// SmallSize is that of the footer and legend.
	SmallSize = 20.0
	// Ink is the colour of page furniture.
	Ink = fallbackInk
)

// The height of a mark on an icon and in the margin of a container, and the
// height of its text as a part of that.
const (
	MarkHeight    = 44.0
	MarkBoxHeight = 32.0
	MarkText      = 0.68
)

// Tone returns the colours of a mark: its ground and its text. The names are
// those of package overlay; another one gives grey. White text has a contrast
// of at least 4.5 to 1 on all of them, dark text on the yellow.
func Tone(name string) (fill, ink string) {
	switch name {
	case "create":
		return "#1A7F37", "#FFFFFF"
	case "update":
		return "#F2B705", Ink
	case "replace":
		return "#8250DF", "#FFFFFF"
	case "delete":
		return "#CF222E", "#FFFFFF"
	case "drift":
		return "#BC4C00", "#FFFFFF"
	case "cost":
		return "#0B5CAD", "#FFFFFF"
	}
	return "#57606A", "#FFFFFF"
}

// EdgeColor is the colour of a provider's arrows.
func EdgeColor(provider string) string {
	if provider == "gcp" {
		return "#000000"
	}
	return "#7B8894"
}

// EdgeHalo is the colour of a light edge on both sides of a provider's arrows, or
// "" for none. Google Cloud's arrows are black, and its cloud and networks are of
// a strong blue, on which black alone is hard to follow. On white it is not seen.
func EdgeHalo(provider string) string {
	if provider == "gcp" {
		return "#FFFFFF"
	}
	return ""
}

// BorderOn returns the colour of a border on a ground: a dark one on a dark ground
// becomes white, like the captions there.
func BorderOn(ground, stroke string) string {
	g, ok1 := brightness(ground)
	s, ok2 := brightness(stroke)
	if ok1 && ok2 && g < 0.5 && s < 0.3 {
		return "#FFFFFF"
	}
	return stroke
}

// StepOf returns a step in its flow's colour, or in the default colour for
// something that is not a colour.
func StepOf(number int, color string) scene.Step {
	c := Color(color, StepColor)
	ink := "#FFFFFF"
	if Ground(c) != "#FFFFFF" {
		ink = Ink
	}
	return scene.Step{Number: number, Color: c, Ink: ink}
}

// StepDiameter is _badge_diameter: wider for three digits.
func StepDiameter(number int) float64 {
	return StepSize + float64(StepDigit*float64(max(0, len(strconv.Itoa(number))-2)))
}

// Ground is _label_ground: the background on which text of a colour can be
// read, dark for light text and white otherwise.
func Ground(color string) string {
	if v, ok := brightness(color); ok && v > 0.6 {
		return Ink
	}
	return "#FFFFFF"
}

// brightness is from 0 for black to 1 for white.
func brightness(color string) (v float64, ok bool) {
	n, err := strconv.ParseUint(strings.TrimPrefix(color, "#"), 16, 32)
	if err != nil || len(color) != 7 {
		return 0, false
	}
	part := func(shift int) float64 { return float64(n>>shift&0xff) / 255 }
	return float64(0.2126*part(16)) + float64(0.7152*part(8)) + float64(0.0722*part(0)), true
}

// Color returns a colour as #RRGGBB: from that form, #RGB, or a common name.
// Anything else gives the fallback, so that text from a file cannot get into
// the output as something other than a colour.
func Color(s, fallback string) string {
	s = strings.TrimSpace(s)
	named := map[string]string{
		"black": "#000000", "white": "#FFFFFF", "red": "#FF0000", "pink": "#FFC0CB", "blue": "#0000FF",
		"green": "#008000", "yellow": "#FFFF00", "orange": "#FFA500", "purple": "#800080", "gray": "#808080",
		"grey": "#808080", "brown": "#A52A2A", "teal": "#008080", "navy": "#000080", "magenta": "#FF00FF",
		"cyan": "#00FFFF", "gold": "#FFD700", "crimson": "#DC143C", "darkgreen": "#006400", "darkblue": "#00008B",
	}
	if c, ok := named[strings.ToLower(s)]; ok {
		return c
	}
	digits := strings.TrimPrefix(s, "#")
	if len(digits) == 3 {
		digits = strings.Repeat(digits[:1], 2) + strings.Repeat(digits[1:2], 2) + strings.Repeat(digits[2:], 2)
	}
	if _, err := strconv.ParseUint(digits, 16, 32); err != nil || len(digits) != 6 {
		return fallback
	}
	return "#" + strings.ToUpper(digits)
}
