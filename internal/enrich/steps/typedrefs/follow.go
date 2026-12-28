package typedrefs

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
)

// Collect finds the references of all nodes and keeps them in the state, if the
// correction of KW-197 is on.
func Collect(ctx context.Context, st *enrich.State, env enrich.Env) error {
	if !st.Corrects(enrich.KW197) || st.NodeList == nil {
		return nil
	}
	root, isPlanned := readModules(st)
	c := &collector{planned: isPlanned}
	refs := map[string][]enrich.TypedReference{}
	for _, node := range st.NodeList.All() {
		if err := ctx.Err(); err != nil {
			return err
		}
		a, err := graph.ParseAddress(node)
		if err != nil || a.Mode == graph.Data {
			continue
		}
		at := place{module: root}
		for _, s := range a.Module {
			at = at.enter(s.Name, s.Key, true)
		}
		if at.module == nil {
			continue
		}
		c.start()
		c.resource(at, a)
		refs[node] = c.found
		slices.Sort(c.unclear)
		for _, name := range slices.Compact(c.unclear) {
			env.Warnf("references", "%s uses one entry of %s, and which one cannot be told; it is not linked to any", node, name)
		}
	}
	st.SetReferences(refs)
	return nil
}

// place is a module instance, as far as it is known.
type place struct {
	module *module
	steps  []graph.ModuleStep
	known  []bool
}

func (p place) enter(call string, key graph.InstanceKey, known bool) place {
	if p.module == nil {
		return p
	}
	return place{
		module: p.module.calls[call],
		steps:  append(slices.Clone(p.steps), graph.ModuleStep{Name: call, Key: key}),
		known:  append(slices.Clone(p.known), known),
	}
}

// leave returns the calling module, and the key of the instance that is left.
func (p place) leave() (place, own) {
	n := len(p.steps) - 1
	return place{p.module.parent, p.steps[:n], p.known[:n]}, own{p.steps[n].Key, p.known[n]}
}

// own is what each.key or count.index is where an expression stands.
type own struct {
	key   graph.InstanceKey
	known bool
}

// selector is an index that a value has where it is used: the [0] of
// module.net.subnet_ids[0] when the value of the output is looked at.
type selector struct {
	kind indexKind // noIndex, literalIndex or otherIndex
	key  graph.InstanceKey
	// paired is set for element(value, count.index), with key the count.index.
	paired bool
}

// selectorOf returns the index that a reference puts on a value, in the scope of
// mine. outer is the one on the expression with the reference.
func selectorOf(r ref, mine own, outer selector) selector {
	switch {
	case r.then == literalIndex:
		return selector{kind: literalIndex, key: r.thenKey}
	case r.then == ownIndex && mine.known:
		return selector{kind: literalIndex, key: mine.key}
	case r.then == ownIndex, r.then == otherIndex:
		return selector{kind: otherIndex}
	case r.paired && mine.known && mine.key.Kind != graph.NoKey:
		return selector{paired: true, key: mine.key}
	}
	return outer
}

type collector struct {
	planned bool // the plan has a configuration

	// For the current node.
	found     []enrich.TypedReference
	attribute string
	seen      map[string]bool
	unclear   []string // values with an index that cannot be told
}

func (c *collector) start() {
	c.found, c.unclear, c.seen = nil, nil, map[string]bool{}
}

// planResource returns the configuration of a resource in the plan.
func planResource(m *module, typ, name string) *graph.Dict {
	list := m.plan.GetList("resources")
	if list == nil {
		return nil
	}
	for _, item := range list.Items {
		r, _ := item.(*graph.Dict)
		if t, _ := r.GetStr("type"); t != typ {
			continue
		}
		if n, _ := r.GetStr("name"); n != name {
			continue
		}
		if mode, _ := r.GetStr("mode"); mode != "data" {
			return r
		}
	}
	return nil
}

// onlyInSource are the blocks whose references the plan does not have.
func onlyInSource(name string) bool {
	return name == "dynamic" || name == "lifecycle" || name == "connection" || name == "provisioner"
}

// resource collects the references in the block of the node.
func (c *collector) resource(at place, a graph.Address) {
	block := at.module.source.block(at.module.name, a.Type, a.Name)
	config := planResource(at.module, a.Type, a.Name)
	mine := own{a.Key, true}

	expressions := map[string]graph.Value{}
	for name, v := range config.GetDict("expressions").All() {
		expressions[name] = v
	}
	for name, key := range map[string]string{"count": "count_expression", "for_each": "for_each_expression", "depends_on": "depends_on"} {
		if v := config.Get(key); v != nil {
			expressions[name] = v
		}
	}
	names := block.Keys()
	for name := range expressions {
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		c.attribute = name
		v := block.Get(name)
		if name == "for_each" {
			v = entryOf(v, a.Key)
			if list := numbered.FindStringSubmatch(graph.PyStr(v)); list != nil && list[1] == list[4] && list[2] == list[5] && a.Key.Kind == graph.StringKey {
				if n, err := strconv.Atoi(a.Key.Str); err == nil {
					v = graph.Str("${" + list[3] + "[" + strconv.Itoa(n) + "]}")
				}
			}
		}
		if onlyInSource(name) {
			c.follow(at, mine, sourceRefs(v, false), selector{}, nil)
			continue
		}
		// A count says how many there are; one goes with one of those counted.
		sel := selector{}
		if name == "count" && a.Key.Kind == graph.IntKey {
			sel = selector{paired: true, key: a.Key}
		}
		expression, inPlan := expressions[name]
		if config != nil && !inPlan {
			continue // not in this version of the code, or only constants
		}
		c.follow(at, mine, both(expression, block.Get(name), v, config != nil, name == "depends_on"), sel, nil)
	}
}

