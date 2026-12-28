package stack

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/enrich/steps/annot"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/dot"
	"github.com/0xnyn/gocasso/internal/ingest/plan"
	"github.com/0xnyn/gocasso/internal/ingest/source"
	"github.com/0xnyn/gocasso/internal/ingest/terragrunt/units"
)

// LoadOptions are the choices for loading a stack.
type LoadOptions struct {
	// Limits are for the size of each plan and graph file.
	Limits graph.Limits
	// Mapping is a mapping file with more wires, or "". See [Mapping].
	Mapping string
	// PlanDir is a folder that has the plans in subfolders named like the units,
	// which is what "terragrunt run --all --json-out-dir" writes. "" looks beside
	// each terragrunt.hcl.
	PlanDir string
	// Engine is the name of the program to mention in messages.
	Engine string
	// Source are the choices for reading the code. Its YAML decoder is set. If
	// it has no Getter, modules that are not on disk are left out, with a
	// warning: links are then traced in the plan alone.
	Source source.Options
	// SkipSource reads no code at all.
	SkipSource bool
	// Progress takes messages for people; it may be nil.
	Progress func(string)
}

func (o LoadOptions) progress(format string, args ...any) {
	if o.Progress != nil {
		o.Progress(fmt.Sprintf(format, args...))
	}
}

// LoadTree reads a folder of Terragrunt units with a plan in JSON for each,
// beside its terragrunt.hcl or in o.PlanDir. No program is run. A unit without a
// plan stays in the stack, with a Problem.
//
// The plan is tfplan.json, plan.json, or else the only file whose name ends in
// plan.json. A graph.dot beside it is used if there is one.
func LoadTree(ctx context.Context, root string, o LoadOptions) (*Stack, error) {
	s, wires, err := terragruntStack(root)
	if err != nil {
		return nil, err
	}
	if len(s.Units) == 0 {
		return nil, fmt.Errorf("no Terragrunt units found in %s; list other root modules in a manifest", root)
	}
	for _, u := range s.Units {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if u.Problem != "" {
			continue
		}
		dir := u.Dir
		if o.PlanDir != "" {
			dir = filepath.Join(o.PlanDir, filepath.FromSlash(string(u.ID)))
		}
		file, err := findPlan(dir)
		if err != nil {
			u.Problem = err.Error()
			continue
		}
		graphFile := filepath.Join(dir, "graph.dot")
		if _, err := os.Stat(graphFile); err != nil {
			graphFile = ""
		}
		s.loadPlan(u, file, graphFile, o)
	}
	return s, s.finish(ctx, wires, o)
}

// terragruntStack finds the units, without plans.
func terragruntStack(root string) (*Stack, *TerragruntWires, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, nil, err
	}
	if root, err = filepath.EvalSymlinks(root); err != nil {
		return nil, nil, err
	}
	found, err := units.Discover(root)
	if err != nil {
		return nil, nil, err
	}
	s := &Stack{}
	wires := &TerragruntWires{root: root, configs: map[UnitID]*units.Config{}, byDir: map[string]UnitID{}}
	for _, f := range found {
		u := &Unit{ID: UnitID(relative(root, f.Dir)), Dir: f.Dir}
		wires.byDir[f.Dir] = u.ID
		s.Units = append(s.Units, u)
		if f.Err != nil {
			u.Problem = "its configuration cannot be read: " + f.Err.Error()
			continue
		}
		wires.configs[u.ID] = f.Config
		for _, p := range f.Config.Problems {
			s.warn("%s: %s", u.ID, p)
		}
		u.CodePath = f.Config.SourceDir
		if !f.Config.HasSource {
			u.CodePath = f.Dir
		}
	}
	// Once all IDs are known.
	for _, u := range s.Units {
		c := wires.configs[u.ID]
		if c == nil {
			continue
		}
		for _, d := range c.Dependencies {
			if d.Dir != "" {
				u.depend(wires.id(d.Dir))
			}
		}
		for _, dir := range c.Paths {
			u.depend(wires.id(dir))
		}
	}
	return s, wires, nil
}

func (u *Unit) depend(on UnitID) {
	if on != u.ID && !slices.Contains(u.Deps, on) {
		u.Deps = append(u.Deps, on)
	}
}

func findPlan(dir string) (string, error) {
	for _, name := range []string{"tfplan.json", "plan.json"} {
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && info.Mode().IsRegular() {
			return filepath.Join(dir, name), nil
		}
	}
	files, err := filepath.Glob(filepath.Join(globEscape(dir), "*plan.json"))
	switch {
	case err != nil:
		return "", err
	case len(files) == 0:
		return "", errors.New("there is no plan for it: neither tfplan.json nor plan.json")
	case len(files) > 1:
		return "", fmt.Errorf("there are %d files that end in plan.json; call the right one plan.json", len(files))
	}
	return files[0], nil
}

func globEscape(dir string) string {
	if filepath.Separator == '\\' {
		return dir
	}
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(dir)
}

func readText(file string) (string, error) {
	data, err := os.ReadFile(file) //nolint:gosec // the user's code
	return strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(string(data)), err
}

