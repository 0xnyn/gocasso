package shaping

import (
	"context"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
)

// GroupRepeatedTypes is group_repeated_types, step 17: a type with many icons
// outside any box gets a box of its own. Only AWS sets a minimum.
//
// Upstream quirk (KW-100): this runs after reverse_relations, but a node that still
// points at a box, for whatever reason, counts as inside it.
func GroupRepeatedTypes(ctx context.Context, st *enrich.State, env enrich.Env) error {
	t := &env.Rules.Tables
	if t.RepeatedTypeBoxMinimum == 0 || len(t.LogicalGroupNodes) == 0 {
		return nil
	}
	return handlers.Guard(func(_ context.Context, st *enrich.State, env enrich.Env) error {
		handlers.GroupRepeated(st, env, t.RepeatedTypeBoxMinimum, t.LogicalGroupNodes[0])
		return nil
	})(ctx, st, env)
}
