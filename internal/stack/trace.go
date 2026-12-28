package stack

import (
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/terragrunt/hclexpr"
)

// targetKind says what a reference leads to in the end.
type targetKind uint8

const (
	toResource targetKind = iota
	toInput               // a value from outside of the unit
	toData                // a data source that depends on nothing else
)

// target is the end of a chain of references within one unit.
type target struct {
	kind    targetKind
	address string            // of a resource or data source, without indexes
	key     graph.InstanceKey // if the reference names an instance
	input   Input
	// text is the reference as it would be in the root module: the address with
	// the attribute.
	text string
}

func (t target) id() string {
	return string(rune('0'+t.kind)) + t.address + t.key.String() + "|" + t.input.String() + "|" + t.text
}

// use is a reference of a managed resource, followed to its end.
type use struct {
	resource string
	place    place
	target   target
}

// place is where in a resource a reference is: names of attributes and blocks,
// and numbers of blocks. What is no attribute, such as the provider, has one
// name with a space in it, or one that no attribute has.
type place []graph.Value

// attribute returns the name of the outermost attribute or block.
func (p place) attribute() string { return graph.PyStr(p[0]) }

func (p place) in(v graph.Value) place { return append(slices.Clip(p), v) }

func (p place) String() string { return graph.PyRepr(graph.NewList(p...)) }

// configuration is the configuration in a plan, as a tree of modules, with the
// source where there is any.
//
// The plan lists the references of each expression, and the source has the
// expression itself. The plan decides what there is; the source adds what the
// plan leaves out, which are locals, dynamic, lifecycle and connection blocks,
// and which part of an object or list is meant (project/spikes/S3-plan-edges.md).
type configuration struct {
	root      *module
	modules   map[string]*module // by path
	providers *graph.Dict
	resources map[string]bool // addresses of managed resources
	dropped   []string        // references that could not be followed
}

type module struct {
	path   string // module.a.module.b, or ""
	parent *module
	name   string
	call   *graph.Dict // in the plan
	conf   *graph.Dict
	source *folder // may be nil
}

func newConfiguration(plan, source *graph.Dict, codePath string) *configuration {
	c := &configuration{modules: map[string]*module{}, resources: map[string]bool{}}
	conf := plan.GetDict("configuration")
	c.providers = conf.GetDict("provider_config")
	code := readFolders(source)
	var add func(m *module)
	add = func(m *module) {
		c.modules[m.path] = m
		m.source = code.of(m, codePath)
		for _, r := range dicts(m.conf.GetList("resources")) {
			if address, managed := blockAddress(r); managed {
				c.resources[join(m.path, address)] = true
			}
		}
		calls := m.conf.GetDict("module_calls")
		for name := range calls.All() {
			call := calls.GetDict(name)
			add(&module{path: join(m.path, "module."+name), parent: m, name: name, call: call, conf: call.GetDict("module")})
		}
	}
	c.root = &module{conf: conf.GetDict("root_module")}
	add(c.root)
	return c
}

func dicts(l *graph.List) []*graph.Dict {
	if l == nil {
		return nil
	}
	var out []*graph.Dict
	for _, v := range l.Items {
		if d, ok := v.(*graph.Dict); ok {
			out = append(out, d)
		}
	}
	return out
}

func join(module, local string) string {
	if module == "" {
		return local
	}
	return module + "." + local
}

// blockAddress returns the address of a resource block within its module.
func blockAddress(r *graph.Dict) (address string, managed bool) {
	kind, _ := r.GetStr("type")
	name, _ := r.GetStr("name")
	mode, _ := r.GetStr("mode")
	if mode == "data" {
		kind = "data." + kind
	}
	return kind + "." + name, mode == "managed"
}

func (m *module) block(address string) *graph.Dict {
	for _, r := range dicts(m.conf.GetList("resources")) {
		if a, _ := blockAddress(r); a == address {
			return r
		}
	}
	return nil
}

// ref is a reference in a module.
type ref struct {
	hclexpr.Ref
	// whole is set for an entry of depends_on: it is all of a module that counts.
	whole bool
}

// key says what a reference is to, without the part of it.
func (r ref) key() string {
	n := 1
	switch r.Root {
	case "module", "data":
		n = 2
	case "each", "count", "path", "terraform", "tofu", "self":
		n = 0
	}
	var b strings.Builder
	b.WriteString(r.Root)
	for _, s := range r.Path {
		if n == 0 {
			break
		}
		if s.Kind == hclexpr.Name && !s.Key {
			b.WriteString(s.String())
			n--
		}
	}
	return b.String()
}

