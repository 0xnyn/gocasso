package enrich

import (
	"fmt"

	"github.com/0xnyn/gocasso/internal/graph"
)

// State is the reference's tfdata dict, as far as enrichment is concerned. A
// nil field means that the key is absent; the tfdata key is given in each
// comment.
//
// Fields are references, as in Python: a step that wants its own copy makes
// one with Clone or DeepCopy. Metadata values that the plan does not know yet
// are Bool(true), the reference's marker for "known after apply".
type State struct {
	// Graph is the graph being enriched ("graphdict").
	Graph *graph.Graph
	// Meta holds the attributes of each node ("meta_data"), after step 2 mostly
	// in the form the HCL source has them. It also has entries for nodes that
	// are no longer in Graph, and none for some that are.
	Meta *graph.Dict

	// OriginalGraph is the base graph ("original_graphdict") and OriginalMeta
	// the attributes from the plan ("original_metadata"), before enrichment.
	OriginalGraph *graph.Graph
	OriginalMeta  *graph.Dict
	// GraphWithRelations is a copy of Graph from the end of add_relations
	// ("original_graphdict_with_relations").
	GraphWithRelations *graph.Graph

	// NodeList is "node_list": the nodes of the base graph.
	NodeList *graph.Names
	// Hidden is "hidden": types not to draw. Usually a list, but an empty dict
	// in some recorded cases; use [State.HiddenTypes] to read it.
	Hidden graph.Value
	// Annotations is "annotations": the user's annotation file, merged.
	Annotations *graph.Dict

	// The parsed source by file name, each a list of blocks: "all_resource",
	// "all_module", "all_output", "all_variable", "all_data", "all_provider".
	// Locals is "all_locals"; step 2 turns it from that shape into one dict per
	// module.
	Resources *graph.Dict
	Modules   *graph.Dict
	Outputs   *graph.Dict
	Variables *graph.Dict
	Data      *graph.Dict
	Providers *graph.Dict
	Locals    *graph.Dict
	// VariableMap ("variable_map") and VariableList ("variable_list") are
	// written by step 2.
	VariableMap  *graph.Dict
	VariableList *graph.Dict
	// ModuleSources is "module_source_dict": module name to source.
	ModuleSources *graph.Dict

	// Plan is "plandata", the terraform show -json document; TFGraph is
	// "tfgraph", terraform graph as JSON; PlannedResources is
	// "tf_resources_created", the plan's resource changes. Read only.
	Plan             *graph.Dict
	TFGraph          *graph.Dict
	PlannedResources *graph.List

	// CodePath is "codepath": the source folder, or a list of them. A relative
	// one starts from [Options].WorkDir.
	CodePath graph.Value
	// VarFiles is "varfile_list", the variable files of the source, and
	// VarFileValues "varfile_values", the values in them, merged in the order
	// Terraform reads them. Whoever parses the source sets both; step 2 needs the
	// values unless the input is a replay.
	VarFiles      *graph.List
	VarFileValues *graph.Dict

	// ProviderDetection is "provider_detection"; see [State.Provider].
	ProviderDetection *graph.Dict

	// The side tables that steps leave for later ones and for drawing.

	// ConsolidatedInto ("consolidated_into") maps a node to the one it was
	// merged into, ResourceNameMap ("resource_name_map") a merged node to the
	// last of its parts.
	ConsolidatedInto *graph.Dict
	ResourceNameMap  *graph.Dict
	// BidirectionalEdges is "bidirectional_edges": a set of two-item sets.
	BidirectionalEdges *graph.Set
	// AutoGrouped is "auto_grouped_resources": a set of nodes.
	AutoGrouped *graph.Set
	// Badges is "badges": a node to the one drawn as a badge on it.
	Badges *graph.Dict
	// AmbiguousRefs is "ambiguous_instance_refs": texts about dropped links. No
	// golden case has any.
	AmbiguousRefs *graph.List

	// Extras holds every other key, in order, unchanged, and keys with a field
	// whose value is None. Never nil after [FromDict].
	Extras *graph.Dict

	// Veil is set for a state from which package overlay has taken the values, for
	// strict mode. Whatever is added to such a diagram later has to hide the same. It
	// is no key of tfdata.
	Veil Veil

	// corrections is no key of tfdata; see [State.CorrectionReport].
	corrections correctionState
}

// Veil is what hides the values of a state.
type Veil interface {
	// Original is the state with all values. Nothing of it may get into an output.
	Original() *State
}

// binding ties a tfdata key to its field.
type binding struct {
	key string
	get func() graph.Value       // nil if absent
	set func(v graph.Value) bool // false if v has the wrong type
}

// bind works for every field that is a pointer to a value type.
func bind[T any, P interface {
	*T
	graph.Value
}](key string, field *P) binding {
	return binding{
		key: key,
		get: func() graph.Value {
			if *field == nil {
				return nil
			}
			return *field
		},
		set: func(v graph.Value) (ok bool) {
			*field, ok = v.(P)
			return ok
		},
	}
}

