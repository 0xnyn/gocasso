package icons

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Table is the icon and container data of one provider.
type Table struct {
	// Provider is aws, azure or gcp.
	Provider string `ref:"-"`
	// Icons maps a resource type to the icon it is drawn with. Order has no
	// effect; entries are sorted by type.
	Icons []TypeIcon `ref:"icons,dict"`
	// ContainerClasses are the kinds of box the provider has, with their style.
	ContainerClasses []Container `ref:"container_classes,dict"`
	// ContainerTypes maps a resource type that is drawn as a box to its class.
	// Order has no effect.
	ContainerTypes []ContainerType `ref:"container_types,dict"`
	// DrawioIconShapes maps an icon file, folder included, to a draw.io shape.
	// It is used for a type without its own entry in DrawioShapeMap.
	DrawioIconShapes []Shape `ref:"drawio_icon_shapes,dict"`
	// DrawioShapeMap maps a resource type to a draw.io shape. Upstream has none
	// for GCP. Some AWS names in it are malformed (a double dot, a space), and
	// some keys are class names; both are upstream's.
	DrawioShapeMap []Shape `ref:"drawio_shape_map,dict,optional"`
}

// TypeIcon is the icon of a resource type.
type TypeIcon struct {
	Type string `ref:"@key"`
	// Icon is folder/file without extension, as in terraform_icons.yml.
	Icon string `ref:"@value"`
}

// ContainerType is the box class of a resource type.
type ContainerType struct {
	Type  string `ref:"@key"`
	Class string `ref:"@value"`
}

// Shape maps an icon file or a resource type to a draw.io shape.
type Shape struct {
	Key   string `ref:"@key"`
	Shape string `ref:"@value"`
}

// Attr is a Graphviz attribute.
type Attr struct {
	Name  string `ref:"@key"`
	Value string `ref:"@value"`
}

// LabelPlaceholder stands for the label text in the texts of a Container.
const LabelPlaceholder = "{label}"

// Container is the style of one kind of box. Image paths in it are relative to
// the reference's root, like the result of [Table.IconPath].
type Container struct {
	// Class is upstream's class name.
	Class string `ref:"@key"`
	// DefaultLabel is nil for a class that must be given a label.
	DefaultLabel *string `ref:"default_label"`
	// AcceptsBadge says whether the box can show a badge at its top. The badge
	// takes the place of Label, which is empty for these classes.
	AcceptsBadge bool `ref:"accepts_badge"`
	// Direction is the box's rankdir.
	Direction string `ref:"direction"`
	// Label is the Graphviz label, plain or HTML.
	Label string `ref:"label"`
	// Attrs are set on top of Defaults.ClusterGraph.
	Attrs []Attr `ref:"attrs,dict"`
	// CornerLabel is a label drawn as a separate node; nil without one.
	CornerLabel *CornerLabel `ref:"corner_label,optional"`
	// Variants replace the look for some labels.
	Variants []ContainerVariant `ref:"variants,optional"`
	// PlacedIn has attributes that depend on where the box is; nil if none do.
	PlacedIn *PlacedIn `ref:"placed_in,optional"`
}

// CornerLabel is a label that is moved to a corner of its box after layout.
type CornerLabel struct {
	Text string `ref:"text"`
	// Icon is empty for a label without one.
	Icon       string `ref:"icon,null"`
	IconWidth  int    `ref:"icon_width,optional"`
	IconHeight int    `ref:"icon_height,optional"`
	// Position is bottom-left, bottom-right or bottom-center.
	Position string `ref:"position"`
	// IconFirst puts the icon before the text; nil if the class does not say.
	IconFirst *bool `ref:"icon_first,optional"`
}

// ContainerVariant is the look of a box whose label contains a text. It
// replaces the Container's fields of the same names.
type ContainerVariant struct {
	LabelContains string       `ref:"label_contains"`
	Direction     string       `ref:"direction"`
	Label         string       `ref:"label"`
	Attrs         []Attr       `ref:"attrs,dict"`
	CornerLabel   *CornerLabel `ref:"corner_label,optional"`
}

// PlacedIn has the attributes set once a box's parent is known.
type PlacedIn struct {
	// OnCloudFrame applies directly on the cloud boundary.
	OnCloudFrame []Attr `ref:"on_cloud_frame,dict"`
	// InOtherBox applies anywhere else.
	InOtherBox []Attr `ref:"in_other_box,dict"`
}

// For returns a new copy of the provider's table, with the icons that gocasso
// adds for types that the reference has none for. Call it once and keep the
// result.
func For(provider string) (*Table, error) {
	table, err := Reference(provider)
	if err != nil {
		return nil, err
	}
	extra := extraIcons(table.Provider)
	for _, kind := range slices.Sorted(maps.Keys(extra)) {
		table.Icons = append(table.Icons, TypeIcon{Type: kind, Icon: extra[kind]})
	}
	return table, nil
}

// Reference is [For] without additions: exactly the reference's data.
func Reference(provider string) (*Table, error) {
	switch strings.ToLower(provider) {
	case "aws":
		return awsTable(), nil
	case "azure":
		return azureTable(), nil
	case "gcp":
		return gcpTable(), nil
	}
	return nil, fmt.Errorf("no icon table for provider %q", provider)
}

// IconPath returns the icon file of a resource type, such as
// resource_images/aws/compute/ec2.png, and whether the type has one.
func (t *Table) IconPath(resourceType string) (string, bool) {
	for _, i := range t.Icons {
		if i.Type != resourceType {
			continue
		}
		if folder, _, _ := strings.Cut(i.Icon, "/"); isTopFolder(folder) {
			return "resource_images/" + i.Icon + ".png", true
		}
		return "resource_images/" + t.Provider + "/" + i.Icon + ".png", true
	}
	return "", false
}

// isTopFolder reports whether an icon name starts at the folder that all
// providers share, not at the provider's own: gcp borrows aws/iot/iot-sensor.
func isTopFolder(folder string) bool {
	switch folder {
	case "aws", "azure", "gcp", "generic", "onprem":
		return true
	}
	return false
}

// SharedIcons returns the types whose icon is not in the provider's own folder,
// with their icon files.
func (t *Table) SharedIcons() []Shape {
	own := "resource_images/" + t.Provider + "/"
	var out []Shape
	for _, i := range t.Icons {
		if path, _ := t.IconPath(i.Type); !strings.HasPrefix(path, own) {
			out = append(out, Shape{Key: i.Type, Shape: path})
		}
	}
	return out
}

// Container returns the box style of a resource type, or nil if the type is
// not drawn as a box.
func (t *Table) Container(resourceType string) *Container {
	for _, c := range t.ContainerTypes {
		if c.Type == resourceType {
			return t.Class(c.Class)
		}
	}
	return nil
}

// Class returns the box style with this class name, or nil. The cloud boundary
// has a class but no resource type: AWSGroup, AZUREGroup and GCPGroup.
func (t *Table) Class(name string) *Container {
	for i := range t.ContainerClasses {
		if t.ContainerClasses[i].Class == name {
			return &t.ContainerClasses[i]
		}
	}
	return nil
}
