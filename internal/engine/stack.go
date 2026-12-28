package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/build"
	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/annot"
	"github.com/0xnyn/gocasso/internal/enrich/steps/pipeline"
	"github.com/0xnyn/gocasso/internal/explain"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/source"
	"github.com/0xnyn/gocasso/internal/ingest/terragrunt"
	"github.com/0xnyn/gocasso/internal/ingest/tfexec"
	"github.com/0xnyn/gocasso/internal/overlay"
	scenes "github.com/0xnyn/gocasso/internal/scene/build"
	"github.com/0xnyn/gocasso/internal/stack"
)

// GroupByUnit is the choice of Options.GroupBy that draws a box for each unit.
const GroupByUnit = "unit"

// CheckGroupBy returns an error for an unknown choice, before any work is done;
// "" lets the networks decide, as in any diagram.
func CheckGroupBy(choice string) error {
	if choice == "" || choice == GroupByUnit {
		return nil
	}
	return fmt.Errorf("unknown grouping %q; there is %s", choice, GroupByUnit)
}

// Units is what a diagram of several root modules shows about them, for
// RenderOptions.Units.
type Units = scenes.Units

// asksForStack reports whether the input can only be meant as several root
// modules.
func asksForStack(in Input, opt Options) bool {
	return in.Stack != "" || in.StackPlans != "" || in.StackMap != "" || opt.GroupBy != ""
}

// stackSource returns the folder or manifest with the units, or "" if the input is
// something else. By default a folder with several Terragrunt units is one.
//
// Upstream quirk (KW-74): those are merged into one plan, and the links between
// them are guessed from names. That is what the profile terravision does.
func (c *compiler) stackSource(in Input) (string, error) {
	if asksForStack(in, c.Options) {
		if in.PlanFile != "" || in.GraphFile != "" {
			return "", errors.New("a plan file is about one root module; for several, name the folder with a plan for each " +
				"(--stack-plans), or list them in a manifest (--stack)")
		}
		return c.path(cmp.Or(in.Stack, in.Source)), nil
	}
	if c.report.Kind == KindPlan || in.Source == "" || !c.Steps.Corrections.Has(exactWires) {
		return "", nil
	}
	dir := c.path(in.Source)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", nil //nolint:nilerr // a URL, or an error that fetch explains
	}
	found, err := terragrunt.Detect(dir)
	if err != nil || !found.Multi() {
		return "", err
	}
	return dir, nil
}

// stack makes the finished graph of several root modules.
func (c *compiler) stack(ctx context.Context, from string, in Input, ai *advisor) (*enrich.State, error) {
	c.report.Kind = KindStack
	limited, cancel := withTimeout(ctx, c.Timeout)
	defer cancel()
	s, root, err := c.loadStack(limited, from, in)
	if err != nil {
		return nil, err
	}
	c.close = s.Close
	c.sourceDir = root
	for _, w := range s.Warnings {
		c.report.warn(w)
	}
	for _, u := range s.Units {
		c.report.MockCreds = c.report.MockCreds || u.MockCreds
	}
	limited, cancel = withTimeout(ctx, c.Timeout)
	defer cancel()
	result, err := stack.Compile(limited, s, stack.CompileOptions{
		Steps: c.Steps, Warnings: c.unitWarning,
		Rest: func(ctx context.Context, merged *enrich.State, env enrich.Env, done int) error {
			return c.finishStack(ctx, root, merged, env, done)
		},
	})
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return nil, fmt.Errorf("stopped: the graph was not finished after %v (GOCASSO_TIMEOUT_MINUTES): %w", c.Timeout, err)
	}
	if err != nil {
		return nil, err
	}
	st := result.State
	env, err := environment(st)
	if err != nil {
		return nil, err
	}
	env.Options, env.Warnings = c.Steps, func(w enrich.Warning) { c.report.Warnings = append(c.report.Warnings, w) }
	if c.report.history != nil {
		c.report.history.Observe("separate units", st, env)
		c.report.chains = chainsOf(result)
	}
	if err := checkFlows(st, env); err != nil {
		return nil, err
	}
	if c.Steps.Corrections.Has(exactWires) && len(s.Units) > 1 {
		st.MarkCorrected(exactWires)
	}
	c.unitReport(s, result)
	if err := finish(ctx, st, c.Options, ai, root, []string{c.Steps.WorkDir, root}); err != nil {
		return nil, err
	}
	c.report.Units = unitsOf(result)
	if c.GroupBy == "" {
		return st, nil
	}
	grouped, boxes, err := result.ByUnit()
	if err != nil {
		return nil, err
	}
	c.report.Units.Boxes, c.report.Units.Emptied = map[string]string{}, map[string]bool{}
	for id, box := range boxes {
		c.report.Units.Boxes[string(id)] = box
	}
	for node, links := range st.Graph.All() {
		if links.Len() > 0 && slices.Contains(env.Rules.Tables.GroupNodes, graph.TypeOf(node)) && grouped.Graph.Get(node).Len() == 0 {
			c.report.Units.Emptied[node] = true
		}
	}
	if c.report.history != nil {
		c.report.history.Observe("group by unit", grouped, env)
	}
	return grouped, nil
}

