package stack

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/0xnyn/gocasso/internal/ingest/terragrunt"
	"github.com/0xnyn/gocasso/internal/ingest/tfexec"
)

// PlanOptions are the choices for [PlanTerragrunt].
type PlanOptions struct {
	// Engine are the options for the runs. Dir is set.
	Engine tfexec.Options
	// Parallel is how many units are planned at once; less than 1 is 1. Each of
	// the others works in a copy of its own, and downloads its own providers
	// unless TF_PLUGIN_CACHE_DIR is set.
	Parallel int
	// Load are the choices for reading the code and more wires. PlanDir has no
	// use.
	Load LoadOptions
}

// planner is what [PlanTerragrunt] needs of terragrunt.Planner.
type planner interface {
	Find(ctx context.Context) ([]terragrunt.Found, error)
	Prepare(units []string) error
	Plan(ctx context.Context, unit string) (terragrunt.Planned, error)
	Close() error
}

// PlanTerragrunt plans the units in a folder with Terragrunt and the engine, in
// a copy, and makes a stack of them. No unit reaches its real backend, so all is
// planned as new, and what a unit takes from another comes from mock_outputs.
//
// A unit that fails stays in the stack without a plan. Its Problem says why, and
// which mock_outputs are missing if that is the reason.
func PlanTerragrunt(ctx context.Context, dir string, o PlanOptions) (*Stack, error) {
	return planTerragrunt(ctx, dir, o, func(ctx context.Context) (planner, error) {
		return terragrunt.NewPlanner(ctx, dir, o.Engine)
	})
}

func planTerragrunt(ctx context.Context, dir string, o PlanOptions, open func(context.Context) (planner, error)) (*Stack, error) {
	s, wires, err := terragruntStack(dir)
	if err != nil {
		return nil, err
	}
	if len(s.Units) == 0 {
		return nil, fmt.Errorf("no Terragrunt units found in %s", dir)
	}
	pool := make([]planner, 0, max(1, o.Parallel))
	s.close = func() error {
		var errs []error
		for _, p := range pool {
			errs = append(errs, p.Close())
		}
		return errors.Join(errs...)
	}
	fail := func(err error) (*Stack, error) { return nil, errors.Join(err, s.Close()) }
	var dirs []string
	for _, u := range s.Units {
		dirs = append(dirs, u.Dir)
	}
	for range min(max(1, o.Parallel), len(s.Units)) {
		p, err := open(ctx)
		if err != nil {
			return fail(err)
		}
		pool = append(pool, p)
		if err := p.Prepare(dirs); err != nil {
			return fail(err)
		}
	}
	if err := s.askTerragrunt(ctx, pool[0], wires); err != nil {
		return fail(err)
	}
	if err := s.planAll(ctx, pool, wires, o); err != nil {
		return fail(err)
	}
	if err := s.finish(ctx, wires, o.Load); err != nil {
		return fail(err)
	}
	return s, nil
}

// askTerragrunt adds the dependencies that Terragrunt knows. It evaluates paths
// that package units does not. The units themselves are those that were found
// before: Terragrunt also lists files that only others include.
func (s *Stack) askTerragrunt(ctx context.Context, p planner, wires *TerragruntWires) error {
	found, err := p.Find(ctx)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		s.warn("the dependencies come from the files alone, as Terragrunt did not list them: %v", err)
		return nil
	}
	for _, f := range found {
		u := s.Unit(wires.id(f.Dir))
		if u == nil {
			continue
		}
		for _, d := range f.Dependencies {
			u.depend(wires.id(d))
		}
		wires.complete(u.ID, f.Dependencies)
	}
	return nil
}

// complete fills in the path of a dependency block that could not be evaluated,
// if it is the only one, and Terragrunt knows exactly one unit more than the
// files show.
func (t *TerragruntWires) complete(id UnitID, dependencies []string) {
	c := t.configs[id]
	if c == nil {
		return
	}
	open := -1
	known := slices.Clone(c.Paths)
	for i, d := range c.Dependencies {
		if d.Dir != "" {
			known = append(known, d.Dir)
			continue
		}
		if open >= 0 {
			return
		}
		open = i
	}
	rest := slices.DeleteFunc(slices.Clone(dependencies), func(d string) bool { return slices.Contains(known, d) })
	if open >= 0 && len(rest) == 1 {
		c.Dependencies[open].Dir = rest[0]
	}
}

