package icons

// Defaults is the style data that providers share.
type Defaults struct {
	// CanvasGraph has the Graphviz attributes of the whole diagram.
	CanvasGraph []Attr `ref:"canvas_graph,dict"`
	// CanvasNode has the default attributes of nodes.
	CanvasNode []Attr `ref:"canvas_node,dict"`
	// CanvasEdge has the default attributes of edges.
	CanvasEdge []Attr `ref:"canvas_edge,dict"`
	// ClusterGraph has the default attributes of boxes, below a Container's own.
	ClusterGraph []Attr `ref:"cluster_graph,dict"`
	// Edge has the attributes set on each edge, above CanvasEdge.
	Edge []Attr `ref:"edge,dict"`
	// Drawio has the draw.io tables.
	Drawio Drawio `ref:"drawio,sorted"`
}

// Common returns a new copy of the data that providers share. Call it once and
// keep the result.
func Common() *Defaults { return commonDefaults() }

// Drawio holds the tables for the draw.io export. Order has no effect in any of
// them.
type Drawio struct {
	// GroupShapes maps a container class to a draw.io group with a corner icon.
	GroupShapes []GroupShape `ref:"drawio_emitter.GROUP_SHAPE_MAP,dict,tuple"`
	// SimpleGroupStyles maps a container class to a plain rectangle.
	SimpleGroupStyles []SimpleGroupStyle `ref:"drawio_emitter.SIMPLE_GROUP_STYLE_MAP,dict,tuple"`
	// GroupCenterStyles maps a container class to a complete draw.io style with
	// a centred icon.
	GroupCenterStyles []Shape `ref:"drawio_emitter.GROUP_CENTER_STYLE_MAP,dict"`
	// AWSShapeOverrides maps an AWS type to a shape, above DrawioShapeMap.
	AWSShapeOverrides []Shape `ref:"drawio_emitter._AWS_SHAPE_OVERRIDES,dict"`
	// LabelIcons maps the icon file of a box label to a draw.io image. An empty
	// image means the icon itself is embedded.
	LabelIcons []LabelIcon `ref:"drawio_emitter._ICON_TO_DRAWIO_SVG,dict"`
	// LogoSizes gives the pixels of label icons that are logos.
	LogoSizes []IntSize `ref:"drawio_emitter._LOGO_ICON_SIZES,dict,tuple"`
	// NodeFootprints gives the width in pixels a resource needs, by provider.
	NodeFootprints []Footprint `ref:"drawio_emitter._DRAWIO_NODE_FOOTPRINT,dict"`

	// AWSResourceIcons is the set of names draw.io draws as a resourceIcon.
	AWSResourceIcons []string `ref:"drawio_aws4_shapes.AWS4_RESICON_NAMES,set"`
	// AWSDirectShapes is the set of names draw.io draws as a shape.
	AWSDirectShapes []string `ref:"drawio_aws4_shapes.AWS4_DIRECT_SHAPE_NAMES,set"`
	// AWSDirectShapeFills gives the fill colour of each direct shape.
	AWSDirectShapeFills []Shape `ref:"drawio_aws4_shapes.AWS4_DIRECT_SHAPE_FILLS,dict"`
	// AWSResourceIconFills gives the fill colour of each resourceIcon.
	AWSResourceIconFills []Shape `ref:"drawio_resicon_colors.AWS_RESICON_FILL_COLORS,dict"`

	// AWSPaletteSizes gives the size of AWS shapes in draw.io's palette.
	AWSPaletteSizes []FloatSize `ref:"drawio_library.AWS4_PALETTE_SIZES,dict,tuple"`
	// AzureImages is the set of draw.io's Azure images.
	AzureImages []string `ref:"drawio_library.AZURE2_SVGS,set"`
	// AzurePaletteSizes gives the size of Azure images in draw.io's palette, by
	// file name.
	AzurePaletteSizes []IntSize `ref:"drawio_library.AZURE2_PALETTE_SIZES,dict,tuple"`
	// GCPShapes maps draw.io's GCP stencils to their colour.
	GCPShapes []Shape `ref:"drawio_library.GCP3_SHAPES,dict"`
	// GCPPaletteSizes gives the size of GCP stencils in draw.io's palette.
	GCPPaletteSizes []FloatSize `ref:"drawio_library.GCP3_PALETTE_SIZES,dict,tuple"`
}

// GroupShape is a draw.io group with an icon in its corner.
type GroupShape struct {
	Class  string `ref:"@key"`
	Icon   string `ref:"icon"`
	Stroke string `ref:"stroke"`
	Fill   string `ref:"fill"`
	Font   string `ref:"font"`
}

// SimpleGroupStyle is a plain draw.io rectangle.
type SimpleGroupStyle struct {
	Class  string `ref:"@key"`
	Stroke string `ref:"stroke"`
	Fill   string `ref:"fill"`
	Font   string `ref:"font"`
	Dashed bool   `ref:"dashed"`
}

// LabelIcon maps an icon file to a draw.io image.
type LabelIcon struct {
	File  string `ref:"@key"`
	Image string `ref:"@value,null"`
}

// IntSize is a size in whole pixels.
type IntSize struct {
	Name   string `ref:"@key"`
	Width  int    `ref:"width"`
	Height int    `ref:"height"`
}

// FloatSize is a size in pixels.
type FloatSize struct {
	Name   string  `ref:"@key"`
	Width  float64 `ref:"width"`
	Height float64 `ref:"height"`
}

// Footprint is the width a provider's resources need.
type Footprint struct {
	Provider string `ref:"@key"`
	Width    int    `ref:"@value"`
}
