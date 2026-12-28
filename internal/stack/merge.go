package stack

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/build"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/annot"
	"github.com/0xnyn/gocasso/internal/enrich/steps/pipeline"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// CompileOptions are the choices for [Compile].
type CompileOptions struct {
	// Steps are for the enrichment steps, as for a single plan.
	Steps enrich.Options
	// Annotations replaces the annotations found with the code of the units, if
	// it is not nil. Names in it are those of the merged graph.
	Annotations *graph.Dict
	// Warnings receives messages for people; it may be nil.
	Warnings func(enrich.Warning)
	// Rest runs the steps after the merge in place of Compile, for a caller that
	// records them or changes the merged state before: those of pipeline.Steps
	// from number done+1 on. The links between units are in the state already.
	Rest func(ctx context.Context, merged *enrich.State, env enrich.Env, done int) error

	// scopeAll puts every unit in a scope of its own, for the tests that led to
	// not doing so.
	scopeAll bool
}

// Result is a finished graph of a stack.
type Result struct {
	// State is finished: all enrichment steps ran.
	State *enrich.State
	// Resolution has the connections between units. Those between two resources
	// are links in State; the others are only here.
	Resolution
	// Scopes has the module that stands for a unit in the names of State, for
	// units whose names would clash with those of others. All other names are
	// Terraform's addresses.
	Scopes map[UnitID]string
	// Placeholders are the units that have no node, with the reason.
	Placeholders map[UnitID]string

	stack *Stack
	base  map[string]Resource // by name in the merged base graph
}

// Resource is a resource instance or block of a unit.
type Resource struct {
	Unit    UnitID
	Address string // as in the unit's plan
}

// recovery is the number of steps that find out what refers to what within a
// root module. They run for each unit alone, as they compare names and look up
// variables, of which another unit has its own.
const recovery = 5

// Compile makes one finished graph of a stack. Each unit goes through the base
// graph and the steps that recover references alone; then the units are merged,
// the links between them added, and the remaining steps run once on the whole.
// So a subnet of one unit ends up in the VPC of another, as if both were in one
// plan.
//
// A unit that cannot be drawn does not end the run. If none can, that is an
// error.
func Compile(ctx context.Context, s *Stack, o CompileOptions) (*Result, error) {
	r := &Result{
		Scopes: map[UnitID]string{}, Placeholders: map[UnitID]string{}, base: map[string]Resource{}, stack: s,
	}
	warn := func(w enrich.Warning) {
		if o.Warnings != nil {
			o.Warnings(w)
		}
	}
	steps := pipeline.Steps()
	parts := map[UnitID]*enrich.State{}
	var order []UnitID
	for _, u := range s.Units {
		if u.Plan == nil {
			r.Placeholders[u.ID] = u.Problem
			continue
		}
		st, err := baseState(u, o.Steps)
		if err == nil {
			err = run(ctx, st, o.Steps, steps[:recovery], func(w enrich.Warning) {
				w.Message = string(u.ID) + ": " + w.Message
				warn(w)
			})
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			r.Placeholders[u.ID] = whyNotDrawn(err)
			continue
		}
		parts[u.ID] = st
		order = append(order, u.ID)
	}
	// After the graphs are built: a unit that cannot be drawn still has a
	// configuration to trace.
	r.Resolution = s.Resolve()
	if len(order) == 0 {
		return nil, fmt.Errorf("no unit of the stack can be drawn: %s", r.reasons())
	}
	r.scope(order, parts, o.scopeAll)
	st, err := r.merge(order, parts, o)
	if err != nil {
		return nil, err
	}
	r.State = st
	if err := st.DetectProvider(); err != nil {
		return nil, err
	}
	if err := r.connect(st); err != nil {
		return nil, err
	}
	if o.Rest != nil {
		env, err := environment(st, o.Steps, warn)
		if err != nil {
			return nil, err
		}
		if err := o.Rest(ctx, st, env, recovery); err != nil {
			return nil, err
		}
	} else if err := run(ctx, st, o.Steps, steps[recovery:], warn); err != nil {
		return nil, err
	}
	r.separate(warn)
	pipeline.Finish(st)
	return r, nil
}