// planAll plans the units in the order of their dependencies, as many at once as
// there are planners. That a unit failed does not keep those that depend on it
// from being planned: they use mock_outputs in any case.
func (s *Stack) planAll(ctx context.Context, pool []planner, wires *TerragruntWires, o PlanOptions) error {
	free := make(chan planner, len(pool))
	for _, p := range pool {
		free <- p
	}
	done := map[UnitID]chan struct{}{}
	for _, u := range s.Units {
		done[u.ID] = make(chan struct{})
	}
	var group sync.WaitGroup
	order := s.order()
	place := map[UnitID]int{}
	for i, u := range order {
		place[u.ID] = i
	}
	crashes := make([]any, len(order))
	for i, u := range order {
		// Taking the planner here, and not in the goroutine, keeps the order.
		for _, d := range u.Deps {
			if at, ok := place[d]; ok && at < i { // later ones are part of a circle
				<-done[d]
			}
		}
		p := <-free
		group.Add(1)
		go func() {
			defer group.Done()
			defer close(done[u.ID])
			defer func() { free <- p }()
			// Whoever called can recover from a panic only in its own goroutine.
			defer func() { crashes[i] = recover() }()
			if u.Problem == "" && ctx.Err() == nil {
				s.planUnit(ctx, p, u, wires, o)
			}
		}()
	}
	group.Wait()
	for _, p := range crashes {
		if p != nil {
			panic(p)
		}
	}
	return ctx.Err()
}

func (s *Stack) planUnit(ctx context.Context, p planner, u *Unit, wires *TerragruntWires, o PlanOptions) {
	o.Load.progress("Planning %s", u.ID)
	planned, err := p.Plan(ctx, u.Dir)
	if err != nil {
		u.Problem = "it could not be planned: " + err.Error()
		missing := wires.missingMocks(u.ID)
		if terragrunt.LacksOutputs(err) && len(missing) > 0 {
			u.Problem = "it could not be planned, because outputs of other units are not known. " + strings.Join(missing, ". ")
		}
		return
	}
	u.Plan, u.Graph, u.CodePath, u.MockCreds = planned.Plan, planned.Graph, planned.Dir, planned.MockCreds
	if changes := u.Plan.GetList("resource_changes"); changes == nil || len(changes.Items) == 0 {
		u.Plan, u.Problem = nil, "its plan has no resources"
	}
}

// order returns the units so that each comes after those it depends on, as far
// as there are no circles, and by ID otherwise.
func (s *Stack) order() []*Unit {
	var out []*Unit
	state := map[UnitID]bool{}
	var visit func(u *Unit)
	visit = func(u *Unit) {
		if u == nil || state[u.ID] {
			return
		}
		state[u.ID] = true
		for _, d := range u.Deps {
			visit(s.Unit(d))
		}
		out = append(out, u)
	}
	for _, u := range s.Units {
		visit(u)
	}
	return out
}

// missingMocks says for each dependency of a unit which outputs its mock_outputs
// lack.
func (t *TerragruntWires) missingMocks(id UnitID) []string {
	c := t.configs[id]
	if c == nil {
		return nil
	}
	used := map[string][]string{}
	for _, in := range c.Inputs() {
		for _, o := range in.Fed.Outputs {
			if !slices.Contains(used[o.Dependency], o.Name) {
				used[o.Dependency] = append(used[o.Dependency], o.Name)
			}
		}
	}
	var out []string
	for _, d := range c.Dependencies {
		if d.MocksOpen || d.SkipOutputs {
			continue
		}
		missing := slices.DeleteFunc(slices.Clone(used[d.Name]), func(o string) bool { return slices.Contains(d.MockNames, o) })
		where := fmt.Sprintf("the block dependency %q in %s", d.Name, relative(t.root, d.File))
		switch {
		case !d.Mocks && len(missing) > 0:
			out = append(out, fmt.Sprintf("Add mock_outputs to %s, with: %s", where, strings.Join(missing, ", ")))
		case !d.Mocks:
			out = append(out, fmt.Sprintf("Add mock_outputs, or skip_outputs = true, to %s", where))
		case len(missing) > 0:
			out = append(out, fmt.Sprintf("The mock_outputs of %s lack: %s", where, strings.Join(missing, ", ")))
		}
	}
	return out
}
