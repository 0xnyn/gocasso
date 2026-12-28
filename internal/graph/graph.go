package graph

import (
	"fmt"
	"iter"
	"slices"
	"strings"
)

// Names is an ordered list of node names; duplicates are allowed. Like a Python
// list it is a reference: two graphs, or two nodes, may share one.
//
// Reading a nil *Names is allowed and finds nothing.
type Names struct{ items []string }

// NewNames returns a list of the given names.
func NewNames(names ...string) *Names { return &Names{items: slices.Clone(names)} }

// Len returns the number of names.
func (n *Names) Len() int {
	if n == nil {
		return 0
	}
	return len(n.items)
}

// At returns the name at position i.
func (n *Names) At(i int) string { return n.items[i] }

// SetAt replaces the name at position i.
func (n *Names) SetAt(i int, name string) { n.items[i] = name }

// Index returns the position of the first occurrence of name, or -1.
func (n *Names) Index(name string) int {
	if n == nil {
		return -1
	}
	return slices.Index(n.items, name)
}

// Contains reports whether name is in the list.
func (n *Names) Contains(name string) bool { return n.Index(name) >= 0 }

// Append adds names at the end, duplicates included.
func (n *Names) Append(names ...string) { n.items = append(n.items, names...) }

// AppendNew adds each name that is not in the list yet.
func (n *Names) AppendNew(names ...string) {
	if len(names) > indexedSet {
		there := make(map[string]bool, len(n.items)+len(names))
		for _, name := range n.items {
			there[name] = true
		}
		for _, name := range names {
			if !there[name] {
				there[name] = true
				n.Append(name)
			}
		}
		return
	}
	for _, name := range names {
		if !n.Contains(name) {
			n.Append(name)
		}
	}
}

// Insert puts name at position i, like list.insert.
func (n *Names) Insert(i int, name string) { n.items = slices.Insert(n.items, i, name) }

// Remove takes out the first occurrence of name, like list.remove, and reports
// whether there was one.
func (n *Names) Remove(name string) bool {
	i := n.Index(name)
	if i < 0 {
		return false
	}
	n.items = slices.Delete(n.items, i, i+1)
	return true
}

// Replace makes names the whole content, like lst[:] = names.
func (n *Names) Replace(names []string) { n.items = slices.Clone(names) }

// Sort sorts in place by code point, like list.sort.
func (n *Names) Sort() { slices.Sort(n.items) }

// Slice returns the names as a new slice.
func (n *Names) Slice() []string {
	if n == nil {
		return nil
	}
	return slices.Clone(n.items)
}

// Clone returns a copy that shares nothing.
func (n *Names) Clone() *Names { return NewNames(n.Slice()...) }

// All iterates over positions and names of the live list. Changing the list
// meanwhile has the effect it has on a Python for loop: the position advances
// by one each time, so removing the current name skips the next, and appended
// names are visited. Iterate over Slice to work on a copy, like list(x).
func (n *Names) All() iter.Seq2[int, string] {
	return func(yield func(int, string) bool) {
		for i := 0; i < n.Len(); i++ {
			if !yield(i, n.items[i]) {
				return
			}
		}
	}
}

// Graph is the reference's graphdict: every node, in insertion order, with the
// ordered list of nodes it points at or contains. Which of the two depends on
// the type of the node. A target need not be a node itself.
//
// The zero value is an empty graph.
type Graph struct{ Map[*Names] }

// NewGraph returns an empty graph.
func NewGraph() *Graph { return &Graph{} }

func (g *Graph) nodes() *Map[*Names] {
	if g == nil {
		return nil
	}
	return &g.Map
}

// Get returns the links of node, or nil, which reads as an empty list.
func (g *Graph) Get(node string) *Names { return g.nodes().Get(node) }

// Lookup returns the links of node and whether it is in the graph.
func (g *Graph) Lookup(node string) (*Names, bool) { return g.nodes().Lookup(node) }

// Has reports whether node is a key of the graph.
func (g *Graph) Has(node string) bool { return g.nodes().Has(node) }

// Len returns the number of nodes.
func (g *Graph) Len() int { return g.nodes().Len() }

// Keys returns the nodes in order, as a new slice.
func (g *Graph) Keys() []string { return g.nodes().Keys() }

// All iterates over nodes and links in insertion order; see [Map.All].
func (g *Graph) All() iter.Seq2[string, *Names] { return g.nodes().All() }

// SetLinks stores a new list of links for node.
func (g *Graph) SetLinks(node string, links ...string) { g.Set(node, NewNames(links...)) }

// EdgeCount returns the number of links, duplicates included.
func (g *Graph) EdgeCount() int {
	n := 0
	for _, links := range g.All() {
		n += links.Len()
	}
	return n
}