// numbered is a for_each over a list whose keys are the places in it:
// {for i, x in var.list : i => x}.
var numbered = regexp.MustCompile(`^\$\{\{\s*for\s+(\w+)\s*,\s*(\w+)\s+in\s+([\w.-]+)\s*:\s*(\w+)\s*=>\s*(\w+)\s*\}\}$`)

// entryOf returns the entry of a for_each map for an instance, if the source
// has the map itself.
func entryOf(v graph.Value, key graph.InstanceKey) graph.Value {
	if d, ok := v.(*graph.Dict); ok && key.Kind == graph.StringKey && d.Has(key.Str) {
		return d.Get(key.Str)
	}
	return v
}

// both joins what the plan and the source say of one expression: the
// references of the plan, with the index that the source has for them. narrowed
// is the part of the source that matters.
func both(plan, source, narrowed graph.Value, hasPlan, bare bool) []ref {
	refs := sourceRefs(narrowed, bare)
	if !hasPlan {
		return refs
	}
	listed := planRefs(plan)
	all := sourceRefs(source, bare)
	has := func(refs []ref, r ref) bool { return slices.ContainsFunc(refs, r.same) }
	// Blocks inside a block can be dynamic too.
	var out []ref
	for _, r := range refs {
		if has(listed, r) || hasDynamic(source) {
			out = append(out, r)
		}
	}
	for _, r := range listed {
		if !has(all, r) {
			out = append(out, r)
		}
	}
	return out
}

func hasDynamic(v graph.Value) bool {
	switch v := v.(type) {
	case *graph.Dict:
		if v.Has("dynamic") {
			return true
		}
		for _, x := range v.All() {
			if hasDynamic(x) {
				return true
			}
		}
	case *graph.List:
		return slices.ContainsFunc(v.Items, hasDynamic)
	}
	return false
}

// sourceRefs returns the references in a value of the source. bare is set for
// depends_on, whose items may be written without ${ }.
func sourceRefs(v graph.Value, bare bool) []ref {
	var out []ref
	switch v := v.(type) {
	case graph.Str:
		if bare && !strings.Contains(string(v), "${") {
			return scanExpression(string(v))
		}
		return scanTemplate(string(v))
	case *graph.List:
		for _, x := range v.Items {
			out = append(out, sourceRefs(x, bare)...)
		}
	case *graph.Dict:
		for key, x := range v.All() {
			out = append(out, scanTemplate(key)...)
			out = append(out, sourceRefs(x, bare)...)
		}
	}
	return out
}

// planRefs returns the references in a value of the plan's configuration: an
// expression, blocks of them, or the list of depends_on.
func planRefs(v graph.Value) []ref {
	var out []ref
	switch v := v.(type) {
	case *graph.Dict:
		if list, ok := v.Get("references").(*graph.List); ok {
			return planned(list)
		}
		if v.Len() == 1 && v.Has("constant_value") {
			return nil // which may look like a block
		}
		for _, x := range v.All() {
			out = append(out, planRefs(x)...)
		}
	case *graph.List:
		for _, x := range v.Items {
			if _, isText := x.(graph.Str); isText {
				return planned(v)
			}
			out = append(out, planRefs(x)...)
		}
	}
	return out
}

// narrow follows attribute names and then an index into a value, as far as it is
// written out. It returns the index if that is still to be applied, and false if
// the value is a list or map of which it cannot be told what is meant.
func narrow(v graph.Value, names []string, sel selector) (graph.Value, selector, bool) {
	for _, name := range names {
		d, ok := v.(*graph.Dict)
		if !ok || !d.Has(name) {
			break
		}
		v = d.Get(name)
	}
	if sel.kind == noIndex && !sel.paired {
		return v, sel, true
	}
	switch x := v.(type) {
	case *graph.List:
		if sel.key.Kind == graph.IntKey && sel.kind != otherIndex && len(x.Items) > 0 {
			at := sel.key.Int
			if sel.paired { // as element() does
				at %= len(x.Items)
			}
			if at < len(x.Items) {
				return x.Items[at], selector{}, true
			}
		}
	case *graph.Dict:
		if sel.key.Kind == graph.StringKey && sel.kind != otherIndex && x.Has(sel.key.Str) {
			return x.Get(sel.key.Str), selector{}, true
		}
	default:
		return v, sel, true
	}
	return v, selector{}, sel.paired || len(sourceRefs(v, false)) < 2
}

