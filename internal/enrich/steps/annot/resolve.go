package annot

import (
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
)

// ResolveAnnotationNames is resolve_annotation_names: a copy of the annotations
// in which each node has the name it has in the graph now, after consolidation,
// variants and numbering. Names under add, and patterns, stay.
//
// Step 8 calls it, and drawing calls it again on the finished graph.
//
// Upstream quirk (KW-151): when two names become one, only the entry of the later is
// kept, so in connect and disconnect the targets of the first are lost. Targets
// that are not a list are dropped without a word.
//
// A flow step with "->" but no spaces around it is understood and written with
// spaces (KW-150).
func ResolveAnnotationNames(annotations *graph.Dict, st *enrich.State, provider *rules.Provider) (out *graph.Dict, err error) {
	defer catch(&err)
	out = annotations.DeepCopy()
	r := newResolver(st, provider)
	fix := func(v graph.Value) graph.Value {
		if s, ok := v.(graph.Str); ok {
			return graph.Str(r.drawnName(string(s), false))
		}
		return v
	}
	fixKeys := func(d *graph.Dict) *graph.Dict {
		fixed := &graph.Dict{}
		for k, v := range d.All() {
			fixed.Set(r.drawnName(k, false), v)
		}
		return fixed
	}
	for _, key := range []string{"connect", "disconnect"} {
		section := out.GetDict(key)
		if section == nil {
			continue
		}
		fixed := &graph.Dict{}
		for source, targets := range section.All() {
			list := graph.NewList()
			if targets, ok := targets.(*graph.List); ok {
				for _, target := range targets.Items {
					if d, ok := target.(*graph.Dict); ok {
						list.Append(fixKeys(d))
					} else {
						list.Append(fix(target))
					}
				}
			}
			name := r.drawnName(source, false)
			if earlier := fixed.GetList(name); earlier != nil && len(earlier.Items) > 0 && st.Corrects(enrich.KW151) {
				for _, v := range earlier.Items {
					if !list.Contains(v) {
						list.Append(v)
					}
				}
				st.MarkCorrected(enrich.KW151)
			}
			fixed.Set(name, list)
		}
		out.Set(key, fixed)
	}
	if remove := out.GetList("remove"); remove != nil {
		for i, v := range remove.Items {
			remove.Items[i] = fix(v)
		}
	}
	if update := out.GetDict("update"); update != nil {
		out.Set("update", fixKeys(update))
	}
	for name, flow := range dictOr(out.Get("flows"), "flows").All() {
		for _, step := range itemsOr(dictOr(flow, "flow "+name).Get("steps"), "steps of flow "+name) {
			step, ok := step.(*graph.Dict)
			if !ok {
				continue
			}
			resource, ok := step.GetStr("resource")
			if !ok {
				continue
			}
			if from, to, arrow := strings.Cut(resource, "->"); arrow {
				resource = r.drawnName(graph.PyStrip(from), true) + " -> " + r.drawnName(graph.PyStrip(to), true)
			} else {
				resource = r.drawnName(resource, true)
			}
			step.Set("resource", graph.Str(resource))
		}
	}
	return out, nil
}

// nodesOf returns the nodes and link targets of a graph, sorted.
func nodesOf(g *graph.Graph) []string {
	var nodes []string
	for node, links := range g.All() {
		nodes = append(append(nodes, node), links.Slice()...)
	}
	slices.Sort(nodes)
	return slices.Compact(nodes)
}

func hasNode(sorted []string, name string) bool {
	_, ok := slices.BinarySearch(sorted, name)
	return ok
}

type resolver struct {
	st     *enrich.State
	nodes  []string // sorted
	merged *graph.Dict
	// originals maps a variant type to the types it can stand for.
	originals map[string][]string
}

func newResolver(st *enrich.State, provider *rules.Provider) *resolver {
	r := &resolver{st: st, nodes: nodesOf(st.Graph), merged: st.ConsolidatedInto, originals: map[string][]string{}}
	if st.ProviderDetection.Len() > 0 && provider != nil {
		for _, v := range provider.Tables.NodeVariants {
			for _, c := range v.Choices {
				if !slices.Contains(r.originals[c.Type], v.Type) {
					r.originals[c.Type] = append(r.originals[c.Type], v.Type)
				}
			}
		}
	}
	return r
}

// drawnName is _drawn_name. With exact it names one node, otherwise a name that
// stands for all copies of a resource.
//
// Upstream quirk (KW-152): the first copy is the first in text order, so "~10" comes
// before "~2".
func (r *resolver) drawnName(name string, exact bool) string {
	for seen := map[string]bool{}; ; {
		if strings.Contains(name, "*") || hasNode(r.nodes, name) {
			return name
		}
		if seen[name] {
			// Python: RecursionError.
			raise("%s is consolidated into itself", name)
		}
		seen[name] = true
		base := beforeCopy(name)
		if node := r.first(func(node string) bool { return beforeCopy(node) == base }); node != "" {
			if exact {
				return node
			}
			return name
		}
		target := r.merged.Get(name)
		if !graph.Truthy(target) {
			target = r.merged.Get(base)
		}
		if graph.Truthy(target) && !graph.PyEqual(target, graph.Str(name)) {
			name = strOf(target, "the node that "+name+" is consolidated into")
			continue
		}
		if node := r.first(func(node string) bool {
			return slices.ContainsFunc(r.variantSources(node), func(source string) bool {
				return source == name || beforeCopy(source) == base
			})
		}); node != "" {
			if exact {
				return node
			}
			return beforeCopy(node)
		}
		return name
	}
}

// first returns the first node that is meant, or "": the first as text, or with
// the correction of KW-152 by the numbers in the names.
func (r *resolver) first(is func(string) bool) string {
	i := slices.IndexFunc(r.nodes, is)
	if i < 0 || !r.st.Corrects(enrich.KW152) {
		if i < 0 {
			return ""
		}
		return r.nodes[i]
	}
	var found []string
	for _, node := range r.nodes[i:] {
		if is(node) {
			found = append(found, node)
		}
	}
	slices.SortStableFunc(found, graph.CompareNames)
	if found[0] != r.nodes[i] {
		r.st.MarkCorrected(enrich.KW152)
	}
	return found[0]
}

// variantSources is _variant_sources: the names a node may have had before
// handle_variants.
func (r *resolver) variantSources(node string) []string {
	parts := strings.Split(node, ".")
	if len(parts) < 2 {
		return nil
	}
	rest, last := parts[:len(parts)-2], parts[len(parts)-1]
	var names []string
	for _, original := range r.originals[parts[len(parts)-2]] {
		names = append(names, strings.Join(slices.Concat(rest, []string{original, last}), "."))
	}
	return names
}