// Clone copies the graph and every list, like copy.deepcopy. The copy of nil is
// nil.
func (g *Graph) Clone() *Graph {
	if g == nil {
		return nil
	}
	c := NewGraph()
	for node, links := range g.All() {
		c.Set(node, links.Clone())
	}
	return c
}

// CloneShallow copies the graph but shares the lists, like dict(graphdict).
func (g *Graph) CloneShallow() *Graph {
	c := NewGraph()
	for node, links := range g.All() {
		c.Set(node, links)
	}
	return c
}

// ToValue returns the graph as a dict of lists, sharing nothing.
func (g *Graph) ToValue() *Dict {
	d := &Dict{}
	for node, links := range g.All() {
		d.Set(node, NewStrList(links.items...))
	}
	return d
}

// FromValue reads a graph from a dict of lists of strings.
func FromValue(v Value) (*Graph, error) {
	d, ok := v.(*Dict)
	if !ok {
		return nil, fmt.Errorf("graph must be an object of nodes, not %s", kindOf(v))
	}
	g := NewGraph()
	for node, targets := range d.All() {
		names, err := NamesFromValue(targets)
		if err != nil {
			return nil, fmt.Errorf("node %q: %w", node, err)
		}
		g.Set(node, names)
	}
	return g, nil
}

// NamesFromValue reads a list of strings.
func NamesFromValue(v Value) (*Names, error) {
	l, ok := v.(*List)
	if !ok {
		return nil, fmt.Errorf("value must be a list of node addresses, not %s", kindOf(v))
	}
	n := &Names{items: make([]string, len(l.Items))}
	for i, item := range l.Items {
		s, ok := item.(Str)
		if !ok {
			return nil, fmt.Errorf("target %s is not a string", PyRepr(item))
		}
		n.items[i] = string(s)
	}
	return n, nil
}

func kindOf(v Value) string {
	switch v.(type) {
	case nil:
		return "null"
	case Bool:
		return "a boolean"
	case Int, *BigInt, Float:
		return "a number"
	case Str:
		return "a string"
	case *List, *Set:
		return "a list"
	default:
		return "an object"
	}
}

// SortGraph is sort_graphdict: it sorts every list in place, so a graph that
// shares them is sorted too, and returns a new graph with the nodes in order.
func SortGraph(g *Graph) *Graph {
	keys := g.Keys()
	slices.Sort(keys)
	sorted := NewGraph()
	for _, node := range keys {
		links := g.Get(node)
		links.Sort()
		sorted.Set(node, links)
	}
	return sorted
}

// ListOfParents is list_of_parents over a graph: the nodes that point at
// target.
//
// Quirks, kept: with exact false, a node counts as soon as one of its links
// *starts with* target, module paths ignored on both sides, so "aws_x.web" also
// finds the parents of "aws_x.web_admin" and of any module's "aws_x.web". A
// target holding ".*" has every "*" removed, but only from the first node on
// that does not list it literally.
//
// An empty target matches only an empty link; Python raises TypeError as soon
// as it meets a link that is not.
func ListOfParents(g *Graph, target string, exact bool) []string {
	var parents []string
	for node, links := range g.All() {
		found := links.Contains(target)
		if found {
			parents = append(parents, node)
		} else if strings.Contains(target, ".*") {
			target = strings.ReplaceAll(target, "*", "")
		}
		if !found && linksMatch(links.items, target, exact) {
			parents = append(parents, node)
		}
	}
	return parents
}

func linksMatch(links []string, target string, exact bool) bool {
	if target == "" {
		return false
	}
	want := NoModuleName(target)
	return slices.ContainsFunc(links, func(link string) bool {
		if link == "" {
			return false
		}
		// Without its modules a name is the end of itself, so most links are ruled
		// out by a plain search, which is much faster.
		if exact {
			return strings.HasSuffix(link, want) && NoModuleName(link) == want
		}
		return strings.Contains(link, want) && strings.HasPrefix(NoModuleName(link), want)
	})
}

// ListOfParentsIn is list_of_parents over a dict of any values, such as
// metadata. Lists behave as in [ListOfParents]. Further quirks, kept: a string
// matches when target occurs anywhere in it; a dict matches when target occurs
// in one of its keys or in str() of one of its values, and its key is then
// returned once *per* such entry.
//
// Items of a list that are not strings are ignored; Python raises.
func ListOfParentsIn(d *Dict, target string, exact bool) []string {
	var parents []string
	for key, value := range d.All() {
		switch value := value.(type) {
		case Str:
			if strings.Contains(string(value), target) {
				parents = append(parents, key)
			}
		case *Dict:
			for sub, v := range value.All() {
				if strings.Contains(PyStr(v), target) || strings.Contains(sub, target) {
					parents = append(parents, key)
				}
			}
		case *List:
			found := value.Contains(Str(target))
			if found {
				parents = append(parents, key)
			} else if strings.Contains(target, ".*") {
				target = strings.ReplaceAll(target, "*", "")
			}
			var links []string
			for _, item := range value.Items {
				if s, ok := item.(Str); ok {
					links = append(links, string(s))
				}
			}
			if !found && linksMatch(links, target, exact) {
				parents = append(parents, key)
			}
		}
	}
	return parents
}

