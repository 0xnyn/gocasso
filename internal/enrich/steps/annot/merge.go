package annot

import (
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// SupportedFormats are the annotation file versions the reference knows
// (SUPPORTED_ANNOTATION_FORMATS), sorted.
func SupportedFormats() []string { return []string{"0.1", "0.2", "0.3"} }

func formatSupported(v graph.Value) bool {
	return slices.Contains(SupportedFormats(), graph.PyStr(v))
}

// CheckFormat is _validate_format: it reports whether the version of an
// annotation file is one that can be read, and warns if not.
//
// Upstream quirk (KW-39): the warning says that the file will be ignored, but
// [MergeAnnotations] uses it all the same. With the correction, the engine leaves
// such a file out before it merges.
func CheckFormat(a *graph.Dict, source string, warn Warn) bool {
	v := a.Get("format")
	if v == nil || formatSupported(v) {
		return true
	}
	warn.say("%s declares unsupported format '%s'. Accepted: %s. Annotations from this file will be ignored.",
		source, graph.PyStr(v), graph.PyRepr(graph.NewStrList(SupportedFormats()...)))
	return false
}

// CheckSections warns of what is wrong with an annotation file for Terraform
// code and would go unnoticed: sections that do not exist, and flows that cannot
// be drawn. It reports whether it found nothing. It is the correction of KW-42.
func CheckSections(a *graph.Dict, warn Warn) bool {
	known := append(GraphAnnotationKeys(), "add", "remove", "disconnect")
	var unknown []string
	for _, key := range a.Keys() {
		if !slices.Contains(known, key) {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		slices.Sort(known)
		warn.say("the annotations have %s, which is not a section and has no effect; there are %s",
			strings.Join(unknown, ", "), strings.Join(known, ", "))
	}
	flows, ok := a.Lookup("flows")
	if !ok || !graph.Truthy(flows) {
		return len(unknown) == 0
	}
	if err := CheckFlows(flows); err != nil {
		warn.say("%s", err.Error())
		return false
	}
	return len(unknown) == 0
}

// MergeAnnotations is merge_annotations: one annotation dict from up to three,
// each of which may be nil. ai has the lowest precedence and cli the highest.
// The result shares nothing with them.
//
//   - format, title: the highest that is set.
//   - add, update: by node, then by attribute.
//   - connect: all targets; the highest label wins, and a target without a
//     label does not remove one.
//   - disconnect, remove: everything.
//   - flows: by name; a flow replaces a lower one of the same name whole.
//   - generated_by: from ai only.
//
// Upstream quirk (KW-38, KW-153): every other key is lost, fontsize and iconsize included
// (KW-38). Every string goes through internal_name, so a title or label that
// looks like a node name with a tv_ type changes too.
func MergeAnnotations(ai, user, cli *graph.Dict, warn Warn) (*graph.Dict, error) {
	return mergeAnnotations(ai, user, cli, warn, func(a *graph.Dict) *graph.Dict {
		return graph.RenameNodes(a, graph.InternalName).(*graph.Dict)
	})
}

// MergeExact is [MergeAnnotations] with the correction of KW-153: only the names
// of nodes are renamed, and titles, labels and other texts stay as they are.
func MergeExact(ai, user, cli *graph.Dict, warn Warn) (*graph.Dict, error) {
	return mergeAnnotations(ai, user, cli, warn, renameNamesOnly)
}

// renameNamesOnly gives the nodes in an annotation file their internal names. It
// changes the places where a name can be, and nothing else.
func renameNamesOnly(a *graph.Dict) *graph.Dict {
	name := func(v graph.Value) graph.Value { return graph.RenameNodes(v, graph.InternalName) }
	// keys renames the keys of a mapping and does with the values what it is told.
	keys := func(v graph.Value, value func(graph.Value) graph.Value) graph.Value {
		d, ok := v.(*graph.Dict)
		if !ok {
			return v
		}
		out := &graph.Dict{}
		for k, x := range d.All() {
			out.Set(string(name(graph.Str(k)).(graph.Str)), value(x))
		}
		return out
	}
	same := func(v graph.Value) graph.Value { return v }
	// targets are names, or mappings from a name to the text of an arrow.
	targets := func(v graph.Value) graph.Value {
		list, ok := v.(*graph.List)
		if !ok {
			return v
		}
		out := graph.NewList()
		for _, x := range list.Items {
			if _, isName := x.(graph.Str); isName {
				out.Append(name(x))
			} else {
				out.Append(keys(x, same))
			}
		}
		return out
	}

	a = a.DeepCopy()
	for section, v := range a.DeepCopy().All() {
		switch section {
		case "add":
			if _, isList := v.(*graph.List); isList {
				a.Set(section, targets(v))
			} else {
				a.Set(section, keys(v, same))
			}
		case "connect", "disconnect":
			a.Set(section, keys(v, targets))
		case "remove":
			a.Set(section, targets(v))
		case "update":
			a.Set(section, keys(v, func(attrs graph.Value) graph.Value {
				if d, ok := attrs.(*graph.Dict); ok && d.Has("edge_labels") {
					d.Set("edge_labels", targets(d.Get("edge_labels")))
				}
				return attrs
			}))
		case "flows":
			for _, flow := range a.GetDict(section).All() {
				flow, _ := flow.(*graph.Dict)
				steps := flow.GetList("steps")
				if steps == nil {
					continue
				}
				for _, step := range steps.Items {
					if step, ok := step.(*graph.Dict); ok && step.Has("resource") {
						step.Set("resource", name(step.Get("resource")))
					}
				}
			}
		}
	}
	return a
}

func mergeAnnotations(ai, user, cli *graph.Dict, warn Warn, rename func(*graph.Dict) *graph.Dict) (merged *graph.Dict, err error) {
	defer catch(&err)
	labels := []string{"terravision.ai.yml", "terravision.yml", "--annotate file"}
	var sources []*graph.Dict
	for i, a := range []*graph.Dict{ai, user, cli} {
		if a.Len() == 0 {
			continue
		}
		a = rename(a)
		CheckFormat(a, labels[i], warn)
		sources = append(sources, a)
		if i == 0 {
			ai = a
		}
	}

	merged = &graph.Dict{}
	for _, src := range sources {
		if v := src.Get("format"); v != nil {
			merged.Set("format", v)
		}
	}
	for _, src := range sources {
		if v := src.Get("title"); graph.Truthy(v) {
			merged.Set("title", v)
		}
	}
	setIfAny := func(key string, d *graph.Dict) {
		if d.Len() > 0 {
			merged.Set(key, d)
		}
	}
	setIfAny("add", mergeAdd(sources))
	setIfAny("connect", mergeConnect(sources))
	setIfAny("disconnect", mergeDisconnect(sources))

	remove := graph.NewList()
	for _, src := range sources {
		for _, node := range itemsOr(src.Get("remove"), "remove") {
			if !remove.Contains(node) {
				remove.Append(node)
			}
		}
	}
	if len(remove.Items) > 0 {
		merged.Set("remove", remove)
	}

	update, flows := &graph.Dict{}, &graph.Dict{}
	for _, src := range sources {
		for node, attrs := range dictOr(src.Get("update"), "update").All() {
			mergeAttributes(update, node, attrs)
		}
		for name, flow := range dictOr(src.Get("flows"), "flows").All() {
			flows.Set(name, flow)
		}
	}
	setIfAny("update", update)
	setIfAny("flows", flows)

	if v := ai.Get("generated_by"); graph.Truthy(v) {
		merged.Set("generated_by", v)
	}
	return merged, nil
}

func mergeAttributes(into *graph.Dict, node string, attrs graph.Value) {
	entry := childDict(into, node, node)
	if attrs, ok := attrs.(*graph.Dict); ok {
		for k, v := range attrs.All() {
			entry.Set(k, v)
		}
	}
}

func mergeAdd(sources []*graph.Dict) *graph.Dict {
	add := &graph.Dict{}
	for _, src := range sources {
		switch nodes := src.Get("add").(type) {
		case *graph.List:
			for _, node := range nodes.Items {
				if node, ok := node.(graph.Str); ok {
					mergeAttributes(add, string(node), nil)
				}
			}
		case *graph.Dict:
			for node, attrs := range nodes.All() {
				mergeAttributes(add, node, attrs)
			}
		}
	}
	return add
}

func mergeConnect(sources []*graph.Dict) *graph.Dict {
	connect := &graph.Dict{}
	for _, src := range sources {
		for source, targets := range dictOr(src.Get("connect"), "connect").All() {
			existing, _ := connect.SetDefault(source, graph.NewList()).(*graph.List)
			for _, target := range itemsOr(targets, "connect of "+source) {
				name, label := target, graph.Value(nil)
				if d, ok := target.(*graph.Dict); ok {
					key := firstKey(d, "a target of "+source)
					name, label = graph.Str(key), d.Get(key)
				}
				at := slices.IndexFunc(existing.Items, func(entry graph.Value) bool {
					if d, ok := entry.(*graph.Dict); ok {
						return graph.PyEqual(graph.Str(firstKey(d, "a target of "+source)), name)
					}
					return graph.PyEqual(entry, name)
				})
				entry := name
				if label != nil {
					entry = dict(string(name.(graph.Str)), label)
				}
				switch {
				case at < 0:
					existing.Append(entry)
				case label != nil:
					existing.Items[at] = entry
				}
			}
		}
	}
	return connect
}

func mergeDisconnect(sources []*graph.Dict) *graph.Dict {
	disconnect := &graph.Dict{}
	for _, src := range sources {
		for source, targets := range dictOr(src.Get("disconnect"), "disconnect").All() {
			existing, _ := disconnect.SetDefault(source, graph.NewList()).(*graph.List)
			for _, target := range itemsOr(targets, "disconnect of "+source) {
				if !existing.Contains(target) {
					existing.Append(target)
				}
			}
		}
	}
	return disconnect
}
