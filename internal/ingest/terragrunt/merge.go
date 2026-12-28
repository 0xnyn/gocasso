package terragrunt

import (
	"regexp"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
)

// unitPlan is what planning one unit gives.
type unitPlan struct {
	name    string
	plan    *graph.Dict
	changes *graph.List // of plan
	graph   *graph.Dict // as dot.Read returns it
	dir     string      // where the engine ran
}

// prefixAddresses puts the resources of a unit into a module of its name.
func prefixAddresses(name string, changes *graph.List) {
	prefix := "module." + name
	for _, v := range changes.Items {
		change, ok := v.(*graph.Dict)
		if !ok {
			continue
		}
		address, _ := change.GetStr("address")
		change.Set("address", graph.Str(prefix+"."+address))
		if module, ok := change.GetStr("module_address"); ok {
			change.Set("module_address", graph.Str(prefix+"."+module))
		} else {
			change.Set("module_address", graph.Str(prefix))
		}
	}
}

// mergeGraphs is _merge_graphs: one graph with the objects and edges of all,
// renumbered, and the names of the objects in a module per unit.
//
// Upstream quirk (KW-192): only the names change, not the labels, and edges keep their
// own numbers, which are then not unique.
func mergeGraphs(units *graph.Map[*graph.Dict]) *graph.Dict {
	objects, edges := graph.NewList(), graph.NewList()
	number := func(d *graph.Dict, key string, offset int) graph.Int {
		n, _ := d.Get(key).(graph.Int)
		return n + graph.Int(offset)
	}
	for name, g := range units.All() {
		offset := len(objects.Items)
		if list := g.GetList("objects"); list != nil {
			for _, v := range list.Items {
				from, _ := v.(*graph.Dict)
				object := copyDict(from)
				object.Set("_gvid", number(from, "_gvid", offset))
				old, _ := from.GetStr("name")
				object.Set("name", graph.Str("module."+name+"."+old))
				objects.Append(object)
			}
		}
		if list := g.GetList("edges"); list != nil {
			for _, v := range list.Items {
				from, _ := v.(*graph.Dict)
				edge := copyDict(from)
				edge.Set("tail", number(from, "tail", offset))
				edge.Set("head", number(from, "head", offset))
				edges.Append(edge)
			}
		}
	}
	merged := &graph.Dict{}
	merged.Set("name", graph.Str("merged"))
	merged.Set("objects", objects)
	merged.Set("edges", edges)
	return merged
}

func copyDict(d *graph.Dict) *graph.Dict {
	c := &graph.Dict{}
	for k, v := range d.All() {
		c.Set(k, v)
	}
	return c
}

var idSuffix = regexp.MustCompile(`_?ids?$`)

// findByTypeHint is _find_resource_by_type_hint: the resource that an output is
// taken to be about, by its name: the first whose type has the name of the
// output in it, without "_id".
//
// Upstream quirk (KW-74): this is a guess. vpc_id finds aws_vpc_dhcp_options if that
// comes first, and an output such as dns_name, that no type has, gives the first
// resource of the unit.
func findByTypeHint(changes *graph.List, output string) string {
	hint := idSuffix.ReplaceAllString(output, "")
	first := ""
	for _, v := range changes.Items {
		change, _ := v.(*graph.Dict)
		if mode, _ := change.GetStr("mode"); mode != "managed" {
			continue
		}
		address, _ := change.GetStr("address")
		if first == "" {
			first = address
		}
		kind, _ := change.GetStr("type")
		if _, rest, ok := strings.Cut(kind, "_"); ok {
			kind = rest
		}
		if hint != "" && strings.Contains(kind, hint) {
			return address
		}
	}
	return first
}

// links holds what is needed to link the units of a merged graph.
type links struct {
	source       string
	dependencies *graph.Map[dependencies] // by unit name
	changes      map[string]*graph.List   // by unit name, with prefixed addresses
}

// inject is _inject_dependency_refs: it links units over the outputs that one
// takes from another.
//
// Upstream quirk (KW-74): every resource of the unit gets a link to the guessed
// resource, not only those that use the input.
func (l links) inject(g *graph.Graph) {
	for consumer, deps := range l.dependencies.All() {
		for _, input := range deps.inputs.All() {
			path, ok := deps.paths.Lookup(input.dependency)
			if !ok || path == "" {
				continue
			}
			changes := l.changes[unitName(l.source, path)]
			if changes == nil {
				continue
			}
			producer := findByTypeHint(changes, input.output)
			if producer == "" {
				continue
			}
			for node, targets := range g.All() {
				if strings.HasPrefix(node, "module."+consumer+".") {
					targets.AppendNew(producer)
				}
			}
		}
	}
}
