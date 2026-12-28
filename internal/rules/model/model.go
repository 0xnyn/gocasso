package model

import "strings"

// Provider is everything the reference configures for one cloud provider.
type Provider struct {
	// Name is the provider's identifier: aws, azure or gcp.
	Name string `ref:"name"`
	// Tables holds the constants of the provider's cloud_config module.
	Tables Tables `ref:"constants,sorted"`
	// Handlers are the resource handler entries in execution order. Order
	// matters: later entries work on what earlier ones produced.
	Handlers []HandlerConfig `ref:"handlers,dict"`
	// HandlerFunctions names the public functions of the reference's
	// resource_handlers module for this provider, in source order. Entries and
	// generator parameters may name only these.
	HandlerFunctions []string `ref:"handler_functions"`
}

// Prefixes returns the prefixes of the provider's Terraform resource types.
func (p *Provider) Prefixes() []string { return p.Tables.ProviderPrefix }

// SpecialResources computes the reference's legacy SPECIAL_RESOURCES table:
// each handler pattern with its function, or config_handler_<pattern> for an
// entry without one. handle_variants still skips the types that are its keys.
func (p *Provider) SpecialResources() []Pair {
	out := make([]Pair, 0, len(p.Handlers))
	for _, h := range p.Handlers {
		function := h.Function
		if function == "" {
			function = "config_handler_" + h.Pattern
		}
		out = append(out, Pair{Key: h.Pattern, Value: function})
	}
	return out
}

// Pair is one entry of a string to string dictionary.
type Pair struct {
	Key   string `ref:"@key"`
	Value string `ref:"@value"`
}

// ListEntry is one entry of a dictionary whose values are lists.
type ListEntry struct {
	Key    string   `ref:"@key"`
	Values []string `ref:"@value"`
}

