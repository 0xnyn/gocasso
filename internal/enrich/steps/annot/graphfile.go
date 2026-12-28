package annot

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// A graph file is drawn as written, so annotations for one can label its arrows
// and set attributes of its nodes, but not add or remove anything.

// EdgeLabelsToConnect is edge_labels_to_connect: it turns {"<node> -> <node>":
// "label"} into the form of a connect section.
func EdgeLabelsToConnect(labels graph.Value) (connect *graph.Dict, err error) {
	defer catch(&err)
	d, ok := labels.(*graph.Dict)
	if !ok || d.Len() == 0 {
		refuse(`Invalid edge_labels: expected a non-empty object such as ` +
			`{"aws_lambda_function.api -> aws_rds_postgres.db": "Reads records"}.`)
	}
	connect = &graph.Dict{}
	for arrow, label := range d.All() {
		from, to, ok := strings.Cut(arrow, " -> ")
		if !ok {
			refuse(`Invalid edge_labels key %s: write the arrow as "<node> -> <node>".`, quoted(arrow))
		}
		if _, ok := label.(graph.Str); !ok {
			refuse("The label for %s in edge_labels must be a string.", quoted(arrow))
		}
		targets, _ := connect.SetDefault(graph.PyStrip(from), graph.NewList()).(*graph.List)
		targets.Append(dict(graph.PyStrip(to), label))
	}
	return connect, nil
}

// ApplyEdgeLabels is apply_edge_labels: it labels arrows the graph has, from a
// connect section, and returns a warning for each label that is not drawn. An
// entry may name an arrow in either direction. It never adds one.
//
// Upstream quirk (KW-154): an entry without a label gets a warning too if there is no
// such arrow, about the empty label.
func ApplyEdgeLabels(st *enrich.State, connect graph.Value) (warnings []string, err error) {
	defer catch(&err)
	return applyEdgeLabels(st, connect), nil
}

func applyEdgeLabels(st *enrich.State, connect graph.Value) (warnings []string) {
	if !graph.Truthy(connect) {
		return nil
	}
	d, ok := connect.(*graph.Dict)
	if !ok {
		refuse("connect must map each source node to a list of {target: label}.")
	}
	containers := containerTypes()
	if st.Meta == nil {
		st.Meta = &graph.Dict{}
	}
	label := func(from string, to, text graph.Value) {
		if st.Corrects(enrich.KW154) && !graph.Truthy(text) {
			st.MarkCorrected(enrich.KW154)
			return // there is no label to draw
		}
		switch to.(type) {
		case *graph.List, *graph.Dict, *graph.Set:
			raise("a target of %s must be a name, not %s", from, short(to))
		}
		where := fmt.Sprintf("The label %s on %s -> %s is not drawn:", graph.PyRepr(text), from, graph.PyStr(to))
		origin, target := from, ""
		if to, ok := to.(graph.Str); ok {
			target = string(to)
		}
		switch _, isStr := to.(graph.Str); {
		case isStr && st.Graph.Get(origin).Contains(target):
		case isStr && st.Graph.Get(target).Contains(origin):
			origin, target = target, origin
		default:
			warnings = append(warnings, where+" there is no arrow between them. A label never adds an arrow; add it to the graph first.")
			return
		}
		if containers[typeOf(origin)] || containers[typeOf(target)] {
			warnings = append(warnings, where+" arrows to containers are not drawn.")
			return
		}
		if !graph.Truthy(text) {
			return
		}
		attrs := childDict(st.Meta, origin, "metadata of "+origin)
		labels, ok := attrs.SetDefault("edge_labels", graph.NewList()).(*graph.List)
		if !ok {
			raise("edge_labels of %s must be a list", origin)
		}
		// The newest first: the first that matches is drawn.
		labels.Items = slices.Insert(labels.Items, 0, graph.Value(dict(target, graph.Str(graph.PyStr(text)))))
	}
	for from, v := range d.All() {
		entries := []graph.Value{v}
		if l, ok := v.(*graph.List); ok {
			entries = l.Items
		}
		for _, entry := range slices.Clone(entries) {
			if d, ok := entry.(*graph.Dict); ok {
				for to, text := range d.All() {
					label(from, graph.Str(to), text)
				}
			} else {
				label(from, entry, graph.Str(""))
			}
		}
	}
	return warnings
}

// CheckAttributeUpdates is check_attribute_updates: it returns an
// [*InvalidError] unless update maps nodes to attributes. what names the
// section in the message: "update", or "attributes" for the MCP server.
func CheckAttributeUpdates(update graph.Value, what string) (err error) {
	defer catch(&err)
	d, ok := update.(*graph.Dict)
	if !ok || d.Len() == 0 {
		refuse(`Invalid %s: expected a non-empty object mapping each node to its attributes, such as `+
			`{"aws_subnet.public~1": {"cidr_block": "10.0.1.0/24"}}.`, what)
	}
	for node, v := range d.All() {
		if node == "" {
			refuse("Invalid %s key '': name a node, such as aws_subnet.public~1.", what)
		}
		if attrs, ok := v.(*graph.Dict); !ok || attrs.Len() == 0 {
			refuse(`The %s for %s must be a non-empty object of attributes, such as {"cidr_block": "10.0.1.0/24"}.`,
				what, quoted(node))
		}
	}
	return nil
}

