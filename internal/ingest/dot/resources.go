package dot

import (
	"bytes"
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// ResourceGraph turns the full graph of "graph -type=plan" into the graph
// between resources and data sources that Terraform 1.7 and later print by
// default, byte for byte: everything else is taken out and the ends of its
// edges joined, and an edge that a longer path implies is dropped.
//
// OpenTofu only has the full graph. The reference reads that as it is and so
// loses every link that runs through a variable, a local or an output.
func ResourceGraph(full []byte) ([]byte, error) {
	g, err := Parse(full)
	if err != nil {
		return nil, err
	}
	resources := map[*Node]resource{}
	var order []*Node
	for _, n := range g.Nodes() {
		if r, ok := parseResource(n.Name); ok {
			resources[n] = r
			order = append(order, n)
		}
	}
	slices.SortStableFunc(order, func(a, b *Node) int { return resources[a].compare(resources[b]) })

	next := map[*Node][]*Node{}
	for _, e := range g.Edges() {
		next[e.Tail] = append(next[e.Tail], e.Head)
	}
	reached := map[*Node]map[*Node]bool{}
	for _, n := range order {
		reached[n] = map[*Node]bool{}
		seen := map[*Node]bool{n: true}
		stack := slices.Clone(next[n])
		for len(stack) > 0 {
			at := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if seen[at] {
				continue
			}
			seen[at] = true
			if _, ok := resources[at]; ok {
				reached[n][at] = true
			} else {
				stack = append(stack, next[at]...)
			}
		}
	}
	return printResources(order, resources, reduce(order, reached)), nil
}

// reduce is the transitive reduction: it drops an edge whose head can also be
// reached by way of another one. The engines refuse graphs with cycles.
func reduce(order []*Node, edges map[*Node]map[*Node]bool) map[*Node]map[*Node]bool {
	below := map[*Node]map[*Node]bool{}
	var descend func(n *Node) map[*Node]bool
	descend = func(n *Node) map[*Node]bool {
		if all, ok := below[n]; ok {
			return all
		}
		all := map[*Node]bool{}
		below[n] = all // ends a cycle, should there be one
		for to := range edges[n] {
			all[to] = true
			for far := range descend(to) {
				all[far] = true
			}
		}
		return all
	}
	out := map[*Node]map[*Node]bool{}
	for _, n := range order {
		out[n] = map[*Node]bool{}
		for to := range edges[n] {
			implied := false
			for via := range edges[n] {
				if via != to && descend(via)[to] {
					implied = true
					break
				}
			}
			if !implied {
				out[n][to] = true
			}
		}
	}
	return out
}

// resource is the address of a resource block.
type resource struct {
	module string // "module.a.module.b", or ""
	mode   string // "data." and the like, or ""
	kind   string
	name   string
}

func (r resource) local() string { return r.mode + r.kind + "." + r.name }

func (r resource) String() string {
	if r.module == "" {
		return r.local()
	}
	return r.module + "." + r.local()
}

// compare is the order in which Terraform prints them.
func (r resource) compare(o resource) int {
	rank := func(mode string) int {
		if mode == "data." {
			return 0
		}
		return 1
	}
	return cmp.Or(
		cmp.Compare(r.module, o.module),
		cmp.Compare(rank(r.mode), rank(o.mode)),
		cmp.Compare(r.kind, o.kind),
		cmp.Compare(r.name, o.name),
	)
}

// parseResource reads a node name like "[root] module.a.aws_x.y (expand)". It
// refuses the nodes of variables, outputs, providers, modules and so on.
func parseResource(node string) (resource, bool) {
	address, ok := strings.CutSuffix(strings.TrimPrefix(node, "[root] "), " (expand)")
	if !ok || strings.Contains(address, "provider[") {
		return resource{}, false
	}
	parts := graph.AddressParts(address)
	var module []string
	for len(parts) > 2 && parts[0] == "module" {
		module = append(module, parts[:2]...)
		parts = parts[2:]
	}
	r := resource{module: strings.Join(module, ".")}
	if len(parts) == 3 && (parts[0] == "data" || parts[0] == "ephemeral") {
		r.mode = parts[0] + "."
		parts = parts[1:]
	}
	if len(parts) != 2 {
		return resource{}, false
	}
	switch parts[0] {
	case "module", "var", "local", "output", "check", "provider", "action", "path", "terraform":
		return resource{}, false
	}
	r.kind, r.name = parts[0], parts[1]
	return r, true
}

// printResources is resourceOnlyGraph of Terraform's graph command.
func printResources(order []*Node, resources map[*Node]resource, edges map[*Node]map[*Node]bool) []byte {
	var b bytes.Buffer
	b.WriteString("digraph G {\n  rankdir = \"RL\";\n  node [shape = rect, fontname = \"sans-serif\"];\n")
	module := ""
	for _, n := range order {
		r := resources[n]
		if r.module != module {
			if module != "" {
				b.WriteString("  }\n")
			}
			module = r.module
			fmt.Fprintf(&b, "  subgraph \"cluster_%s\" {\n    label = %q\n    fontname = \"sans-serif\"\n", module, module)
		}
		if module != "" {
			b.WriteString("  ")
		}
		fmt.Fprintf(&b, "  %q [label=%q];\n", r.String(), r.local())
	}
	if module != "" {
		b.WriteString("  }\n")
	}
	for _, from := range order {
		for _, to := range order {
			if edges[from][to] {
				fmt.Fprintf(&b, "  %q -> %q;\n", resources[from].String(), resources[to].String())
			}
		}
	}
	b.WriteString("}\n")
	return b.Bytes()
}