func (r *Result) reasons() string {
	var all []string
	for _, u := range r.stack.Units {
		if reason, ok := r.Placeholders[u.ID]; ok {
			all = append(all, fmt.Sprintf("%s: %s", u.ID, reason))
		}
	}
	return strings.Join(all, "; ")
}

func whyNotDrawn(err error) string {
	switch {
	case errors.Is(err, graph.ErrNoProvider), errors.Is(err, build.ErrNoCloudResources):
		return "it has no AWS, Azure or Google resources"
	case errors.Is(err, build.ErrNoResources):
		return "its plan creates nothing"
	}
	return err.Error()
}

// baseState builds the base graph of a unit.
func baseState(u *Unit, steps enrich.Options) (*enrich.State, error) {
	g := u.Graph
	if g == nil {
		var err error
		if g, err = u.configuration().graph(); err != nil {
			return nil, err
		}
	}
	// The base graph completes the plan in place.
	st, err := build.New(build.Input{
		Plan: u.Plan.DeepCopy(), Graph: g, CodePath: graph.Str(u.CodePath), WorkDir: steps.WorkDir, Corrections: steps.Corrections,
	})
	if err != nil {
		return nil, err
	}
	st.PlannedResources = drawable(st.Plan)
	if len(st.PlannedResources.Items) == 0 {
		return nil, build.ErrNoResources
	}
	if err := build.MakeGraph(st); err != nil {
		return nil, err
	}
	source := u.Source.DeepCopy()
	if source.GetDict("all_resource") == nil {
		source = sourceFromPlan(u.Plan)
	}
	if err := build.AddSource(st, source); err != nil {
		return nil, err
	}
	return st, st.DetectProvider()
}

// drawable returns the resource changes whose block is in the configuration.
// Others are to be deleted, and the graph does not have them.
func drawable(plan *graph.Dict) *graph.List {
	have := newConfiguration(plan, nil, "").resources
	out := graph.NewList()
	for _, change := range dicts(plan.GetList("resource_changes")) {
		address, _ := change.GetStr("address")
		if mode, _ := change.GetStr("mode"); mode != "managed" || have[blockOf(address)] {
			out.Append(change)
		}
	}
	return out
}

// blockOf returns the address of the block of an instance: without any index.
func blockOf(node string) string {
	a, err := graph.ParseAddress(node)
	if err != nil {
		return graph.InstanceBase(node)
	}
	a = a.Resource()
	for i := range a.Module {
		a.Module[i].Key = graph.InstanceKey{}
	}
	return a.String()
}

func environment(st *enrich.State, o enrich.Options, warn func(enrich.Warning)) (enrich.Env, error) {
	env, err := enrich.NewEnv(st)
	env.Options, env.Warnings = o, warn
	return env, err
}

func run(ctx context.Context, st *enrich.State, o enrich.Options, steps []enrich.StepInfo, warn func(enrich.Warning)) error {
	env, err := environment(st, o, warn)
	if err != nil {
		return err
	}
	for _, step := range steps {
		if err := step.Apply(ctx, st, env); err != nil {
			return err
		}
	}
	return nil
}

var notInName = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// scope decides which units need a scope: those with a resource whose address
// another unit has, too. The steps know no scope but a module, so the unit is
// one around its resources then. All other units keep Terraform's addresses.
func (r *Result) scope(order []UnitID, parts map[UnitID]*enrich.State, all bool) {
	owner := map[string]UnitID{}
	clash := map[UnitID]bool{}
	for _, id := range order {
		for node := range parts[id].Graph.All() {
			block := blockOf(node)
			if other, ok := owner[block]; ok && other != id {
				clash[id], clash[other] = true, true
			}
			owner[block] = id
		}
	}
	// A scope must not look like a module that some unit has.
	taken := map[string]bool{}
	for _, id := range order {
		for path := range r.stack.Unit(id).configuration().modules {
			first, _, _ := strings.Cut(strings.TrimPrefix(path, "module."), ".")
			taken[first] = true
		}
	}
	for _, id := range order {
		if !clash[id] && !all {
			continue
		}
		name := strings.Trim(notInName.ReplaceAllString(string(id), "-"), "-")
		if name == "" {
			name = "unit"
		}
		unique := name
		for n := 2; taken[unique]; n++ {
			unique = fmt.Sprintf("%s-%d", name, n)
		}
		taken[unique] = true
		r.Scopes[id] = "module." + unique
	}
}

