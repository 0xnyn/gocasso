package terragrunt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/tfexec"
)

// Planner plans units one by one, for package stack: without merging them, and
// so that one that fails does not end the others. [Run] is the reference's way.
//
// It is not safe for concurrent use. Two planners are independent of each other
// and can work at the same time.
type Planner struct{ session *session }

// NewPlanner makes a private copy of a folder and checks Terragrunt's version.
// It uses the options as [Run] does.
func NewPlanner(ctx context.Context, dir string, o tfexec.Options) (_ *Planner, err error) {
	if o.Notify == nil {
		o.Notify = func(string) {}
	}
	program := tfexec.Engine{Name: "terragrunt", Path: tfexec.Find("terragrunt", o.Env)}
	if program.Path == "" {
		return nil, ErrNotFound
	}
	o.Dir = dir
	area, err := tfexec.NewArea(o)
	if err != nil {
		return nil, fmt.Errorf("prepare a folder to plan in: %w", err)
	}
	s := &session{Options: o, terragrunt: program, area: area}
	if err := s.checkVersion(ctx); err != nil {
		return nil, errors.Join(err, area.Close())
	}
	return &Planner{s}, nil
}

// Close removes the copy, and with it the code that [Planned.Dir] names.
func (p *Planner) Close() error { return p.session.area.Close() }

// Root is the real folder that is planned, absolute and without symbolic links.
func (p *Planner) Root() string { return p.session.area.Root() }

// Found is a unit as Terragrunt lists it.
type Found struct {
	// Dir and Dependencies are absolute paths. A dependency need not exist.
	Dir          string
	Dependencies []string
}

// Find asks Terragrunt for the units and their dependencies:
//
//	terragrunt find --json --dependencies
//
// Checked with version 1.2.4. That runs no engine and reads no state; it writes
// a list of objects with type, path and dependencies, the paths relative to the
// folder. A unit whose file cannot be parsed is in the list without
// dependencies. Versions before the command "find" existed give an error.
func (p *Planner) Find(ctx context.Context) ([]Found, error) {
	s := p.session
	stdout, stderr, err := s.area.Run(ctx, tfexec.Command{
		Program: s.terragrunt, Dir: s.area.Dir(), Args: []string{"find", "--json", "--dependencies"},
		Env: s.environment(), Data: true,
	})
	if ctx.Err() != nil {
		return nil, err
	}
	if err != nil {
		return nil, &Error{Message: "Terragrunt find failed:\n" + string(stderr), Err: err}
	}
	return parseFound(stdout, s.area.Root())
}

func parseFound(data []byte, root string) ([]Found, error) {
	var list []struct {
		Type         string   `json:"type"`
		Path         string   `json:"path"`
		Dependencies []string `json:"dependencies"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("the output of terragrunt find: %w", err)
	}
	absolute := func(path string) string {
		path = filepath.FromSlash(path)
		if filepath.IsAbs(path) {
			return filepath.Clean(path)
		}
		return filepath.Join(root, path)
	}
	var found []Found
	for _, e := range list {
		if e.Type != "unit" {
			continue
		}
		f := Found{Dir: absolute(e.Path)}
		for _, d := range e.Dependencies {
			f.Dependencies = append(f.Dependencies, absolute(d))
		}
		found = append(found, f)
	}
	return found, nil
}

// Planned is the plan of one unit.
type Planned struct {
	// Plan and Graph are as package plan and dot.Read return them.
	Plan, Graph *graph.Dict
	// Dir is the folder with the Terraform code of the unit, until the planner is
	// closed.
	Dir string
	// MockCreds says whether placeholder credentials were used.
	MockCreds bool
}

// Prepare writes the override that keeps every unit away from its real backend.
// It has to be called with the real paths of all units before the first is
// planned.
func (p *Planner) Prepare(units []string) error { return p.session.overrideAll(units) }

// Plan plans one unit, given by its real path.
func (p *Planner) Plan(ctx context.Context, unit string) (Planned, error) {
	s := p.session
	s.mocked = false
	u, err := s.planUnit(ctx, unit, unitName(s.area.Root(), unit))
	if err != nil {
		return Planned{}, err
	}
	return Planned{Plan: u.plan, Graph: u.graph, Dir: u.dir, MockCreds: s.mocked}, nil
}

// LacksOutputs reports whether a unit could not be planned because one that it
// depends on has no outputs yet and no mock_outputs for them.
func LacksOutputs(err error) bool {
	var e *Error
	if !errors.As(err, &e) {
		return false
	}
	text := strings.ToLower(e.Message)
	return strings.Contains(text, "detected no outputs") || strings.Contains(text, "no outputs, but mock outputs") ||
		strings.Contains(text, "unsupported attribute") && strings.Contains(text, "dependency.")
}