// planRefs returns the references in a value of the plan's configuration: an
// expression, blocks of them of any depth, or the list of depends_on.
func planRefs(v graph.Value) []ref {
	var out []ref
	switch v := v.(type) {
	case *graph.Dict:
		if list, ok := v.Get("references").(*graph.List); ok {
			return listed(list, false)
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
				return listed(v, true)
			}
			out = append(out, planRefs(x)...)
		}
	}
	return out
}

// listed reads a list of references. Terraform writes each with all its
// prefixes after it, as in a.b[0].id, a.b[0], a.b; those are no references of
// their own.
func listed(list *graph.List, whole bool) []ref {
	var out []ref
	previous := ""
	for _, item := range list.Items {
		text, _ := item.(graph.Str)
		s := string(text)
		isPrefix := len(s) < len(previous) && strings.HasPrefix(previous, s) && strings.ContainsRune(".[", rune(previous[len(s)]))
		previous = s
		if r, ok := hclexpr.ParseRef(s); ok && !isPrefix {
			out = append(out, ref{r, whole})
		}
	}
	return out
}

// sourceRefs returns the references in a part of a value of the source. ok is
// false if it cannot be read.
func sourceRefs(v graph.Value, path hclexpr.Path) (refs []ref, ok bool) {
	e, err := hclexpr.FromValue(v)
	if err != nil {
		return nil, false
	}
	for _, r := range e.Select(path, nil) {
		refs = append(refs, ref{Ref: r})
	}
	return refs, true
}

// both joins what the plan and the source say of a part of one expression. The
// source is only believed if it has all that the plan has: else it is not the
// code that was planned, or it has something this package does not understand.
// The plan alone does not say which part is meant, so then all of it counts.
func both(plan, source graph.Value, inSource bool, path hclexpr.Path) []ref {
	inPlan := planRefs(plan)
	if !inSource {
		return inPlan
	}
	all, ok := sourceRefs(source, nil)
	if !ok {
		return inPlan
	}
	known := map[string]bool{}
	for _, r := range all {
		known[r.key()] = true
	}
	for _, r := range inPlan {
		if !known[r.key()] {
			return inPlan
		}
	}
	part, _ := sourceRefs(source, path)
	return part
}

// follower follows references to their ends and visits each only once.
type follower struct {
	c     *configuration
	seen  map[string]bool
	found []target
	// stop ends at data sources, which Terraform's graph has as nodes.
	stop bool
}

func (c *configuration) follow(m *module, refs []ref) []target {
	f := follower{c: c, seen: map[string]bool{}}
	f.refs(m, refs)
	return f.found
}

func (f *follower) add(t target) {
	if !slices.ContainsFunc(f.found, func(o target) bool { return o.id() == t.id() }) {
		f.found = append(f.found, t)
	}
}

func (f *follower) drop(m *module, r ref, why string) {
	text := join(m.path, r.String()) + ": " + why
	if !slices.Contains(f.c.dropped, text) {
		f.c.dropped = append(f.c.dropped, text)
	}
}

func (f *follower) refs(m *module, refs []ref) {
	for _, r := range refs {
		id := m.path + "|" + r.String()
		if r.whole {
			id += "|*"
		}
		if f.seen[id] {
			continue
		}
		f.seen[id] = true
		f.ref(m, r)
	}
}

func (f *follower) ref(m *module, r ref) {
	switch r.Root {
	case "each", "count", "self", "path", "terraform", "tofu", "ephemeral", "provider":
		// for_each and count are attributes of their own.
	case "var":
		if name := r.Path.Names(1); name != nil {
			f.variable(m, name[0], r.Path[1:])
		}
	case "local":
		if name := r.Path.Names(1); name != nil {
			f.local(m, r, name[0])
		}
	case "module":
		f.output(m, r)
	case "data":
		if names := r.Path.Names(2); names != nil {
			f.data(m, names[0], names[1], r.Path[2:])
		}
	case "resource":
		if names := r.Path.Names(2); names != nil {
			f.resource(m, r, names[0], names[1], r.Path[2:])
		}
	default:
		if name := r.Path.Names(1); name != nil {
			f.resource(m, r, r.Root, name[0], r.Path[1:])
		}
	}
}

func (f *follower) resource(m *module, r ref, kind, name string, path hclexpr.Path) {
	address := join(m.path, kind+"."+name)
	if !f.c.resources[address] {
		// The name of a for expression that was not understood, or drift.
		f.drop(m, r, "there is no such resource in the plan's configuration")
		return
	}
	f.add(target{kind: toResource, address: address, key: instanceKey(path), text: address + path.String()})
}