func bindGraph(key string, field **graph.Graph) binding {
	return binding{
		key: key,
		get: func() graph.Value {
			if *field == nil {
				return nil
			}
			return (*field).ToValue()
		},
		set: func(v graph.Value) bool {
			g, err := graph.FromValue(v)
			*field = g
			return err == nil
		},
	}
}

func bindValue(key string, field *graph.Value) binding {
	return binding{
		key: key,
		get: func() graph.Value { return *field },
		set: func(v graph.Value) bool {
			*field = v
			return v != nil
		},
	}
}

// bindings lists the fields in the order that Python has the keys.
func (s *State) bindings() []binding {
	return []binding{
		bindValue("codepath", &s.CodePath),
		bind("plandata", &s.Plan),
		bind("tf_resources_created", &s.PlannedResources),
		bind("tfgraph", &s.TFGraph),
		bindGraph("graphdict", &s.Graph),
		bind("meta_data", &s.Meta),
		bind("all_output", &s.Outputs),
		{
			key: "node_list",
			get: func() graph.Value {
				if s.NodeList == nil {
					return nil
				}
				return graph.NewStrList(s.NodeList.Slice()...)
			},
			set: func(v graph.Value) bool {
				n, err := graph.NamesFromValue(v)
				s.NodeList = n
				return err == nil
			},
		},
		bindValue("hidden", &s.Hidden),
		bind("annotations", &s.Annotations),
		bindGraph("original_graphdict", &s.OriginalGraph),
		bind("original_metadata", &s.OriginalMeta),
		bind("module_source_dict", &s.ModuleSources),
		bind("all_module", &s.Modules),
		bind("all_resource", &s.Resources),
		bind("all_data", &s.Data),
		bind("all_provider", &s.Providers),
		bind("all_variable", &s.Variables),
		bind("all_locals", &s.Locals),
		bind("varfile_list", &s.VarFiles),
		bind("varfile_values", &s.VarFileValues),
		bind("provider_detection", &s.ProviderDetection),
		bind("variable_list", &s.VariableList),
		bind("variable_map", &s.VariableMap),
		bindGraph("original_graphdict_with_relations", &s.GraphWithRelations),
		bind("resource_name_map", &s.ResourceNameMap),
		bind("consolidated_into", &s.ConsolidatedInto),
		bind("ambiguous_instance_refs", &s.AmbiguousRefs),
		bind("auto_grouped_resources", &s.AutoGrouped),
		bind("badges", &s.Badges),
		bind("bidirectional_edges", &s.BidirectionalEdges),
	}
}

// FromDict makes a State from a tfdata dict. Graphs and node lists are copied;
// other values are shared with d. A key with a field but a value of another
// type is an error, so that nothing is lost.
func FromDict(d *graph.Dict) (*State, error) {
	s := &State{Extras: &graph.Dict{}}
	fields := map[string]binding{}
	for _, b := range s.bindings() {
		fields[b.key] = b
	}
	for key, v := range d.All() {
		b, ok := fields[key]
		if !ok || v == nil { // a field cannot tell None from absent
			s.Extras.Set(key, v)
			continue
		}
		if !b.set(v) {
			return nil, fmt.Errorf("tfdata key %q has an unexpected value: %.80s", key, graph.PyRepr(v))
		}
	}
	return s, nil
}

// FromReplay makes a State from a recorded tfdata.json, the file that the
// reference's --debug writes, as load_json_source does: enrichment starts again
// from the base graph and the plan's attributes, whatever the file has under
// "graphdict" and "meta_data".
//
// Upstream quirk (KW-180): only the outer dicts are copied. The lists of links in Graph
// are those of OriginalGraph, and the attributes in Meta those of OriginalMeta,
// until a step replaces them, so what a step changes in place before that also
// changes the "original". A fresh run copies both.
//
// Dumps written after a crash hold sets as text, which the reference's own
// replay overwrites or stumbles over. Here they count as absent.
func FromReplay(d *graph.Dict) (*State, error) {
	for _, key := range []string{"all_resource", "original_graphdict", "original_metadata"} {
		if d.Get(key) == nil {
			return nil, fmt.Errorf("not a tfdata.json to replay: it has no %q", key)
		}
	}
	in := &graph.Dict{}
	for key, v := range d.All() {
		_, isText := v.(graph.Str)
		switch {
		case key == "graphdict" || key == "meta_data":
		case isText && (key == "bidirectional_edges" || key == "auto_grouped_resources"):
		default:
			in.Set(key, v)
		}
	}
	s, err := FromDict(in)
	if err != nil {
		return nil, err
	}
	s.Graph = s.OriginalGraph.CloneShallow()
	s.Meta = &graph.Dict{}
	for node, v := range s.OriginalMeta.All() {
		s.Meta.Set(node, v)
	}
	return s, nil
}

