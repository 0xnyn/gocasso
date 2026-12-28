package style

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/icons"
	"github.com/0xnyn/gocasso/internal/scene"
)

// The reference's sizes suit its own cards, which are twice as large and far
// apart. These bring its margins and caption sizes to the scale used here.
const (
	marginScale      = 0.6
	minMargin        = 30.0
	maxMargin        = 60.0
	cornerIconScale  = 0.55
	cornerIconMin    = 40.0
	logoScale        = 0.45
	minCaption       = 24.0
	maxCaption       = 32.0
	captionInset     = 12.0
	defaultCaption   = 28.0 // Cluster._default_graph_attrs
	cornerCaption    = 20.0 // CLUSTER_LABEL_FONTSIZE
	defaultRadius    = 10.0
	fallbackInk      = "#2D3436"
	graphvizFontSize = 28.0
)

// Frame is the look of a container.
type Frame struct {
	Style scene.Style
	// Pad is the margin around the content.
	Pad float64
	// Text is the caption, "" for a logo alone.
	Text string
	// Icon is the caption's picture, a path for [icons.Set.OpenPath], or "".
	Icon string
	// IconW and IconH are its size in points; a picture is fitted into it.
	IconW, IconH float64
	// IconLast puts the picture after the text.
	IconLast bool
	// Size and Ink are those of the caption's text.
	Size  float64
	Ink   string
	Side  scene.Side
	Align scene.Align
	// Corner is set if the caption's picture sits in the very corner.
	Corner bool
}

// Set is the style of one provider's containers.
type Set struct {
	table    *icons.Table
	defaults map[string]string
	provider string
}

// For returns the style of a provider. common is icons.Common().
func For(table *icons.Table, common *icons.Defaults) *Set {
	return &Set{table: table, defaults: attrs(common.ClusterGraph), provider: table.Provider}
}

// CloudClass is the class of the cloud boundary.
func (s *Set) CloudClass() string { return strings.ToUpper(s.provider) + "Group" }

// Cloud is the look of the cloud boundary.
func (s *Set) Cloud() (Frame, error) {
	c := s.table.Class(s.CloudClass())
	if c == nil {
		return Frame{}, fmt.Errorf("there is no container class %s", s.CloudClass())
	}
	label := ""
	if c.DefaultLabel != nil {
		label = *c.DefaultLabel
	}
	return s.frame(c, label, false), nil
}

// Container is the look of a type of box with a caption, or false if the type
// is not drawn as a box. onCloud says that it is directly on the cloud
// boundary, which decides the colour of some captions.
func (s *Set) Container(resourceType, caption string, onCloud bool) (Frame, bool) {
	c := s.table.Container(resourceType)
	if c == nil {
		return Frame{}, false
	}
	return s.frame(c, caption, onCloud), true
}

func attrs(lists ...[]icons.Attr) map[string]string {
	m := map[string]string{}
	for _, list := range lists {
		for _, a := range list {
			m[a.Name] = a.Value
		}
	}
	return m
}

var (
	image     = regexp.MustCompile(`(?i)<img\b[^>]*?\bsrc="([^"]+)"`)
	imageSize = regexp.MustCompile(`(?i)\bwidth="(\d+)" height="(\d+)"`)
	fontColor = regexp.MustCompile(`(?i)<font\b[^>]*?\bcolor="([^"]+)"`)
	fontSize  = regexp.MustCompile(`(?i)<font\b[^>]*?\bpoint-size="([^"]+)"`)
)

func (s *Set) frame(c *icons.Container, caption string, onCloud bool) Frame {
	label, own, corner := c.Label, c.Attrs, c.CornerLabel
	for _, v := range c.Variants {
		if strings.Contains(caption, v.LabelContains) {
			label, own, corner = v.Label, v.Attrs, v.CornerLabel
			break
		}
	}
	a := attrs(own)
	if c.PlacedIn != nil {
		placed := c.PlacedIn.InOtherBox
		if onCloud {
			placed = c.PlacedIn.OnCloudFrame
		}
		for _, p := range placed {
			a[p.Name] = p.Value
		}
	}
	get := func(name string) string {
		if v, ok := a[name]; ok {
			return v
		}
		return s.defaults[name]
	}
	f := Frame{
		Style: box(get),
		Pad:   min(maxMargin, max(minMargin, number(get("margin"), 50)*marginScale)),
		Ink:   Color(get("fontcolor"), fallbackInk),
		Size:  number(get("fontsize"), defaultCaption),
	}
	switch get("labeljust") {
	case "c":
		f.Align = scene.Center
	case "r":
		f.Align = scene.Right
	}
	if get("labelloc") == "b" {
		f.Side = scene.Bottom
	}
	if corner != nil {
		f.Text = strings.ReplaceAll(corner.Text, icons.LabelPlaceholder, caption)
		f.Icon, f.IconW, f.IconH = corner.Icon, float64(corner.IconWidth), float64(corner.IconHeight)
		f.IconLast = corner.IconFirst != nil && !*corner.IconFirst
		f.Size = cornerCaption
		f.Side = scene.Bottom
		switch corner.Position {
		case "bottom-right":
			f.Align = scene.Right
		case "bottom-center":
			f.Align = scene.Center
		default:
			f.Align = scene.Left
		}
	} else {
		if strings.Contains(label, icons.LabelPlaceholder) {
			f.Text = caption
		}
		if m := image.FindStringSubmatch(label); m != nil {
			f.Icon = m[1]
			f.IconW, f.IconH = 94, 94 // what an icon takes at its own size
			if m := imageSize.FindStringSubmatch(label); m != nil {
				f.IconW, f.IconH = number(m[1], 94), number(m[2], 94)
			}
		}
		if m := fontColor.FindStringSubmatch(label); m != nil {
			f.Ink = Color(m[1], f.Ink)
		}
		if m := fontSize.FindStringSubmatch(label); m != nil {
			f.Size = number(m[1], f.Size)
		}
	}
	f.Size = min(maxCaption, max(minCaption, f.Size))
	switch {
	case f.Icon == "":
	case f.IconW == f.IconH:
		f.IconW = max(cornerIconMin, f.IconW*cornerIconScale)
		f.IconH = f.IconW
	case f.IconW > 200: // a logo at its natural size
		f.IconW, f.IconH = f.IconW*logoScale, f.IconH*logoScale
	}
	// AWS puts the picture in the corner itself, touching both borders.
	f.Corner = s.provider == "aws" && f.Icon != "" && f.Side == scene.Top && f.Align == scene.Left
	return f
}

// Inset is the distance of the caption from the border.
func (f Frame) Inset() float64 {
	if f.Corner {
		return 0
	}
	return captionInset
}

func box(get func(string) string) scene.Style {
	styles := strings.Split(get("style"), ",")
	has := func(name string) bool {
		for _, s := range styles {
			if s == name {
				return true
			}
		}
		return false
	}
	var st scene.Style
	if has("invis") {
		return st
	}
	st.Width = number(get("penwidth"), 1.5)
	if c := get("pencolor"); c != "none" && st.Width > 0 {
		st.Stroke = Color(c, "#000000")
		st.Width = min(4, max(2, st.Width))
	}
	if c := get("fillcolor"); has("filled") && c != "none" {
		st.Fill = Color(c, "")
	}
	st.Dashed = has("dashed")
	if has("rounded") {
		st.Radius = defaultRadius
	}
	return st
}

func number(s string, fallback float64) float64 {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return fallback
	}
	return v
}
