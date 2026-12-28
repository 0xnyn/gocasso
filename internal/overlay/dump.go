package overlay

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/overlay/redact"
)

// DumpRedactor hides the secrets of a state in its debug dump. What a replay of
// the dump needs stays: names, and the references in expressions. It implements
// plan.Redactor, for a whole tfdata dict as well as for a plan alone.
type DumpRedactor struct {
	r     *redact.Redactor
	marks map[string]Marks
	// secret are the variables that the plan or the source declares sensitive,
	// or that are named like secrets.
	secret map[string]bool
}

// NewDumpRedactor returns the redactor for the dump of a state.
func NewDumpRedactor(st *enrich.State) *DumpRedactor {
	return &DumpRedactor{r: NewRedactor(st, false), marks: PlanMarks(st), secret: sensitiveVariables(st)}
}

// Redact returns a copy of a tfdata dict or of a plan without secrets.
func (d *DumpRedactor) Redact(v *graph.Dict) *graph.Dict {
	if v.Has("resource_changes") {
		return d.plan(v)
	}
	out := &graph.Dict{}
	for key, x := range v.All() {
		out.Set(key, d.part(key, x))
	}
	return out
}

// part is one key of tfdata.
func (d *DumpRedactor) part(key string, v graph.Value) graph.Value {
	switch key {
	case "plandata":
		if p, ok := v.(*graph.Dict); ok {
			return d.plan(p)
		}
	case "tf_resources_created":
		return each(v, d.change)
	case "meta_data", "original_metadata":
		nodes, ok := v.(*graph.Dict)
		if !ok {
			return v
		}
		out := &graph.Dict{}
		for node := range nodes.All() {
			attrs, ok := nodes.Get(node).(*graph.Dict)
			if !ok {
				out.Set(node, nodes.Get(node))
				continue
			}
			clean := d.r.Loose(attrs, d.marks[node].Sensitive)
			out.Set(node, d.keepReferences("", attrs, clean))
		}
		return out
	case "all_resource", "all_data":
		return d.source(v, 2, nil)
	case "all_module", "all_provider":
		return d.source(v, 1, nil)
	case "all_variable":
		return d.source(v, 1, []string{"default"})
	case "all_output":
		return d.source(v, 1, []string{"value"})
	case "all_locals":
		return d.source(v, 0, nil)
	case "tf_comments", "tf_unattached_comments":
		return d.texts(v)
	case "varfile_values", "annotations", "variable_list", "variable_map":
		return d.settings(v)
	}
	// Names, of files, nodes and types.
	return graph.DeepCopy(v)
}

// source is the parsed code by file: lists of blocks, whose attributes are below
// so many labels. The valued attributes hold what a block of a secret name is
// about.
func (d *DumpRedactor) source(v graph.Value, labels int, valued []string) graph.Value {
	files, ok := v.(*graph.Dict)
	if !ok {
		return graph.DeepCopy(v)
	}
	var block func(name string, v graph.Value, labels int) graph.Value
	block = func(name string, v graph.Value, labels int) graph.Value {
		b, ok := v.(*graph.Dict)
		if !ok {
			return d.expression(name, v)
		}
		if labels == 0 {
			out := d.expressions(b)
			for _, key := range valued {
				if b.Has(key) && (d.secret[name] || redact.SecretName(name)) {
					out.Set(key, d.keepReferences(key, b.Get(key), hidden))
				}
			}
			return out
		}
		out := &graph.Dict{}
		for label, x := range b.All() {
			out.Set(label, block(label, x, labels-1))
		}
		return out
	}
	out := &graph.Dict{}
	for file, blocks := range files.All() {
		out.Set(file, each(blocks, func(b graph.Value) graph.Value { return block("", b, labels) }))
	}
	return out
}

// settings are values by name of the variable, or by module and name.
func (d *DumpRedactor) settings(v graph.Value) graph.Value {
	values, ok := v.(*graph.Dict)
	if !ok {
		return each(v, d.settings)
	}
	return d.settingsOf(values, values.Keys())
}

