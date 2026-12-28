package azurehandlers

import (
	"regexp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
)

// typeOf is _type_of, which raises for an empty name.
func typeOf(node string) string {
	if node == "" {
		handlers.Raise("an empty name has no type")
	}
	return graph.TypeOf(node)
}

// dictOf returns a value that the original calls get() on; without that method
// it raises.
func dictOf(v graph.Value) *graph.Dict {
	d, ok := v.(*graph.Dict)
	if !ok {
		handlers.Raise("%s is not a dict", graph.PyRepr(v))
	}
	return d
}

// getOr is d.get(key, "").
func getOr(d *graph.Dict, key string) graph.Value {
	if v, ok := d.Lookup(key); ok {
		return v
	}
	return graph.Str("")
}

// hclMeta is tfdata["meta_data"].get(node, {}).
func hclMeta(st *enrich.State, node string) *graph.Dict {
	if v, ok := st.Meta.Lookup(node); ok {
		return dictOf(v)
	}
	return nil
}

// metadataOf is _metadata_of: a node's entry in one of the two metadata dicts,
// or, since handle_variants renames nodes but not their metadata, the first
// entry with the same name after the first dot.
//
// Upstream quirk (KW-136): that also finds the attributes of an unrelated resource of
// another type with the same name.
func metadataOf(st *enrich.State, view *graph.Dict, node string) *graph.Dict {
	if v, ok := view.Lookup(node); ok {
		return dictOf(v)
	}
	name := afterFirstDot(node)
	for key, v := range view.All() {
		if afterFirstDot(key) == name {
			// With the correction of KW-98 a renamed node has its own metadata.
			if st.Corrects(enrich.KW136) && st.Corrects(enrich.KW98) {
				st.MarkCorrected(enrich.KW136)
				return nil
			}
			return dictOf(v)
		}
	}
	return nil
}

// afterFirstDot is name.split(".", 1)[-1].
func afterFirstDot(name string) string {
	if _, rest, ok := strings.Cut(name, "."); ok {
		return rest
	}
	return name
}

// searchText is _search_text: the text of an attribute in the source and in the
// plan, whichever are set.
func searchText(st *enrich.State, node, key string) string {
	var texts []string
	for _, view := range []*graph.Dict{st.Meta, st.OriginalMeta} {
		if v := metadataOf(st, view, node).Get(key); graph.Truthy(v) {
			texts = append(texts, graph.PyStr(v))
		}
	}
	return strings.Join(texts, " ")
}

// textValue is _value: an attribute that is a text, from the plan or else from
// the source, or "".
func textValue(st *enrich.State, node, key string) string {
	for _, view := range []*graph.Dict{st.OriginalMeta, st.Meta} {
		if s, ok := metadataOf(st, view, node).Get(key).(graph.Str); ok && s != "" {
			return string(s)
		}
	}
	return ""
}

// nodeMatches is _node_matches: whether a reference, an expression or a
// resolved id, points at a node.
//
// Upstream quirk (KW-10): the node's address, its address without the type and its
// deployed name are looked for anywhere in the reference, so "app" is also found
// in a reference to "app2" and in the word "application" (KW-10).
func nodeMatches(st *enrich.State, node string, reference graph.Value) bool {
	if !graph.Truthy(reference) {
		return false
	}
	text := graph.PyStr(reference)
	if st.Corrects(enrich.KW10) {
		exact := namesNode(st, node, text)
		if name := textValue(st, node, "name"); exact != (strings.Contains(text, afterFirstDot(beforeCopy(node))) ||
			name != "" && strings.Contains(text, name)) {
			st.MarkCorrected(enrich.KW10)
		}
		return exact
	}
	// The address without the type occurs wherever the whole address does
	if strings.Contains(text, afterFirstDot(beforeCopy(node))) {
		return true
	}
	name := textValue(st, node, "name")
	return name != "" && strings.Contains(text, name)
}

// namesNode reports whether a text has the address of a node or, as a word of its
// own, the node's deployed name.
func namesNode(st *enrich.State, node, text string) bool {
	a, err := graph.ParseAddress(beforeCopy(node))
	if err != nil {
		return false
	}
	for _, r := range graph.References(text) {
		if r.Type == a.Type && r.Name == a.Name && (len(r.Module) == 0 || r.ModulePath() == a.ModulePath()) &&
			(r.Key.Kind == graph.NoKey || r.Key.String() == a.Key.String()) {
			return true
		}
	}
	return handlers.ContainsWord(text, textValue(st, node, "name"))
}

