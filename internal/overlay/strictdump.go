package overlay

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay/redact"
)

// StrictDump writes the debug dump of strict mode. It implements plan.Redactor, like
// [DumpRedactor]. A replay of it has the resources and their links, but not what
// depends on values.
type StrictDump struct{ s *Strict }

// Dump returns the redactor for the debug dump.
func (s *Strict) Dump() StrictDump { return StrictDump{s} }

// Redact returns a tfdata dict or a plan with only what is allowed. Keys that are not
// known here have no value.
func (d StrictDump) Redact(v *graph.Dict) *graph.Dict {
	if v.Has("resource_changes") {
		return d.plan(v)
	}
	if st, err := enrich.FromDict(v); err == nil {
		d.s.nodes = map[string]bool{}
		for _, node := range append(nodesOf(st.Graph), nodesOf(st.OriginalGraph)...) {
			d.s.nodes[node] = true
		}
	}
	out := &graph.Dict{}
	for key, x := range v.All() {
		out.Set(key, d.part(key, x))
	}
	return out
}

func (d StrictDump) part(key string, v graph.Value) graph.Value {
	dict, isDict := v.(*graph.Dict)
	switch key {
	case "codepath", "workdir", "terraform_init_dir", "varfile_list", // paths on this machine
		"hidden", "provider_detection", "mockcreds", "is_terragrunt", "gocasso_steps_done":
		return graph.DeepCopy(v)
	case "graphdict", "original_graphdict", "original_graphdict_with_relations", "node_list", "resource_name_map",
		"consolidated_into", "auto_grouped_resources", "badges", "bidirectional_edges":
		return d.s.nodeValue(v)
	case "plandata":
		if isDict {
			return d.plan(dict)
		}
	case "tf_resources_created":
		return each(v, d.change)
	case "tfgraph":
		return d.terraformGraph(v)
	case "original_metadata":
		return d.s.attributes(dict, true)
	case "meta_data":
		return d.s.attributes(dict, false)
	case "all_resource", "all_data":
		return d.source(v, 2)
	case "all_module", "all_provider", "all_variable", "all_output":
		return d.source(v, 1)
	case "all_locals":
		return d.source(v, 0)
	case "annotations":
		if isDict {
			return d.s.annotations(dict)
		}
	case "varfile_values", "variable_map", "variable_list", "module_source_dict":
		return d.named(v)
	}
	if v == nil || isDict {
		return &graph.Dict{}
	}
	return hidden
}

// source is the parsed code by file: lists of blocks, whose attributes are below so
// many labels.
func (d StrictDump) source(v graph.Value, labels int) graph.Value {
	var block func(v graph.Value, labels int) graph.Value
	block = func(v graph.Value, labels int) graph.Value {
		b, ok := v.(*graph.Dict)
		if !ok {
			return d.value(v)
		}
		if labels == 0 {
			return d.named(b)
		}
		out := &graph.Dict{}
		for label, x := range b.All() {
			if labels == 1 {
				if attrs, ok := x.(*graph.Dict); ok {
					out.Set(d.s.known(label), d.s.r.Attributes(attrs))
					continue
				}
			}
			out.Set(d.s.known(label), block(x, labels-1))
		}
		return out
	}
	return byName(v, func(_ string, blocks graph.Value) graph.Value {
		return each(blocks, func(b graph.Value) graph.Value { return block(b, labels) })
	})
}

// value is one whose attribute is not known.
func (d StrictDump) value(v graph.Value) graph.Value {
	one := &graph.Dict{}
	one.Set("value", v)
	return d.s.r.Attributes(one).Get("value")
}