// ListOfParentNodes is list_of_parent_nodes: the parents of all the given nodes
// (see [ListOfParents], not exact) that are not numbered copies. A parent of
// several nodes is repeated.
func ListOfParentNodes(g *Graph, nodes []string) []string {
	var parents []string
	for _, node := range nodes {
		for _, p := range ListOfParents(g, node, false) {
			if !strings.Contains(p, "~") {
				parents = append(parents, p)
			}
		}
	}
	return parents
}

// KeysContaining is list_of_dictkeys_containing: the keys with keyword anywhere
// in them. Quirk, kept: that includes module names and longer types, so
// "aws_lb" finds "aws_lb_listener.x".
func KeysContaining[V any](m *Map[V], keyword string) []string {
	var keys []string
	for k := range m.All() {
		if strings.Contains(k, keyword) {
			keys = append(keys, k)
		}
	}
	return keys
}

// CommonElement is a target that two nodes both point at.
type CommonElement struct{ Key1, Key2, Element string }

// FindCommonElements is find_common_elements: every target shared by two nodes
// whose names both contain keyword. Quirk, kept: each pair is reported in both
// directions, and a target listed twice under Key1 twice.
func FindCommonElements(g *Graph, keyword string) []CommonElement {
	var common []CommonElement
	for key1, list1 := range g.All() {
		if !strings.Contains(key1, keyword) {
			continue
		}
		for key2, list2 := range g.All() {
			if key1 == key2 || !strings.Contains(key2, keyword) {
				continue
			}
			for _, element := range list1.All() {
				if list2.Contains(element) {
					common = append(common, CommonElement{key1, key2, element})
				}
			}
		}
	}
	return common
}

// FindSharedSecurityGroups is find_shared_security_groups: the nodes that point
// at a security group some other link points at too, group by group. Quirk,
// kept: anything with "aws_security_group" in its name counts as one, rules
// included.
func FindSharedSecurityGroups(g *Graph) []string {
	users := Graph{}
	for node, links := range g.All() {
		for _, link := range links.All() {
			if strings.Contains(link, "aws_security_group") {
				users.SetDefault(link, NewNames()).Append(node)
			}
		}
	}
	var shared []string
	for _, nodes := range users.All() {
		if nodes.Len() > 1 {
			shared = append(shared, nodes.items...)
		}
	}
	return shared
}

// FindResourceReferences is find_resource_references: the part of the graph
// whose lists have target anywhere in one of their names. The lists are shared
// with g.
func FindResourceReferences(g *Graph, target string) *Graph {
	found := NewGraph()
	for node, links := range g.All() {
		if slices.ContainsFunc(links.Slice(), func(l string) bool { return strings.Contains(l, target) }) {
			found.Set(node, links)
		}
	}
	return found
}

// MutualPairs is mutual_pairs: the pairs of nodes that list each other, as a
// set of two-item sets, in the order met.
func MutualPairs(g *Graph) *Set {
	pairs := NewSet()
	arrows := make(map[[2]string]bool, g.EdgeCount())
	for a, links := range g.All() {
		for _, b := range links.All() {
			arrows[[2]string{a, b}] = true
		}
	}
	for a, links := range g.All() {
		for _, b := range links.All() {
			if a != b && arrows[[2]string{b, a}] {
				pairs.Add(NewSet(Str(a), Str(b)))
			}
		}
	}
	return pairs
}

// FindCircularRefs is find_circular_refs: every pair of nodes that list each
// other, once, as [a, b, a]. Quirk, kept: a node that lists itself counts.
func FindCircularRefs(g *Graph) [][3]string {
	var cycles [][3]string
	seen := map[[2]string]bool{}
	for a, links := range g.All() {
		for _, b := range links.All() {
			key := [2]string{min(a, b), max(a, b)}
			if !seen[key] && g.Get(b).Contains(a) {
				seen[key] = true
				cycles = append(cycles, [3]string{a, b, a})
			}
		}
	}
	return cycles
}

// WithoutModules is process_graphdict: the graph with [NoModuleName] applied to
// every name. Quirk, kept: nodes that only differ by module become one, with
// the links of the last.
func WithoutModules(g *Graph) *Graph {
	plain := NewGraph()
	for node, links := range g.All() {
		names := NewNames()
		for _, link := range links.All() {
			names.Append(NoModuleName(link))
		}
		plain.Set(NoModuleName(node), names)
	}
	return plain
}