// settingsOf is settings with the keys to write.
func (d *DumpRedactor) settingsOf(values *graph.Dict, keys []string) *graph.Dict {
	clean := d.expressions(values)
	out, i := &graph.Dict{}, 0
	for name, x := range values.All() {
		y := clean.Get(name)
		switch inner, isDict := x.(*graph.Dict); {
		case d.secret[name]:
			y = d.keepReferences(name, x, hidden)
		case isDict:
			y = d.settingsOf(inner, d.r.Keys(name, inner))
		}
		out.Set(keys[i], y)
		i++
	}
	return out
}

// plan is the output of terraform show -json.
func (d *DumpRedactor) plan(p *graph.Dict) *graph.Dict {
	out := &graph.Dict{}
	for key, v := range p.All() {
		switch key {
		case "resource_changes", "resource_drift", "deferred_changes":
			v = each(v, d.change)
		case "output_changes":
			v = byName(v, func(name string, x graph.Value) graph.Value {
				if c, ok := x.(*graph.Dict); ok {
					return d.beforeAfter(name, c)
				}
				return x
			})
		case "planned_values":
			v = d.values(v)
		case "prior_state":
			v = byName(v, func(name string, x graph.Value) graph.Value {
				if name == "values" {
					return d.values(x)
				}
				return graph.DeepCopy(x)
			})
		case "variables":
			v = d.variables(v, "value")
		case "configuration":
			v = d.configuration(v)
		default:
			v = d.known(key, v, nil)
		}
		out.Set(key, v)
	}
	return out
}

// change is one entry of resource_changes.
func (d *DumpRedactor) change(v graph.Value) graph.Value {
	return byName(v, func(name string, x graph.Value) graph.Value {
		if c, ok := x.(*graph.Dict); ok && name == "change" {
			return d.beforeAfter("", c)
		}
		if name == "change" { // deferred_changes nests them
			return x
		}
		if name == "resource_change" {
			return d.change(x)
		}
		return graph.DeepCopy(x)
	})
}

// beforeAfter is a change of a resource, or of the output of the given name.
func (d *DumpRedactor) beforeAfter(name string, c *graph.Dict) graph.Value {
	group := changeGroup(c)
	return byName(c, func(key string, v graph.Value) graph.Value {
		switch key {
		case "before", "after":
			return d.marked(name, v, c.Get(key+"_sensitive"), group)
		case "before_sensitive", "after_sensitive", "after_unknown":
			return d.known(name, v, group)
		case "generated_config":
			if s, ok := v.(graph.Str); ok {
				return graph.Str(d.r.Text(string(s)))
			}
		}
		return d.known("", v, nil)
	})
}

// changeGroup is what of a change belongs together: both versions and their masks,
// whose hidden keys are numbered as one.
func changeGroup(c *graph.Dict) []graph.Value {
	return []graph.Value{c.Get("before"), c.Get("after"), c.Get("after_unknown"), c.Get("before_sensitive"), c.Get("after_sensitive")}
}

// marked is a value with its mask, one of a group. The name is that of an output, or
// "" for the attributes of a resource.
func (d *DumpRedactor) marked(name string, v, mask graph.Value, group []graph.Value) graph.Value {
	if v == nil {
		return nil
	}
	if attrs, ok := v.(*graph.Dict); ok && name == "" && mask != graph.Value(graph.Bool(true)) {
		return d.r.AttributesOf(attrs, group, mask)
	}
	in := func(v graph.Value) *graph.Dict {
		wrapped := &graph.Dict{}
		wrapped.Set(name, v)
		return wrapped
	}
	var wrapped []graph.Value
	for _, x := range group {
		wrapped = append(wrapped, in(x))
	}
	return d.r.AttributesOf(in(v), wrapped, in(mask)).Get(name)
}