// reference is _REFERENCE: the address of a resource inside an attribute, with
// the modules it is in.
//
// Upstream quirk (KW-137): a module with a key, module.m["a"], does not match, so only
// what follows it is taken.
var reference = regexp.MustCompile(`(?:module\.[\p{L}\p{N}_-]+\.)*(?:azurerm|azuread)_[\p{L}\p{N}_]+\.[\p{L}\p{N}_-]+`)

// sourceValue is _source_value: the text of an attribute in the Terraform
// source.
//
// Upstream quirk (KW-136): the first resource of that type and name counts, whatever its
// module.
func sourceValue(st *enrich.State, node, attribute string) string {
	kind, name, _ := strings.Cut(beforeCopy(graph.NoModuleName(node)), ".")
	name, _, _ = strings.Cut(name, "[")
	for _, blocks := range st.Resources.All() {
		var list []graph.Value
		switch blocks := blocks.(type) {
		case *graph.List:
			list = blocks.Items
		case graph.Str, *graph.Dict, *graph.Set: // their items are no dicts
		default:
			handlers.Raise("%s is not a list of blocks", graph.PyRepr(blocks))
		}
		for _, block := range list {
			b, ok := block.(*graph.Dict)
			if !ok {
				continue
			}
			resources, ok := b.Lookup(kind)
			if !ok {
				continue
			}
			if st.Corrects(enrich.KW136) {
				if body, ok := ownBlock(dictOf(resources), node, kind); ok {
					return graph.PyStr(getOr(body, attribute))
				}
				if _, ok := dictOf(resources).Get(name).(*graph.Dict); ok {
					st.MarkCorrected(enrich.KW136) // of a resource in another module
				}
				continue
			}
			if body, ok := dictOf(resources).Get(name).(*graph.Dict); ok {
				return graph.PyStr(getOr(body, attribute))
			}
		}
	}
	return ""
}

// ownBlock finds the block of a node among the resources of its type. In a module
// their names are whole addresses, as step 1 leaves them.
func ownBlock(resources *graph.Dict, node, kind string) (*graph.Dict, bool) {
	own := graph.RemoveBracketsAndNumbers(beforeCopy(node))
	for name, v := range resources.All() {
		if !strings.HasPrefix(name, "module.") {
			name = kind + "." + name
		}
		if body, ok := v.(*graph.Dict); ok && graph.RemoveBracketsAndNumbers(name) == own {
			return body, true
		}
	}
	return nil, false
}

// exactlyReferenced corrects KW-136 for the nodes that a text refers to: the
// instance named, if one is, and of resources in several modules that in the
// node's own.
func exactlyReferenced(st *enrich.State, node, text string) []string {
	module := graph.ModuleAddress(node)
	named := map[string]bool{}
	for _, ref := range graph.References(text) {
		var all, near []string
		for candidate := range st.Graph.All() {
			a, err := graph.ParseAddress(beforeCopy(candidate))
			if err != nil || candidate == node || a.Type != ref.Type || a.Name != ref.Name ||
				ref.Key.Kind != graph.NoKey && ref.Key.String() != a.Key.String() ||
				len(ref.Module) > 0 && ref.ModulePath() != a.ModulePath() &&
					ref.ModulePath() != graph.RemoveBracketsAndNumbers(a.ModulePath()) {
				continue
			}
			all = append(all, candidate)
			if a.ModulePath() == module {
				near = append(near, candidate)
			}
		}
		if len(ref.Module) == 0 && len(near) > 0 {
			all = near
		}
		for _, n := range all {
			named[n] = true
		}
	}
	return slices.DeleteFunc(st.Graph.Keys(), func(n string) bool { return !named[n] })
}

// referencedNodes is _referenced_nodes: the nodes that an attribute refers to,
// in graph order.
//
// Upstream quirk (KW-136): a reference finds resources of its address in any module, and
// all instances of a resource, whichever the reference names.
func referencedNodes(st *enrich.State, node, attribute string) []string {
	text := searchText(st, node, attribute) + " " + sourceValue(st, node, attribute)
	references := reference.FindAllString(text, -1)
	var found []string
	for candidate := range st.Graph.All() {
		if candidate == node {
			continue
		}
		base := graph.WithoutOwnIndex(candidate)
		for _, ref := range references {
			if base == ref || strings.HasSuffix(base, "."+ref) {
				found = append(found, candidate)
				break
			}
		}
	}
	if st.Corrects(enrich.KW136) {
		exact := exactlyReferenced(st, node, text)
		if !slices.Equal(exact, found) {
			st.MarkCorrected(enrich.KW136)
		}
		return exact
	}
	return found
}