// nodesNamed is _nodes_named: the nodes a key under update stands for, that is
// all with the text before the "*" anywhere in them, or the node of that name,
// or all its numbered copies.
func nodesNamed(name string, nodes []string) []string {
	prefix, pattern := wildcard(name)
	if !pattern && hasNode(nodes, name) {
		return []string{name}
	}
	var found []string
	for _, n := range nodes {
		if pattern && strings.Contains(n, prefix) || !pattern && beforeCopy(n) == name {
			found = append(found, n)
		}
	}
	return found
}

// ApplyAttributeUpdates is apply_attribute_updates: it sets attributes of nodes
// the graph has, from an update section, and returns a warning for each name
// that matches none and each edge label that is not drawn.
func ApplyAttributeUpdates(st *enrich.State, update graph.Value) (warnings []string, err error) {
	defer catch(&err)
	if !graph.Truthy(update) {
		return nil, nil
	}
	if err := CheckAttributeUpdates(update, "update"); err != nil {
		return nil, err
	}
	nodes := nodesOf(st.Graph)
	if st.Meta == nil {
		st.Meta = &graph.Dict{}
	}
	for name, attrs := range dictOf(update, "update").All() {
		targets := nodesNamed(name, nodes)
		if len(targets) == 0 {
			warnings = append(warnings, updateNotApplied(name, nodes))
		}
		for _, node := range targets {
			for attr, v := range dictOf(attrs, name).All() {
				if attr == "edge_labels" {
					warnings = append(warnings, applyEdgeLabels(st, dict(node, v))...)
				} else {
					childDict(st.Meta, node, "metadata of "+node).Set(attr, graph.DeepCopy(v))
				}
			}
		}
	}
	return warnings, nil
}

// GraphAnnotationKeys are the sections an annotation file for a graph file may
// have (GRAPH_ANNOTATION_KEYS).
func GraphAnnotationKeys() []string {
	return []string{"format", "title", "flows", "connect", "update", "fontsize", "iconsize", "generated_by"}
}

// YAMLDecoder reads one YAML document as PyYAML's safe_load does. [DecodeYAML]
// is one.
type YAMLDecoder func([]byte) (graph.Value, error)

// LoadGraphAnnotations is load_graph_annotations: it reads and checks an
// annotation file for a graph file, and warns of flow steps that will draw no
// badge. Apply its connect section with [ApplyEdgeLabels] and update with
// [ApplyAttributeUpdates].
//
// path is opened as given.
func LoadGraphAnnotations(path string, g *graph.Graph, decode YAMLDecoder, warn Warn) (loaded *graph.Dict, err error) {
	defer catch(&err)
	cannotRead := func(reason string) { refuse("Cannot read annotation file %s: %s", path, reason) }
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		cannotRead(osErrorText(err, path))
	}
	if data = graph.UTF8(data); !utf8.Valid(data) {
		raise("annotation file %s is not valid UTF-8", path)
	}
	v, err := decode(data)
	if err != nil {
		var y *YAMLError
		if errors.As(err, &y) {
			cannotRead(y.Text(path))
		}
		cannotRead(err.Error())
	}
	if !graph.Truthy(v) {
		v = &graph.Dict{}
	}
	d, ok := v.(*graph.Dict)
	if !ok {
		refuse("Annotation file %s must be a YAML mapping.", path)
	}
	loaded = graph.RenameNodes(d, graph.InternalName).(*graph.Dict)

	keys, allowed := loaded.Keys(), GraphAnnotationKeys()
	slices.Sort(keys)
	var structural, unknown []string
	for _, k := range keys {
		switch {
		case k == "add" || k == "remove" || k == "disconnect":
			structural = append(structural, k)
		case !slices.Contains(allowed, k):
			unknown = append(unknown, k)
		}
	}
	if len(structural) > 0 {
		refuse("%s has %s, which a graph file does not take: adding, removing or disconnecting nodes changes the "+
			"graph, so change the graph itself instead (connect is allowed, to label arrows the graph already has, "+
			"and update, to set attributes on its nodes). Allowed here: %s.",
			path, strings.Join(structural, ", "), strings.Join(allowed, ", "))
	}
	if len(unknown) > 0 {
		refuse("%s has %s, which is not an annotation section. Allowed here: %s.",
			path, strings.Join(unknown, ", "), strings.Join(allowed, ", "))
	}
	if update, ok := loaded.Lookup("update"); ok {
		if err := CheckAttributeUpdates(update, "update"); err != nil {
			return nil, err
		}
	}
	if format := loaded.Get("format"); format != nil && !formatSupported(format) {
		refuse("%s declares unsupported format %s. Accepted: %s.",
			path, graph.PyRepr(format), strings.Join(SupportedFormats(), ", "))
	}
	if flows, ok := loaded.Lookup("flows"); ok {
		if err := CheckFlows(flows); err != nil {
			return nil, err
		}
		// Upstream quirk (KW-150): this warns of an arrow without spaces around it,
		// which is drawn all the same.
		warnings, err := FlowWarnings(flows, g)
		if err != nil {
			return nil, err
		}
		for _, w := range warnings {
			warn.say("%s", w)
		}
	}
	return loaded, nil
}
