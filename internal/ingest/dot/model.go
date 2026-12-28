package dot

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// Graph is a DOT graph or subgraph, as Graphviz's cgraph library holds it.
type Graph struct {
	// Name is the graph's name; one without a name is called "%1", "%3"...
	Name             string
	Directed, Strict bool // of the root graph
	Subgraphs        []*Graph
	Attrs            map[string]string

	parent *Graph // nil for the root
	root   *root
	nodes  map[*Node]bool
	edges  map[*Edge]bool
	// defaults of attributes set in this graph itself, by kind of object.
	defaults [3]map[string]string
}

// Node is a node. Equal names are the same node in the whole graph.
type Node struct {
	Name  string
	Attrs map[string]string
	seq   int
}

// Edge is an edge.
type Edge struct {
	Tail, Head *Node
	Attrs      map[string]string
	key        string
	keyed      bool
	seq        int
}

// The kinds of objects with attributes.
const (
	graphAttr = iota
	nodeAttr
	edgeAttr
)

// root holds what the graph and its subgraphs share.
type root struct {
	graph    *Graph
	nodes    []*Node // in order of creation
	byName   map[string]*Node
	edges    []*Edge // in order of creation
	declared [3]map[string]bool
	counter  int // for objects without a name
}

func newGraph(name string, named, directed, strict bool) *Graph {
	r := &root{byName: map[string]*Node{}, counter: 1}
	for k := range r.declared {
		r.declared[k] = map[string]bool{}
	}
	g := &Graph{Directed: directed, Strict: strict}
	g.init(r)
	r.graph = g
	g.Name = name
	if !named {
		g.Name = r.anonymous()
	}
	// Graphviz declares this one before it reads anything.
	r.declared[nodeAttr]["label"] = true
	g.defaults[nodeAttr]["label"] = `\N`
	return g
}

func (g *Graph) init(r *root) {
	g.root = r
	g.nodes, g.edges = map[*Node]bool{}, map[*Edge]bool{}
	g.Attrs = map[string]string{}
	for k := range g.defaults {
		g.defaults[k] = map[string]string{}
	}
}

// anonymous takes the next number for an object without a name. Edges without
// a key use them up as well.
func (r *root) anonymous() string {
	n := r.counter
	r.counter += 2
	return fmt.Sprintf("%%%d", n)
}

// Nodes returns all nodes of the graph in the order in which they were first
// mentioned anywhere.
func (g *Graph) Nodes() []*Node {
	return slices.SortedFunc(maps.Keys(g.nodes), func(a, b *Node) int { return cmp.Compare(a.seq, b.seq) })
}

// Edges returns all edges of the graph in the order in which they were written.
func (g *Graph) Edges() []*Edge {
	return slices.SortedFunc(maps.Keys(g.edges), func(a, b *Edge) int { return cmp.Compare(a.seq, b.seq) })
}

// inherited returns the attributes a new object of a kind starts with.
func (g *Graph) inherited(kind int) map[string]string {
	attrs := map[string]string{}
	for name := range g.root.declared[kind] {
		for at := g; at != nil; at = at.parent {
			if v, ok := at.defaults[kind][name]; ok {
				attrs[name] = v
				break
			}
		}
	}
	return attrs
}

// declare makes an attribute known: every object has it from then on, empty.
func (g *Graph) declare(kind int, name string) {
	r := g.root
	if r.declared[kind][name] {
		return
	}
	r.declared[kind][name] = true
	r.graph.defaults[kind][name] = ""
	switch kind {
	case graphAttr:
		r.graph.each(func(s *Graph) { s.Attrs[name] = "" })
	case nodeAttr:
		for _, n := range r.nodes {
			n.Attrs[name] = ""
		}
	case edgeAttr:
		for _, e := range r.edges {
			e.Attrs[name] = ""
		}
	}
}

// each calls f for the graph and all subgraphs, parents first.
func (g *Graph) each(f func(*Graph)) {
	f(g)
	for _, s := range g.Subgraphs {
		s.each(f)
	}
}

// setDefault is "node [name=value]" and its like in the graph.
func (g *Graph) setDefault(kind int, name, value string) {
	g.declare(kind, name)
	g.defaults[kind][name] = value
	if kind == graphAttr {
		g.Attrs[name] = value
	}
}

// subgraph opens the subgraph of that name, which may exist.
func (g *Graph) subgraph(name string, named bool) *Graph {
	if !named {
		name = g.root.anonymous()
	}
	for _, s := range g.Subgraphs {
		if named && s.Name == name {
			return s
		}
	}
	s := &Graph{Name: name, parent: g, Directed: g.Directed, Strict: g.Strict}
	s.init(g.root)
	s.Attrs = g.inherited(graphAttr)
	g.Subgraphs = append(g.Subgraphs, s)
	return s
}

func (g *Graph) node(name string) *Node {
	r := g.root
	n := r.byName[name]
	if n == nil {
		n = &Node{Name: name, seq: len(r.nodes), Attrs: g.inherited(nodeAttr)}
		r.byName[name] = n
		r.nodes = append(r.nodes, n)
	}
	for at := g; at != nil; at = at.parent {
		at.nodes[n] = true
	}
	return n
}

// find returns the first edge of g between two nodes, with the key if one is
// given.
func (g *Graph) find(tail, head *Node, key *string) *Edge {
	for _, e := range g.root.edges {
		if e.Tail == tail && e.Head == head && g.edges[e] && (key == nil || e.keyed && e.key == *key) {
			return e
		}
	}
	return nil
}

func (g *Graph) findEither(tail, head *Node, key *string) *Edge {
	e := g.find(tail, head, key)
	if e == nil && !g.Directed {
		e = g.find(head, tail, key)
	}
	return e
}

