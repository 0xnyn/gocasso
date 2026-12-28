package drawio

import (
	"encoding/base64"
	"path"
	"strings"

	"github.com/0xnyn/gocasso/internal/icons"
	"github.com/0xnyn/gocasso/internal/scene"
)

// source says where the picture of a resource comes from.
type source int

const (
	// generic is a plain rectangle: there is no picture at all.
	generic source = iota
	// embedded is our own icon, copied into the file.
	embedded
	// native is a shape or image that draw.io has.
	native
)

// shape is the picture of a resource.
type shape struct {
	source source
	// style draws the picture alone, filling its cell.
	style styles
	// image is the value of draw.io's image style, "" for a stencil.
	image string
	// w and h are the size that draw.io's palette gives it, 0 if it has none.
	w, h float64
}

// library finds shapes. It is the reference's _build_node_style: the first of
// these that draw.io has is used:
//
//  1. a correction for the resource type (AWS);
//  2. the shape for the resource type;
//  3. the shape for the icon file, which covers types without an entry;
//  4. our own icon, embedded;
//  5. a rectangle.
//
// The reference takes a name from steps 1 and 2 unseen. Nine of its names are
// not in draw.io, which shows nothing for them (Appendix C, 5.3); here such a
// name leads to the next step.
type library struct {
	provider           string
	overrides, byType  map[string]string
	byIcon             map[string]string
	resIcons, directs  map[string]string // name to fill colour
	azure              map[string]bool
	gcp                map[string]string // name to fill colour
	sizes              map[string][2]float64
	labelIcons         map[string]string
	groups             map[string]icons.GroupShape
	simple             map[string]icons.SimpleGroupStyle
	centered           map[string]string
	images             []scene.Image
	embeddedPictures   map[int]string
	defaultAWSFill     string
	defaultPaletteSize float64
}

func shapeMap(list []icons.Shape) map[string]string {
	m := make(map[string]string, len(list))
	for _, s := range list {
		m[s.Key] = s.Shape
	}
	return m
}

func newLibrary(provider string, images []scene.Image) (*library, error) {
	table, err := icons.For(provider)
	if err != nil {
		return nil, err
	}
	d := icons.Common().Drawio
	l := &library{
		provider: provider, images: images, embeddedPictures: map[int]string{},
		byType: shapeMap(table.DrawioShapeMap), byIcon: shapeMap(table.DrawioIconShapes),
		sizes: map[string][2]float64{}, defaultAWSFill: "#232F3E", defaultPaletteSize: paletteSize(provider),
	}
	switch provider {
	case "azure":
		l.azure = map[string]bool{}
		for _, name := range d.AzureImages {
			l.azure[name] = true
		}
		for _, s := range d.AzurePaletteSizes {
			l.sizes[s.Name] = [2]float64{float64(s.Width), float64(s.Height)}
		}
		l.labelIcons = map[string]string{}
		for _, i := range d.LabelIcons {
			l.labelIcons[i.File] = i.Image
		}
	case "gcp":
		l.gcp = shapeMap(d.GCPShapes)
		for _, s := range d.GCPPaletteSizes {
			l.sizes[s.Name] = [2]float64{s.Width, s.Height}
		}
	default:
		l.overrides = shapeMap(d.AWSShapeOverrides)
		fills := func(names []string, colors []icons.Shape) map[string]string {
			m := shapeMap(colors)
			for _, n := range names {
				if m[n] == "" {
					m[n] = l.defaultAWSFill
				}
			}
			return m
		}
		l.resIcons = fills(d.AWSResourceIcons, d.AWSResourceIconFills)
		l.directs = fills(d.AWSDirectShapes, d.AWSDirectShapeFills)
		correctAWS(l)
		for _, s := range d.AWSPaletteSizes {
			l.sizes[s.Name] = [2]float64{s.Width, s.Height}
		}
		l.groups = map[string]icons.GroupShape{}
		for _, g := range d.GroupShapes {
			l.groups[g.Class] = g
		}
		// The reference's keys for these two match no class, so its accounts
		// and sites on premises lose their AWS look (Appendix C, 5.3).
		l.groups["AWSAccount"] = l.groups["AccountGroup"]
		l.groups["OnPrem"] = l.groups["OnPremGroup"]
		l.simple = map[string]icons.SimpleGroupStyle{}
		for _, s := range d.SimpleGroupStyles {
			l.simple[s.Class] = s
		}
		l.centered = shapeMap(d.GroupCenterStyles)
	}
	return l, nil
}

// correctAWS corrects the reference's tables, which can be seen in draw.io only.
// A Lambda function and a certificate were green, where AWS has them orange, as all
// of Compute, and red, as all of Security. A policy had the helmet of a role, or the general sign of IAM; draw.io
// has the list that is our own icon for it.
func correctAWS(l *library) {
	l.directs["lambda_function"] = "#ED7100"
	l.directs["certificate_manager"] = "#DD344C"
	for _, t := range []string{"aws_iam_policy", "aws_iam_policy_attachment", "aws_iam_role_policy", "aws_iam_role_policy_attachment"} {
		l.overrides[t] = "permissions"
	}
}