// named are values by the name of a variable, local or module, or by module and name.
func (d StrictDump) named(v graph.Value) graph.Value {
	values, ok := v.(*graph.Dict)
	if !ok {
		return d.value(v)
	}
	out := &graph.Dict{}
	for name, x := range values.All() {
		name = d.s.known(name)
		for n := 2; out.Has(name); n++ {
			name = "(sensitive " + strconv.Itoa(n) + ")"
		}
		if inner, ok := x.(*graph.Dict); ok && name != redact.Placeholder {
			out.Set(name, d.named(inner))
		} else {
			out.Set(name, d.value(x))
		}
	}
	return out
}

var isVersion = regexp.MustCompile(`^[0-9]{1,3}(?:\.[0-9]{1,4}){1,2}$`)

func (d StrictDump) plan(p *graph.Dict) *graph.Dict {
	out := &graph.Dict{}
	for key, v := range p.All() {
		switch key {
		case "format_version", "terraform_version":
			if text, ok := v.(graph.Str); ok && isVersion.MatchString(string(text)) {
				out.Set(key, text)
			}
		case "resource_changes", "resource_drift", "deferred_changes":
			out.Set(key, each(v, d.change))
		case "output_changes":
			out.Set(key, d.byKnown(v, func(x graph.Value) graph.Value {
				c, _ := x.(*graph.Dict)
				return d.beforeAfter(c, false)
			}))
		case "planned_values":
			out.Set(key, d.values(v))
		case "prior_state":
			state := &graph.Dict{}
			if s, ok := v.(*graph.Dict); ok && s.Has("values") {
				state.Set("values", d.values(s.Get("values")))
			}
			out.Set(key, state)
		case "variables":
			out.Set(key, d.byKnown(v, func(x graph.Value) graph.Value {
				s, _ := x.(*graph.Dict)
				one := &graph.Dict{}
				one.Set("value", d.value(s.Get("value")))
				return one
			}))
		case "configuration":
			conf := &graph.Dict{}
			if c, ok := v.(*graph.Dict); ok {
				conf.Set("root_module", d.module(c.GetDict("root_module")))
			}
			out.Set(key, conf)
		}
	}
	return out
}

// byKnown applies f to the items of a dict whose keys are names in the code.
func (d StrictDump) byKnown(v graph.Value, f func(graph.Value) graph.Value) *graph.Dict {
	out := &graph.Dict{}
	if values, ok := v.(*graph.Dict); ok {
		for name, x := range values.All() {
			out.Set(d.s.known(name), f(x))
		}
	}
	return out
}

func (d StrictDump) change(v graph.Value) graph.Value {
	rc, ok := v.(*graph.Dict)
	if !ok {
		return hidden
	}
	out := &graph.Dict{}
	d.s.head(rc, out)
	if c, ok := rc.Get("change").(*graph.Dict); ok {
		out.Set("change", d.beforeAfter(c, true))
	}
	if inner := rc.GetDict("resource_change"); inner != nil { // deferred_changes nests them
		out.Set("resource_change", d.change(inner))
	}
	return out
}

func (d StrictDump) beforeAfter(c *graph.Dict, attributes bool) graph.Value {
	group := changeGroup(c)
	out := &graph.Dict{}
	for key, v := range c.All() {
		switch key {
		case "actions":
			out.Set(key, d.s.words(v))
		case "before", "after":
			mask := c.Get(key + "_sensitive")
			switch attrs, ok := v.(*graph.Dict); {
			case v == nil:
				out.Set(key, nil)
			case mask == graph.Value(graph.Bool(true)):
				out.Set(key, hidden)
			case ok && attributes:
				out.Set(key, d.s.r.AttributesOf(attrs, group, mask))
			default:
				out.Set(key, d.value(v))
			}
		case "before_sensitive", "after_sensitive", "after_unknown":
			if attributes {
				out.Set(key, d.mask("", v, group, true))
			} else {
				out.Set(key, graph.Bool(anyTrue(v)))
			}
		}
	}
	return out
}