// instanceKey returns the index that a path starts with, if it is a constant.
func instanceKey(path hclexpr.Path) graph.InstanceKey {
	if len(path) > 0 && path[0].Kind == hclexpr.Index {
		return graph.InstanceKey{Kind: graph.IntKey, Int: path[0].Index}
	}
	if len(path) > 0 && path[0].Kind == hclexpr.Name && path[0].Key {
		return graph.InstanceKey{Kind: graph.StringKey, Str: path[0].Name}
	}
	return graph.InstanceKey{}
}

func (f *follower) variable(m *module, name string, path hclexpr.Path) {
	if m.parent == nil {
		f.add(target{kind: toInput, input: Input{Variable: name, Path: path}})
		return
	}
	argument := m.call.GetDict("expressions").Get(name)
	if argument == nil {
		return // the default, which is a constant
	}
	written, ok := m.parent.source.argument(m.name, name)
	f.refs(m.parent, both(argument, written, ok, path))
}

func (f *follower) local(m *module, r ref, name string) {
	v, ok := m.source.local(name)
	if !ok {
		f.drop(m, r, "the plan does not have the definition of locals, and there is no source for it")
		return
	}
	refs, ok := sourceRefs(v, r.Path[1:])
	if !ok {
		f.drop(m, r, "the definition is not understood")
		return
	}
	f.refs(m, refs)
}

func (f *follower) output(m *module, r ref) {
	name := r.Path.Names(1)
	if name == nil {
		return
	}
	child := f.c.modules[join(m.path, "module."+name[0])]
	if child == nil {
		f.drop(m, r, "there is no such module in the plan's configuration")
		return
	}
	path := r.Path[1:]
	if len(path) > 0 && (path[0].Kind != hclexpr.Name || path[0].Key) {
		path = path[1:] // the index of the module instance
	}
	if r.whole && len(path) == 0 {
		for address := range f.c.resources {
			if strings.HasPrefix(address, child.path+".") {
				f.add(target{kind: toResource, address: address})
			}
		}
		return
	}
	outputs := child.conf.GetDict("outputs")
	names := outputs.Keys() // the module as an object
	if len(path) > 0 && path[0].Kind == hclexpr.Name {
		names, path = []string{path[0].Name}, path[1:]
	}
	for _, n := range names {
		f.refs(child, f.c.outputRefs(child, n, path))
	}
}

// outputRefs returns the references in a part of an output of a module.
func (c *configuration) outputRefs(m *module, name string, path hclexpr.Path) []ref {
	output := m.conf.GetDict("outputs").GetDict(name)
	written, ok := m.source.output(name)
	return append(both(output.Get("expression"), written, ok, path), planRefs(output.Get("depends_on"))...)
}

// data goes through a data source to what its arguments refer to. The state of
// another root module is an input.
func (f *follower) data(m *module, kind, name string, path hclexpr.Path) {
	local := "data." + kind + "." + name
	address := join(m.path, local)
	block := m.block(local)
	if block == nil {
		f.drop(m, ref{Ref: hclexpr.Ref{Root: local, Path: path}}, "there is no such data source in the plan's configuration")
		return
	}
	if f.stop {
		f.add(target{kind: toData, address: address})
		return
	}
	if kind == "terraform_remote_state" {
		if len(path) > 0 && (path[0].Kind != hclexpr.Name || path[0].Key) {
			path = path[1:]
		}
		if len(path) > 0 && path[0].Name == "outputs" {
			path = path[1:]
		}
		f.add(target{kind: toInput, input: Input{RemoteState: address, Path: path}})
		return
	}
	before := len(f.found)
	for _, a := range f.c.attributes(m, block) {
		f.refs(a.module, a.refs)
	}
	if len(f.found) == before {
		f.add(target{kind: toData, address: address})
	}
}

// attribute is one argument of a resource, or of a block in it, with its
// references.
type attribute struct {
	place  place
	module *module // where the references stand
	refs   []ref
}