// paletteSize is the size in pixels of a typical icon of a provider in
// draw.io's palette. The drawing is scaled so that its icons have this size and
// match what the user adds later.
func paletteSize(provider string) float64 {
	switch provider {
	case "azure":
		return 68
	case "gcp":
		return 50
	}
	return 78
}

// find returns the shape for a resource type with an icon. Both may be unknown:
// "" and -1.
func (l *library) find(resourceType string, icon int) shape {
	names := []string{l.overrides[resourceType], l.byType[resourceType]}
	if icon >= 0 {
		names = append(names, l.byIcon[iconKey(l.images[icon].Path)])
	}
	for _, name := range names {
		if s, ok := l.native(name); ok {
			return s
		}
	}
	return l.embed(icon)
}

// iconKey is _icon_key: the folder and name of an icon file.
func iconKey(file string) string { return path.Base(path.Dir(file)) + "/" + path.Base(file) }

// native returns a shape by the name it has in the tables, if draw.io has it.
func (l *library) native(name string) (shape, bool) {
	if name == "" {
		return shape{}, false
	}
	size := func(name string) (w, h float64) {
		if s, ok := l.sizes[name]; ok {
			return s[0], s[1]
		}
		return l.defaultPaletteSize, l.defaultPaletteSize
	}
	switch l.provider {
	case "azure":
		if !l.azure[name] {
			return shape{}, false
		}
		w, h := size(path.Base(name))
		return shape{source: native, image: name, w: w, h: h, style: styles{"image", "aspect=fixed", "html=1", "image=" + name}}, true
	case "gcp":
		fill, ok := l.gcp[name]
		if !ok {
			return shape{}, false
		}
		w, h := size(name)
		return shape{source: native, w: w, h: h, style: styles{
			"sketch=0", "html=1", "aspect=fixed", "pointerEvents=1", "shape=mxgraph.gcp3." + name, "fillColor=" + fill, "strokeColor=none",
		}}, true
	}
	const prefix = "mxgraph.aws4."
	// 142 names in the tables have two dots, some a space.
	name = strings.TrimLeft(strings.TrimPrefix(strings.ReplaceAll(name, " ", "_"), prefix), ".")
	common := styles{"sketch=0", "outlineConnect=0", "gradientColor=none", "dashed=0", "html=1", "fontStyle=0", "aspect=fixed"}
	if fill, ok := l.directs[name]; ok {
		w, h := size(name)
		return shape{source: native, w: w, h: h, style: append(common,
			"fillColor="+fill, "strokeColor=none", "pointerEvents=1", "shape="+prefix+name)}, true
	}
	if fill, ok := l.resIcons[name]; ok {
		// The white line and the connection points are part of the shape.
		return shape{source: native, w: l.defaultPaletteSize, h: l.defaultPaletteSize, style: append(common,
			"points=[[0,0,0],[0.25,0,0],[0.5,0,0],[0.75,0,0],[1,0,0],[0,1,0],[0.25,1,0],[0.5,1,0],[0.75,1,0],[1,1,0],"+
				"[0,0.25,0],[0,0.5,0],[0,0.75,0],[1,0.25,0],[1,0.5,0],[1,0.75,0]]",
			"fillColor="+fill, "strokeColor=#ffffff", "shape="+prefix+"resourceIcon", "resIcon="+prefix+name)}, true
	}
	return shape{}, false
}

// embed returns our own icon, or a rectangle if that is missing or blank. The
// reference embeds the blank image, which leaves a resource that cannot be seen.
func (l *library) embed(icon int) shape {
	if icon < 0 || l.images[icon].Path == icons.BlankPath || len(l.images[icon].Data) == 0 {
		return shape{source: generic, style: styles{"rounded=1", "html=1", "fillColor=#dae8fc", "strokeColor=#6c8ebf"}}
	}
	image := l.picture(icon)
	return shape{source: embedded, image: image, style: styles{"shape=image", "html=1", "imageAspect=0", "aspect=fixed", "image=" + image}}
}

// picture returns an image file as draw.io wants it: without the ";base64" of
// other data URIs, because a semicolon ends an entry of a style.
func (l *library) picture(icon int) string {
	uri, ok := l.embeddedPictures[icon]
	if !ok {
		uri = "data:" + l.images[icon].MediaType + "," + base64.StdEncoding.EncodeToString(l.images[icon].Data)
		l.embeddedPictures[icon] = uri
	}
	return uri
}

// caption returns the picture in the caption of a container.
func (l *library) caption(icon int) shape {
	if s, ok := l.native(l.labelIcons[path.Base(l.images[icon].Path)]); ok {
		return s
	}
	return l.find("", icon)
}