// Tables holds a provider's constants. A table the provider does not define is
// nil or zero; one it defines as empty is an empty, non-nil slice.
type Tables struct {
	// ProviderName is the name shown to people.
	ProviderName string `ref:"PROVIDER_NAME,plain"`
	// ProviderPrefix lists the prefixes of the provider's Terraform resource
	// types. Order has no effect.
	ProviderPrefix []string `ref:"PROVIDER_PREFIX,plain"`
	// IconLibrary names the folder of the provider's icons.
	IconLibrary string `ref:"ICON_LIBRARY,plain"`
	// OllamaHost is the default address of the Ollama server for AI annotations.
	OllamaHost string `ref:"OLLAMA_HOST,plain"`
	// OllamaModel is the default Ollama model for AI annotations.
	OllamaModel string `ref:"OLLAMA_MODEL,plain"`

	// ConsolidatedNodes lists type prefixes whose resources are merged into one
	// node. Order matters: the first matching prefix wins.
	ConsolidatedNodes []ConsolidatedNode `ref:"CONSOLIDATED_NODES,onekey"`
	// GroupNodes lists the types drawn as boxes. Order matters: it is part of
	// the draw order.
	GroupNodes []string `ref:"GROUP_NODES"`
	// LogicalGroupNodes lists the box types a user declares a logical group
	// with. Order matters: repeated-type boxes use the first.
	LogicalGroupNodes []string `ref:"LOGICAL_GROUP_NODES"`
	// EdgeNodes lists type prefixes drawn inside the cloud but outside any
	// network. Order matters: it is part of the draw order.
	EdgeNodes []string `ref:"EDGE_NODES"`
	// OuterNodes lists types drawn outside the cloud boundary. Order matters:
	// it is part of the draw order.
	OuterNodes []string `ref:"OUTER_NODES"`
	// DrawOrder lists the stages nodes are drawn in; each stage is the types of
	// one of the other tables, matched as prefixes. Order matters.
	DrawOrder []DrawStage `ref:"DRAW_ORDER"`

	// AutoAnnotations lists the nodes and links added for a type prefix without
	// the user asking. Order matters: rules apply in turn.
	AutoAnnotations []AutoAnnotation `ref:"AUTO_ANNOTATIONS,onekey"`
	// NodeVariants gives types that are redrawn as another type depending on
	// their attributes. Order matters: the first type and the first keyword that
	// match win, so aurora-mysql precedes aurora and mysql.
	NodeVariants []NodeVariant `ref:"NODE_VARIANTS,dict"`
	// ImpliedConnections maps an attribute keyword to a type: a resource whose
	// attributes contain the keyword is linked to every resource of the type.
	// Order has no effect: if several keywords occur, the reference uses an
	// arbitrary one.
	ImpliedConnections []Pair `ref:"IMPLIED_CONNECTIONS,dict"`

	// ReverseArrowList lists text fragments, usually the start of an address. A
	// link found through an attribute whose text contains one is turned round.
	// Order matters: it is not if the resource itself contains an earlier entry.
	ReverseArrowList []string `ref:"REVERSE_ARROW_LIST"`
	// ForcedDest lists type prefixes that only receive arrows. Order has no
	// effect.
	ForcedDest []string `ref:"FORCED_DEST"`
	// ForcedOrigin lists type prefixes that only send arrows. Order matters:
	// between two origins the arrow turns only towards the earlier entry.
	ForcedOrigin []string `ref:"FORCED_ORIGIN"`
	// BidirectionalNodes lists type prefixes whose links always have two
	// arrowheads. Order has no effect.
	BidirectionalNodes []string `ref:"BIDIRECTIONAL_NODES"`
	// DisconnectList lists name fragments of nodes whose outgoing links are
	// removed before relationships are detected. Order has no effect.
	DisconnectList []string `ref:"DISCONNECT_LIST"`

	// SharedServices lists types that serve the whole diagram: they are not
	// copied per instance, and lines to them are drawn invisible. Order has no
	// effect.
	SharedServices []string `ref:"SHARED_SERVICES"`
	// AlwaysDrawLine lists types whose lines to a shared service are drawn after
	// all. Lines from a shared service stay invisible. Order has no effect.
	AlwaysDrawLine []string `ref:"ALWAYS_DRAW_LINE"`
	// NeverDrawLine lists types whose lines are always invisible. Order has no
	// effect.
	NeverDrawLine []string `ref:"NEVER_DRAW_LINE"`
	// HideNodes lists types that stay in the graph but are not drawn. Order has
	// no effect.
	HideNodes []string `ref:"HIDE_NODES"`
	// GroupLinks lists resources drawn as a line between two boxes, such as a
	// network peering, instead of as an icon.
	GroupLinks []GroupLink `ref:"GROUP_LINKS"`

	// MultiInstancePatterns lists resources that span subnets or zones without
	// a count, and how to tell how many copies to draw. Order matters: patterns
	// apply in turn.
	MultiInstancePatterns []MultiInstancePattern `ref:"MULTI_INSTANCE_PATTERNS"`
	// SkipSingularExpansion lists name fragments of resources that subnet
	// handlers copy themselves, so count expansion leaves links to them alone.
	// Order has no effect.
	SkipSingularExpansion []string `ref:"SKIP_SINGULAR_EXPANSION,optional"`

	// RepeatedTypeBoxMinimum is the number of icons of one type, outside any
	// box, from which they get a box of their own. Zero turns this off.
	RepeatedTypeBoxMinimum int `ref:"REPEATED_TYPE_BOX_MINIMUM,optional"`
	// BoxLinkMinimum is the number of arrows between a box and one other end
	// from which they are drawn as one line. A provider without it uses
	// CommonTables.BoxLinkMinimum; rules.BoxLinks returns the right one.
	BoxLinkMinimum int `ref:"BOX_LINK_MINIMUM,optional"`
	// BoxLinkSkip lists names of boxes that keep their separate arrows. A
	// provider without it uses CommonTables.BoxLinkSkip. Order has no effect.
	BoxLinkSkip []string `ref:"BOX_LINK_SKIP,optional"`

	// SimplifiedRemoveNodes lists types left out by --simplified. Order has no
	// effect.
	SimplifiedRemoveNodes []string `ref:"SIMPLIFIED_REMOVE_NODES"`
	// SimplifiedSummary lists types that --simplified replaces with one counted
	// icon. Order matters: linked summaries are joined in list order.
	SimplifiedSummary []SimplifiedSummary `ref:"SIMPLIFIED_SUMMARY,optional"`
	// SimplifiedGatewayTypes lists gateways that compute is linked to when
	// --simplified removes the network around both. Order has no effect.
	SimplifiedGatewayTypes []string `ref:"SIMPLIFIED_GATEWAY_TYPES"`
	// SimplifiedInternetGatewayTypes lists gateways that --simplified links
	// compute to in a network without one of SimplifiedGatewayTypes. Order has
	// no effect.
	SimplifiedInternetGatewayTypes []string `ref:"SIMPLIFIED_INTERNET_GATEWAY_TYPES,optional"`
	// SimplifiedComputeTypes lists the compute that is linked to those
	// gateways. Order has no effect.
	SimplifiedComputeTypes []string `ref:"SIMPLIFIED_COMPUTE_TYPES"`

	// AcronymsList lists words written in capitals in labels. Order has no
	// effect.
	AcronymsList []string `ref:"ACRONYMS_LIST"`
	// NameReplacements maps a resource type without its provider prefix, or its
	// first word, to label text. Order has no effect.
	NameReplacements []Pair `ref:"NAME_REPLACEMENTS,dict"`

	// PermissionLinks lists resources that grant access, drawn as a labelled,
	// dashed arrow instead of a node. Azure only. Order matters: entries apply
	// in turn.
	PermissionLinks []PermissionLink `ref:"PERMISSION_LINKS,optional"`
	// PermissionSources lists identity types: an arrow from one is a
	// permission. Azure only. Order has no effect.
	PermissionSources []string `ref:"PERMISSION_SOURCES,optional"`
	// LoadBalancerComponents lists the parts of a load balancer that share one
	// box. GCP only; the handler for forwarding rules has the same list. Order
	// matters: parts join the box in turn.
	LoadBalancerComponents []string `ref:"LOAD_BALANCER_COMPONENTS,optional"`
}

