package handlers

import (
	"context"
	"fmt"

	"github.com/0xnyn/gocasso/internal/enrich"
	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/rules/model"
)

// NewSteps returns the three steps that run provider code: step 3
// handle_special_cases, step 10 handle_special_resources and step 16
// match_resources. Each acts for the provider detected in the state it is given.
// For a provider without registered steps they return an
// [enrich.ErrNotImplemented].
func NewSteps(reg Registry) (handleSpecialCases, handleSpecialResources, matchResources enrich.Step) {
	handleSpecialCases = func(ctx context.Context, st *enrich.State, env enrich.Env) error {
		p, err := reg.registered(st.Provider())
		if err != nil {
			return err
		}
		return p.specialCases(ctx, st, env)
	}
	handleSpecialResources = func(ctx context.Context, st *enrich.State, env enrich.Env) error {
		if _, err := reg.registered(st.Provider()); err != nil {
			return err
		}
		return runHandlers(ctx, reg, st, env)
	}
	matchResources = func(ctx context.Context, st *enrich.State, env enrich.Env) error {
		p, err := reg.registered(st.Provider())
		if err != nil {
			return err
		}
		return p.match(ctx, st, env)
	}
	return handleSpecialCases, handleSpecialResources, matchResources
}

// runHandlers is handle_special_resources: it runs the handler entries whose
// pattern occurs in any resource type of the node list, in table order.
//
// Upstream quirk (KW-26): the pattern is a substring, so the entry aws_lb also runs for
// a plan with only an aws_lb_target_group (KW-26).
//
// Upstream quirk (KW-33): the node list is the plan's, so an entry does not run for a
// type that only an earlier step or entry added (KW-33).
func runHandlers(ctx context.Context, reg Registry, st *enrich.State, env enrich.Env) error {
	if st.NodeList == nil {
		return fmt.Errorf("handle_special_resources: the state has no node_list")
	}
	types := map[string]bool{}
	for _, node := range st.NodeList.All() {
		types[graph.TypeOf(node)] = true
	}
	made := map[string]bool{} // types that only an earlier step added
	if st.Corrects(enrich.KW33) {
		for node := range st.Graph.All() {
			if t := graph.TypeOf(node); !types[t] {
				made[t] = true
			}
		}
	}
	for i := range env.Rules.Handlers {
		h := &env.Rules.Handlers[i]
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("before handler %s: %w", h.Pattern, err)
		}
		runs := false
		for t := range types { // any match will do, so the order is irrelevant
			runs = runs || h.Matches(t)
		}
		if runs && st.Corrects(enrich.KW26) {
			runs = false
			for t := range types {
				runs = runs || graph.TypeMatches(t, h.Pattern)
			}
			if !runs {
				st.MarkCorrected(enrich.KW26)
			}
		}
		if !runs {
			for t := range made {
				runs = runs || graph.TypeMatches(t, h.Pattern)
			}
			if !runs {
				continue
			}
			st.MarkCorrected(enrich.KW33)
		}
		if err := runHandler(ctx, reg, h, st, env); err != nil {
			return fmt.Errorf("handler %s: %w", h.Pattern, err)
		}
	}
	return nil
}

func runHandler(ctx context.Context, reg Registry, h *model.HandlerConfig, st *enrich.State, env enrich.Env) error {
	run := func(context.Context, *enrich.State, enrich.Env) error { return nil }
	if h.Function != "" {
		fn, err := reg.function(st.Provider(), h.Function)
		if err != nil {
			return err
		}
		run = fn
	}
	if h.Order == model.OrderBefore {
		if err := run(ctx, st, env); err != nil {
			return err
		}
		return ApplyTransformations(ctx, reg, h.Transformations, st, env)
	}
	if err := ApplyTransformations(ctx, reg, h.Transformations, st, env); err != nil {
		return err
	}
	return run(ctx, st, env)
}
