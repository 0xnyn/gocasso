package azurehandlers

import (
	"slices"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
)

// handlePermissionLinks is azure_handle_permission_links: every grant of the
// permission table becomes links from the identities to what they may use, which
// are also listed in the identity's permission_edges and labelled in its
// edge_labels. The grant is removed, with or without such links; its metadata
// stays.
//
// Upstream quirk (KW-139): an identity gets an entry in the metadata even if the grant
// has no target, and a label is added again for each grant that repeats a link.
func handlePermissionLinks(st *enrich.State, env enrich.Env) {
	for _, link := range env.Rules.Tables.PermissionLinks {
		for _, grant := range st.Graph.Keys() {
			if typeOf(grant) != link.ResourceType {
				continue
			}
			label := textValue(st, grant, link.LabelAttribute)
			if label == "" && link.LabelReference != "" {
				if roles := referencedNodes(st, grant, link.LabelReference); len(roles) > 0 {
					label = textValue(st, roles[0], "name")
				}
			}
			if label == "" {
				label = link.Label
			}
			// A box cannot be the end of an arrow
			ends := func(attribute string) []string {
				return slices.DeleteFunc(referencedNodes(st, grant, attribute), func(n string) bool {
					return slices.Contains(env.Rules.Tables.GroupNodes, typeOf(n))
				})
			}
			sources, targets := ends(link.FromAttribute), ends(link.ToAttribute)
			for _, source := range sources {
				if !st.Meta.Has(source) {
					handlers.SetMeta(st, source, &graph.Dict{})
				}
				for _, target := range targets {
					handlers.Links(st, source).AppendNew(target)
					meta := dictOf(st.Meta.Get(source))
					if edges := listIn(meta, "permission_edges"); !edges.Contains(graph.Str(target)) {
						edges.Append(graph.Str(target))
					}
					if label != "" {
						text := &graph.Dict{}
						text.Set(target, graph.Str(label))
						labels := listIn(meta, "edge_labels")
						if labels.Contains(text) && st.Corrects(enrich.KW139) {
							st.MarkCorrected(enrich.KW139)
							continue
						}
						labels.Append(text)
					}
				}
			}
			st.DeleteNode(grant, true, false)
		}
	}
}

// listIn is meta.setdefault(key, []).
func listIn(meta *graph.Dict, key string) *graph.List {
	if !meta.Has(key) {
		meta.Set(key, graph.NewList())
	}
	list, ok := meta.Get(key).(*graph.List)
	if !ok {
		handlers.Raise("%s is not a list", key)
	}
	return list
}