// merge joins the states of the units after the steps that recover references.
func (r *Result) merge(order []UnitID, parts map[UnitID]*enrich.State, o CompileOptions) (*enrich.State, error) {
	m := &enrich.State{
		Graph: graph.NewGraph(), Meta: &graph.Dict{}, OriginalGraph: graph.NewGraph(), OriginalMeta: &graph.Dict{},
		GraphWithRelations: graph.NewGraph(), NodeList: graph.NewNames(), Hidden: graph.NewList(), Annotations: &graph.Dict{},
		Resources: &graph.Dict{}, Modules: &graph.Dict{}, Outputs: &graph.Dict{}, Variables: &graph.Dict{},
		Data: &graph.Dict{}, Providers: &graph.Dict{}, Locals: &graph.Dict{}, VariableMap: &graph.Dict{},
		ModuleSources: &graph.Dict{}, PlannedResources: graph.NewList(), VarFiles: graph.NewList(),
		VarFileValues: &graph.Dict{}, CodePath: graph.NewList(), Extras: &graph.Dict{},
	}
	m.UseCorrections(o.Steps.Corrections)
	plans := &planMerger{}
	routes := map[string]enrich.SubnetRoutes{}
	routed := 0 // units with route tables
	for _, id := range order {
		st := parts[id]
		scope := r.Scopes[id]
		name := func(n string) string { return join(scope, n) }
		for _, g := range [][2]*graph.Graph{{m.Graph, st.Graph}, {m.OriginalGraph, st.OriginalGraph}, {m.GraphWithRelations, st.GraphWithRelations}} {
			for node, links := range g[1].All() {
				if isRemoteState(node) {
					continue
				}
				renamed := graph.NewNames()
				for _, link := range links.All() {
					if !isRemoteState(link) {
						renamed.Append(name(link))
					}
				}
				g[0].Set(name(node), renamed)
				r.base[name(node)] = Resource{id, node}
			}
		}
		text := scopeText(scope, st)
		for node, v := range st.Meta.All() {
			m.Meta.Set(name(node), text(v))
		}
		for node, v := range st.OriginalMeta.All() {
			m.OriginalMeta.Set(name(node), v)
		}
		for _, node := range st.NodeList.All() {
			if !isRemoteState(node) {
				m.NodeList.Append(name(node))
			}
		}
		hidden, _ := m.Hidden.(*graph.List)
		for _, kind := range st.HiddenTypes() {
			if !hidden.Contains(graph.Str(kind)) {
				hidden.Append(graph.Str(kind))
			}
		}
		if err := r.mergeSource(m, st, id, scope); err != nil {
			return nil, err
		}
		if slices.ContainsFunc(st.NodeList.Slice(), isRouting) {
			routed++
		}
		for subnet, to := range st.SubnetRoutes() {
			routes[name(subnet)] = to.Rename(name)
		}
		plans.add(id, scope, st)
		m.PlannedResources.Append(plans.changesOf(st.PlannedResources, scope)...)
		for _, c := range st.CorrectionReport().Changed {
			m.MarkCorrected(c)
		}
	}
	// With tables in several units, one can be about the subnets of another, which
	// neither sees.
	if routed < 2 {
		m.SetSubnetRoutes(routes)
	}
	m.Plan = plans.plan()
	if o.Annotations != nil {
		m.Annotations = o.Annotations
	}
	return m, nil
}

// isRouting reports whether a node is a part of the routing in an AWS network.
func isRouting(node string) bool {
	return slices.Contains([]string{
		"aws_route_table", "aws_default_route_table", "aws_route", "aws_route_table_association", "aws_main_route_table_association",
	}, graph.TypeOf(node))
}

// isRemoteState reports whether a node is a terraform_remote_state data source.
// It is a wire and no part of the architecture: what it leads to is in the graph,
// or in the connections if that is not known.
func isRemoteState(node string) bool { return graph.TypeOf(node) == "terraform_remote_state" }