// ConsolidatedNode merges resources of a type prefix into one node.
type ConsolidatedNode struct {
	// Prefix is matched against the start of the type.
	Prefix string `ref:"@key"`
	// ResourceName is the address of the merged node.
	ResourceName string `ref:"resource_name"`
	// ImportLocation is a Python module path that nothing reads.
	ImportLocation string `ref:"import_location"`
	// EdgeService is not read by the reference either; nil if not set.
	EdgeService *bool `ref:"edge_service,optional"`
}

// DrawStage names the table whose types are drawn in one stage.
type DrawStage string

// The draw stages.
const (
	DrawOuterNodes        DrawStage = "OUTER_NODES"
	DrawEdgeNodes         DrawStage = "EDGE_NODES"
	DrawGroupNodes        DrawStage = "GROUP_NODES"
	DrawConsolidatedNodes DrawStage = "CONSOLIDATED_NODES"
	// DrawEverythingElse is the last stage: the empty prefix, which matches
	// every type.
	DrawEverythingElse DrawStage = "EVERYTHING_ELSE"
)

// DrawPrefixes returns the type prefixes of a draw stage in order, or nil for
// a stage that does not exist.
func (t *Tables) DrawPrefixes(stage DrawStage) []string {
	switch stage {
	case DrawOuterNodes:
		return t.OuterNodes
	case DrawEdgeNodes:
		return t.EdgeNodes
	case DrawGroupNodes:
		return t.GroupNodes
	case DrawConsolidatedNodes:
		prefixes := make([]string, 0, len(t.ConsolidatedNodes))
		for _, c := range t.ConsolidatedNodes {
			prefixes = append(prefixes, c.Prefix)
		}
		return prefixes
	case DrawEverythingElse:
		return []string{""}
	}
	return nil
}

// Arrow is the direction of an automatic link, seen from the matched resource.
type Arrow string

// The arrow directions.
const (
	ArrowForward Arrow = "forward"
	ArrowReverse Arrow = "reverse"
)

// AutoAnnotation adds links for every resource whose type has a prefix.
type AutoAnnotation struct {
	// Prefix is matched against the start of the node's address.
	Prefix string `ref:"@key"`
	// Link lists the nodes to link to. "type.*" means the first node of that
	// type, or a new one.
	Link []string `ref:"link"`
	// Delete lists prefixes of nodes to unlink.
	Delete []string `ref:"delete,optional"`
	Arrow  Arrow    `ref:"arrow"`
	// FollowForcedOrigin makes the matched type obey ForcedOrigin, which other
	// automatically annotated types are exempt from.
	FollowForcedOrigin bool `ref:"follow_forced_origin,optional"`
}

// NodeVariant redraws a type as another one, in one of two ways.
//
// With Attribute empty, it applies to addresses that start with Type, and the
// first Choice whose Match occurs anywhere in the text of the resource's
// attributes wins. Otherwise it applies to exactly Type, and Match is compared
// with the lower-cased value of that attribute.
type NodeVariant struct {
	Type      string
	Attribute string
	// Default is the attribute value assumed when it is not set; may be empty.
	Default string
	Choices []VariantChoice
}

// VariantChoice is one outcome of a NodeVariant.
type VariantChoice struct {
	Match string `ref:"@key"`
	Type  string `ref:"@value"`
}

// GroupLink draws a resource as a line between two boxes.
type GroupLink struct {
	ResourceType string `ref:"resource_type"`
	// LocalAttribute names the box that declares the link.
	LocalAttribute string `ref:"local_attribute"`
	// Icon is the image on the line, relative to the reference's root.
	Icon string `ref:"icon,optional"`
	// RemoteAttribute names the box at the other end.
	RemoteAttribute string `ref:"remote_attribute"`
	Label           string `ref:"label"`
}

// MultiInstancePattern detects a resource that needs one copy per subnet or
// zone.
type MultiInstancePattern struct {
	ResourceTypes []string `ref:"resource_types"`
	// TriggerAttributes are the attributes whose references are counted.
	TriggerAttributes []string `ref:"trigger_attributes"`
	// AlsoExpandAttributes name related resources that get the same count.
	AlsoExpandAttributes []string `ref:"also_expand_attributes"`
	// ResourcePattern is the regular expression that finds a reference; its
	// first group is the resource. All are valid in Go.
	ResourcePattern string `ref:"resource_pattern"`
	// LinkReferencedInstances draws each copy in the network it names.
	LinkReferencedInstances bool   `ref:"link_referenced_instances,optional"`
	Description             string `ref:"description"`
}

