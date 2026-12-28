package relations_test

import (
	"context"
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/enrich/steps/relations"
)

func TestInjectDataSourceNodesParity(t *testing.T) {
	paritytest.RunStepParity(t, "inject_data_source_nodes", paritytest.WithStep(relations.InjectDataSourceNodes))
}

func TestAddRelationsParity(t *testing.T) {
	paritytest.RunStepParity(t, "add_relations", paritytest.WithStep(relations.AddRelations))
}

func TestReverseRelationsParity(t *testing.T) {
	paritytest.RunStepParity(t, "reverse_relations", paritytest.WithStep(relations.ReverseRelations))
}

func TestFindBidirectionalLinksParity(t *testing.T) {
	paritytest.RunStepParity(t, "find_bidirectional_links", paritytest.WithStep(relations.FindBidirectionalLinks))
}

// inARow returns, for each case, a step that is another of steps every time it
// is run.
func inARow(steps ...enrich.Step) paritytest.Option {
	return paritytest.WithStepFor(func(*paritytest.Case) enrich.Step {
		next := 0
		return func(ctx context.Context, st *enrich.State, env enrich.Env) error {
			step := steps[next]
			next++
			return step(ctx, st, env)
		}
	})
}

func TestDataSourcesThenRelations(t *testing.T) {
	paritytest.RunPipelineParity(t, "inject_data_source_nodes", "add_relations",
		inARow(relations.InjectDataSourceNodes, relations.AddRelations))
}

func TestReverseThenBidirectional(t *testing.T) {
	paritytest.RunPipelineParity(t, "reverse_relations", "find_bidirectional_links",
		inARow(relations.ReverseRelations, relations.FindBidirectionalLinks))
}
