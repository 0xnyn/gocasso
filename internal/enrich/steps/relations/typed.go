package relations

import (
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// linkReferences is the second half of the correction of KW-197: it links a node
// to what its references lead to, as step 1 found them, in place of searching
// its attributes for names. What a keyword implies (KW-06) is still searched
// for.
func (s *scanner) linkReferences(node string) error {
	for _, ref := range s.References()[node] {
		if ref.Data {
			continue // linked in step 4
		}
		var pairs []string
		for _, target := range s.referred(node, ref) {
			if target == node {
				continue
			}
			var err error
			reverse := shouldReverseArrow(ref.Type+"."+ref.Name, node, s.tables.ReverseArrowList)
			if s.Corrects(enrich.KW84) {
				// The types decide, not a module or a resource named like one.
				if exact := reversedType(ref.Type, graph.TypeOf(node), s.tables.ReverseArrowList); exact != reverse {
					reverse = exact
					s.MarkCorrected(enrich.KW84)
				}
			}
			if pairs, err = s.addPair(pairs, target, node, reverse); err != nil {
				return err
			}
		}
		if len(pairs) > 0 {
			s.MarkCorrected(enrich.KW197)
		}
		if err := s.addPairs(pairs); err != nil {
			return err
		}
	}
	return nil
}

// linkDataReferences links data sources to what refers to them. The graph of
// Terraform leaves out a link if there is another way: from a DNS record to its
// zone, if the record points at something that needs the zone as well.
func linkDataReferences(st *enrich.State, env enrich.Env, sources []string) {
	s := &scanner{State: st, env: env, nodes: sources}
	scopes := scopeTypes()
	for _, node := range st.Graph.Keys() {
		for _, ref := range st.References()[node] {
			if !ref.Data || slices.Contains(scopes, ref.Type) {
				continue
			}
			for _, source := range s.referred(node, ref) {
				if links := st.Graph.Get(source); source != node && links != nil && !links.Contains(node) {
					links.Append(node)
					st.MarkCorrected(enrich.KW197)
				}
			}
		}
	}
}

// refersTo reports whether a reference is to a node, or to another instance of
// its resource.
func refersTo(ref enrich.TypedReference, node string) bool {
	a, err := graph.ParseAddress(node)
	return err == nil && a.Type == ref.Type && a.Name == ref.Name && ref.InModule(a)
}

// reversedType is shouldReverseArrow for types.
func reversedType(target, source string, reverse []string) bool {
	first := func(kind string) int {
		return slices.IndexFunc(reverse, func(s string) bool { return strings.HasPrefix(kind+".", s) })
	}
	inTarget, inSource := first(target), first(source)
	return inTarget >= 0 && (inSource < 0 || inSource >= inTarget)
}

// referred returns the nodes that a reference of a node is to.
func (s *scanner) referred(node string, ref enrich.TypedReference) []string {
	var nodes []string
	var keys []graph.InstanceKey
	for _, n := range s.nodes {
		a, err := graph.ParseAddress(n)
		if err != nil || a.Type != ref.Type || a.Name != ref.Name || !ref.InModule(a) || slices.Contains(nodes, n) {
			continue
		}
		nodes, keys = append(nodes, n), append(keys, a.Key)
	}
	withKey := func(key graph.InstanceKey) []string {
		var found []string
		for i, n := range nodes {
			if keys[i].String() == key.String() {
				found = append(found, n)
			}
		}
		return found
	}
	if len(nodes) < 2 && ref.Select != enrich.SelectKey {
		return nodes
	}
	switch ref.Select {
	case enrich.SelectAll:
		return nodes
	case enrich.SelectKey:
		found := withKey(ref.Key)
		if len(found) == 0 && !slices.ContainsFunc(keys, func(k graph.InstanceKey) bool { return k.Kind != graph.NoKey }) {
			return nodes // it has no count any more
		}
		return found
	case enrich.SelectPaired:
		if found := withKey(ref.Key); len(found) > 0 {
			return found
		}
		if ref.Key.Kind == graph.IntKey { // as element() does
			if found := withKey(graph.InstanceKey{Kind: graph.IntKey, Int: ref.Key.Int % len(nodes)}); len(found) > 0 {
				return found
			}
		}
	case enrich.SelectUnknown:
	}
	// It cannot be told from the code. The rules of the reference look at the
	// values that the plan has, and leave the link out if that does not help.
	found := s.disambiguateInstances(nodes, node, []graph.Value{graph.Str("")})
	return slices.DeleteFunc(slices.Clone(found), func(n string) bool { return !numberedNodesMatch(n, node) })
}