// SimplifiedSummary replaces resources with one counted icon in a box.
type SimplifiedSummary struct {
	Types []string `ref:"types"`
	Label string   `ref:"label"`
	Box   string   `ref:"box"`
	// LinkUsers draws a line to each resource that uses one of them.
	LinkUsers bool `ref:"link_users,optional"`
}

// PermissionLink draws a grant as an arrow from the identity to the resource.
// Its label is the value of LabelAttribute, or the name of what LabelReference
// points at, or the fixed Label.
type PermissionLink struct {
	ResourceType   string `ref:"resource_type"`
	FromAttribute  string `ref:"from_attribute"`
	ToAttribute    string `ref:"to_attribute"`
	LabelAttribute string `ref:"label_attribute,optional"`
	LabelReference string `ref:"label_reference,optional"`
	Label          string `ref:"label,optional"`
}

// HandlerOrder says when an entry's function runs.
type HandlerOrder string

// The handler orders.
const (
	// OrderDefault is an entry that does not say; it means OrderAfter.
	OrderDefault HandlerOrder = ""
	OrderBefore  HandlerOrder = "before"
	OrderAfter   HandlerOrder = "after"
)

// HandlerConfig is one resource handler entry.
type HandlerConfig struct {
	// Pattern is written as upstream does. The entry runs if it is a substring
	// of any resource type in the graph's node list.
	Pattern     string `ref:"@key"`
	Description string `ref:"description"`
	// Order places Function before or after Transformations.
	Order HandlerOrder `ref:"handler_execution_order,optional"`
	// Function names a handler function; may be empty.
	Function string `ref:"additional_handler_function,optional"`
	// Transformations run in order; may be empty.
	Transformations []Transformation `ref:"transformations,optional"`
}

// HandlerKind classifies an entry the way the reference's documentation does.
type HandlerKind string

// The handler kinds.
const (
	KindConfig   HandlerKind = "config"
	KindHybrid   HandlerKind = "hybrid"
	KindFunction HandlerKind = "function"
)

// Kind says whether the entry has transformations, a function, or both.
func (h *HandlerConfig) Kind() HandlerKind {
	switch {
	case h.Function == "":
		return KindConfig
	case len(h.Transformations) == 0:
		return KindFunction
	}
	return KindHybrid
}

// Matches reports whether the entry runs for a graph that has a resource of
// this type.
func (h *HandlerConfig) Matches(resourceType string) bool {
	return strings.Contains(resourceType, h.Pattern)
}

// Transformation is one step of a handler entry.
type Transformation struct {
	// Operation names a [Transformer].
	Operation string `ref:"operation"`
	// Params are the arguments as written; a parameter left out has the
	// transformer's default. Order has no effect.
	Params []Param `ref:"params,dict"`
}

// Param returns the named argument as written, or nil if it is left out.
func (t *Transformation) Param(name string) Value {
	for _, p := range t.Params {
		if p.Name == name {
			return p.Value
		}
	}
	return nil
}

// Param is one argument of a transformation.
type Param struct {
	Name  string `ref:"@key"`
	Value Value  `ref:"@value"`
}

// Value is an argument or a default: a [String], [Int], [Bool], [Strings] or
// [Null].
type Value interface{ value() }

// The kinds of Value.
type (
	// String is a text value.
	String string
	// Int is a whole number.
	Int int
	// Bool is a truth value.
	Bool bool
	// Strings is a list of texts, in order.
	Strings []string
	// Null is Python's None.
	Null struct{}
)

func (String) value()  {}
func (Int) value()     {}
func (Bool) value()    {}
func (Strings) value() {}
func (Null) value()    {}

// Transformer describes the parameters of one generic operation.
type Transformer struct {
	Name string `ref:"@key"`
	// Params are in the order of the reference's signature.
	Params []TransformerParam `ref:"@value,dict"`
}

// Param returns the named parameter, or nil.
func (t *Transformer) Param(name string) *TransformerParam {
	for i := range t.Params {
		if t.Params[i].Name == name {
			return &t.Params[i]
		}
	}
	return nil
}

// TransformerParam is one parameter of a transformer.
type TransformerParam struct {
	Name string `ref:"@key"`
	// Type is the reference's Python annotation. "Any" is move_into_group's
	// resource_pattern, a string or a list of strings.
	Type     string `ref:"type"`
	Required bool   `ref:"required"`
	// Default is nil for a required parameter.
	Default Value `ref:"default,optional"`
}
