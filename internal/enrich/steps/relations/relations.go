package relations

import (
	"context"
	"fmt"
	"iter"
	"regexp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

const stepName = "add_relations"

// AddRelations is add_relations: it searches the attributes of every node for
// references to other nodes and links the two, then does the same for the
// arguments of module calls. A copy of the result stays in
// st.GraphWithRelations.
func AddRelations(ctx context.Context, st *enrich.State, env enrich.Env) error {
	if err := checkState(st); err != nil {
		return err
	}
	st.Graph = st.Graph.Clone()
	s := scanner{
		State:  st,
		env:    env,
		tables: &env.Rules.Tables,
		nodes:  st.NodeList.Slice(),
		hidden: st.HiddenTypes(),
	}
	if err := s.scanNodes(ctx); err != nil {
		return err
	}
	if s.References() == nil { // those go through the arguments of module calls
		if err := s.scanModules(ctx); err != nil {
			return err
		}
	}
	leaveOtherVPCs(st)
	// The base graph has no instances, so a subnet that the plan deletes is linked
	// to what its siblings hold (KW-205).
	leaving := st.Leaving()
	for node := range leaving {
		if !graph.IsSubnet(node) {
			continue
		}
		links := st.Graph.Get(node)
		staying := slices.DeleteFunc(links.Slice(), func(l string) bool { return !leaving[l] })
		if len(staying) < links.Len() {
			links.Replace(staying)
			st.MarkCorrected(enrich.KW205)
		}
	}
	st.GraphWithRelations = st.Graph.Clone()
	return nil
}

// scanner holds what the functions of the step share.
type scanner struct {
	*enrich.State
	env    enrich.Env
	tables *model.Tables
	nodes  []string // node_list, which the step does not change
	hidden []string
}

// scanNodes is _scan_node_relationships.
//
// Upstream quirk (KW-01, KW-02): the base graph points from dependency to dependent
// and these links the other way, without a check for the opposite one, so many
// pairs end up linked both ways.
func (s *scanner) scanNodes(ctx context.Context) error {
	for _, node := range s.nodes {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := node // the node's key in the metadata
		if !s.Meta.Has(node) {
			name = graph.WithoutOwnIndex(node)
		}
		if skipNode(node, name) {
			continue
		}
		meta, ok := s.scannedMeta(node, name)
		if err := s.linkReferences(node); err != nil {
			return err
		}
		if !ok {
			continue
		}
		for path := range leafPaths(meta) {
			pairs, err := s.checkRelationship(node, path)
			if err != nil {
				return err
			}
			if err := s.addPairs(pairs); err != nil {
				return err
			}
		}
	}
	return nil
}

// skipNode is _should_skip_node. Upstream quirk (KW-84): these are prefixes, so
// aws_security_group_rule is skipped too.
func skipNode(node, name string) bool {
	node = graph.NoModuleName(node)
	return strings.HasPrefix(graph.NoModuleName(name), "random") ||
		strings.HasPrefix(node, "aws_security_group") ||
		strings.HasPrefix(node, "null")
}

// scannedMeta is _get_metadata_generator without the generator: the metadata to
// search. A node without any gets a copy of the plan's.
func (s *scanner) scannedMeta(node, name string) (graph.Value, bool) {
	if meta, ok := s.Meta.Lookup(name); ok {
		return meta, true
	}
	meta, ok := s.OriginalMeta.Lookup(node)
	if ok {
		s.Meta.Set(node, graph.DeepCopy(meta))
	}
	return meta, ok
}

// leafPaths is dict_generator: for every value in nested dicts and lists, the
// keys that lead to it and the value itself.
//
// Upstream quirk (KW-83): a list directly inside a list is not entered but is one
// value, and empty dicts and lists have none.
func leafPaths(v graph.Value) iter.Seq[[]graph.Value] {
	return func(yield func([]graph.Value) bool) { walkLeaves(v, nil, yield) }
}

func walkLeaves(v graph.Value, path []graph.Value, yield func([]graph.Value) bool) bool {
	d, ok := v.(*graph.Dict)
	if !ok {
		return yield(extend(path, v))
	}
	for key, value := range d.All() {
		at := extend(path, graph.Str(key))
		l, ok := value.(*graph.List)
		if !ok {
			if !walkLeaves(value, at, yield) {
				return false
			}
			continue
		}
		for _, item := range l.Items {
			if !walkLeaves(item, at, yield) {
				return false
			}
		}
	}
	return true
}

// extend is path + [v]: the result never shares memory with path.
func extend(path []graph.Value, v graph.Value) []graph.Value {
	return append(slices.Clip(path), v)
}

// checkRelationship is check_relationship: the links that one attribute of a
// node calls for, as a flat list origin, target, origin, target...
//
// Upstream quirks (KW-17, KW-82): the attribute's names are searched like its value, so a tag
// named after a resource links to it. The hidden types are compared with whole
// addresses, so they never exclude anything (KW-17).
func (s *scanner) checkRelationship(node string, path []graph.Value) ([]string, error) {
	var pairs []string
	for _, p := range path {
		param := graph.PyStr(p)
		var matching []string
		if s.References() == nil {
			matching = s.matchingResources(param, node)
			matching = s.disambiguateInstances(matching, node, path)
		}
		var implied []string
		for _, n := range s.nearby(node, s.impliedConnections(param)) {
			// Upstream quirk (KW-85): a keyword can link a node to itself.
			if !slices.Contains(matching, n) && (n != node || s.References() == nil) {
				implied = append(implied, n)
			}
		}
		for _, match := range append(matching, implied...) {
			if slices.Contains(s.hidden, match) || slices.Contains(s.hidden, node) {
				continue
			}
			if !numberedNodesMatch(match, node) {
				if !s.Corrects(enrich.KW18) || !namedWithIndex(param, match) {
					continue
				}
				s.MarkCorrected(enrich.KW18)
			}
			var err error
			reverse := shouldReverseArrow(param, node, s.tables.ReverseArrowList)
			if pairs, err = s.addPair(pairs, match, node, reverse); err != nil {
				return nil, err
			}
		}
	}
	return pairs, nil
}

// impliedConnections is _find_implied_connections: all nodes of the type that a
// keyword in the text stands for.
//
// Upstream quirks (KW-06): they are linked wherever they are in the configuration
// (KW-06), and of several keywords in one text only one counts. The reference
// takes the first of a set, so which one depends on the hash seed; here it is
// the first in the table.
func (s *scanner) impliedConnections(param string) []string {
	i := slices.IndexFunc(s.tables.ImpliedConnections, func(c model.Pair) bool {
		return strings.Contains(param, c.Key)
	})
	if i < 0 {
		return nil
	}
	kind := s.tables.ImpliedConnections[i].Value
	var matching []string
	for _, n := range s.nodes {
		if strings.HasPrefix(graph.NoModuleName(n), kind) {
			matching = append(matching, n)
		}
	}
	return matching
}

// nearby is the correction of KW-06: of the nodes that a keyword stands for only
// those in the module of the node with the keyword count, or in a network with
// it.
func (s *scanner) nearby(node string, implied []string) []string {
	if !s.Corrects(enrich.KW06) || len(implied) == 0 {
		return implied
	}
	networks := s.boxesAround(node)
	near := slices.DeleteFunc(slices.Clone(implied), func(n string) bool {
		return graph.ModuleAddress(n) != graph.ModuleAddress(node) &&
			!slices.ContainsFunc(s.boxesAround(n), func(b string) bool { return slices.Contains(networks, b) })
	})
	if len(near) < len(implied) {
		s.MarkCorrected(enrich.KW06)
	}
	return near
}

// boxesAround returns the boxes that hold a node in the base graph, at any
// distance.
func (s *scanner) boxesAround(node string) []string {
	found := []string{node}
	for i := 0; i < len(found); i++ {
		for box, links := range s.OriginalGraph.All() {
			if s.isGroup(box) && links.Contains(found[i]) && !slices.Contains(found, box) {
				found = append(found, box)
			}
		}
	}
	return found[1:]
}

// Python's \w, \d and \s, see package graph.
const (
	pyWord  = `\p{L}\p{N}_`
	pySpace = `[\t-\r\x{1c}-\x{20}\x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}]`
)

var (
	countIndex        = regexp.MustCompile(`\[\p{Nd}+\]`)
	leadingCountIndex = regexp.MustCompile(`\A\[\p{Nd}+\]`)
)

// findMatchingResources is _find_matching_resources: the nodes that a text
// refers to. source is the node the text belongs to.
//
// Upstream quirks (KW-10, KW-11, KW-81), all from comparing text instead of addresses:
//   - A reference matches every node whose name contains it: aws_instance.web
//     finds aws_instance.web_admin (KW-10), and names are cut at a hyphen
//     (KW-11).
//   - One count index anywhere in the text switches to the opposite test, for
//     nodes whose name occurs in the text. References without index, or into
//     modules, are then only found if that finds nothing.
//   - [count.index] is dropped, so such a reference matches all instances.
func findMatchingResources(param string, nodes []string, source string) []string {
	param = strings.ReplaceAll(param, "[count.index]", "")
	if countIndex.MatchString(param) && !strings.Contains(param, "[*]") {
		return findIndexedResources(param, nodes, source)
	}
	var matching []string
	scope := graph.ModuleAddress(source)
	for _, ref := range graph.ExtractTerraformResource(param) {
		// The original also tries cleanup_curlies(ref), but a reference has no
		// braces.
		var candidates, scoped []string
		for _, n := range nodes {
			if strings.Contains(n, ref) && !slices.Contains(matching, n) && !slices.Contains(candidates, n) {
				candidates = append(candidates, n)
			}
		}
		// Inside a module a plain reference means the same module instance, if
		// that has such a resource.
		if source != "" && !strings.HasPrefix(ref, "module.") {
			for _, n := range candidates {
				if graph.ModuleAddress(n) == scope {
					scoped = append(scoped, n)
				}
			}
		}
		if len(scoped) > 0 {
			candidates = scoped
		}
		matching = append(matching, candidates...)
	}
	return matching
}

// findIndexedResources is the branch of _find_matching_resources for texts with
// a count index.
func findIndexedResources(param string, nodes []string, source string) []string {
	var matching []string
	for _, n := range nodes {
		if strings.Contains(param, beforeCopy(n)) && !slices.Contains(matching, n) {
			matching = append(matching, n)
		}
	}
	if len(matching) > 0 {
		return matching
	}
	prefix := ""
	if base := beforeCopy(source); strings.Contains(base, "module.") {
		if parts := strings.Split(base, "."); len(parts) > 2 {
			prefix = strings.Join(parts[:len(parts)-2], ".") + "."
		}
	}
	for _, ref := range graph.ExtractTerraformResource(param) {
		_, rest, _ := strings.Cut(param, ref)
		ref += leadingCountIndex.FindString(rest)
		var found []string // a node listed twice is found twice
		for _, n := range nodes {
			if strings.Contains(n, ref) && !slices.Contains(matching, n) && strings.HasPrefix(n, prefix) {
				found = append(found, n)
			}
		}
		matching = append(matching, found...)
	}
	return matching
}

// beforeCopy is the idiom name.split("~")[0].
func beforeCopy(name string) string {
	name, _, _ = strings.Cut(name, "~")
	return name
}

// shouldReverseArrow is _should_reverse_arrow: whether the text names something
// that arrows come from, unless the node itself matches an earlier entry of the
// list. Upstream quirk (KW-84): entries match anywhere in text and name.
func shouldReverseArrow(param, node string, reverse []string) bool {
	first := func(text string) int {
		return slices.IndexFunc(reverse, func(s string) bool { return strings.Contains(text, s) })
	}
	inParam, inNode := first(param), first(node)
	return inParam >= 0 && (inNode < 0 || inNode >= inParam)
}

// numberedNodesMatch is _numbered_nodes_match: false for two copies with
// different numbers. Upstream quirk (KW-18): that drops explicit references
// between them, such as from x[0]~1 to y[1]~2.
func numberedNodesMatch(a, b string) bool {
	partsA, partsB := strings.Split(a, "~"), strings.Split(b, "~")
	return len(partsA) < 2 || len(partsB) < 2 || partsA[1] == partsB[1]
}

// addPair is _add_connection_pair. Upstream quirk (KW-85): only a reversed link is left
// out when the opposite one exists, and a match is also left out if it already
// is the origin of another pair. The latter decides whether a node that refers
// to itself and to others gets a link to itself: only if it is matched first,
// which in the reference depends on the hash seed.
func (s *scanner) addPair(pairs []string, match, node string, reverse bool) ([]string, error) {
	if reverse {
		links, err := s.links(match)
		if err != nil || links.Contains(node) {
			return pairs, err
		}
		if links, err = s.links(node); err != nil || links.Contains(match) {
			return pairs, err
		}
		return append(pairs, match, node), nil
	}
	links, err := s.links(node)
	if err != nil || links.Contains(match) || slices.Contains(pairs, match) {
		return pairs, err
	}
	return append(pairs, node, match), nil
}

// links returns the links of a node that must exist; Python raises KeyError.
func (s *scanner) links(node string) (*graph.Names, error) {
	links, ok := s.Graph.Lookup(node)
	if !ok {
		return nil, fmt.Errorf("node %q is in the node list but not in the graph", node)
	}
	return links, nil
}

// addPairs is _process_connection_pairs.
func (s *scanner) addPairs(pairs []string) error {
	for pair := range slices.Chunk(pairs, 2) {
		if _, err := s.links(pair[0]); err != nil {
			return err
		}
		s.addConnection(pair[0], pair[1])
	}
	return nil
}

// addConnection is add_connection. A link to a numbered copy replaces one to
// the resource without number.
func (s *scanner) addConnection(origin, target string) {
	links := s.Graph.Get(origin)
	if links.Contains(target) || strings.HasPrefix(graph.NoModuleName(origin), "aws_security_group") {
		return
	}
	links.Append(target)
	if strings.Contains(origin, "~") && strings.Contains(target, "~") {
		links.Remove(beforeCopy(target))
	}
}
