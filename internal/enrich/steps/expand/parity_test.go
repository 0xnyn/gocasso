package expand_test

import (
	"context"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/enrich/steps/expand"
)

func TestDetectAndSetCountsParity(t *testing.T) {
	paritytest.RunStepParity(t, "detect_and_set_counts", paritytest.WithStep(expand.DetectAndSetCounts))
}

func TestCreateMultipleResourcesParity(t *testing.T) {
	paritytest.RunStepParity(t, "create_multiple_resources", paritytest.WithStep(expand.CreateMultipleResources))
}

func TestCleanupCrossSubnetConnectionsParity(t *testing.T) {
	paritytest.RunStepParity(t, "cleanup_cross_subnet_connections",
		paritytest.WithStep(expand.CleanupCrossSubnetConnections))
}

// inTurn runs the given steps one after the other on each case, for a run over
// as many consecutive steps.
func inTurn(steps ...enrich.Step) paritytest.Option {
	return paritytest.WithStepFor(func(*paritytest.Case) enrich.Step {
		next := 0
		return func(ctx context.Context, st *enrich.State, env enrich.Env) error {
			step := steps[next]
			next++
			return step(ctx, st, env)
		}
	})
}

func TestCopyPipelineParity(t *testing.T) {
	paritytest.RunPipelineParity(t, "create_multiple_resources", "cleanup_cross_subnet_connections",
		inTurn(expand.CreateMultipleResources, expand.CleanupCrossSubnetConnections))
}