// values is a "values" part: outputs and modules with their resources.
func (d *DumpRedactor) values(v graph.Value) graph.Value {
	return byName(v, func(key string, x graph.Value) graph.Value {
		switch key {
		case "outputs":
			return byName(x, func(name string, o graph.Value) graph.Value {
				output, ok := o.(*graph.Dict)
				if !ok {
					return o
				}
				return byName(output, func(key string, v graph.Value) graph.Value {
					if key == "value" {
						return d.marked(name, v, output.Get("sensitive"), nil)
					}
					return graph.DeepCopy(v)
				})
			})
		case "root_module":
			return d.values(x)
		case "child_modules":
			return each(x, d.values)
		case "resources":
			return each(x, func(res graph.Value) graph.Value {
				r, ok := res.(*graph.Dict)
				if !ok {
					return graph.DeepCopy(res)
				}
				group := []graph.Value{r.Get("values"), r.Get("sensitive_values")}
				return byName(r, func(key string, v graph.Value) graph.Value {
					switch key {
					case "values":
						return d.marked("", v, r.Get("sensitive_values"), group)
					case "sensitive_values":
						return d.known("", v, group)
					}
					return graph.DeepCopy(v)
				})
			})
		}
		return graph.DeepCopy(x)
	})
}

// variables are the values or declarations of variables, by name.
func (d *DumpRedactor) variables(v graph.Value, key string) graph.Value {
	return byName(v, func(name string, x graph.Value) graph.Value {
		return byName(x, func(k string, v graph.Value) graph.Value {
			if k == key && (d.secret[name] || redact.SecretName(name)) {
				return d.keepReferences(k, v, hidden)
			}
			return d.expression(k, v)
		})
	})
}

// configuration is that part of the plan: expressions, with what they refer to.
func (d *DumpRedactor) configuration(v graph.Value) graph.Value {
	if l, ok := v.(*graph.List); ok {
		return each(l, d.configuration)
	}
	return byName(v, func(key string, x graph.Value) graph.Value {
		switch key {
		case "variables":
			return d.variables(x, "default")
		case "expressions":
			if e, ok := x.(*graph.Dict); ok {
				return d.expressions(e)
			}
		case "outputs":
			return byName(x, func(name string, o graph.Value) graph.Value {
				if redact.SecretName(name) {
					return byName(o, func(k string, v graph.Value) graph.Value {
						if k == "expression" {
							return d.keepReferences(k, v, hidden)
						}
						return d.known(k, v, nil)
					})
				}
				return d.known(name, o, nil)
			})
		}
		return d.configuration(x)
	})
}

// known replaces what is known to be secret in a value without attributes.
// Its keys can be those of attributes, as in after_unknown. name is that of the
// value, and group what it belongs to, for a mask.
func (d *DumpRedactor) known(name string, v graph.Value, group []graph.Value) graph.Value {
	switch v := v.(type) {
	case *graph.Dict:
		out, i := &graph.Dict{}, 0
		keys := d.r.Keys(name, v, group...)
		for key, x := range v.All() {
			out.Set(keys[i], d.known(key, x, redact.Below(group, key)))
			i++
		}
		return out
	case *graph.List:
		out := graph.NewList()
		for i, x := range v.Items {
			out.Append(d.known(name, x, redact.Below(group, strconv.Itoa(i))))
		}
		return out
	case graph.Str:
		return graph.Str(d.r.Known(string(v)))
	}
	return v
}

// texts are words of people, such as comments, by name or in a list.
func (d *DumpRedactor) texts(v graph.Value) graph.Value {
	switch v := v.(type) {
	case *graph.Dict:
		return byName(v, func(_ string, x graph.Value) graph.Value { return d.texts(x) })
	case *graph.List:
		return each(v, d.texts)
	case graph.Str:
		return graph.Str(d.r.Text(string(v)))
	}
	return v
}

// expressions are attributes as the code has them, or as the configuration in a
// plan does.
func (d *DumpRedactor) expressions(attrs *graph.Dict) *graph.Dict {
	return d.keepReferences("", attrs, d.r.Attributes(attrs)).(*graph.Dict)
}

func (d *DumpRedactor) expression(name string, v graph.Value) graph.Value {
	wrapped := &graph.Dict{}
	wrapped.Set(name, v)
	return d.expressions(wrapped).Get(name)
}

// hidden stands for a value of which nothing is to be seen.
const hidden = graph.Str(redact.Placeholder)

