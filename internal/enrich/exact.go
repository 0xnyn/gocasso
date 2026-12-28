package enrich

import (
	"slices"

	"github.com/0xnyn/gocasso/internal/graph"
)

// The searches below are those of the reference, unless the correction given or
// named applies; then they go by parsed addresses. They record it when that
// finds something else.

// Parents returns the nodes that link to target: [graph.ListOfParents], or with
// the correction [graph.Parents].
func (s *State) Parents(target string, id Correction) []string {
	return s.choose(id, graph.ListOfParents(s.Graph, target, false),
		func() []string { return graph.Parents(s.Graph, target) })
}

// Unrelated reports whether the correction applies and the source has no
// reference between two nodes, as far as add_relations found, and records it. It
// cannot tell for a node that stands for several resources.
func (s *State) Unrelated(a, b string, id Correction) bool {
	if !s.Corrects(id) || !s.GraphWithRelations.Has(a) || !s.GraphWithRelations.Has(b) {
		return false
	}
	refers := func(from, to string) bool {
		return slices.ContainsFunc(s.GraphWithRelations.Get(from).Slice(),
			func(link string) bool { return graph.SameResource(to, link) })
	}
	if refers(a, b) || refers(b, a) {
		return false
	}
	s.MarkCorrected(id)
	return true
}

// NodesLike returns the nodes that a pattern of the rules or of a handler is
// about: all with the text anywhere in their name, or with the correction of
// KW-26 those of the types that the pattern stands for.
func (s *State) NodesLike(pattern string) []string {
	return s.choose(KW26, graph.KeysContaining(&s.Graph.Map, pattern), func() []string {
		return slices.DeleteFunc(s.Graph.Keys(), func(n string) bool { return !graph.IsLike(n, pattern) })
	})
}

// Like is [State.NodesLike] for a list of names.
func (s *State) Like(names []string, pattern string) []string {
	return s.choose(KW26, graph.FindAllResourcesContaining(names, pattern), func() []string {
		return slices.DeleteFunc(slices.Clone(names), func(n string) bool { return !graph.IsLike(n, pattern) })
	})
}

// SortNodes sorts names in place, as text or with the correction of KW-20 with
// numbers by their value, so that copy 10 comes after copy 2.
func (s *State) SortNodes(names []string) {
	slices.Sort(names)
	if !s.Corrects(KW20) || slices.IsSortedFunc(names, graph.CompareNames) {
		return
	}
	s.MarkCorrected(KW20)
	slices.SortStableFunc(names, graph.CompareNames)
}

func (s *State) choose(id Correction, faithful []string, exact func() []string) []string {
	if !s.Corrects(id) {
		return faithful
	}
	corrected := exact()
	if !slices.Equal(faithful, corrected) {
		s.MarkCorrected(id)
	}
	return corrected
}

// Leaving returns the nodes that the plan deletes, with the correction of KW-205;
// without it there are none. A resource that is replaced stays.
func (s *State) Leaving() map[string]bool {
	if !s.Corrects(KW205) || s.PlannedResources == nil || s.Graph == nil {
		return nil
	}
	deleted := map[string]bool{}
	for _, item := range s.PlannedResources.Items {
		change, _ := item.(*graph.Dict)
		actions := change.GetDict("change").GetList("actions")
		if actions == nil || len(actions.Items) != 1 || actions.Items[0] != graph.Value(graph.Str("delete")) {
			continue
		}
		if address, _ := change.GetStr("address"); address != "" {
			if a, err := graph.ParseAddress(address); err == nil {
				deleted[instance(a)] = true
			}
		}
	}
	if len(deleted) == 0 {
		return nil
	}
	leaving := map[string]bool{}
	for node := range s.Graph.All() {
		if a, err := graph.ParseAddress(node); err == nil && deleted[instance(a)] {
			leaving[node] = true
		}
	}
	return leaving
}

// instance is an address without what only nodes have: the copy number, and a
// for_each key that is written twice.
func instance(a graph.Address) string {
	return graph.Address{Module: a.Module, Mode: a.Mode, Type: a.Type, Name: a.Name, Key: a.Key}.String()
}

// WithoutLeaving returns the nodes that the plan does not delete, unless it
// deletes all of them. Nothing new is put into the rest.
func (s *State) WithoutLeaving(nodes []string) []string {
	leaving := s.Leaving()
	if len(leaving) == 0 {
		return nodes
	}
	staying := slices.DeleteFunc(slices.Clone(nodes), func(n string) bool { return leaving[n] })
	if len(staying) == 0 || len(staying) == len(nodes) {
		return nodes
	}
	s.MarkCorrected(KW205)
	return staying
}
