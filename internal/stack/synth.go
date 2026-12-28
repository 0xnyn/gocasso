package stack

import (
	"fmt"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/dot"
)

// GraphFromPlan makes the graph between the resources of a plan, as dot.Read
// returns that of "terraform graph", from the references in the plan. A stack of
// plans has no graphs otherwise. With the code (source.Read's result, and the
// folder it is of) the graph is the one that Terraform prints, as far as tested;
// without, links through locals and dynamic blocks are missing
// (project/spikes/S3-plan-edges.md).
func GraphFromPlan(plan, source *graph.Dict, codePath string) (*graph.Dict, error) {
	return newConfiguration(plan, source, codePath).graph()
}

func (c *configuration) graph() (*graph.Dict, error) {
	var b strings.Builder
	node := func(address string) string { return fmt.Sprintf("\"[root] %s (expand)\"", address) }
	b.WriteString("digraph {\n")
	for _, m := range c.modules {
		for _, block := range dicts(m.conf.GetList("resources")) {
			address, managed := blockAddress(block)
			if mode, _ := block.GetStr("mode"); !managed && mode != "data" {
				continue
			}
			from := node(join(m.path, address))
			fmt.Fprintf(&b, "%s [label = %q]\n", from, address)
			for _, a := range c.attributes(m, block) {
				f := follower{c: c, seen: map[string]bool{}, stop: true}
				f.refs(a.module, a.refs)
				for _, t := range f.found {
					if to := node(t.address); t.kind != toInput && to != from {
						fmt.Fprintf(&b, "%s -> %s\n", from, to)
					}
				}
			}
		}
	}
	b.WriteString("}\n")
	reduced, err := dot.ResourceGraph([]byte(b.String()))
	if err != nil {
		return nil, err
	}
	return dot.Read(reduced)
}

// planRoot is the made-up folder of code that is made from a plan.
const planRoot = "/plan"

// sourceFromPlan makes the parsed source, as source.Read returns it, from the
// configuration in a plan, for units without code. An expression becomes the
// list of its references. Those to locals are left out, as nothing can resolve
// them.
func sourceFromPlan(plan *graph.Dict) *graph.Dict {
	out, calls := &graph.Dict{}, &graph.Dict{}
	out.Set("module_source_dict", calls)
	put := func(kind, dir string, block *graph.Dict) {
		files := out.GetDict(kind)
		if files == nil {
			files = &graph.Dict{}
			out.Set(kind, files)
		}
		file := dir + "/plan.tf"
		if files.GetList(file) == nil {
			files.Set(file, graph.NewList())
		}
		files.GetList(file).Append(block)
	}
	nest := func(v graph.Value, names ...string) *graph.Dict {
		for i := len(names) - 1; i >= 0; i-- {
			d := &graph.Dict{}
			d.Set(names[i], v)
			v = d
		}
		d, _ := v.(*graph.Dict)
		return d
	}
	var module func(dir string, conf *graph.Dict)
	module = func(dir string, conf *graph.Dict) {
		for _, r := range dicts(conf.GetList("resources")) {
			body, _ := written(r.GetDict("expressions")).(*graph.Dict)
			if body == nil {
				body = &graph.Dict{}
			}
			for name, key := range map[string]string{"count": "count_expression", "for_each": "for_each_expression"} {
				if v := r.Get(key); v != nil {
					body.Set(name, written(v))
				}
			}
			if list := r.GetList("depends_on"); list != nil {
				body.Set("depends_on", written(list))
			}
			kind, _ := r.GetStr("type")
			name, _ := r.GetStr("name")
			switch mode, _ := r.GetStr("mode"); mode {
			case "managed":
				put("all_resource", dir, nest(body, kind, name))
			case "data":
				put("all_data", dir, nest(body, kind, name))
			}
		}
		outputs := conf.GetDict("outputs")
		for name := range outputs.All() {
			put("all_output", dir, nest(written(outputs.GetDict(name).Get("expression")), name, "value"))
		}
		variables := conf.GetDict("variables")
		for name := range variables.All() {
			put("all_variable", dir, nest(variables.GetDict(name).DeepCopy(), name))
		}
		children := conf.GetDict("module_calls")
		for name := range children.All() {
			call := children.GetDict(name)
			body, _ := written(call.GetDict("expressions")).(*graph.Dict)
			if body == nil {
				body = &graph.Dict{}
			}
			body.Set("source", call.Get("source"))
			put("all_module", dir, nest(body, name))
			calls.Set(name, graph.Str(dir+"/"+name))
			module(dir+"/"+name, call.GetDict("module"))
		}
	}
	module(planRoot, plan.GetDict("configuration").GetDict("root_module"))
	providers := plan.GetDict("configuration").GetDict("provider_config")
	for key := range providers.All() {
		name, _ := providers.GetDict(key).GetStr("name")
		if body, ok := written(providers.GetDict(key).GetDict("expressions")).(*graph.Dict); ok {
			put("all_provider", planRoot, nest(body, name))
		}
	}
	values := &graph.Dict{}
	variables := plan.GetDict("variables")
	for name := range variables.All() {
		values.Set(name, variables.GetDict(name).Get("value"))
	}
	out.Set("varfile_list", graph.NewList())
	out.Set("varfile_values", values)
	out.Set("annotations", &graph.Dict{})
	return out
}

// written turns a value of the plan's configuration into the form of the source.
func written(v graph.Value) graph.Value {
	switch v := v.(type) {
	case *graph.Dict:
		if v == nil {
			return nil
		}
		if c, ok := v.Lookup("constant_value"); ok && v.Len() == 1 {
			return graph.DeepCopy(c)
		}
		if _, ok := v.Get("references").(*graph.List); ok {
			var texts []string
			for _, r := range planRefs(v) {
				if r.Root != "local" {
					texts = append(texts, r.String())
				}
			}
			switch len(texts) {
			case 0:
				return nil
			case 1:
				return graph.Str("${" + texts[0] + "}")
			}
			return graph.Str("${[" + strings.Join(texts, ", ") + "]}")
		}
		out := &graph.Dict{}
		for name, x := range v.All() {
			out.Set(name, written(x))
		}
		return out
	case *graph.List:
		out := graph.NewList()
		for _, x := range v.Items {
			if s, ok := x.(graph.Str); ok { // depends_on
				out.Append(graph.Str("${" + string(s) + "}"))
				continue
			}
			out.Append(written(x))
		}
		return out
	}
	return v
}