// Dict returns the state as a tfdata dict: the inverse of [FromDict], except
// that Extras come last.
func (s *State) Dict() *graph.Dict {
	d := &graph.Dict{}
	for _, b := range s.bindings() {
		if v := b.get(); v != nil {
			d.Set(b.key, v)
		}
	}
	for key, v := range s.Extras.All() {
		d.Set(key, v)
	}
	return d
}

// Clone returns a copy that shares nothing with s. It keeps the record of
// corrections, which [State.Dict] does not have.
func (s *State) Clone() *State {
	c, err := FromDict(s.Dict().DeepCopy())
	if err != nil {
		// Dict only returns values that came out of fields of the right type.
		panic("enrich: clone state: " + err.Error())
	}
	c.InheritCorrections(s)
	c.Veil = s.Veil
	return c
}

// DetectProvider fills ProviderDetection from the parsed resources, unless it
// is there already, as the reference does before the first step.
func (s *State) DetectProvider() error {
	if s.ProviderDetection != nil {
		return nil
	}
	d, err := graph.DetectProviders(s.Resources)
	if s.Corrects(KW75) {
		if planned := s.plannedTypes(); planned != nil {
			byPlan, planErr := graph.DetectProviders(planned)
			if planErr == nil && (err != nil || byPlan.Get("primary_provider") != d.Get("primary_provider")) {
				s.MarkCorrected(KW75)
			}
			if planErr == nil {
				d, err = byPlan, nil
			}
		}
	}
	if err != nil {
		return fmt.Errorf("detect the cloud provider: %w", err)
	}
	s.ProviderDetection = d
	return nil
}

// plannedTypes returns the types of the planned instances in the form of
// Resources, or nil if there is no plan. By these the base graph is made too
// (KW-75).
func (s *State) plannedTypes() *graph.Dict {
	if s.PlannedResources == nil {
		return nil
	}
	list := graph.NewList()
	for _, item := range s.PlannedResources.Items {
		change, _ := item.(*graph.Dict)
		if mode, _ := change.GetStr("mode"); mode != "managed" {
			continue
		}
		if kind, _ := change.GetStr("type"); kind != "" {
			list.Append(graph.Str(kind))
		}
	}
	if len(list.Items) == 0 {
		return nil
	}
	all := &graph.Dict{}
	all.Set("plan", list)
	return all
}

// Provider returns the primary provider, by the name [rules.Lookup] takes, or
// "" before detection.
func (s *State) Provider() string {
	name, _ := s.ProviderDetection.GetStr("primary_provider")
	return name
}

// HiddenTypes returns the types in Hidden: its items, or its keys if it is a
// dict, which is what Python's "in" and "for" see.
func (s *State) HiddenTypes() []string {
	switch h := s.Hidden.(type) {
	case *graph.Dict:
		return h.Keys()
	case *graph.List:
		var types []string
		for _, item := range h.Items {
			if t, ok := item.(graph.Str); ok {
				types = append(types, string(t))
			}
		}
		return types
	default:
		return nil
	}
}

// NodeMeta returns the metadata of a node, or nil, which reads as empty.
func (s *State) NodeMeta(node string) *graph.Dict { return s.Meta.GetDict(node) }

// AsMetadata returns metadata as a dict. Annotations can put something else in
// its place; the result then holds just that, under an empty name, so that a
// search through its text finds the same.
func AsMetadata(v graph.Value) *graph.Dict {
	if d, ok := v.(*graph.Dict); ok {
		return d
	}
	d := &graph.Dict{}
	d.Set("", v)
	return d
}

// DeleteNode is delete_node: it removes a node from the graph, if asked also
// the first link to it from every node, and its metadata.
func (s *State) DeleteNode(node string, fromLinks, meta bool) {
	s.Graph.Delete(node)
	if meta && s.Meta != nil {
		s.Meta.Delete(node)
	}
	if fromLinks {
		for _, links := range s.Graph.All() {
			links.Remove(node)
		}
	}
}

// RenameNode is rename_node: the node leaves its place and is set under its new
// name, so at the end of the graph, or over a node that has the name. If asked, the first link to it from
// every node and its metadata follow. It does nothing if there is no such node.
func (s *State) RenameNode(from, to string, inLinks, meta bool) {
	node, ok := s.Graph.Pop(from)
	if !ok {
		return
	}
	s.Graph.Set(to, node)
	if meta && s.Meta != nil {
		if v, ok := s.Meta.Pop(from); ok {
			s.Meta.Set(to, v)
		}
	}
	if inLinks {
		for _, links := range s.Graph.All() {
			if i := links.Index(from); i >= 0 {
				links.SetAt(i, to)
			}
		}
	}
}

// RemoveLink is safe_remove_connection: it removes the first link from one node
// to another and reports whether there was one.
func (s *State) RemoveLink(from, to string) bool {
	links := s.Graph.Get(from)
	return links != nil && links.Remove(to)
}