// loadStack reads or makes the plans. root is the folder that it is all in.
func (c *compiler) loadStack(ctx context.Context, from string, in Input) (s *stack.Stack, root string, err error) {
	info, err := os.Stat(from)
	if err != nil {
		return nil, "", fmt.Errorf("the units: %w", err)
	}
	load := stack.LoadOptions{
		Limits:  c.limits(),
		Mapping: c.path(in.StackMap), PlanDir: c.path(in.StackPlans), Progress: c.Ingest.Progress, Source: c.sourceOptions(),
	}
	for _, file := range c.Ingest.VarFiles {
		load.Source.VarFiles = append(load.Source.VarFiles, c.path(file))
	}
	if program, err := tfexec.Select(c.Ingest.Engine, c.Ingest.Env); err == nil {
		load.Engine = program.Name
	}
	switch {
	case !info.IsDir() && strings.HasSuffix(strings.ToLower(from), ".json"):
		return nil, "", fmt.Errorf("%s is a finished graph or a recorded run; plans of units, a map and a grouping are only for several root modules", from)
	case !info.IsDir() && load.PlanDir != "":
		return nil, "", fmt.Errorf("%s is a manifest and names the plans itself; --stack-plans is for a folder of Terragrunt units", from)
	case !info.IsDir():
		s, err = stack.LoadManifest(ctx, from, load)
		return s, filepath.Dir(from), err
	case load.PlanDir != "":
		s, err = stack.LoadTree(ctx, from, load)
		return s, from, err
	}
	o, err := c.engineOptions(ctx, from)
	if err != nil {
		return nil, "", err
	}
	s, err = stack.PlanTerragrunt(ctx, from, stack.PlanOptions{Engine: o, Parallel: c.Ingest.Parallel, Load: load})
	return s, from, err
}

// stepsDone is the key in the tfdata.json of a stack that says how many steps ran
// before it was written. They run for each unit alone and cannot be repeated on
// the whole, where two units can have variables of one name. TerraVision does not
// know the key and repeats them; it then misses some links between units.
const stepsDone = "gocasso_steps_done"

// resume is the part of a replay for the dump of a stack: it goes on with the
// graph and attributes as they were. It returns nil for any other dump.
func resume(dump *graph.Dict) (st *enrich.State, done int, err error) {
	n, ok := dump.Get(stepsDone).(graph.Int)
	if !ok {
		return nil, 0, nil
	}
	if n < 0 || int(n) >= len(pipeline.Steps()) {
		return nil, 0, fmt.Errorf("%s is %d", stepsDone, n)
	}
	dump = dump.DeepCopy()
	dump.Delete(stepsDone)
	st, err = enrich.FromDict(dump)
	return st, int(n), err
}

// finishStack runs the steps after the merge, with what the engine does around
// them for a single root module.
func (c *compiler) finishStack(ctx context.Context, root string, st *enrich.State, env enrich.Env, done int) error {
	if err := c.limits().Check(st.Graph); err != nil {
		return graph.Named("the stack", err)
	}
	if err := c.annotateStack(root, st); err != nil {
		return err
	}
	if err := c.redaction(st, root); err != nil {
		return err
	}
	if c.DebugDir != "" {
		st.Extras.Set(stepsDone, graph.Int(done))
		defer st.Extras.Delete(stepsDone)
		file, err := build.DebugDump(st, c.DebugDir, c.dumpRedactor(st))
		if err != nil {
			return err
		}
		c.report.DebugFile = file
	}
	if !c.Explain {
		return runFrom(ctx, st, env, done)
	}
	var err error
	c.report.env = env
	c.report.history, err = explain.TraceFrom(ctx, st, env, done)
	return err
}

// annotateStack puts the annotation files of the stack's folder and of the user
// over those of the units, in this order.
func (c *compiler) annotateStack(root string, st *enrich.State) error {
	var files []string
	for _, name := range source.FileNames() {
		file := filepath.Join(root, name)
		if info, err := os.Stat(file); err == nil && info.Mode().IsRegular() {
			files = append(files, file)
		}
	}
	if c.Annotations != "" {
		files = append(files, c.path(c.Annotations))
	}
	for _, file := range files {
		data, err := os.ReadFile(file) //nolint:gosec // the user names it
		if err != nil {
			return fmt.Errorf("read annotations: %w", err)
		}
		v, err := annot.DecodeYAML(data)
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		d, _ := v.(*graph.Dict)
		if d.Has("stack") { // the units and wires can be in the same file
			d = d.DeepCopy()
			d.Delete("stack")
		}
		if d.Has(redactKey) && filepath.Base(file) == ownFile {
			d = d.DeepCopy()
			d.Delete(redactKey)
		}
		if d.Len() == 0 || c.Steps.Corrections.Has(enrich.KW39) && !c.acceptAnnotations(d, file) {
			continue
		}
		c.Ingest.Progress("  Will use architecture annotation file : " + file)
		if st.Annotations, err = c.mergeAnnotations(st.Annotations, d, file); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
	}
	c.markAnnotations(st)
	return nil
}

