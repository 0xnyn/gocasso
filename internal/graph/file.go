package graph

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// ErrDebugDump means that a JSON file is not a graph file but the reference's
// tfdata.json, which holds the input of the pipeline rather than its result.
var ErrDebugDump = errors.New("this is a tfdata.json debug dump, not a graph file")

// PublicName is public_name: the node with its type under the name used in
// graph files, where the types TerraVision invents carry a "tv_" prefix.
func PublicName(name string) string { return renameType(name, renamedTypes) }

// InternalName is internal_name, the inverse of [PublicName]. The pipeline's
// rules are written for these names.
func InternalName(name string) string {
	short := make(map[string]string, len(renamedTypes))
	for from, to := range renamedTypes {
		short[to] = from
	}
	return renameType(name, short)
}

// renameType is _rename_type. Quirk, kept: the type of a data source is only
// recognised inside a module; outside, its first part is "data".
func renameType(name string, types map[string]string) string {
	plain := NoModuleName(name)
	kind, rest, found := strings.Cut(plain, ".")
	if !found {
		return name
	}
	to, ok := types[kind]
	if !ok {
		return name
	}
	return name[:len(name)-len(plain)] + to + "." + rest
}

// RenameNodes is rename_nodes: v with rename applied to every string in it,
// keys included. A string of the form "A -> B" names an arrow, and both ends
// are renamed. When two keys become one, the later value wins, at the position
// of the earlier.
func RenameNodes(v Value, rename func(string) string) Value {
	switch v := v.(type) {
	case *Dict:
		d := &Dict{}
		for k, x := range v.All() {
			d.Set(renameArrow(k, rename), RenameNodes(x, rename))
		}
		return d
	case *List:
		l := &List{Items: make([]Value, len(v.Items))}
		for i, x := range v.Items {
			l.Items[i] = RenameNodes(x, rename)
		}
		return l
	case Str:
		return Str(renameArrow(string(v), rename))
	default:
		return v
	}
}

func renameArrow(s string, rename func(string) string) string {
	parts := strings.Split(s, " -> ")
	for i, part := range parts {
		parts[i] = rename(part)
	}
	return strings.Join(parts, " -> ")
}

// FormatVersion is the version of the envelope that [FileContent] reads.
const FormatVersion = "1"

// FileContent returns the graph in a decoded graph file. That is the file itself
// without "$schema", which editors read, or the "graph" of an envelope:
//
//	{"$schema": "...", "version": "1", "graph": {"aws_vpc.main": []}}
//
// The reference takes the text of "$schema" for a list of links, one to each
// character (KW-47). Neither key can be the address of a node, as these have a
// dot.
func FileContent(v Value) (Value, error) {
	file, ok := v.(*Dict)
	if !ok || !file.Has("$schema") && !file.Has("version") {
		return v, nil
	}
	if schema := file.Get("$schema"); file.Has("$schema") {
		if _, ok := schema.(Str); !ok {
			return nil, errors.New(`"$schema" must be a text, the address of a schema`)
		}
	}
	version, versioned := file.Lookup("version")
	content := &Dict{}
	for key, x := range file.All() {
		if key != "$schema" {
			content.Set(key, x)
		}
	}
	if !versioned {
		return content, nil
	}
	if text := PyStr(version); text != FormatVersion {
		return nil, fmt.Errorf("the graph file has version %s; this program reads version %s", text, FormatVersion)
	}
	for key := range content.All() {
		if key != "version" && key != "graph" {
			return nil, fmt.Errorf(`a graph file with a version has only "$schema", "version" and "graph", not %s`, PyRepr(Str(key)))
		}
	}
	g, ok := content.Get("graph").(*Dict)
	if !ok {
		return nil, errors.New(`a graph file with a version needs the nodes in an object "graph"`)
	}
	return g, nil
}

// LoadFile reads a graph file (.tvg.json) as load_json_source does: types get
// their internal names, a graph of several providers is refused, and targets
// that are not nodes are added where they would be drawn. It returns
// [ErrDebugDump] for a tfdata.json.
//
// Where the reference crashes on a file of another shape, this returns an
// error.
func LoadFile(data []byte) (*Graph, error) {
	v, err := DecodeJSON(UTF8(data))
	if err != nil {
		return nil, err
	}
	return LoadValue(v)
}

// LoadValue is [LoadFile] for the decoded content of a file.
func LoadValue(v Value) (*Graph, error) {
	if d, ok := v.(*Dict); ok && d.Has("all_resource") {
		return nil, ErrDebugDump
	}
	v, err := FileContent(v)
	if err != nil {
		return nil, err
	}
	g, err := FromValue(RenameNodes(v, InternalName))
	if err != nil {
		return nil, err
	}
	for node, links := range g.All() {
		if node == "" || links.Contains("") {
			return nil, errors.New("a node name is empty")
		}
	}
	if err := checkSingleProvider(g); err != nil {
		return nil, err
	}
	addLeafTargets(g)
	return g, nil
}