// keepReferences puts the references of expressions back into their redacted
// form: ${var.password} says what a resource depends on, and is no secret.
func (d *DumpRedactor) keepReferences(name string, v, clean graph.Value) graph.Value {
	switch v := v.(type) {
	case *graph.Dict:
		c, sameShape := clean.(*graph.Dict)
		var keys []string
		if sameShape {
			keys = c.Keys()
		} else {
			keys = d.r.Keys(name, v)
		}
		out, i := &graph.Dict{}, 0
		for key, x := range v.All() {
			switch {
			case key == "references":
				x = graph.DeepCopy(x)
			case sameShape:
				x = d.keepReferences(key, x, c.Get(keys[i]))
			default:
				x = d.keepReferences(key, x, hidden)
			}
			out.Set(keys[i], x)
			i++
		}
		return out
	case *graph.List:
		c, sameShape := clean.(*graph.List)
		out := graph.NewList()
		for i, x := range v.Items {
			if sameShape && i < len(c.Items) {
				out.Append(d.keepReferences(name, x, c.Items[i]))
			} else {
				out.Append(d.keepReferences(name, x, hidden))
			}
		}
		return out
	case graph.Str:
		if clean != graph.Value(v) && strings.Contains(string(v), "${") {
			return graph.Str(d.withoutLiterals(string(v)))
		}
	case nil, graph.Bool:
		return v
	}
	return clean
}

// quotedText is a text inside an expression. A text in brackets is the key of an
// instance and stays.
var quotedText = regexp.MustCompile(`(^|[^\[\\])\\?"((?:[^"\\]|\\.)*)"`)

// keyInCode is a key without quotes in a map inside an expression, or the key of an
// instance. Both stay, unless they are secrets.
var keyInCode = regexp.MustCompile(`[\w-]+\s*(?:=[^=>]|:)|\["[^"]*"\]`)

func (d *DumpRedactor) codeKeys(s string) string {
	return keyInCode.ReplaceAllStringFunc(s, func(match string) string {
		key := strings.Trim(match, "[]\"=: \t\r\n")
		one := &graph.Dict{}
		one.Set(key, nil)
		return strings.Replace(match, key, d.r.Keys("", one)[0], 1)
	})
}

// withoutLiterals hides everything in a template except its expressions, and
// the texts in those.
func (d *DumpRedactor) withoutLiterals(s string) string {
	var b strings.Builder
	for s != "" {
		from := strings.Index(s, "${")
		if from < 0 {
			from = len(s)
		}
		if strings.Trim(s[:from], `" `) != "" {
			b.WriteString(redact.Placeholder)
		} else {
			b.WriteString(s[:from])
		}
		end, depth := from, 0
		for end < len(s) {
			c := s[end]
			end++
			if c == '{' {
				depth++
			}
			if c == '}' {
				if depth--; depth == 0 {
					break
				}
			}
		}
		b.WriteString(quotedText.ReplaceAllStringFunc(d.codeKeys(s[from:end]), func(match string) string {
			m := quotedText.FindStringSubmatch(match)
			inner := redact.Placeholder
			if strings.Contains(m[2], "${") {
				inner = d.withoutLiterals(m[2]) // a template in the expression
			}
			return m[1] + `"` + inner + `"`
		}))
		s = s[end:]
	}
	return b.String()
}

// byName applies f to the items of a dict; another value is copied.
func byName(v graph.Value, f func(string, graph.Value) graph.Value) graph.Value {
	d, ok := v.(*graph.Dict)
	if !ok {
		return graph.DeepCopy(v)
	}
	out := &graph.Dict{}
	for key, x := range d.All() {
		out.Set(key, f(key, x))
	}
	return out
}

// each applies f to the items of a list; another value is copied.
func each(v graph.Value, f func(graph.Value) graph.Value) graph.Value {
	l, ok := v.(*graph.List)
	if !ok {
		return graph.DeepCopy(v)
	}
	out := graph.NewList()
	for _, x := range l.Items {
		out.Append(f(x))
	}
	return out
}