// mergeSource joins what later steps, redaction and labels read of the source.
// Two units can have the same files, so the ID goes in front of their names.
func (r *Result) mergeSource(m, st *enrich.State, id UnitID, scope string) error {
	for _, d := range [][2]*graph.Dict{
		{m.Modules, st.Modules},
		{m.Outputs, st.Outputs},
		{m.Variables, st.Variables},
		{m.Data, st.Data},
		{m.Providers, st.Providers},
		{m.VariableMap, st.VariableMap},
	} {
		for file, v := range d[1].All() {
			d[0].Set(string(id)+":"+file, v)
		}
	}
	for file := range st.Resources.All() {
		blocks := graph.NewList()
		for _, block := range dicts(st.Resources.GetList(file)) {
			blocks.Append(scopeBlock(block, scope))
		}
		m.Resources.Set(string(id)+":"+file, blocks)
	}
	for name, v := range st.VarFileValues.All() {
		if other, ok := m.VarFileValues.Lookup(name); ok {
			// Only redaction still reads these, by name. It must learn all values.
			v = graph.NewList(other, v)
		}
		m.VarFileValues.Set(name, v)
	}
	if path, ok := st.CodePath.(graph.Str); ok && path != "" {
		if list, ok := m.CodePath.(*graph.List); ok {
			list.Append(path)
		}
	}
	if st.Annotations.Len() == 0 {
		return nil
	}
	merged, err := annot.MergeExact(m.Annotations, st.Annotations, nil, func(string) {})
	if err != nil {
		return fmt.Errorf("%s: %w", id, err)
	}
	m.Annotations = merged
	return nil
}

// scopeBlock renames the resources in a block of all_resource, as step 1 does
// for those of modules.
func scopeBlock(block *graph.Dict, scope string) *graph.Dict {
	if scope == "" {
		return block
	}
	out := &graph.Dict{}
	for kind, v := range block.All() {
		named, ok := v.(*graph.Dict)
		if !ok {
			out.Set(kind, v)
			continue
		}
		renamed := &graph.Dict{}
		for name, body := range named.All() {
			if !strings.HasPrefix(name, "module.") {
				name = kind + "." + name
			}
			renamed.Set(scope+"."+name, body)
		}
		out.Set(kind, renamed)
	}
	return out
}

// scopeText returns a function that puts the scope before the addresses in the
// attributes of a unit. Later steps search those for names of nodes, and would
// find a resource of the same name in another unit.
func scopeText(scope string, st *enrich.State) func(graph.Value) graph.Value {
	if scope == "" {
		return func(v graph.Value) graph.Value { return v }
	}
	blocks := map[string]bool{}
	for node := range st.Graph.All() {
		blocks[blockOf(node)] = true
	}
	var apply func(v graph.Value) graph.Value
	apply = func(v graph.Value) graph.Value {
		switch v := v.(type) {
		case graph.Str:
			return graph.Str(addScope(string(v), scope, blocks))
		case *graph.List:
			out := graph.NewList()
			for _, x := range v.Items {
				out.Append(apply(x))
			}
			return out
		case *graph.Dict:
			out := &graph.Dict{}
			for k, x := range v.All() {
				out.Set(k, apply(x))
			}
			return out
		}
		return v
	}
	return apply
}

var addressInText = regexp.MustCompile(`(?:module\.[\w-]+(?:\[[^\]]*\])?\.)*[A-Za-z][\w-]*\.[A-Za-z_][\w-]*`)

func addScope(text, scope string, blocks map[string]bool) string {
	if !strings.Contains(text, ".") {
		return text
	}
	var b strings.Builder
	last := 0
	for _, at := range addressInText.FindAllStringIndex(text, -1) {
		if at[0] > 0 && strings.ContainsAny(text[at[0]-1:at[0]], ".-_/@:") {
			continue
		}
		if blocks[graph.InstanceBase(text[at[0]:at[1]])] {
			b.WriteString(text[last:at[0]] + scope + ".")
			last = at[0]
		}
	}
	return b.String() + text[last:]
}

// planMerger joins plans into one for what reads a plan after enrichment:
// overlays, and above all redaction, which must know the secrets of all units.
type planMerger struct {
	changes, drift, planned, prior *graph.List
	calls, outputs, variables      *graph.Dict
	version                        graph.Value
}

