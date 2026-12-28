package interp_test

import (
	"context"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/enrich/steps/interp"
)

func TestPrefixModuleNamesParity(t *testing.T) {
	paritytest.RunStepParity(t, "prefix_module_names", paritytest.WithStep(interp.PrefixModuleNames))
}

func TestResolveAllVariablesParity(t *testing.T) {
	paritytest.RunStepParity(t, "resolve_all_variables", paritytest.WithStep(interp.ResolveAllVariables))
}

// Both steps in a row, on one state. WithStep would run the same function in
// both places, so this one runs both and the harness's second call does
// nothing.
func TestBothStepsParity(t *testing.T) {
	paritytest.RunPipelineParity(t, "prefix_module_names", "resolve_all_variables",
		paritytest.WithStepFor(func(*paritytest.Case) enrich.Step {
			done := false
			return func(ctx context.Context, st *enrich.State, env enrich.Env) error {
				if done {
					return nil
				}
				done = true
				if err := interp.PrefixModuleNames(ctx, st, env); err != nil {
					return err
				}
				return interp.ResolveAllVariables(ctx, st, env)
			}
		}))
}