// unitWarning takes a warning of a step. Those of the first steps start with the
// unit.
func (c *compiler) unitWarning(w enrich.Warning) {
	if unit, node, is := strings.Cut(w.Message, noAttributes); is {
		w.Message = unit + overlay.Address(strings.TrimSpace(node)) + " is drawn without its attributes, because the plan has none for it; " +
			"links and labels that need them can be missing"
	}
	c.report.Warnings = append(c.report.Warnings, w)
}

// lessExact starts the warnings about connections that no two resources are known
// for.
const lessExact = "Only known by unit: "

// unitReport warns of what is not drawn, or less exactly than it should be.
func (c *compiler) unitReport(s *stack.Stack, r *stack.Result) {
	for _, u := range s.Units {
		if reason, ok := r.Placeholders[u.ID]; ok {
			c.report.warn(fmt.Sprintf("the unit %s is a placeholder: %s", u.ID, reason))
		}
	}
	for _, x := range r.Connections {
		if x.Precision != stack.ResourceToResource && r.Placeholders[x.From.Unit] == "" && r.Placeholders[x.To.Unit] == "" {
			c.report.warn(fmt.Sprintf("%s%s: %s", lessExact, x, x.Reason))
		}
	}
	for _, u := range s.Units {
		for _, text := range r.Dropped[u.ID] {
			c.report.warn(fmt.Sprintf("%s: a link to another unit may be missing: %s", u.ID, text))
		}
	}
}

// unitsOf returns what the drawing shows about the units.
func unitsOf(r *stack.Result) *Units {
	units := &Units{Of: map[string]string{}}
	for node := range r.State.Graph.All() {
		var names []string
		for _, id := range r.UnitsOf(node) {
			names = append(names, string(id))
		}
		if len(names) > 0 {
			units.Of[node] = strings.Join(names, ", ")
		}
	}
	at := map[[2]stack.UnitID]int{}
	for _, c := range r.Connections {
		pair := [2]stack.UnitID{c.From.Unit, c.To.Unit}
		i, ok := at[pair]
		if !ok {
			i = len(units.Links)
			at[pair] = i
			units.Links = append(units.Links, scenes.UnitLink{From: string(pair[0]), To: string(pair[1])})
		}
		link := &units.Links[i]
		switch c.Precision {
		case stack.ResourceToResource:
			link.Exact = true
		case stack.ResourceToUnit:
			if name := c.From.Resource + c.From.Key.String(); !slices.Contains(link.Resources, name) {
				link.Resources = append(link.Resources, name)
			}
		case stack.UnitToUnit:
		}
	}
	for id, reason := range r.Placeholders {
		units.Missing = append(units.Missing, scenes.MissingUnit{Unit: string(id), Reason: reason})
	}
	slices.SortFunc(units.Missing, func(a, b scenes.MissingUnit) int { return strings.Compare(a.Unit, b.Unit) })
	return units
}

// chain is a link between resources of two units and where it is written.
type chain struct {
	from, to string // resource blocks, as the merged graph names them
	text     string
}

func chainsOf(r *stack.Result) []chain {
	var out []chain
	name := func(e stack.End) string {
		if scope := r.Scopes[e.Unit]; scope != "" {
			return scope + "." + e.Resource
		}
		return e.Resource
	}
	for _, c := range r.Connections {
		if c.Precision != stack.ResourceToResource {
			continue
		}
		var hops []string
		for _, w := range c.Chain {
			hop := w.String()
			if where := w.Origin.String(); where != "" {
				hop += " (" + where + ")"
			}
			hops = append(hops, hop)
		}
		out = append(out, chain{name(c.From), name(c.To), fmt.Sprintf("%s. Wired by %s", c, strings.Join(hops, ", then "))})
	}
	return out
}

// between says how the resources of a node or link are wired to other units.
func between(x explain.Explanation, chains []chain) []string {
	var ends [][]string // the blocks at each end; only one for a node
	switch {
	case x.Edge != nil:
		ends = [][]string{{graph.InstanceBase(x.Edge.From)}, {graph.InstanceBase(x.Edge.To)}}
	default:
		blocks := []string{graph.InstanceBase(x.Name)}
		for _, r := range x.Resources {
			blocks = append(blocks, graph.InstanceBase(r))
		}
		ends = [][]string{blocks}
	}
	var lines []string
	for _, c := range chains {
		if len(ends) == 1 && (slices.Contains(ends[0], c.from) || slices.Contains(ends[0], c.to)) ||
			len(ends) == 2 && (slices.Contains(ends[0], c.from) && slices.Contains(ends[1], c.to) ||
				slices.Contains(ends[0], c.to) && slices.Contains(ends[1], c.from)) {
			lines = append(lines, c.text)
		}
	}
	return lines
}