// edge is agedge: an edge that exists already if it has a key or the graph is
// strict, else a new one. It returns nil where a strict graph allows none.
func (g *Graph) edge(tail, head *Node, key *string) *Edge {
	r := g.root
	var e *Edge
	if key != nil || g.Strict {
		if e = g.findEither(tail, head, key); e == nil {
			e = r.graph.findEither(tail, head, key)
		}
	}
	if e == nil {
		if g.Strict && g.find(tail, head, nil) != nil {
			return nil
		}
		e = &Edge{Tail: tail, Head: head, seq: len(r.edges), Attrs: g.inherited(edgeAttr)}
		if key != nil {
			e.key, e.keyed = *key, true
		} else {
			r.anonymous()
		}
		r.edges = append(r.edges, e)
	}
	for at := g; at != nil; at = at.parent {
		at.edges[e] = true
		at.nodes[tail], at.nodes[head] = true, true
	}
	return e
}

func (g *Graph) isCluster() bool {
	if len(g.Name) >= 7 && strings.EqualFold(g.Name[:7], "cluster") {
		return true
	}
	switch v := strings.ToLower(g.Attrs["cluster"]); v {
	case "true", "yes":
		return true
	default:
		n, err := strconv.Atoi(v)
		return err == nil && n != 0
	}
}

// clusters returns the outermost clusters in the graph.
func (g *Graph) clusters() []*Graph {
	var found []*Graph
	for _, s := range g.Subgraphs {
		if s.isCluster() {
			found = append(found, s)
		} else {
			found = append(found, s.clusters()...)
		}
	}
	return found
}

// arrangeClusters is what Graphviz's layout does to clusters before the graph
// is written: a node stays only in the first of several side by side, and a
// cluster gets every edge between its nodes.
func (g *Graph) arrangeClusters() {
	taken := map[*Node]bool{}
	for _, c := range g.clusters() {
		for _, n := range c.Nodes() {
			if taken[n] {
				c.each(func(s *Graph) { s.drop(n) })
			}
			taken[n] = true
		}
		for _, e := range g.root.edges {
			if c.nodes[e.Tail] && c.nodes[e.Head] {
				c.edges[e] = true
			}
		}
		c.arrangeClusters()
	}
}

func (g *Graph) drop(n *Node) {
	delete(g.nodes, n)
	maps.DeleteFunc(g.edges, func(e *Edge, _ bool) bool { return e.Tail == n || e.Head == n })
}

// JSON returns the graph as "dot -Txdot_json" writes it: subgraphs first,
// numbered depth first, then nodes by first mention. Edges are listed as
// written, but numbered by tail node and then by head node.
//
// It also does to the graph what Graphviz does to clusters, so it is the last
// thing to call.
func (g *Graph) JSON() *graph.Dict {
	g.arrangeClusters()
	subgraphs, nodes, edges := map[*Graph]int{}, map[*Node]int{}, map[*Edge]int{}
	var order []*Graph
	g.each(func(s *Graph) {
		if s != g {
			subgraphs[s] = len(order)
			order = append(order, s)
		}
	})
	for i, n := range g.Nodes() {
		nodes[n] = len(order) + i
	}
	written := g.Edges()
	byNode := slices.Clone(written)
	slices.SortStableFunc(byNode, func(a, b *Edge) int {
		return cmp.Or(cmp.Compare(a.Tail.seq, b.Tail.seq), cmp.Compare(a.Head.seq, b.Head.seq))
	})
	for i, e := range byNode {
		edges[e] = i
	}

	d := &graph.Dict{}
	d.Set("name", graph.Str(g.Name))
	d.Set("directed", graph.Bool(g.Directed))
	d.Set("strict", graph.Bool(g.Strict))
	setAttrs(d, g.Attrs)
	d.Set("_subgraph_cnt", graph.Int(len(order)))
	objects := graph.NewList()
	for i, s := range order {
		o := &graph.Dict{}
		o.Set("name", graph.Str(s.Name))
		setAttrs(o, s.Attrs)
		o.Set("_gvid", graph.Int(i))
		setNumbers(o, "subgraphs", s.Subgraphs, subgraphs)
		setNumbers(o, "nodes", s.Nodes(), nodes)
		setNumbers(o, "edges", s.Edges(), edges)
		objects.Append(o)
	}
	for _, n := range g.Nodes() {
		o := &graph.Dict{}
		o.Set("_gvid", graph.Int(nodes[n]))
		o.Set("name", graph.Str(n.Name))
		setAttrs(o, n.Attrs)
		objects.Append(o)
	}
	if len(objects.Items) > 0 {
		d.Set("objects", objects)
	}
	if len(written) > 0 {
		list := graph.NewList()
		for _, e := range written {
			o := &graph.Dict{}
			o.Set("_gvid", graph.Int(edges[e]))
			o.Set("tail", graph.Int(nodes[e.Tail]))
			o.Set("head", graph.Int(nodes[e.Head]))
			setAttrs(o, e.Attrs)
			list.Append(o)
		}
		d.Set("edges", list)
	}
	return d
}

// setAttrs adds the attributes that have a value, sorted; a label also without.
func setAttrs(d *graph.Dict, attrs map[string]string) {
	for _, name := range slices.Sorted(maps.Keys(attrs)) {
		if v := attrs[name]; v != "" || name == "label" {
			d.Set(name, graph.Str(v))
		}
	}
}

func setNumbers[T comparable](d *graph.Dict, key string, items []T, number map[T]int) {
	if len(items) == 0 {
		return
	}
	l := graph.NewList()
	for _, item := range items {
		l.Append(graph.Int(number[item]))
	}
	d.Set(key, l)
}
