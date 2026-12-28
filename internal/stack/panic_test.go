package stack

import (
	"context"
	"testing"

	"github.com/0xnyn/gocasso/internal/ingest/terragrunt"
)

type brokenPlanner struct{ planner }

func (brokenPlanner) Plan(context.Context, string) (terragrunt.Planned, error) { panic("boom") }

// A panic reaches whoever called, who can recover from it. In the goroutine of a
// unit it would end the program, and with it the MCP server.
func TestPanicWhilePlanning(t *testing.T) {
	t.Parallel()
	defer func() {
		if p := recover(); p != "boom" {
			t.Errorf("recovered %v", p)
		}
	}()
	s := &Stack{Units: []*Unit{{ID: "a"}, {ID: "b", Deps: []UnitID{"a"}}}}
	err := s.planAll(t.Context(), []planner{brokenPlanner{}, brokenPlanner{}}, nil, PlanOptions{})
	t.Errorf("no panic, but %v", err)
}