func (p *planMerger) add(id UnitID, scope string, st *enrich.State) {
	if p.changes == nil {
		p.changes, p.drift, p.planned, p.prior = graph.NewList(), graph.NewList(), graph.NewList(), graph.NewList()
		p.calls, p.outputs, p.variables = &graph.Dict{}, &graph.Dict{}, &graph.Dict{}
	}
	if p.version == nil {
		p.version = st.Plan.Get("format_version")
	}
	p.changes.Append(p.changesOf(st.Plan.GetList("resource_changes"), scope)...)
	p.drift.Append(p.changesOf(st.Plan.GetList("resource_drift"), scope)...)
	module := &graph.Dict{}
	module.Set("module", st.Plan.GetDict("configuration").Get("root_module"))
	p.calls.Set(string(id), module)
	for _, part := range []struct {
		to     *graph.List
		values *graph.Dict
	}{{p.planned, st.Plan.GetDict("planned_values")}, {p.prior, st.Plan.GetDict("prior_state").GetDict("values")}} {
		if root := part.values.GetDict("root_module"); root != nil {
			part.to.Append(root)
		}
		outputs := part.values.GetDict("outputs")
		for name := range outputs.All() {
			collect(p.outputs, name, outputs.GetDict(name))
		}
	}
	variables := st.Plan.GetDict("variables")
	for name := range variables.All() {
		collect(p.variables, name, variables.GetDict(name))
	}
}

// collect adds a value under a name that several units can have. The value is
// then the list of all.
func collect(into *graph.Dict, name string, v *graph.Dict) {
	entry := into.GetDict(name)
	if entry == nil {
		entry = &graph.Dict{}
		entry.Set("value", graph.NewList())
		into.Set(name, entry)
	}
	entry.GetList("value").Append(v.Get("value"))
	if graph.Truthy(v.Get("sensitive")) {
		entry.Set("sensitive", graph.Bool(true))
	}
}

func (p *planMerger) changesOf(list *graph.List, scope string) []graph.Value {
	var out []graph.Value
	for _, change := range dicts(list) {
		if scope == "" {
			out = append(out, change)
			continue
		}
		c := &graph.Dict{}
		for k, v := range change.All() {
			c.Set(k, v)
		}
		address, _ := change.GetStr("address")
		module, _ := change.GetStr("module_address")
		c.Set("address", graph.Str(scope+"."+address))
		c.Set("module_address", graph.Str(strings.TrimSuffix(scope+"."+module, ".")))
		out = append(out, c)
	}
	return out
}

func (p *planMerger) plan() *graph.Dict {
	root := func(modules *graph.List) *graph.Dict {
		values, module := &graph.Dict{}, &graph.Dict{}
		module.Set("child_modules", modules)
		values.Set("outputs", p.outputs)
		values.Set("root_module", module)
		return values
	}
	prior, configuration, module := &graph.Dict{}, &graph.Dict{}, &graph.Dict{}
	prior.Set("values", root(p.prior))
	module.Set("module_calls", p.calls)
	configuration.Set("root_module", module)
	out := &graph.Dict{}
	out.Set("format_version", p.version)
	out.Set("variables", p.variables)
	out.Set("planned_values", root(p.planned))
	out.Set("resource_changes", p.changes)
	if len(p.drift.Items) > 0 {
		out.Set("resource_drift", p.drift)
	}
	out.Set("prior_state", prior)
	out.Set("configuration", configuration)
	return out
}

// connect adds the links between resources of different units, in the way that
// they are there for resources of one plan at this point: the base graph has a
// link from what is needed to what needs it, and add_relations adds the
// reference the other way. For the types in the provider's list of reversed
// arrows it is the other way round.
func (r *Result) connect(st *enrich.State) error {
	provider, err := rules.Lookup(st.Provider())
	if err != nil {
		return err
	}
	reverse := provider.Tables.ReverseArrowList
	instances := map[string][]string{} // unit|block to the planned nodes
	for _, node := range st.NodeList.All() {
		at := r.base[node]
		id := string(at.Unit) + "|" + blockOf(at.Address)
		instances[id] = append(instances[id], node)
	}
	of := func(e End) []string {
		all := instances[string(e.Unit)+"|"+e.Resource]
		if e.Key.Kind == graph.NoKey {
			return all
		}
		var one []string
		for _, node := range all {
			if a, err := graph.ParseAddress(r.base[node].Address); err == nil && a.Key.String() == e.Key.String() {
				one = append(one, node)
			}
		}
		if len(one) == 0 {
			return all
		}
		return one
	}
	r.fill(st, of)
	for _, c := range r.Connections {
		if c.Precision != ResourceToResource {
			continue
		}
		for _, from := range of(c.From) {
			for _, to := range of(c.To) {
				link(st, from, to, reverse)
			}
		}
	}
	return nil
}