// follow goes from references to the resources they lead to.
func (c *collector) follow(at place, mine own, refs []ref, sel selector, via []string) {
	for _, r := range refs {
		if r.inIndex {
			continue
		}
		switch r.kind {
		case toResource:
			c.target(at, mine, r, sel, via)
		case toVariable:
			c.variable(at, r, selectorOf(r, mine, sel), via)
		case toLocal:
			c.local(at, r, selectorOf(r, mine, sel), via)
		case toModule:
			c.output(at, mine, r, selectorOf(r, mine, sel), via)
		}
	}
}

// enter reports whether a definition is new for the current attribute; it ends
// circles, and keeps the work small.
func (c *collector) enter(at place, what string, r ref, sel selector) bool {
	id := fmt.Sprint(c.attribute, sel.kind, sel.paired, sel.key.String()) + "|" + graph.Address{Module: at.steps}.ModulePath() + "|" + what + "|" + strings.Join(r.path, ".")
	for _, known := range at.known {
		if !known {
			id += "?"
		}
	}
	if c.seen[id] {
		return false
	}
	c.seen[id] = true
	return true
}

func hop(via []string, name string) []string { return append(slices.Clone(via), name) }

func (c *collector) variable(at place, r ref, sel selector, via []string) {
	if at.module.parent == nil || !c.enter(at, "var."+r.name, r, sel) {
		return // a value from outside the configuration
	}
	args, exprs := at.module.arguments(), at.module.call.GetDict("expressions")
	outer, mine := at.leave()
	whole := args.Get(r.name)
	name := joinPath(at.module.path, "var."+r.name)
	part, sel, told := narrow(whole, r.path, sel)
	if !told {
		c.unclear = append(c.unclear, name)
		return
	}
	expression, given := exprs.Lookup(r.name)
	hasPlan := at.module.call != nil
	if hasPlan && !given {
		return // the default, which is a constant
	}
	c.follow(outer, mine, both(expression, whole, part, hasPlan, false), sel, hop(via, name))
}

func (c *collector) local(at place, r ref, sel selector, via []string) {
	if at.module.source == nil || !c.enter(at, "local."+r.name, r, sel) {
		return
	}
	v, ok := at.module.source.locals[r.name]
	if !ok {
		return
	}
	name := joinPath(at.module.path, "local."+r.name)
	part, sel, told := narrow(v, r.path, sel)
	if !told {
		c.unclear = append(c.unclear, name)
		return
	}
	c.follow(at, own{}, sourceRefs(part, false), sel, hop(via, name))
}

func (c *collector) output(at place, mine own, r ref, sel selector, via []string) {
	key, known := r.key, r.index == literalIndex
	if r.index == noIndex {
		call := at.module.calls[r.name]
		known = call != nil && !call.call.Has("count_expression") && !call.call.Has("for_each_expression")
	}
	if r.index == ownIndex {
		key, known = mine.key, mine.known
	}
	inner := at.enter(r.name, key, known)
	if inner.module == nil || len(r.path) == 0 || !c.enter(inner, "output."+r.path[0], r, sel) {
		return // a whole module says nothing about its resources
	}
	name := r.path[0]
	var whole graph.Value
	if inner.module.source != nil {
		whole = inner.module.source.outputs[name].Get("value")
	}
	part, sel, told := narrow(whole, r.path[1:], sel)
	if !told {
		c.unclear = append(c.unclear, joinPath(inner.module.path, name))
		return
	}
	declared, inPlan := inner.module.plan.GetDict("outputs").Lookup(name)
	config, _ := declared.(*graph.Dict)
	c.follow(inner, own{}, both(config.Get("expression"), whole, part, inPlan, false), sel, hop(via, joinPath(inner.module.path, name)))
}

func (c *collector) target(at place, mine own, r ref, sel selector, via []string) {
	t := enrich.TypedReference{
		Module: at.steps, Known: at.known, Type: r.typ, Name: r.name, Data: r.data, Attribute: c.attribute, Via: via,
	}
	switch {
	case r.index == literalIndex:
		t.Select, t.Key = enrich.SelectKey, r.key
	case r.index == ownIndex && mine.known:
		t.Select, t.Key = enrich.SelectKey, mine.key
	case r.index == ownIndex:
		t.Select = enrich.SelectUnknown
	case r.paired && mine.known && mine.key.Kind != graph.NoKey:
		t.Select, t.Key = enrich.SelectPaired, mine.key
	case r.index == otherIndex:
		t.Select = enrich.SelectUnknown
	case sel.paired:
		t.Select, t.Key = enrich.SelectPaired, sel.key
	case sel.kind == literalIndex:
		t.Select, t.Key = enrich.SelectKey, sel.key
	case sel.kind == otherIndex, r.planned:
		t.Select = enrich.SelectUnknown
	}
	c.found = append(c.found, t)
}