// attributes returns what a resource refers to, by attribute, with what holds
// for its whole module and its provider.
func (c *configuration) attributes(m *module, block *graph.Dict) []attribute {
	var out []attribute
	add := func(name string, at *module, refs []ref) {
		if len(refs) > 0 {
			out = append(out, attribute{place{graph.Str(name)}, at, refs})
		}
	}
	address, _ := blockAddress(block)
	written := m.source.resource(address)
	expressions := block.GetDict("expressions")
	for name, v := range expressions.All() {
		x, ok := written.Lookup(name)
		out = append(out, nested(m, place{graph.Str(name)}, v, x, ok)...)
	}
	for name, key := range map[string]string{"count": "count_expression", "for_each": "for_each_expression"} {
		if v := block.Get(key); v != nil {
			x, ok := written.Lookup(name)
			add(name, m, both(v, x, ok, nil))
		}
	}
	add("depends_on", m, planRefs(block.Get("depends_on")))
	for _, p := range dicts(block.GetList("provisioners")) {
		add("provisioner", m, planRefs(p.Get("expressions")))
	}
	for _, name := range []string{"dynamic", "lifecycle", "connection", "provisioner"} {
		if v, ok := written.Lookup(name); ok {
			refs, _ := sourceRefs(v, nil)
			// Of these only what certainly is a reference to a block counts.
			add(name, m, slices.DeleteFunc(refs, func(r ref) bool { return !c.exists(m, r) }))
		}
	}
	for at := m; at.parent != nil; at = at.parent {
		for _, key := range []string{"count_expression", "for_each_expression", "depends_on"} {
			add(strings.TrimSuffix(key, "_expression")+" of "+at.path, at.parent, planRefs(at.call.Get(key)))
		}
	}
	if key, ok := block.GetStr("provider_config_key"); ok {
		if p, at := c.provider(key); p != nil {
			add("provider", at, planRefs(p.Get("expressions")))
		}
	}
	slices.SortStableFunc(out, func(a, b attribute) int { return strings.Compare(a.place.String(), b.place.String()) })
	return out
}

// nested goes into the blocks of a value of the plan's configuration, and at the
// same time into those of the source, down to expressions.
func nested(m *module, at place, plan, source graph.Value, inSource bool) []attribute {
	var out []attribute
	switch v := plan.(type) {
	case *graph.List:
		blocks, _ := source.(*graph.List)
		for i, x := range v.Items {
			if _, isBlock := x.(*graph.Dict); !isBlock {
				break
			}
			known := inSource && blocks != nil && len(blocks.Items) == len(v.Items)
			var y graph.Value
			if known {
				y = blocks.Items[i]
			}
			out = append(out, nested(m, at.in(graph.Int(i)), x, y, known)...)
		}
		return out
	case *graph.Dict:
		if v.Has("references") || v.Len() == 1 && v.Has("constant_value") {
			break
		}
		block, _ := source.(*graph.Dict)
		if list, ok := source.(*graph.List); ok && len(list.Items) == 1 {
			block, _ = list.Items[0].(*graph.Dict) // such as timeouts, of which there is one
		}
		for name, x := range v.All() {
			y, ok := block.Lookup(name)
			out = append(out, nested(m, at.in(graph.Str(name)), x, y, inSource && ok)...)
		}
		if block.Has("dynamic") && inSource {
			refs, _ := sourceRefs(block.Get("dynamic"), nil)
			out = append(out, attribute{at.in(graph.Str("dynamic")), m, refs})
		}
		return out
	}
	if refs := both(plan, source, inSource, nil); len(refs) > 0 {
		out = append(out, attribute{at, m, refs})
	}
	return out
}

// exists reports whether a reference is to something that the plan has.
func (c *configuration) exists(m *module, r ref) bool {
	switch r.Root {
	case "var", "local", "module", "data":
		return true
	}
	name := r.Path.Names(1)
	return name != nil && c.resources[join(m.path, r.Root+"."+name[0])]
}

// provider returns the configuration that a key means: that of the module, or
// of the nearest one around it that has any.
func (c *configuration) provider(key string) (*graph.Dict, *module) {
	path, name := "", key
	if i := strings.LastIndexByte(key, ':'); i >= 0 {
		path, name = key[:i], key[i+1:]
	}
	for {
		full := name
		if path != "" {
			full = path + ":" + name
		}
		if p := c.providers.GetDict(full); p.GetDict("expressions").Len() > 0 {
			address, _ := p.GetStr("module_address")
			if at := c.modules[address]; at != nil {
				return p, at
			}
			return p, c.root
		}
		if path == "" {
			return nil, nil
		}
		if i := strings.LastIndex(path, ".module."); i >= 0 {
			path = path[:i]
		} else {
			path = ""
		}
	}
}

// uses returns what the managed resources of the unit lead to.
func (c *configuration) uses() []use {
	var out []use
	paths := make([]string, 0, len(c.modules))
	for path := range c.modules {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	for _, path := range paths {
		m := c.modules[path]
		for _, block := range dicts(m.conf.GetList("resources")) {
			address, managed := blockAddress(block)
			if !managed {
				continue
			}
			for _, a := range c.attributes(m, block) {
				for _, t := range c.follow(a.module, a.refs) {
					out = append(out, use{join(path, address), a.place, t})
				}
			}
		}
	}
	return out
}

// output returns what a part of an output of the root module leads to. ok is
// false if there is no such output.
func (c *configuration) output(name string, path hclexpr.Path) (targets []target, ok bool) {
	if !c.root.conf.GetDict("outputs").Has(name) {
		return nil, false
	}
	return c.follow(c.root, c.outputRefs(c.root, name, path)), true
}