// fill puts references into the attributes that take values from other units,
// since some handlers read them there: the subnets of a database, for one. In
// the metadata such an attribute has nothing but a variable without a value. In
// the planned values it has what the plan was given: the real value, or a mock.
// It is a mock if the other unit does not know the value itself yet, and then
// counts as unknown.
func (r *Result) fill(st *enrich.State, of func(End) []string) {
	type attribute struct{ unit, resource, place string }
	texts := map[attribute][]string{}
	places := map[attribute]place{}
	unknown := map[attribute]bool{}
	var order []attribute
	for _, c := range r.Connections {
		if c.Precision != ResourceToResource {
			continue
		}
		for _, ref := range c.references {
			at := attribute{string(c.From.Unit), c.From.Resource, ref.place.String()}
			if places[at] == nil {
				places[at] = ref.place
				order = append(order, at)
				// With what the attribute refers to in its own unit.
				for _, u := range r.stack.Unit(c.From.Unit).configuration().uses() {
					if u.target.kind == toResource && u.resource == at.resource && u.place.String() == at.place {
						texts[at] = append(texts[at], join(r.Scopes[c.From.Unit], u.target.text))
					}
				}
			}
			texts[at] = append(texts[at], join(r.Scopes[c.To.Unit], ref.text))
			name := strings.TrimPrefix(ref.text, c.To.Resource+c.To.Key.String()+".")
			for _, node := range of(c.To) {
				v, ok := st.OriginalMeta.GetDict(node).Lookup(name)
				if !ok || v == nil || v == graph.Bool(true) {
					unknown[at] = true
				}
			}
		}
	}
	for _, at := range order {
		text := "${" + texts[at][0] + "}"
		if len(texts[at]) > 1 {
			text = "${[" + strings.Join(texts[at], ", ") + "]}"
		}
		for _, node := range of(End{Unit: UnitID(at.unit), Resource: at.resource}) {
			setAt(st.Meta.Get(node), places[at], graph.Str(text))
			if unknown[at] {
				setAt(st.OriginalMeta.Get(node), places[at], graph.Bool(true))
			}
		}
	}
}

// setAt sets a value that is there already.
func setAt(v graph.Value, at place, to graph.Value) {
	for i, step := range at {
		last := i == len(at)-1
		switch step := step.(type) {
		case graph.Str:
			if l, ok := v.(*graph.List); ok && len(l.Items) == 1 {
				v = l.Items[0]
			}
			d, _ := v.(*graph.Dict)
			if !d.Has(string(step)) {
				return
			}
			if last {
				d.Set(string(step), to)
				return
			}
			v = d.Get(string(step))
		case graph.Int:
			l, ok := v.(*graph.List)
			if !ok { // one block, not in a list
				continue
			}
			if int(step) >= len(l.Items) {
				return
			}
			v = l.Items[step]
		}
	}
}

// link adds the links for one dependency. See processEdges in package build, and
// addPair in enrich/steps/relations.
func link(st *enrich.State, from, to string, reverse []string) {
	kind := graph.TypeOf(from)
	add := func(a, b string, all ...*graph.Graph) {
		for _, g := range all {
			if links := g.Get(a); links != nil {
				links.AppendNew(b)
			}
		}
	}
	if slices.ContainsFunc(reverse, func(p string) bool { return strings.HasPrefix(kind, p) }) {
		add(from, to, st.OriginalGraph, st.Graph, st.GraphWithRelations)
	} else {
		add(to, from, st.OriginalGraph, st.Graph, st.GraphWithRelations)
	}
	// add_relations reads no attributes of these.
	for _, skipped := range []string{"random", "aws_security_group", "null"} {
		if strings.HasPrefix(kind, skipped) {
			return
		}
	}
	first := func(node string) int {
		return slices.IndexFunc(reverse, func(p string) bool { return strings.Contains(graph.NoModuleName(node), p) })
	}
	target, own := first(to), first(from)
	if target >= 0 && (own < 0 || own >= target) {
		if !st.Graph.Get(from).Contains(to) {
			add(to, from, st.Graph, st.GraphWithRelations)
		}
		return
	}
	add(from, to, st.Graph, st.GraphWithRelations)
}