// loadPlan reads the plan and graph of a unit. What is wrong with them is a
// Problem of the unit, not of the stack.
func (s *Stack) loadPlan(u *Unit, planFile, graphFile string, o LoadOptions) {
	o.progress("Reading the plan of %s", u.ID)
	p, err := plan.LoadFileWithin(o.Limits, planFile, cmp.Or(o.Engine, "terraform"), func(m string) { s.warn("%s: %s", u.ID, m) })
	var bad *plan.Error
	if errors.As(err, &bad) && bad.Reason == plan.NoResources {
		u.Problem = "its plan has no resources"
		return
	}
	if err != nil {
		u.Problem = err.Error()
		return
	}
	if p.GetDict("configuration").GetDict("root_module") == nil {
		u.Problem = "its plan has no configuration, so it is not the output of show -json for a plan"
		return
	}
	if graphFile != "" {
		g, err := readGraph(o.Limits, graphFile)
		if err != nil {
			u.Problem = fmt.Sprintf("%s: %v", graphFile, err)
			return
		}
		u.Graph = g
	}
	u.Plan = p
}

// readGraph reads the output of "terraform graph" of any version.
func readGraph(limits graph.Limits, file string) (*graph.Dict, error) {
	data, err := limits.ReadFile(file)
	if err != nil {
		return nil, err
	}
	data = graph.UTF8(data)
	if strings.Contains(string(data), "[root] ") {
		if data, err = dot.ResourceGraph(data); err != nil {
			return nil, err
		}
	}
	return dot.Read(data)
}

// LoadManifest reads a stack whose units a mapping file lists. No program is
// run.
func LoadManifest(ctx context.Context, file string, o LoadOptions) (*Stack, error) {
	m, err := ReadMapping(file)
	if err != nil {
		return nil, err
	}
	if len(m.Units) == 0 {
		return nil, fmt.Errorf("%s: a manifest must list units", file)
	}
	s := &Stack{}
	for _, entry := range m.Units {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		u := &Unit{ID: entry.ID, Dir: entry.Source, CodePath: entry.Source}
		for _, d := range entry.Deps {
			u.depend(d)
		}
		s.Units = append(s.Units, u)
		if entry.Plan == "" {
			u.Problem = "the manifest names no plan for it"
			continue
		}
		s.loadPlan(u, entry.Plan, entry.Graph, o)
	}
	for _, entry := range m.Units {
		for _, d := range entry.Deps {
			if s.Unit(d) == nil {
				return nil, fmt.Errorf("%s: %s depends on %q, which is not in the list", file, entry.ID, d)
			}
		}
	}
	slices.SortStableFunc(s.Units, func(a, b *Unit) int { return cmp.Compare(a.ID, b.ID) })
	manual, err := m.resolve(s)
	if err != nil {
		return nil, err
	}
	s.Wires = append(s.Wires, manual)
	return s, s.finish(ctx, nil, o)
}

// finish reads the code and sets the sources of wires. What the user lists
// comes first, and what follows from backends last.
func (s *Stack) finish(ctx context.Context, terragrunt *TerragruntWires, o LoadOptions) error {
	if o.Mapping != "" {
		m, err := ReadMapping(o.Mapping)
		if err != nil {
			return err
		}
		if len(m.Units) > 0 {
			return fmt.Errorf("%s: units can only be listed in a manifest, not for a folder of units", o.Mapping)
		}
		manual, err := m.resolve(s)
		if err != nil {
			return err
		}
		s.Wires = append(s.Wires, manual)
	}
	if terragrunt != nil {
		s.Wires = append(s.Wires, terragrunt)
	}
	if !o.SkipSource {
		for _, u := range s.Units {
			if err := s.readSource(ctx, u, o); err != nil {
				return err
			}
		}
	}
	matched := matchBackends(s)
	s.Wires = append(s.Wires, matched)
	// What is wired is a dependency, too.
	for _, w := range s.Wires {
		m, ok := w.(*ManualWires)
		if !ok {
			continue
		}
		for _, wire := range m.wires {
			s.Unit(wire.To).depend(wire.From)
		}
		for _, r := range m.remote {
			if u := s.Unit(r.unit); u != nil {
				u.depend(r.from)
			}
		}
	}
	return nil
}

// readSource reads the code of a unit. Without it links are still found, only
// not all.
func (s *Stack) readSource(ctx context.Context, u *Unit, o LoadOptions) error {
	if u.Plan == nil || u.CodePath == "" {
		return nil
	}
	if info, err := os.Stat(u.CodePath); errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir() {
		s.warn("%s: there is no folder %s; its links come from the plan alone", u.ID, u.CodePath)
		u.CodePath = ""
		return nil
	}
	opt := o.Source
	opt.YAML = annot.DecodeYAML
	if opt.WorkDir == "" {
		opt.WorkDir = u.CodePath
	}
	found, err := source.Read(ctx, []string{u.CodePath}, opt)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		s.warn("%s: the code is not used, so its links come from the plan alone: %v", u.ID, err)
		return nil
	}
	for _, w := range found.Warnings {
		s.warn("%s: %s", u.ID, w)
	}
	u.Source = found.TFData
	return nil
}