// MixedProvidersMessage is the reference's text for a graph with resources of
// more than one provider, or "" for at most one. The validator uses it too.
func MixedProvidersMessage(providers []Provider) string {
	prefixes := map[Provider]string{AWS: "aws_*", Azure: "azurerm_*", GCP: "google_*"}
	seen := map[Provider]bool{}
	for _, p := range providers {
		if prefixes[p] != "" {
			seen[p] = true
		}
	}
	if len(seen) < 2 {
		return ""
	}
	var names []string
	for _, p := range slices.Sorted(maps.Keys(seen)) {
		names = append(names, prefixes[p])
	}
	last := len(names) - 1
	return fmt.Sprintf("Graph mixes %s and %s resources; use one cloud provider per graph.",
		strings.Join(names[:last], ", "), names[last])
}

// checkSingleProvider is _check_single_provider.
func checkSingleProvider(g *Graph) error {
	var providers []Provider
	for node, links := range g.All() {
		providers = append(providers, ProviderForNode(node))
		for _, link := range links.All() {
			providers = append(providers, ProviderForNode(link))
		}
	}
	if msg := MixedProvidersMessage(providers); msg != "" {
		return errors.New(msg) // the reference's wording, shown to users as it is
	}
	return nil
}

// addLeafTargets is _add_leaf_targets: a target that is not a node becomes one,
// with no links, unless
//
//   - a node with the same [BaseAddress] exists: "main" next to "main~1" is a
//     stale reference to something already drawn; or
//   - only nodes of hidden types point at it: it was never drawn.
//
// Quirk, kept: the hidden types are those of all providers together.
func addLeafTargets(g *Graph) {
	hidden := map[string]bool{}
	for _, types := range hideNodes {
		for _, t := range types {
			hidden[t] = true
		}
	}
	bases := map[string]bool{}
	for node := range g.All() {
		bases[BaseAddress(node)] = true
	}
	for node, links := range g.All() {
		if hidden[TypeOf(node)] {
			continue
		}
		for _, target := range links.All() {
			if !g.Has(target) && !bases[BaseAddress(target)] {
				g.SetLinks(target)
			}
		}
	}
}

// Export is innermost_listings: a copy of the graph for a graph file. A node
// listed in several boxes, one around the other, stays only in the innermost,
// and types get their public names.
//
// Quirk, kept: renaming comes last, so lists that were sorted may no longer be.
func Export(g *Graph, provider Provider) *Graph {
	out := g.Clone()
	groups := map[string]bool{}
	for _, t := range groupNodes[provider] {
		groups[t] = true
	}
	parents := NewGraph()
	for node, links := range out.All() {
		if !groups[TypeOf(node)] {
			continue
		}
		for _, target := range links.All() {
			parents.SetDefault(target, NewNames()).Append(node)
		}
	}
	around := OuterBoxes(parents)
	for node, boxes := range parents.All() {
		outer := slices.DeleteFunc(boxes.Slice(), func(box string) bool { return !around[node][box] })
		if len(outer) == boxes.Len() {
			continue // boxes that contain each other: no innermost one
		}
		for _, box := range outer {
			links := out.Get(box)
			links.Replace(RemoveAllItems(links.Slice(), node))
		}
	}
	return renameGraph(out, PublicName)
}

// renameGraph is [RenameNodes] for a graph.
func renameGraph(g *Graph, rename func(string) string) *Graph {
	renamed := NewGraph()
	for node, links := range g.All() {
		names := NewNames()
		for _, link := range links.All() {
			names.Append(renameArrow(link, rename))
		}
		renamed.Set(renameArrow(node, rename), names)
	}
	return renamed
}

// ExportJSON is the file the reference's graphdata command writes: [Export],
// with nodes sorted by name, indented by four, and no newline at the end. Lists
// keep their order.
func ExportJSON(g *Graph, provider Provider) []byte {
	return EncodeJSON(Export(g, provider).ToValue(), JSONFormat{Indent: 4, SortKeys: true})
}

// ServicesJSON is the file graphdata writes with --show_services: the
// [UniqueServices] of the nodes. Quirk, kept: these are internal names, so a
// Fargate service is "aws_fargate" here and "tv_aws_fargate" in the graph.
func ServicesJSON(g *Graph) []byte {
	return EncodeJSON(NewStrList(UniqueServices(g.Keys())...), JSONFormat{Indent: 4})
}