// UnitsOf returns the units whose resources a node of the finished graph stands
// for, sorted. It is empty for a node that enrichment made up, such as the
// internet, and can have several for one that takes in several resources.
func (r *Result) UnitsOf(node string) []UnitID {
	var found []UnitID
	for _, res := range r.ResourcesOf(node) {
		if !slices.Contains(found, res.Unit) {
			found = append(found, res.Unit)
		}
	}
	slices.Sort(found)
	return found
}

// ResourcesOf returns the resources of the units that a node stands for.
func (r *Result) ResourcesOf(node string) []Resource {
	plain, _, _ := strings.Cut(node, "~")
	var found []Resource
	add := func(name string) {
		for _, n := range []string{name, graph.WithoutOwnIndex(name)} {
			for base, res := range r.base {
				if base == n || strings.HasPrefix(base, n+"~") || strings.HasPrefix(base, n+"[") {
					if !slices.Contains(found, res) {
						found = append(found, res)
					}
				}
			}
			if len(found) > 0 {
				return
			}
		}
	}
	if res, ok := r.base[node]; ok {
		return []Resource{res}
	}
	add(plain)
	for from, into := range r.State.ConsolidatedInto.All() {
		if s, ok := into.(graph.Str); ok && (string(s) == node || string(s) == plain) {
			add(from)
		}
	}
	if len(found) == 0 {
		for _, original := range r.variantOf(plain) {
			add(original)
		}
	}
	slices.SortFunc(found, func(a, b Resource) int {
		if a.Unit != b.Unit {
			return strings.Compare(string(a.Unit), string(b.Unit))
		}
		return strings.Compare(a.Address, b.Address)
	})
	return found
}

// variantOf returns the names that a node can have had before it was drawn as a
// variant of its type.
func (r *Result) variantOf(node string) []string {
	provider, err := rules.Lookup(r.State.Provider())
	if err != nil {
		return nil
	}
	a, err := graph.ParseAddress(node)
	if err != nil {
		return nil
	}
	var names []string
	kind := a.Type
	for _, v := range provider.Tables.NodeVariants {
		if slices.ContainsFunc(v.Choices, func(c model.VariantChoice) bool { return c.Type == kind }) {
			a.Type = v.Type
			names = append(names, a.String())
		}
	}
	return names
}

// separate removes links between units that have nothing to do with each other.
// Some handlers go by names that are only unique within an account and region,
// such as that of a DB subnet group, and two units can use the same one. Nodes
// that enrichment makes one of for the whole diagram keep their links.
func (r *Result) separate(warn func(enrich.Warning)) {
	related := map[UnitID]UnitID{}
	var root func(id UnitID) UnitID
	root = func(id UnitID) UnitID {
		if up, ok := related[id]; ok && up != id {
			return root(up)
		}
		return id
	}
	for _, u := range r.stack.Units {
		for _, d := range u.Deps {
			related[root(u.ID)] = root(d)
		}
	}
	for _, c := range r.Connections {
		related[root(c.From.Unit)] = root(c.To.Unit)
	}
	shared := map[string]bool{}
	for _, into := range r.State.ConsolidatedInto.All() {
		if s, ok := into.(graph.Str); ok {
			shared[string(s)] = true
		}
	}
	isShared := func(node string) bool {
		plain, _, _ := strings.Cut(node, "~")
		return shared[plain]
	}
	units := map[string][]UnitID{}
	for node := range r.State.Graph.All() {
		units[node] = r.UnitsOf(node)
	}
	for node, links := range r.State.Graph.All() {
		for _, link := range links.Slice() {
			a, b := units[node], units[link]
			if len(a) != 1 || len(b) != 1 || a[0] == b[0] || root(a[0]) == root(b[0]) || isShared(node) || isShared(link) {
				continue
			}
			r.State.RemoveLink(node, link)
			warn(enrich.Warning{Step: "stack", Message: fmt.Sprintf(
				"%s and %s are not linked: a rule matched them by name, but their units %s and %s have nothing to do with each other",
				node, link, a[0], b[0])})
		}
	}
}
