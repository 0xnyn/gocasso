package stack

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/plan"
	"github.com/0xnyn/gocasso/internal/ingest/terragrunt"
)

// fakes are planners that give recorded plans and write down what happens.
type fakes struct {
	mu            sync.Mutex
	finished      []string
	running, most int
	closed        int
	broken        string
}

type fake struct{ all *fakes }

func (f fake) Find(context.Context) ([]terragrunt.Found, error) {
	return nil, errors.New("no such command")
}
func (f fake) Prepare([]string) error { return nil }
func (f fake) Close() error           { f.all.closed++; return nil }

func (f fake) Plan(ctx context.Context, unit string) (terragrunt.Planned, error) {
	name := filepath.Base(unit)
	f.all.mu.Lock()
	f.all.running++
	f.all.most = max(f.all.most, f.all.running)
	f.all.mu.Unlock()
	select {
	case <-time.After(20 * time.Millisecond):
	case <-ctx.Done():
	}
	f.all.mu.Lock()
	defer f.all.mu.Unlock()
	f.all.running--
	f.all.finished = append(f.all.finished, name)
	switch name {
	case f.all.broken:
		return terragrunt.Planned{}, errors.New("broken")
	case "nomocks":
		return terragrunt.Planned{}, &terragrunt.Error{Message: "is a dependency of x but detected no outputs."}
	}
	p, err := plan.LoadFile(filepath.Join("../../testdata/stack/terragrunt/plans", name, "tfplan.json"), "tofu", nil)
	return terragrunt.Planned{Plan: p, Graph: (*graph.Dict)(nil), Dir: ""}, err
}

func TestPlanning(t *testing.T) {
	const live = "../../testdata/stack/terragrunt/live"
	for _, parallel := range []int{0, 1, 3} {
		all := &fakes{broken: "data-stores"}
		s, err := planTerragrunt(t.Context(), live, PlanOptions{Parallel: parallel},
			func(context.Context) (planner, error) { return fake{all}, nil })
		if err != nil {
			t.Fatal(err)
		}
		if all.most > max(1, parallel) || parallel == 3 && all.most < 2 {
			t.Errorf("%d at once, want %d", all.most, parallel)
		}
		at := func(name string) int { return slices.Index(all.finished, name) }
		if len(all.finished) != 5 || at("network") != 0 || at("app") < at("data-stores") || at("frontend") < at("app") {
			t.Errorf("planned in the order %v", all.finished)
		}
		for id, problem := range map[UnitID]string{
			"network": "", "app": "", "frontend": "", "data-stores": "it could not be planned: broken",
			"nomocks": `Add mock_outputs to the block dependency "network" in nomocks/terragrunt.hcl, with: vpc_id`,
		} {
			if u := s.Unit(id); !strings.Contains(u.Problem, problem) || (problem == "") != (u.Problem == "") {
				t.Errorf("%s: %q", id, u.Problem)
			}
		}
		if !slices.ContainsFunc(s.Warnings, func(w string) bool { return strings.Contains(w, "Terragrunt did not list them") }) {
			t.Error(s.Warnings)
		}
		if err := s.Close(); err != nil || all.closed != max(1, parallel) {
			t.Error(err, all.closed)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := planTerragrunt(ctx, live, PlanOptions{}, func(context.Context) (planner, error) { return fake{&fakes{}}, nil }); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}
