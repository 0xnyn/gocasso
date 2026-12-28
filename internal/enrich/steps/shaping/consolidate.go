package shaping

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
)

// nullMarker takes the place of a link that is dropped while the list it is in
// is being iterated.
const nullMarker = "null"

// ConsolidateNodes is consolidate_nodes, step 7: it merges each family of
// resources into one node, and drops null resources.
//
// Upstream quirk (KW-05): types match by prefix and the first entry wins, so
// aws_lb_target_group merges into the load balancer and aws_ecs_cluster into
// the service. The merged node has no module path: a family is one node for the
// whole diagram (KW-05).
//
// The reference collects the links of a merged node in a Python set, so their
// order there depends on the hash seed. Here it is the order they are met in.
func ConsolidateNodes(_ context.Context, st *enrich.State, env enrich.Env) error {
	if st.Corrects(enrich.KW05) {
		consolidateParts(st, env)
	}
	for _, resource := range st.Graph.Keys() {
		// Upstream quirk (KW-94): this matches anywhere in the address, module names
		// and keys included, and links to the node are left dangling.
		if strings.Contains(resource, "null_resource") {
			if !st.Corrects(enrich.KW94) {
				st.DeleteNode(resource, false, false)
				continue
			}
			isNull := graph.TypeOf(resource) == "null_resource"
			if !isNull || len(graph.ListOfParents(st.Graph, resource, true)) > 0 {
				st.MarkCorrected(enrich.KW94)
			}
			if isNull {
				st.DeleteNode(resource, true, false)
				continue
			}
		}
		data := consolidationMeta(st, resource)
		if data == nil && st.Corrects(enrich.KW96) {
			data = &graph.Dict{}
			links := st.Graph.Get(resource).Slice()
			if slices.ContainsFunc(append(links, resource), func(n string) bool {
				_, merges := handlers.ConsolidatedNode(env, n)
				return merges
			}) {
				st.MarkCorrected(enrich.KW96)
			}
		}
		if data == nil {
			// Upstream quirk (KW-96): a resource without metadata is not merged, nor are
			// its links redirected to merged nodes.
			continue
		}
		node := resource
		if merged, ok := handlers.ConsolidatedNode(env, resource); ok {
			if err := mergeInto(st, env, resource, merged, data); err != nil {
				return err
			}
			node = merged
		}
		redirectLinks(st, env, node)
	}
	return nil
}

// consolidationMeta returns the metadata of a resource, or nil if it has none.
//
// Upstream quirk (KW-95): that of the address without index comes first, so an instance
// gives its own attributes only if the resource block has none.
func consolidationMeta(st *enrich.State, resource string) graph.Value {
	// The reference first cuts the "~N" of a name that has no metadata;
	// without_own_index cuts it in any case.
	if v := st.Meta.Get(graph.WithoutOwnIndex(resource)); graph.Truthy(v) {
		return v
	}
	if v := st.Meta.Get(resource); graph.Truthy(v) {
		return v
	}
	return nil
}

// mergeInto adds a resource to the node its family is merged into.
func mergeInto(st *enrich.State, env enrich.Env, resource, merged string, data graph.Value) error {
	if !graph.Truthy(st.Meta.Get(merged)) {
		// Upstream quirk (KW-96): a node of that name without metadata loses its links.
		if !st.Corrects(enrich.KW96) || !st.Graph.Has(merged) {
			st.Graph.SetLinks(merged)
		} else if st.Graph.Get(merged).Len() > 0 {
			st.MarkCorrected(enrich.KW96)
		}
		if !st.Corrects(enrich.KW96) || !st.Meta.Has(merged) {
			st.Meta.Set(merged, &graph.Dict{})
		}
	}
	recordMerge(st, resource, merged)

	attributes, ok := data.(*graph.Dict)
	into := st.Meta.GetDict(merged)
	if !ok || into == nil {
		return fmt.Errorf("merge %s into %s: metadata is not a dict", resource, merged)
	}
	// Upstream quirk (KW-95): attributes of different resources end up in one dict, the
	// last resource winning, count and for_each included.
	into = into.DeepCopy()
	for key, v := range attributes.DeepCopy().All() {
		into.Set(key, v)
	}
	st.Meta.Set(merged, into)

	links := graph.NewNames()
	links.AppendNew(st.Graph.Get(merged).Slice()...)
	for _, link := range st.Graph.Get(resource).Slice() {
		if to, ok := handlers.ConsolidatedNode(env, link); ok && to == merged {
			continue // a link inside the family
		}
		links.AppendNew(link)
	}
	st.Graph.Set(merged, links)
	if resource != merged {
		st.DeleteNode(resource, false, false)
	}
	return nil
}

// recordMerge keeps the side tables. Upstream quirk (KW-97): resource_name_map only
// remembers the last resource merged into a node.
func recordMerge(st *enrich.State, resource, merged string) {
	if st.ResourceNameMap == nil {
		st.ResourceNameMap = &graph.Dict{}
	}
	if resource == merged {
		return
	}
	st.ResourceNameMap.Set(merged, graph.Str(resource))
	if st.ConsolidatedInto == nil {
		st.ConsolidatedInto = &graph.Dict{}
	}
	st.ConsolidatedInto.Set(resource, graph.Str(merged))
	base, _, _ := strings.Cut(resource, "~")
	st.ConsolidatedInto.SetDefault(base, graph.Str(merged))
}

// redirectLinks points the links of a node at merged nodes, each once, and not
// at itself.
//
// The list changes while it is iterated, as in the reference: a dropped link is
// replaced by a marker, by inserting that and removing the first link of the
// same name. If that is an earlier one, everything between moves up by one.
func redirectLinks(st *enrich.State, env enrich.Env, node string) {
	links := st.Graph.Get(node)
	for i, link := range links.All() {
		merged, ok := handlers.ConsolidatedNode(env, link)
		if !ok || merged == link {
			continue
		}
		// Upstream quirk (KW-96): a substring test, so a node whose name is part of the
		// merged node's name loses the link too.
		inName := strings.Contains(merged, node)
		if inName && merged != node && st.Corrects(enrich.KW96) {
			inName = false
			st.MarkCorrected(enrich.KW96)
		}
		if !links.Contains(merged) && !inName {
			links.SetAt(i, merged)
			continue
		}
		links.Insert(i, nullMarker)
		links.Remove(link)
	}
	if links.Contains(nullMarker) {
		st.Graph.SetLinks(node, graph.RemoveAllItems(links.Slice(), nullMarker)...)
	}
}