// mask is one of a plan: true where it applies, and the keys of what it is for.
func (d StrictDump) mask(name string, v graph.Value, group []graph.Value, top bool) graph.Value {
	switch v := v.(type) {
	case graph.Bool:
		return v
	case *graph.Dict:
		keys := v.Keys()
		if top {
			empty := &graph.Dict{}
			for _, key := range keys {
				empty.Set(key, nil)
			}
			keys = d.s.r.Attributes(empty).Keys()
		} else {
			keys = d.s.r.Keys(name, v, group...)
		}
		out, i := &graph.Dict{}, 0
		for key, x := range v.All() {
			out.Set(keys[i], d.mask(key, x, redact.Below(group, key), false))
			i++
		}
		return out
	case *graph.List:
		out := graph.NewList()
		for i, x := range v.Items {
			out.Append(d.mask(name, x, redact.Below(group, strconv.Itoa(i)), false))
		}
		return out
	}
	return nil
}

// values is a "values" part of a plan or state.
func (d StrictDump) values(v graph.Value) graph.Value {
	in, _ := v.(*graph.Dict)
	out := &graph.Dict{}
	if in.Has("outputs") {
		out.Set("outputs", d.byKnown(in.Get("outputs"), func(x graph.Value) graph.Value {
			o, _ := x.(*graph.Dict)
			one := &graph.Dict{}
			one.Set("sensitive", graph.Bool(graph.Truthy(o.Get("sensitive"))))
			one.Set("value", d.value(o.Get("value")))
			return one
		}))
	}
	if in.Has("root_module") {
		out.Set("root_module", d.resources(in.GetDict("root_module")))
	}
	return out
}

func (d StrictDump) resources(module *graph.Dict) graph.Value {
	out := &graph.Dict{}
	if a, ok := module.GetStr("address"); ok {
		out.Set("address", graph.Str(strings.TrimSuffix(d.s.Address(a+".aws_x.x"), ".aws_x.x")))
	}
	if module.Has("resources") {
		list := graph.NewList()
		for _, res := range dicts(module.GetList("resources")) {
			r := &graph.Dict{}
			d.s.head(res, r)
			group := []graph.Value{res.Get("values"), res.Get("sensitive_values")}
			if attrs := res.GetDict("values"); attrs != nil {
				r.Set("values", d.s.r.AttributesOf(attrs, group, res.Get("sensitive_values")))
			}
			r.Set("sensitive_values", d.mask("", res.Get("sensitive_values"), group, true))
			list.Append(r)
		}
		out.Set("resources", list)
	}
	if module.Has("child_modules") {
		list := graph.NewList()
		for _, child := range dicts(module.GetList("child_modules")) {
			list.Append(d.resources(child))
		}
		out.Set("child_modules", list)
	}
	return out
}

// module is one of the configuration.
func (d StrictDump) module(m *graph.Dict) graph.Value {
	out := &graph.Dict{}
	for key, v := range m.All() {
		switch key {
		case "resources":
			list := graph.NewList()
			for _, res := range dicts(m.GetList(key)) {
				r := &graph.Dict{}
				d.s.head(res, r)
				for _, part := range []string{"expressions", "count_expression", "for_each_expression", "depends_on"} {
					if res.Has(part) {
						r.Set(part, d.expression("", res.Get(part)))
					}
				}
				list.Append(r)
			}
			out.Set(key, list)
		case "module_calls":
			out.Set(key, d.byKnown(v, func(x graph.Value) graph.Value {
				call, _ := x.(*graph.Dict)
				c := &graph.Dict{}
				for _, part := range []string{"count_expression", "for_each_expression", "depends_on"} {
					if call.Has(part) {
						c.Set(part, d.expression("", call.Get(part)))
					}
				}
				c.Set("expressions", d.byKnownOrAttribute(call.GetDict("expressions")))
				c.Set("module", d.module(call.GetDict("module")))
				return c
			}))
		case "variables", "outputs":
			out.Set(key, d.byKnown(v, func(x graph.Value) graph.Value {
				o, _ := x.(*graph.Dict)
				one := &graph.Dict{}
				if o.Has("default") {
					one.Set("default", d.value(o.Get("default")))
				}
				if o.Has("expression") {
					one.Set("expression", d.expression("", o.Get("expression")))
				}
				if yes, ok := o.Get("sensitive").(graph.Bool); ok {
					one.Set("sensitive", yes)
				}
				return one
			}))
		}
	}
	return out
}

// byKnownOrAttribute are the arguments of a module call: variables of the module.
func (d StrictDump) byKnownOrAttribute(args *graph.Dict) *graph.Dict {
	return d.byKnown(args, func(x graph.Value) graph.Value { return d.expression("", x) })
}

// expression is one of the configuration: what it refers to, and a constant.
func (d StrictDump) expression(name string, v graph.Value) graph.Value {
	switch v := v.(type) {
	case *graph.Dict:
		if !v.Has("references") && !v.Has("constant_value") {
			out := &graph.Dict{}
			for key, x := range v.All() {
				out.Set(key, d.expression(key, x)) // attributes of the provider's schema
			}
			return out
		}
		out := &graph.Dict{}
		if v.Has("references") {
			out.Set("references", d.references(v.Get("references")))
		}
		if v.Has("constant_value") {
			one := &graph.Dict{}
			one.Set("value", v.Get("constant_value"))
			if name != "" {
				one = &graph.Dict{}
				one.Set(name, v.Get("constant_value"))
			}
			out.Set("constant_value", d.s.r.Attributes(one).Get(one.Keys()[0]))
		}
		return out
	case *graph.List:
		if name == "" {
			return d.references(v)
		}
		return each(v, func(x graph.Value) graph.Value { return d.expression(name, x) })
	case nil, graph.Bool:
		return v
	}
	return hidden
}

func (d StrictDump) references(v graph.Value) graph.Value {
	out := graph.NewList()
	if l, ok := v.(*graph.List); ok {
		for _, x := range l.Items {
			if text, ok := x.(graph.Str); ok {
				if ref := d.s.names.Reference(string(text)); ref != "" {
					out.Append(graph.Str(ref))
				}
			}
		}
	}
	return out
}

// inGraph is a name in Terraform's graph around an address.
var inGraph = regexp.MustCompile(`^(\[root\] )?(.*?)( \((?:expand|close|destroy|orphan|clean up state)\))?$`)

func (d StrictDump) terraformGraph(v graph.Value) graph.Value {
	g, ok := v.(*graph.Dict)
	if !ok {
		return hidden
	}
	name := func(v graph.Value) graph.Value {
		text, _ := v.(graph.Str)
		m := inGraph.FindStringSubmatch(string(text))
		if m == nil {
			return hidden
		}
		if ref := d.s.names.Reference(m[2]); ref != "" && len(graph.AddressParts(ref)) == len(graph.AddressParts(m[2])) {
			return graph.Str(m[1] + ref + m[3])
		}
		return graph.Str(m[1] + redact.Placeholder + m[3])
	}
	out := &graph.Dict{}
	for key, v := range g.All() {
		switch key {
		case "directed", "strict", "_subgraph_cnt":
			if _, text := v.(graph.Str); !text {
				out.Set(key, graph.DeepCopy(v))
			}
		case "objects", "edges":
			out.Set(key, each(v, func(x graph.Value) graph.Value {
				from, _ := x.(*graph.Dict)
				one := &graph.Dict{}
				for key, v := range from.All() {
					switch key {
					case "_gvid", "tail", "head":
						if n, ok := v.(graph.Int); ok {
							one.Set(key, n)
						}
					case "name", "label":
						one.Set(key, name(v))
					case "nodes", "edges", "subgraphs":
						one.Set(key, each(v, func(n graph.Value) graph.Value {
							if n, ok := n.(graph.Int); ok {
								return n
							}
							return nil
						}))
					}
				}
				return one
			}))
		}
	}
	return out
}
